package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// One key can be copied to more phones than the person meant: a friend gets the
// link, and the owner never pressed "add device". VPN apps say which phone is
// asking whenever they fetch the subscription: Happ, Incy, v2RayTun and others
// send "x-hwid" with the model and system (the header set Happ introduced). So
// each key remembers the phones that use it. The first is taken to be the
// owner's; every further one is reported in the chat, with a button that cuts
// it off.

// Phone is one app install seen fetching a key's subscription.
type Phone struct {
	Key     string `json:"key"` // a short hash; the phone's own id is never stored
	Model   string `json:"model,omitempty"`
	System  string `json:"system,omitempty"`
	App     string `json:"app,omitempty"`
	FirstMs int64  `json:"first_ms"`
	LastMs  int64  `json:"last_ms"`
	Blocked bool   `json:"blocked,omitempty"`
}

const (
	// phonesKept bounds the list, so a leaked link cannot grow it without end
	// or flood the owner with messages.
	phonesKept = 10
	// phoneSeenEvery is how often "last seen" is written. Apps refresh hourly;
	// writing the users file for each refresh would be wasted work.
	phoneSeenEvery = 6 * time.Hour
)

// clientApps are VPN apps that may fetch a subscription without sending x-hwid. Such a
// fetch is told apart by the app's name only. Anything else, like Telegram's
// link preview or a browser, is not a phone using the key and is ignored.
var clientApps = []string{
	"happ", "incy", "v2raytun", "v2rayng", "v2rayn", "streisand", "hiddify", "v2box",
	"shadowrocket", "nekobox", "nekoray", "throne", "clash", "mihomo", "flclash", "sing-box",
	"karing", "foxray", "stash", "quantumult", "loon", "surge",
}

// phoneFrom reads who is fetching the subscription. ok is false when nothing
// marks the request as coming from a VPN app on a device.
func phoneFrom(r *http.Request) (Phone, bool) {
	app := appName(r.UserAgent())
	id := strings.TrimSpace(r.Header.Get("X-Hwid"))
	if id == "" {
		if !slices.Contains(clientApps, strings.ToLower(app)) {
			return Phone{}, false
		}
		id = "app:" + strings.ToLower(app)
	}
	system := strings.TrimSpace(clean(r.Header.Get("X-Device-Os")) + " " + clean(r.Header.Get("X-Ver-Os")))
	return Phone{
		Key:    tokenHash("hwid:" + id)[:12],
		Model:  clean(r.Header.Get("X-Device-Model")),
		System: clean(system),
		App:    clean(app),
	}, true
}

// appName is the first word of a user agent: "Happ/3.1.2 ios" is Happ.
func appName(agent string) string {
	name, _, _ := strings.Cut(strings.TrimSpace(agent), "/")
	name, _, _ = strings.Cut(name, " ")
	return name
}

// clean keeps what an app sends short and printable before it is stored and
// shown in a chat.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if runes := []rune(s); len(runes) > 40 {
		s = string(runes[:40])
	}
	return s
}

// notePhone records the phone on the device's key and reports whether it is
// cut off. A phone seen for the first time on a key that already has one is
// reported to the key's owner.
func (a *App) notePhone(id int64, d Device, p Phone, now time.Time) (blocked bool) {
	if i := slices.IndexFunc(d.Phones, func(x Phone) bool { return x.Key == p.Key }); i >= 0 {
		known := d.Phones[i]
		if known.Blocked || now.Sub(time.UnixMilli(known.LastMs)) < phoneSeenEvery {
			return known.Blocked
		}
	}
	var report bool
	_, err := a.users.Update(id, func(r *UserRecord) error {
		i := slices.IndexFunc(r.Devices, func(x Device) bool { return x.Slot == d.Slot && x.SubToken == d.SubToken })
		if i < 0 {
			return errNoDevice
		}
		dev := &r.Devices[i]
		dev.Phones = slices.Clone(dev.Phones)
		if j := slices.IndexFunc(dev.Phones, func(x Phone) bool { return x.Key == p.Key }); j >= 0 {
			blocked = dev.Phones[j].Blocked
			dev.Phones[j].LastMs = now.UnixMilli()
			if p.Model != "" || p.System != "" {
				dev.Phones[j].Model, dev.Phones[j].System, dev.Phones[j].App = p.Model, p.System, p.App
			}
			return nil
		}
		if len(dev.Phones) >= phonesKept {
			return nil
		}
		p.FirstMs, p.LastMs = now.UnixMilli(), now.UnixMilli()
		report = len(dev.Phones) > 0
		dev.Phones = append(dev.Phones, p)
		return nil
	})
	if err != nil {
		return false
	}
	if report && !appOnly(id) && a.bot != nil {
		a.phoneRuns.Go(func() { a.tellNewPhone(id, d.Slot, p) })
	}
	return blocked
}

// tellNewPhone asks the owner about a phone that joined one of their keys.
func (a *App) tellNewPhone(id int64, slot string, p Phone) {
	c := a.chatFor(context.Background(), id)
	rec, _ := a.users.Get(id)
	d, ok := rec.Device(slot)
	if !ok {
		return
	}
	arg := slot + "." + p.Key
	c.show(view{"devices", t(c.lang, "phone_new", c.deviceName(d), c.phoneName(p)), keyboard(
		row(styled(action(plain(c.lang, "btn_phone_off"), "ph_off:"+arg, "x"), "danger")),
		row(action(plain(c.lang, "btn_phone_mine"), "ph_ok:"+arg, "check")),
	)})
}

func (c *chat) phoneName(p Phone) string {
	var parts []string
	for _, s := range []string{p.Model, p.System, p.App} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return plain(c.lang, "phone_unknown")
	}
	return strings.Join(parts, " · ")
}

// phoneLines lists the phones on a key for the device screen, with a button
// for each one that can be cut off. A single phone needs no button: cutting
// off the only phone is what "new key" and "disconnect" already do.
func (c *chat) phoneLines(d Device) (text string, buttons [][]button) {
	var lines []string
	var live []Phone
	for _, p := range d.Phones {
		if !p.Blocked {
			live = append(live, p)
		}
	}
	if len(live) == 0 {
		return "", nil
	}
	for _, p := range live {
		seen := time.UnixMilli(p.LastMs).In(moscow).Format("02.01 15:04")
		lines = append(lines, t(c.lang, "phone_line", c.phoneName(p), seen))
	}
	if len(live) > 1 {
		for _, p := range live {
			buttons = append(buttons, row(styled(action(plain(c.lang, "btn_phone_off_named", c.phoneName(p)),
				"ph_off:"+d.Slot+"."+p.Key, "x"), "danger")))
		}
	}
	return t(c.lang, "phones_title") + "\n" + strings.Join(lines, "\n"), buttons
}

var errNoPhone = errors.New("no such phone")

// kickPhone cuts one phone off a key. Telling a phone apart only works while
// it fetches the subscription; the VPN connection itself looks the same from
// every phone. So the key gets a new id on every server, the link stays the
// same, and the cut-off phone is refused the list from now on. The owner's own
// phones pick the new key up on their next refresh.
func (a *App) kickPhone(id int64, slot, key string) error {
	defer a.locks.lock(id)()
	rec, _ := a.users.Get(id)
	old, ok := rec.Device(slot)
	if !ok {
		return errNoDevice
	}
	i := slices.IndexFunc(old.Phones, func(p Phone) bool { return p.Key == key })
	if i < 0 {
		return errNoPhone
	}
	if old.Phones[i].Blocked {
		return nil
	}
	fresh := old
	fresh.Phones = slices.Clone(old.Phones)
	fresh.Phones[i].Blocked = true
	fresh.ID = uuid.NewString()
	if err := a.fleet.Remove(old.Email); err != nil {
		return err
	}
	if err := a.fleet.Apply(fresh, rec.ExpiresMs); err != nil {
		return err
	}
	_, err := a.users.Update(id, func(r *UserRecord) error {
		j := slices.IndexFunc(r.Devices, func(d Device) bool { return d.Slot == slot })
		if j < 0 {
			return errNoDevice
		}
		r.Devices[j] = fresh
		return nil
	})
	if err == nil {
		a.tellOwner(id, "feed_phone_off")
	}
	return err
}

func (c *chat) phoneOff(arg string) {
	slot, key, _ := strings.Cut(arg, ".")
	rec, _ := c.a.users.Get(c.id)
	d, ok := rec.Device(slot)
	if !ok {
		c.show(c.devicesView())
		return
	}
	name := plain(c.lang, "phone_unknown")
	if i := slices.IndexFunc(d.Phones, func(p Phone) bool { return p.Key == key }); i >= 0 {
		name = c.phoneName(d.Phones[i])
	}
	err := c.a.kickPhone(c.id, slot, key)
	switch {
	case errors.Is(err, errNoDevice), errors.Is(err, errNoPhone):
		c.show(c.devicesView())
		return
	case err != nil:
		c.fail("phone off", err)
		return
	}
	c.show(view{"devices", t(c.lang, "phone_off_done", name, c.deviceName(d)), keyboard(
		row(action(plain(c.lang, "btn_devices"), "dev_card:"+slot, "phone")),
		row(action(plain(c.lang, "btn_menu"), "menu", "home")),
	)})
}

func (c *chat) phoneMine(arg string) {
	slot, _, _ := strings.Cut(arg, ".")
	c.show(view{"devices", t(c.lang, "phone_mine_done"), keyboard(
		row(action(plain(c.lang, "btn_devices"), "dev_card:"+slot, "phone")),
		row(action(plain(c.lang, "btn_menu"), "menu", "home")),
	)})
}

package main

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-telegram/bot"
	"github.com/google/uuid"
)

// App is the whole service. The Telegram bot and the Mini App are two thin
// doors into the same functions in this file, so they can never disagree.
type App struct {
	cfg        *Config
	bot        *bot.Bot
	username   string
	lastBackup string // the Moscow day of the last daily copy; background loop only

	users    *UserStore
	fleet    *Fleet
	payments *PaymentStore
	orders   *OrderStore
	gifts    *GiftStore
	status   *StatusStore

	locks        keyedLocks
	plategaLocks keyedLocks // serialize settlement per buyer, independently of fulfilment
	photos       *photoCache
	renames      sync.Map // user id to the device slot being renamed
	drafts       sync.Map // owner id to the server being named; empty while waiting
	tvWait       sync.Map // user id to the device waiting for a television code
	ipWait       sync.Map // owner id to the server waiting for its new address

	loginWait sync.Map // owner id to the setup waiting for a server's IP and password

	cryptoWait sync.Map // owner id, while the bot waits for a @CryptoBot token
	ymWait     sync.Map // owner id, while the bot waits for the YooMoney wallet and secret
	npdWait    sync.Map // owner id to the «Мой налог» sign-in under way
	npd        *npdBook // receipts in «Мой налог», see npd.go
	npdRuns    sync.WaitGroup
	phoneRuns  sync.WaitGroup // messages about a new phone on a key
	feedOff    atomic.Bool    // the owner turned off messages about people's actions

	ykWait      sync.Map // owner id, while the bot waits for the YooKassa shop id and key
	plategaWait sync.Map // owner id, while the bot waits for Platega credentials
	supWait     sync.Map // owner id, while the bot waits for the support account's app id, key and phone
	supLogins   sync.Map // one time code page token to its expiry
	supMu       sync.Mutex
	supAcc      *supportAccount // the support account signed in on the server, see supacc.go

	storeGone     atomic.Value // map of App Store ids missing from the Russian store
	ownIPs        atomic.Value // map of our servers' addresses, see ourServer
	storeEndpoint string       // Apple's lookup; tests point it elsewhere
	cryptoAPIs    []string     // real money first, then the test network
	install       func(address, password, command string) (string, error)
	setups        sync.Map // one time address to the server promised there
	limiter       *rateLimiter

	heavy      heavyWatch // used by the background loop only
	tvEndpoint string

	allowed       whitelist
	whitelistBase string
	ownAddress    sync.Once
	ownHosts      []string // the addresses of our own domain

	appLogins     sync.Map   // login code to *appLogin, see appauth.go
	appLoginMu    sync.Mutex // guards the fields of every appLogin
	appSessions   *appSessionStore
	appDevices    *appDeviceStore // phone app accounts, see appdevice.go
	appMoves      sync.Map        // move code to appMove
	appMoveMu     sync.Mutex
	appMoveMisses map[string]appMoveMisses

	ask  supportModel // nil while no API key is set
	desk supportDesk
}

// NewApp opens every data file.
func NewApp(cfg *Config) (*App, error) {
	path := func(name string) string { return filepath.Join(cfg.DataDir, name) }
	a := &App{cfg: cfg, limiter: newRateLimiter(120), tvEndpoint: happTV, install: sshInstall, whitelistBase: whitelistBase,
		photos: loadPhotoCache(path("photos.json")), cryptoAPIs: []string{cryptoMainAPI, cryptoTestAPI},
		storeEndpoint: "https://itunes.apple.com/lookup"}
	a.loadCrypto()
	a.loadYooMoney()
	a.loadFeed()
	a.loadYooKassa()
	a.loadPlatega()
	a.npd = newNpdBook(cfg.DataDir)
	var err error
	if a.users, err = NewUserStore(path("users.txt")); err != nil {
		return nil, err
	}
	if a.fleet, err = LoadFleet(cfg.DataDir); err != nil {
		return nil, err
	}
	if a.payments, err = NewPaymentStore(path("payments.json")); err != nil {
		return nil, err
	}
	if a.orders, err = NewOrderStore(path("orders.json")); err != nil {
		return nil, err
	}
	if a.gifts, err = NewGiftStore(path("gifts.json")); err != nil {
		return nil, err
	}
	if a.status, err = NewStatusStore(path("status.json")); err != nil {
		return nil, err
	}
	if a.appSessions, err = loadAppSessions(cfg.DataDir); err != nil {
		return nil, err
	}
	if a.appDevices, err = loadAppDevices(cfg.DataDir); err != nil {
		return nil, err
	}
	if err = a.loadSetups(); err != nil {
		return nil, err
	}
	if cfg.GroqKey != "" {
		a.ask = groqModel(groqEndpoint, cfg.GroqKey, cfg.SupportModel)
	}
	return a, nil
}

// keyedLocks serialises work per person, so a double tap cannot run a purchase
// or a trial twice while the first panel call is still in flight.
type keyedLocks struct{ m sync.Map }

func (k *keyedLocks) lock(id int64) (unlock func()) {
	value, _ := k.m.LoadOrStore(id, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

var (
	errHasKey       = errors.New("already has a subscription")
	errDeviceLimit  = errors.New("device limit reached")
	errNoDevice     = errors.New("no such device")
	errGiftUsed     = errors.New("gift link already used")
	errGiftForOther = errors.New("gift is meant for someone else")
)

const maxSlots = 20

func newToken() string { return rand.Text() }

func cmpOr(value, fallback string) string { return cmp.Or(value, fallback) }

func (a *App) duration(p Plan) time.Duration {
	return time.Duration(a.cfg.Tiers[p.Duration].Hours) * time.Hour
}

// planOf reads the stored plan. Old records have none and count as Lite.
func planOf(rec UserRecord) Plan {
	plan, err := ParsePlan(rec.Plan)
	if err != nil {
		return Plan{}
	}
	return plan
}

// maxDevices is how many devices this subscription may hold.
func (a *App) maxDevices(rec UserRecord) int {
	return max(a.cfg.Tiers[planOf(rec).Users].Users, 1)
}

// startTrial gives a new person the free days. Trial and purchase share grant,
// so both end up in the same state.
func (a *App) startTrial(id int64) (UserRecord, error) {
	defer a.locks.lock(id)()
	rec, _ := a.users.Get(id)
	if rec.TrialUsed || len(rec.Devices) > 0 {
		return rec, errHasKey
	}
	if _, err := a.grant(id, Plan{}, a.cfg.TrialDuration(), false); err != nil {
		return rec, err
	}
	rec, err := a.users.Update(id, func(r *UserRecord) error {
		r.TrialUsed = true
		return nil
	})
	if err == nil {
		a.tellOwner(id, "feed_trial")
	}
	return rec, err
}

// extendedUntil calculates the end date for a subscription that is running or
// starts immediately. A paused subscription has no calendar end date yet.
func extendedUntil(rec UserRecord, length time.Duration) int64 {
	return max(time.Now().UnixMilli(), rec.ExpiresMs) + length.Milliseconds()
}

// paidLeft is how much of what this person bought is still unused.
func paidLeft(rec UserRecord, now time.Time) time.Duration {
	left := time.Duration(rec.PausedLeftMs) * time.Millisecond
	if rec.Active(now) {
		left += time.UnixMilli(rec.ExpiresMs).Sub(now)
	}
	return left
}

// firstPaid reports whether this payment is an invited friend's first real one.
func firstPaid(rec UserRecord, dueRub int) bool {
	return dueRub > 0 && rec.ReferredBy != 0 && !rec.RefPaid
}

// paidLength is what a payment buys: the term, plus the welcome bonus.
func (a *App) paidLength(rec UserRecord, plan Plan, dueRub int) time.Duration {
	length := a.duration(plan)
	if firstPaid(rec, dueRub) {
		length += time.Duration(a.cfg.RefBonusDays) * 24 * time.Hour
	}
	return length
}

// grant extends a subscription and pushes the result to the servers. The
// panels go first and the file second: if a panel fails, nothing is recorded
// and the person can simply try again. The caller holds the person's lock.
func (a *App) grant(id int64, plan Plan, length time.Duration, lifetime bool) (UserRecord, error) {
	rec, _ := a.users.Get(id)
	if rec.Paused() {
		return a.users.Update(id, func(r *UserRecord) error {
			r.Plan = plan.Code()
			r.PausedLeftMs += length.Milliseconds()
			r.PausedLifetime = r.PausedLifetime || lifetime
			return nil
		})
	}
	devices := rec.Devices
	if len(devices) == 0 {
		first, err := freshDevice(id, rec)
		if err != nil {
			return rec, err
		}
		devices = []Device{first}
	}
	var expiry int64
	if !lifetime && !rec.Lifetime() {
		expiry = extendedUntil(rec, length)
	}
	for _, d := range devices {
		if err := a.fleet.Apply(d, expiry); err != nil {
			return rec, err
		}
	}
	return a.users.Update(id, func(r *UserRecord) error {
		r.Devices, r.ExpiresMs, r.Plan, r.Reminded = devices, expiry, plan.Code(), 0
		return nil
	})
}

// freshDevice prepares a device in the first free slot. It is not saved yet.
func freshDevice(id int64, rec UserRecord) (Device, error) {
	for n := 1; n <= maxSlots; n++ {
		slot := fmt.Sprintf("d%d", n)
		if _, taken := rec.Device(slot); !taken {
			return Device{
				Slot:     slot,
				ID:       uuid.NewString(),
				Email:    fmt.Sprintf("tg_%d_%s", id, slot),
				SubToken: newToken(),
				AddedMs:  time.Now().UnixMilli(),
			}, nil
		}
	}
	return Device{}, errDeviceLimit
}

// addDevice creates one more device within the plan's limit.
func (a *App) addDevice(id int64) (Device, error) {
	defer a.locks.lock(id)()
	rec, _ := a.users.Get(id)
	if !rec.Active(time.Now()) {
		return Device{}, errNoDevice
	}
	if len(rec.Devices) >= a.maxDevices(rec) {
		return Device{}, errDeviceLimit
	}
	d, err := freshDevice(id, rec)
	if err != nil {
		return Device{}, err
	}
	if err := a.fleet.Apply(d, rec.ExpiresMs); err != nil {
		return Device{}, err
	}
	_, err = a.users.Update(id, func(r *UserRecord) error {
		r.Devices = append(r.Devices, d)
		return nil
	})
	if err == nil {
		a.tellOwner(id, "feed_device_add", len(rec.Devices)+1)
	}
	return d, err
}

// removeDevice cuts one device off. The slot is looked up in the record of the
// person asking, so nobody can reach a device of another account.
func (a *App) removeDevice(id int64, slot string) error {
	defer a.locks.lock(id)()
	rec, _ := a.users.Get(id)
	d, ok := rec.Device(slot)
	if !ok {
		return errNoDevice
	}
	if err := a.fleet.Remove(d.Email); err != nil {
		return err
	}
	_, err := a.users.Update(id, func(r *UserRecord) error {
		r.Devices = slices.DeleteFunc(r.Devices, func(x Device) bool { return x.Slot == slot })
		return nil
	})
	if err == nil {
		a.tellOwner(id, "feed_device_off")
	}
	return err
}

// reissueDevice gives a device a new key and a new link. The old ones stop at
// once on every server, whoever holds them. The old key goes first: a device
// that briefly has no key is better than a leaked key that keeps working.
func (a *App) reissueDevice(id int64, slot string) (Device, error) {
	defer a.locks.lock(id)()
	rec, _ := a.users.Get(id)
	old, ok := rec.Device(slot)
	if !ok {
		return Device{}, errNoDevice
	}
	if err := a.fleet.Remove(old.Email); err != nil {
		return Device{}, err
	}
	fresh := old
	fresh.ID, fresh.SubToken, fresh.FirstSeenMs = uuid.NewString(), newToken(), 0
	fresh.Phones = nil // a new link starts with nobody on it
	if err := a.fleet.Apply(fresh, rec.ExpiresMs); err != nil {
		return Device{}, err
	}
	_, err := a.users.Update(id, func(r *UserRecord) error {
		i := slices.IndexFunc(r.Devices, func(d Device) bool { return d.Slot == slot })
		if i < 0 {
			return errNoDevice
		}
		r.Devices[i] = fresh
		return nil
	})
	return fresh, err
}

// forget deletes a person: their keys leave every server and their record
// leaves the file. Only paid orders still waiting stay, so money is never lost.
// Someone who had the free trial keeps one mark that says so and nothing else,
// so deleting is never a way to a second trial.
func (a *App) forget(id int64) error {
	defer a.locks.lock(id)()
	a.tellOwner(id, "feed_forget")
	rec, _ := a.users.Get(id)
	for _, d := range rec.Devices {
		if err := a.fleet.Remove(d.Email); err != nil {
			return err
		}
	}
	if err := a.orders.DropUnpaid(id); err != nil {
		return err
	}
	if err := a.appSessions.dropUser(id); err != nil {
		return err
	}
	if !rec.TrialUsed {
		// A phone that never had the trial may start over as new. One that
		// had it stays tied to its mark below.
		if err := a.appDevices.dropUser(id); err != nil {
			return err
		}
		return a.users.Delete(id)
	}
	_, err := a.users.Update(id, func(r *UserRecord) error {
		*r = UserRecord{TrialUsed: true, Lang: rec.Lang}
		return nil
	})
	return err
}

// renameDevice stores the owner's name for a device.
func (a *App) renameDevice(id int64, slot, name string) error {
	_, err := a.users.Update(id, func(r *UserRecord) error {
		i := slices.IndexFunc(r.Devices, func(d Device) bool { return d.Slot == slot })
		if i < 0 {
			return errNoDevice
		}
		r.Devices[i].Name = name
		return nil
	})
	return err
}

// newOrder fixes the price of a purchase on the server. Balance is spent first
// and whatever remains is due in real money.
func (a *App) newOrder(id int64, plan Plan, gift bool) (Order, error) {
	rec, _ := a.users.Get(id)
	price := a.cfg.Price(plan)
	balance := min(rec.Balance, price)
	o := Order{
		ID:         uuid.NewString(),
		UserID:     id,
		Plan:       plan.Code(),
		Gift:       gift,
		PriceRub:   price,
		BalanceRub: balance,
		DueRub:     price - balance,
		CreatedMs:  time.Now().UnixMilli(),
	}
	if o.DueRub > 0 {
		o.Stars = a.cfg.Stars(o.DueRub)
	}
	return o, a.orders.Put(o)
}

// settle records money that arrived and delivers the purchase. The books are
// written first, so a failure afterwards can be repaired by the retry job.
func (a *App) settle(o Order, chargeID string, rub, stars int) error {
	fresh, err := a.payments.AddIfNew(Payment{
		ChargeID: chargeID, Rub: rub, Stars: stars, AtMs: time.Now().UnixMilli(),
	})
	if err != nil || !fresh {
		return err
	}
	return a.deliverPayment(o, chargeID, rub, stars)
}

func (a *App) deliverPayment(o Order, chargeID string, rub, stars int) error {
	o.PaidMs = time.Now().UnixMilli()
	if err := a.orders.Put(o); err != nil {
		return err
	}
	a.queueReceipt(o, chargeID)
	if err := a.fulfil(o); err != nil {
		log.Printf("order %s: %v", o.ID, err)
		a.notify(o.UserID, "pay_delayed")
		a.alert(fmt.Sprintf("Payment received, delivery failed: user %d, order %s. Retrying automatically.", o.UserID, o.ID))
		return err
	}
	a.tellOwnerPaid(o, chargeID, rub, stars)
	return nil
}

// fulfil delivers a paid order exactly once. A gift for a named friend is handed
// over only after the buyer's lock is gone: two friends gifting each other at
// the same moment would otherwise each wait for the other's lock forever.
// Milestones wait for the same reason: they take the inviter's lock.
func (a *App) fulfil(o Order) error {
	code, referrer, err := a.settleOrder(o)
	if err == nil && code != "" {
		a.handOver(code, o.GiftFor)
	}
	if err == nil && referrer != 0 {
		a.rewardMilestones(referrer)
	}
	return err
}

// handOver gives a gift to its friend at once if they know the bot. If not, or
// if a panel fails, it simply waits for their next /start.
func (a *App) handOver(code, username string) {
	id, known := a.users.FindStartedUsername(username)
	if !known {
		return
	}
	rec, err := a.redeemGift(id, code)
	if err != nil {
		log.Printf("hand over gift: %v", err)
		return
	}
	if rec.Paused() {
		a.notify(id, "gift_paused")
		return
	}
	a.notify(id, "gift_got")
}

// refMilestones are free time for friends who really paid, on top of the balance.
var refMilestones = []struct{ friends, days int }{{3, 30}, {10, 365}}

// rewardMilestones runs after the buyer's lock is gone, because it takes the
// lock of a different person.
func (a *App) rewardMilestones(id int64) {
	unlock := a.locks.lock(id)
	defer unlock()
	rec, _ := a.users.Get(id)
	for i, milestone := range refMilestones {
		if i < rec.RefLevel || rec.RefFriends < milestone.friends {
			continue
		}
		if !rec.Lifetime() {
			if _, err := a.grant(id, planOf(rec), time.Duration(milestone.days)*24*time.Hour, false); err != nil {
				log.Printf("milestone for %d: %v", id, err)
				return
			}
		}
		if _, err := a.users.Update(id, func(r *UserRecord) error {
			r.RefLevel = i + 1
			return nil
		}); err != nil {
			log.Printf("milestone for %d: %v", id, err)
			return
		}
		a.notify(id, "ref_level", milestone.friends, span(milestone.days*24, a.langOf(id)))
	}
}

const (
	pauseCooldown = 30 * 24 * time.Hour
	pauseMin      = 24 * time.Hour
)

var errPauseRefused = errors.New("pause is not available now")

// pause freezes the time left. The key stops working on every server, so a
// paused subscription cannot quietly keep running for free.
func (a *App) pause(id int64, now time.Time) (time.Duration, error) {
	defer a.locks.lock(id)()
	rec, _ := a.users.Get(id)
	left := time.UnixMilli(rec.ExpiresMs).Sub(now)
	if !rec.Active(now) || rec.Lifetime() || left < pauseMin || now.Sub(time.UnixMilli(rec.LastPauseMs)) < pauseCooldown {
		return 0, errPauseRefused
	}
	for _, d := range rec.Devices {
		if err := a.fleet.Apply(d, now.UnixMilli()); err != nil {
			return 0, err
		}
	}
	_, err := a.users.Update(id, func(r *UserRecord) error {
		r.ExpiresMs = now.UnixMilli()
		r.PausedLeftMs = left.Milliseconds()
		r.LastPauseMs = now.UnixMilli()
		return nil
	})
	if err == nil {
		a.tellOwner(id, "feed_pause")
	}
	return left, err
}

// resume gives the frozen time back.
func (a *App) resume(id int64, now time.Time) error {
	defer a.locks.lock(id)()
	rec, _ := a.users.Get(id)
	if !rec.Paused() {
		return errPauseRefused
	}
	expiry := now.UnixMilli() + rec.PausedLeftMs
	if rec.PausedLifetime {
		expiry = 0
	}
	for _, d := range rec.Devices {
		if err := a.fleet.Apply(d, expiry); err != nil {
			return err
		}
	}
	_, err := a.users.Update(id, func(r *UserRecord) error {
		r.ExpiresMs, r.PausedLeftMs, r.Reminded = expiry, 0, 0
		r.PausedLifetime = false
		return nil
	})
	return err
}

// settleOrder does the work of fulfil and returns the code of any named gift.
// When this was the first payment of an invited person it also returns who
// invited them, whom the bot then forgets.
func (a *App) settleOrder(o Order) (string, int64, error) {
	defer a.locks.lock(o.UserID)()
	if current, ok := a.orders.Get(o.ID); ok && current.DoneMs != 0 {
		return "", 0, nil
	}
	plan, err := ParsePlan(o.Plan)
	if err != nil {
		return "", 0, err
	}
	rec, _ := a.users.Get(o.UserID)
	referrer := rec.ReferredBy
	first := firstPaid(rec, o.DueRub)

	named := ""
	if o.Gift {
		code, err := a.gifts.Create(Gift{Plan: o.Plan, For: o.GiftFor})
		if err != nil {
			return "", 0, err
		}
		// One message either way, so a gift never reveals who uses a VPN.
		if o.GiftFor == "" {
			a.giftCard(o.UserID, a.giftLink(code), "gift_ready", a.giftLink(code))
		} else {
			named = code
			a.giftCard(o.UserID, a.giftLink(code), "gift_sent", o.GiftFor, a.giftLink(code))
		}
	} else {
		length := a.paidLength(rec, plan, o.DueRub)
		if length > 0 {
			if rec, err = a.grant(o.UserID, plan, length, false); err != nil {
				return "", 0, err
			}
		}
		a.paidNotice(o, rec)
	}

	if _, err := a.users.Update(o.UserID, func(r *UserRecord) error {
		r.Balance -= min(o.BalanceRub, r.Balance)
		r.RefPaid = r.RefPaid || first
		r.Paid = r.Paid || !o.Gift
		if r.RefPaid {
			r.ReferredBy = 0
		}
		return nil
	}); err != nil {
		return "", 0, err
	}
	if !first {
		referrer = 0
	}
	if referrer != 0 {
		a.rewardReferrer(referrer, o.DueRub)
	}
	o.DoneMs = time.Now().UnixMilli()
	return named, referrer, a.orders.Put(o)
}

func (a *App) rewardReferrer(referrer int64, paidRub int) {
	reward := a.cfg.RefReward(paidRub)
	if _, known := a.users.Get(referrer); reward <= 0 || !known {
		return
	}
	if _, err := a.users.Update(referrer, func(r *UserRecord) error {
		r.Balance += reward
		r.RefEarned += reward
		r.RefFriends++
		return nil
	}); err != nil {
		log.Printf("referral %d: %v", referrer, err)
		return
	}
	a.notify(referrer, "ref_earned", reward)
}

// redeemGift turns a one time link into a subscription. The code is taken
// first, so a second click finds nothing, and comes back if delivery fails.
func (a *App) redeemGift(id int64, code string) (UserRecord, error) {
	defer a.locks.lock(id)()
	rec, _ := a.users.Get(id)
	gift, err := a.gifts.Take(code, rec.Username)
	if err != nil {
		return UserRecord{}, err
	}
	plan, err := ParsePlan(gift.Plan)
	if err == nil {
		length := a.duration(plan)
		if gift.Days > 0 {
			// Days from a friend extend whatever this person already has.
			length = time.Duration(gift.Days) * 24 * time.Hour
			plan = planOf(rec)
		}
		var rec UserRecord
		if rec, err = a.grant(id, plan, length, gift.Lifetime); err == nil {
			a.tellOwner(id, "feed_gift")
			return rec, nil
		}
	}
	if restoreErr := a.gifts.Restore(code, gift); restoreErr != nil {
		log.Printf("restore gift: %v", restoreErr)
	}
	return UserRecord{}, err
}

// ensureUser creates a record on first contact. A referrer can only be set
// here, once, so nobody can attach themselves to someone later.
func (a *App) ensureUser(id int64, username, languageCode string, referrer int64, source string) {
	username = strings.ToLower(username)
	rec, known := a.users.Get(id)
	if known && rec.Lang != "" && rec.Username == username {
		return
	}
	valid := referrer != 0 && referrer != id
	if valid {
		_, valid = a.users.Get(referrer)
	}
	if _, err := a.users.Update(id, func(r *UserRecord) error {
		r.Lang = cmpOr(r.Lang, guessLang(languageCode))
		r.Username = username
		if !known {
			if r.BotStarted == nil {
				r.BotStarted = new(bool)
			}
			r.JoinedMs = time.Now().UnixMilli()
			r.Source = source
			r.TgLang = strings.ToLower(clean(languageCode))
		}
		if !known && valid {
			r.ReferredBy = referrer
		}
		return nil
	}); err != nil {
		log.Printf("create user %d: %v", id, err)
		return
	}
	if !known && valid {
		if _, err := a.users.Update(referrer, func(r *UserRecord) error {
			r.RefCount++
			return nil
		}); err != nil {
			log.Printf("count referral: %v", err)
		}
	}
	if !known {
		a.tellOwner(id, "owner_new_user", a.users.Len(), trusted(a.arrival(id, referrer, valid)))
	}
}

func guessLang(code string) string {
	switch code {
	case "ru", "uk", "be", "kk":
		return "ru"
	}
	return "en"
}

func (a *App) langOf(id int64) string {
	rec, _ := a.users.Get(id)
	return cmpOr(rec.Lang, "ru")
}

// subLink is what goes into the VPN app. Our own address merges all servers
// into one list; before a domain exists it falls back to the panel's link.
func (a *App) subLink(d Device) string {
	if a.cfg.PublicURL != "" {
		return a.cfg.PublicURL + "/sub/" + d.SubToken
	}
	panels := a.fleet.Panels()
	if len(panels) == 0 {
		return ""
	}
	return strings.ReplaceAll(panels[0].cfg.LinkTemplate, "{UUID}", d.ID)
}

// connectURL is the one tap page that opens the VPN app with the key filled in.
func (a *App) connectURL(d Device) string {
	if a.cfg.PublicURL == "" {
		return ""
	}
	return a.cfg.PublicURL + "/c/" + d.SubToken
}

// familyURL is a page for someone who has neither the bot nor Telegram.
func (a *App) familyURL(d Device) string {
	if a.cfg.PublicURL == "" {
		return ""
	}
	return a.cfg.PublicURL + "/f/" + d.SubToken
}

func (a *App) termsURL() string   { return a.cfg.PublicURL + "/app/terms.html" }
func (a *App) privacyURL() string { return a.cfg.PublicURL + "/app/privacy.html" }

// refLink ends up on posters and in public chats, so it carries a random code
// instead of the person's Telegram id.
func (a *App) refLink(id int64) string {
	rec, _ := a.users.Get(id)
	code := rec.RefCode
	if code == "" {
		code = newToken()[:10]
		if _, err := a.users.Update(id, func(r *UserRecord) error {
			r.RefCode = code
			return nil
		}); err != nil {
			log.Printf("ref code for %d: %v", id, err)
			return fmt.Sprintf("https://t.me/%s?start=ref_%d", a.username, id)
		}
	}
	return fmt.Sprintf("https://t.me/%s?start=ref_%s", a.username, code)
}

func (a *App) giftLink(code string) string {
	return fmt.Sprintf("https://t.me/%s?start=gift_%s", a.username, code)
}

func shareURL(link, text string) string {
	return "https://t.me/share/url?url=" + url.QueryEscape(link) + "&text=" + url.QueryEscape(text)
}

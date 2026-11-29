package main

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"
)

// admin runs owner commands. For everyone else it reports false and the bot
// behaves as if these commands do not exist. The check uses the numeric id
// Telegram attaches to the message, which nobody can fake or transfer.
func (c *chat) admin(m *models.Message, parts []string) bool {
	if c.a.cfg.AdminID == 0 || c.id != c.a.cfg.AdminID {
		return false
	}
	switch parts[0] {
	case "/backup":
		if err := c.a.backup(c.ctx, time.Now(), true); err != nil {
			c.say("Backup failed: "+err.Error(), nil)
		}
	case "/gift":
		c.lifetimeGift(parts[1:])
	case "/stats":
		c.stats()
	case "/users":
		c.usersList()
	case "/link":
		c.sourceLink(parts[1:])
	case "/sources":
		c.sourcesReport()
	case "/feed":
		c.switchFeed()
	case "/top":
		c.topTraffic()
	case "/broadcast":
		c.broadcast(strings.TrimSpace(strings.TrimPrefix(m.Text, parts[0])))
	case "/wl":
		if len(parts) == 2 {
			c.say(c.listedText(parts[1]), nil)
		}
	case "/addserver":
		c.addServer(parts)
	case "/sshkey":
		c.addSSHKey(m, parts)
	case "/apk":
		c.sendApp()
	default:
		return false
	}
	return true
}

var usernamePattern = regexp.MustCompile(`^[a-z0-9_]{4,32}$`)

// lifetimeGift makes a one time link, or with a username gives the subscription
// to that person: at once if they know the bot, on their first visit if not.
func (c *chat) lifetimeGift(args []string) {
	gift := Gift{Plan: Plan{TOTAL, TOTAL, TOTAL}.Code(), Lifetime: true}
	if len(args) > 0 {
		gift.For = strings.ToLower(strings.TrimPrefix(args[0], "@"))
		if !usernamePattern.MatchString(gift.For) {
			c.say("Usage: /gift or /gift @username", nil)
			return
		}
	}
	code, err := c.a.gifts.Create(gift)
	if err != nil {
		c.fail("gift", err)
		return
	}
	if gift.For == "" {
		c.say(c.a.giftLink(code), nil)
		return
	}
	id, known := c.a.users.FindStartedUsername(gift.For)
	if !known {
		c.say(fmt.Sprintf("@%s has not opened the bot yet. The gift waits for their first visit, or send them this link:\n%s",
			gift.For, c.a.giftLink(code)), nil)
		return
	}
	rec, err := c.a.redeemGift(id, code)
	if err != nil {
		log.Printf("gift to %s: %v", gift.For, err)
		c.say("The panel did not answer, so the gift is waiting. Try again in a minute: "+c.a.giftLink(code), nil)
		return
	}
	if rec.Paused() {
		c.a.notify(id, "gift_paused")
	} else {
		c.a.notify(id, "gift_got")
	}
	c.say(fmt.Sprintf("@%s now has it.", gift.For), nil)
}

func (c *chat) stats() {
	now := time.Now()
	total, active, trial, lifetime, waitCards := 0, 0, 0, 0, 0
	for _, rec := range c.a.users.Snapshot() {
		total++
		if rec.Active(now) {
			active++
		}
		if rec.TrialUsed {
			trial++
		}
		if rec.Lifetime() {
			lifetime++
		}
		if rec.WaitRub {
			waitCards++
		}
	}
	payments, rub := c.a.payments.Total()
	c.say(fmt.Sprintf("Users: %d\nActive: %d\nTrials used: %d\nLifetime: %d\nWaiting for card payments: %d\nPayments, last 30 days: %d\nRevenue, last 30 days: %d ₽",
		total, active, trial, lifetime, waitCards, payments, rub), nil)
}

// topTraffic lists the heaviest keys. One key carrying the traffic of a crowd is
// the clearest sign of resale, and it needs no record of what anyone visited.
func (c *chat) topTraffic() {
	used := c.a.trafficByKey()
	names := slices.SortedFunc(maps.Keys(used), func(a, b string) int { return cmp.Compare(used[b], used[a]) })
	var report strings.Builder
	for _, name := range names[:min(len(names), 10)] {
		fmt.Fprintf(&report, "%s: %.1f GB\n", name, float64(used[name])/(1<<30))
	}
	c.say(cmpOr(report.String(), "No clients yet."), nil)
}

// trafficByKey adds up what each key has used on all servers, ever.
func (a *App) trafficByKey() map[string]int64 {
	used := make(map[string]int64)
	for _, p := range a.fleet.Panels() {
		clients, err := p.Clients()
		if err != nil {
			log.Printf("%s: traffic: %v", p.Name(), err)
			continue
		}
		for _, client := range clients {
			used[client.Email] += client.Traffic.Up + client.Traffic.Down
		}
	}
	return used
}

// heavyWatch remembers the day's starting counters. It lives in memory, so a
// restart simply starts counting again.
type heavyWatch struct {
	day  string
	base map[string]int64
	told map[string]bool
}

// watchHeavy warns the owner about a key pulling far more than a person does.
// Encrypted torrents can slip past the server's rule, but not past a counter.
// It only ever looks at amounts, never at what the traffic was.
func (a *App) watchHeavy(now time.Time) {
	limit := int64(a.cfg.HeavyGB) << 30
	if limit == 0 {
		return
	}
	used := a.trafficByKey()
	if day := now.In(moscow).Format("2006-01-02"); day != a.heavy.day {
		a.heavy = heavyWatch{day: day, base: used, told: make(map[string]bool)}
		return
	}
	for key, total := range used {
		start, known := a.heavy.base[key]
		if !known {
			a.heavy.base[key] = total
			continue
		}
		if grew := total - start; grew >= limit && !a.heavy.told[key] {
			a.heavy.told[key] = true
			a.alert(fmt.Sprintf("Key %s used %.0f GB today. Check it with /top: this looks like torrents or resale.", key, float64(grew)/(1<<30)))
		}
	}
}

// broadcast messages everyone at a pace Telegram accepts.
func (c *chat) broadcast(text string) {
	if text == "" {
		return
	}
	go func() {
		sent := 0
		for id := range c.a.users.Snapshot() {
			if appOnly(id) {
				continue
			}
			// It takes the menu's place, so the chat still holds one message.
			to := c.a.chatFor(c.ctx, id)
			to.show(view{"main", html.EscapeString(text), keyboard(row(action(plain(to.lang, "btn_menu"), "menu", "home")))})
			sent++
			time.Sleep(50 * time.Millisecond)
		}
		c.a.alert(fmt.Sprintf("Broadcast delivered to %d people.", sent))
	}()
}

// addServer takes the one line printed by deploy/new-server.sh. The line holds
// panel credentials; like every message, it is deleted from the chat right away.
func (c *chat) addServer(parts []string) {
	if len(parts) != 2 {
		c.say("Usage: /addserver <line from new-server.sh>", nil)
		return
	}
	data, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		c.say("That line is damaged. Copy it again.", nil)
		return
	}
	var cfg ServerConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		c.say("That line is damaged. Copy it again.", nil)
		return
	}
	panel, err := c.a.fleet.Add(cfg)
	if err != nil {
		log.Printf("add server: %v", err)
		c.say("Could not add the server: "+err.Error(), nil)
		return
	}
	c.say(fmt.Sprintf("%s connected. Copying keys to it now.", panel.Name()), nil)
	go c.a.syncServer(panel)
}

// syncServer copies every existing key to a new server, so it is ready for
// everyone the moment it joins the list.
func (a *App) syncServer(p *PanelClient) {
	copied, failed := 0, 0
	for _, rec := range a.users.Snapshot() {
		for _, d := range rec.Devices {
			if err := upsert(p, d, rec.ExpiresMs); err != nil {
				log.Printf("sync %s: %v", d.Email, err)
				failed++
				continue
			}
			copied++
		}
	}
	a.alert(fmt.Sprintf("%s is ready: %d keys copied, %d failed.", p.Name(), copied, failed))
}

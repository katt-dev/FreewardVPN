package main

import (
	"cmp"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
)

// The owner wants to see that real people come and what they do in the bot:
// who arrived, who took the trial, who paid. Only actions in the bot are
// reported, never anything about what people open on the internet. /feed turns
// the messages off and on; /users lists everyone.

type feedSaved struct {
	Off bool `json:"off"`
}

func (a *App) feedPath() string { return a.cfg.DataDir + "/owner-feed.json" }

func (a *App) loadFeed() {
	var saved feedSaved
	if err := readJSON(a.feedPath(), &saved); err != nil {
		log.Printf("owner feed: %v", err)
	}
	a.feedOff.Store(saved.Off)
}

// who names a person for the owner: the username, or a link to the profile.
func (a *App) who(id int64) trusted {
	if appOnly(id) {
		return trusted(plain(a.langOf(a.cfg.AdminID), "feed_app_user"))
	}
	if rec, _ := a.users.Get(id); rec.Username != "" {
		return trusted("@" + rec.Username)
	}
	return trusted(fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, id, plain(a.langOf(a.cfg.AdminID), "feed_no_username")))
}

// tellOwner reports one action of a person. The owner's own actions are not.
func (a *App) tellOwner(id int64, key string, args ...any) {
	if id == a.cfg.AdminID || a.cfg.AdminID == 0 || a.feedOff.Load() {
		return
	}
	a.alertHTML(t(a.langOf(a.cfg.AdminID), key, append([]any{a.who(id)}, args...)...))
}

// payWay says how a payment came in, from its charge id.
func payWay(lang, charge string, stars int) string {
	switch {
	case strings.HasPrefix(charge, "ym:"):
		return plain(lang, "feed_way_card")
	case strings.HasPrefix(charge, "yk:"):
		return plain(lang, "feed_way_sbp")
	case strings.HasPrefix(charge, "platega:"):
		return "Platega"
	case strings.HasPrefix(charge, "crypto:"):
		return plain(lang, "feed_way_crypto")
	case stars > 0:
		return "Telegram Stars"
	}
	return plain(lang, "feed_way_balance")
}

// tellOwnerPaid reports a delivered payment.
func (a *App) tellOwnerPaid(o Order, charge string, rub, stars int) {
	lang := a.langOf(a.cfg.AdminID)
	plan, _ := ParsePlan(o.Plan)
	what := plain(lang, "feed_months", a.cfg.Months(plan))
	if o.Gift {
		what = plain(lang, "feed_gift_bought", a.cfg.Months(plan))
	}
	sum := fmt.Sprintf("%d ₽", rub)
	if stars > 0 {
		sum = fmt.Sprintf("%d ⭐", stars)
	}
	a.tellOwner(o.UserID, "feed_paid", sum, payWay(lang, charge, stars), what)
}

// usersList answers /users: everyone, newest first, with what they have.
func (c *chat) usersList() {
	now := time.Now()
	type person struct {
		id  int64
		rec UserRecord
	}
	var people []person
	active, paid := 0, 0
	for id, rec := range c.a.users.Snapshot() {
		people = append(people, person{id, rec})
		if rec.Active(now) {
			active++
		}
		if rec.Paid {
			paid++
		}
	}
	slices.SortFunc(people, func(x, y person) int {
		if n := cmp.Compare(y.rec.JoinedMs, x.rec.JoinedMs); n != 0 {
			return n
		}
		return cmp.Compare(x.id, y.id)
	})
	l := c.lang
	var lines []string
	shown := people[:min(len(people), 60)]
	for _, p := range shown {
		lines = append(lines, t(l, "users_line", c.a.who(p.id), c.userState(p.rec, now)+c.whereFrom(p.rec)))
	}
	head := t(l, "users_head", len(people), active, paid)
	if len(people) > len(shown) {
		head += t(l, "users_more", len(shown))
	}
	// Telegram takes 4096 characters a message, so a long list goes in parts.
	var part strings.Builder
	part.WriteString(head)
	for _, line := range lines {
		if part.Len()+len(line) > 3500 {
			c.a.alertHTML(part.String())
			part.Reset()
		}
		part.WriteString("\n" + line)
	}
	c.a.alertHTML(part.String())
}

// userState says in a few words where a person stands.
func (c *chat) userState(rec UserRecord, now time.Time) string {
	l := c.lang
	joined := ""
	if rec.JoinedMs > 0 {
		joined = plain(l, "users_joined", time.UnixMilli(rec.JoinedMs).In(moscow).Format("02.01"))
	}
	until := time.UnixMilli(rec.ExpiresMs).In(moscow).Format("02.01")
	var state string
	switch {
	case rec.Lifetime():
		state = plain(l, "users_forever")
	case rec.Paused():
		state = plain(l, "users_paused")
	case rec.Active(now) && rec.Paid:
		state = plain(l, "users_paid_until", until)
	case rec.Active(now):
		state = plain(l, "users_trial_until", until)
	case rec.Paid:
		state = plain(l, "users_paid_over")
	case rec.TrialUsed:
		state = plain(l, "users_trial_over")
	default:
		state = plain(l, "users_nothing")
	}
	return state + joined
}

// switchFeed answers /feed: messages about people's actions off or on.
func (c *chat) switchFeed() {
	off := !c.a.feedOff.Load()
	if err := writeJSON(c.a.feedPath(), feedSaved{Off: off}); err != nil {
		c.say("Could not save: "+err.Error(), nil)
		return
	}
	c.a.feedOff.Store(off)
	key := "feed_on_done"
	if off {
		key = "feed_off_done"
	}
	c.a.alertHTML(t(c.lang, key))
}

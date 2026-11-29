package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// happTV is where Happ's own service passes a subscription to a television.
const happTV = "https://check.happ.su/sendtv/"

var tvCode = regexp.MustCompile(`^\d{5}$`)

// sendToTV hands a key to the television showing this five digit code.
func (a *App) sendToTV(ctx context.Context, code string, d Device) error {
	if !tvCode.MatchString(code) {
		return errors.New("bad television code")
	}
	body, err := json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString([]byte(a.subLink(d)))})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.tvEndpoint+code, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return redact(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("television service answered %d", resp.StatusCode)
	}
	return nil
}

func (c *chat) askTV(slot string) {
	rec, _ := c.a.users.Get(c.id)
	if !rec.Active(time.Now()) {
		c.show(c.mainView())
		return
	}
	c.a.tvWait.Store(c.id, slot)
	c.show(view{"connect", t(c.lang, "tv_title"), keyboard(row(c.back("connect")))})
}

func (c *chat) onTVCode(slot, text string) {
	rec, _ := c.a.users.Get(c.id)
	d, ok := pickDevice(rec, slot)
	code := strings.TrimSpace(text)
	if !ok || !tvCode.MatchString(code) {
		c.a.tvWait.Store(c.id, slot)
		c.show(view{"connect", t(c.lang, "tv_bad"), keyboard(row(c.back("connect")))})
		return
	}
	if err := c.a.sendToTV(c.ctx, code, d); err != nil {
		log.Printf("television for %d: %v", c.id, err)
		c.show(view{"connect", t(c.lang, "tv_failed"), keyboard(row(c.back("connect")))})
		return
	}
	c.show(view{"connect", t(c.lang, "tv_sent"), keyboard(row(c.back("menu")))})
}

func (a *App) handleTV(w http.ResponseWriter, r *http.Request, u webUser) {
	var request struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || !tvCode.MatchString(strings.TrimSpace(request.Code)) {
		http.Error(w, "bad code", http.StatusBadRequest)
		return
	}
	rec, _ := a.users.Get(u.ID)
	d, ok := pickDevice(rec, "")
	if !ok || !rec.Active(time.Now()) {
		http.Error(w, "no subscription", http.StatusConflict)
		return
	}
	if err := a.sendToTV(r.Context(), strings.TrimSpace(request.Code), d); err != nil {
		log.Printf("television for %d: %v", u.ID, err)
		http.Error(w, "try again later", http.StatusBadGateway)
		return
	}
	sendJSON(w, map[string]bool{"ok": true})
}

// voteOptions are countries people can ask for. Voting is a quiet page of its
// own: nobody is ever prompted, and a vote can be changed or left empty.
var voteOptions = []struct{ Code, RU, EN string }{
	{"de", "Германия", "Germany"}, {"fi", "Финляндия", "Finland"}, {"se", "Швеция", "Sweden"},
	{"ch", "Швейцария", "Switzerland"}, {"tr", "Турция", "Turkey"}, {"us", "США", "USA"},
	{"jp", "Япония", "Japan"}, {"kz", "Казахстан", "Kazakhstan"},
}

// tally counts votes without keeping any list of who chose what outside the
// person's own record.
func (a *App) tally() map[string]int {
	counts := make(map[string]int)
	for _, rec := range a.users.Snapshot() {
		if rec.Vote != "" {
			counts[rec.Vote]++
		}
	}
	return counts
}

func (a *App) voteAnswer(id int64) any {
	type option struct {
		Code  string `json:"code"`
		Name  string `json:"name"`
		Votes int    `json:"votes"`
	}
	rec, _ := a.users.Get(id)
	counts := a.tally()
	lang := a.langOf(id)
	options := make([]option, 0, len(voteOptions))
	total := 0
	for _, o := range voteOptions {
		name := o.EN
		if lang == "ru" {
			name = o.RU
		}
		options = append(options, option{o.Code, name, counts[o.Code]})
		total += counts[o.Code]
	}
	return map[string]any{"options": options, "mine": rec.Vote, "total": total}
}

func (a *App) handleVotes(w http.ResponseWriter, _ *http.Request, u webUser) {
	sendJSON(w, a.voteAnswer(u.ID))
}

// handleVote records a choice. An empty code takes the vote back.
func (a *App) handleVote(w http.ResponseWriter, r *http.Request, u webUser) {
	var request struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	known := request.Code == ""
	for _, o := range voteOptions {
		known = known || o.Code == request.Code
	}
	if !known {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if _, err := a.users.Update(u.ID, func(r *UserRecord) error {
		r.Vote = request.Code
		return nil
	}); err != nil {
		log.Printf("vote for %d: %v", u.ID, err)
		http.Error(w, "try again later", http.StatusInternalServerError)
		return
	}
	sendJSON(w, a.voteAnswer(u.ID))
}

// voteLeaders is what the owner sees when deciding where to buy a server.
func (a *App) voteLeaders() string {
	counts := a.tally()
	var lines []string
	for _, o := range voteOptions {
		if counts[o.Code] > 0 {
			lines = append(lines, fmt.Sprintf("%s: %d", o.RU, counts[o.Code]))
		}
	}
	return strings.Join(lines, "\n")
}

const (
	giveMaxDays = 30
	giveKeep    = 24 * time.Hour // what must stay on the giver's own subscription
)

var errGiveRefused = errors.New("days cannot be given now")

// giveMax says how many days this person may pass on. Only paid time counts:
// free trials on spare accounts must not add up to a free subscription.
func giveMax(rec UserRecord, now time.Time) int {
	if !rec.Paid || !rec.Active(now) || rec.Lifetime() {
		return 0
	}
	spare := time.UnixMilli(rec.ExpiresMs).Sub(now) - giveKeep
	return min(max(int(spare/(24*time.Hour)), 0), giveMaxDays)
}

// giveDays moves days to a friend. The gift exists before the giver loses
// anything, so a failure on the way can never lose them.
func (a *App) giveDays(id int64, friend string, days int, now time.Time) error {
	code, err := a.takeDays(id, friend, days, now)
	if err != nil {
		return err
	}
	a.handOver(code, friend)
	return nil
}

func (a *App) takeDays(id int64, friend string, days int, now time.Time) (string, error) {
	defer a.locks.lock(id)()
	rec, _ := a.users.Get(id)
	if days < 1 || days > giveMax(rec, now) || friend == rec.Username {
		return "", errGiveRefused
	}
	code, err := a.gifts.Create(Gift{Plan: Plan{}.Code(), For: friend, Days: days})
	if err != nil {
		return "", err
	}
	expiry := rec.ExpiresMs - (time.Duration(days) * 24 * time.Hour).Milliseconds()
	for _, d := range rec.Devices {
		if err := a.fleet.Apply(d, expiry); err != nil {
			if _, takeErr := a.gifts.Take(code, friend); takeErr != nil {
				log.Printf("take back gift: %v", takeErr)
			}
			return "", err
		}
	}
	_, err = a.users.Update(id, func(r *UserRecord) error {
		r.ExpiresMs = expiry
		return nil
	})
	return code, err
}

func (a *App) handleGive(w http.ResponseWriter, r *http.Request, u webUser) {
	var request struct {
		To   string `json:"to"`
		Days int    `json:"days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	friend := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(request.To), "@"))
	if !usernamePattern.MatchString(friend) {
		http.Error(w, "bad username", http.StatusBadRequest)
		return
	}
	if err := a.giveDays(u.ID, friend, request.Days, time.Now()); err != nil {
		log.Printf("give days: %v", err)
		http.Error(w, "not now", http.StatusConflict)
		return
	}
	sendJSON(w, a.buildMe(u))
}

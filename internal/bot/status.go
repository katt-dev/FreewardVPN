package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// paidOutage is how long the whole service must be down before everyone gets
// days back. Shorter hiccups are not worth a message to every customer.
const paidOutage = 30 * time.Minute

// Incident is a stretch when no server was working.
type Incident struct {
	StartMs   int64 `json:"start_ms"`
	EndMs     int64 `json:"end_ms,omitempty"`
	BonusDays int   `json:"bonus_days,omitempty"`
}

type monthStat struct {
	Checks int `json:"checks"`
	Up     int `json:"up"`
}

// StatusStore remembers how the service has really worked. It holds no trace
// of any customer, so it can be shown to anyone.
type StatusStore struct {
	mu   sync.Mutex
	path string
	data struct {
		Months    map[string]monthStat `json:"months"`
		Incidents []Incident           `json:"incidents"`
		Reported  string               `json:"reported,omitempty"`
	}
}

func NewStatusStore(path string) (*StatusStore, error) {
	s := &StatusStore{path: path}
	if err := readJSON(path, &s.data); err != nil {
		return nil, err
	}
	if s.data.Months == nil {
		s.data.Months = make(map[string]monthStat)
	}
	return s, nil
}

func monthKey(t time.Time) string { return t.In(moscow).Format("2006-01") }

// Note records one check. When an outage ends it returns that incident.
func (s *StatusStore) Note(now time.Time, up bool) (Incident, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	month := s.data.Months[monthKey(now)]
	month.Checks++
	if up {
		month.Up++
	}
	s.data.Months[monthKey(now)] = month

	var closed Incident
	ended := false
	last := len(s.data.Incidents) - 1
	open := last >= 0 && s.data.Incidents[last].EndMs == 0
	switch {
	case !up && !open:
		s.data.Incidents = append(s.data.Incidents, Incident{StartMs: now.UnixMilli()})
	case up && open:
		incident := &s.data.Incidents[last]
		incident.EndMs = now.UnixMilli()
		if length := time.Duration(incident.EndMs-incident.StartMs) * time.Millisecond; length >= paidOutage {
			incident.BonusDays = int((length + 24*time.Hour - 1) / (24 * time.Hour))
		}
		closed, ended = *incident, true
	}
	if err := writeJSON(s.path, s.data); err != nil {
		log.Printf("status: %v", err)
	}
	return closed, ended
}

// Month gives the share of good checks, and the incidents, of one month.
func (s *StatusStore) Month(key string) (percent float64, checks int, incidents []Incident) {
	s.mu.Lock()
	defer s.mu.Unlock()
	month := s.data.Months[key]
	if month.Checks > 0 {
		percent = 100 * float64(month.Up) / float64(month.Checks)
	}
	for _, incident := range s.data.Incidents {
		if monthKey(time.UnixMilli(incident.StartMs)) == key {
			incidents = append(incidents, incident)
		}
	}
	return percent, month.Checks, incidents
}

// Recent lists the latest incidents, newest first.
func (s *StatusStore) Recent(limit int) []Incident {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []Incident
	for i := len(s.data.Incidents) - 1; i >= 0 && len(list) < limit; i-- {
		list = append(list, s.data.Incidents[i])
	}
	return list
}

// MarkReported reports whether this month still needed its report.
func (s *StatusStore) MarkReported(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Reported >= key {
		return false
	}
	s.data.Reported = key
	if err := writeJSON(s.path, s.data); err != nil {
		log.Printf("status: %v", err)
	}
	return true
}

func (a *App) noteStatus(now time.Time) {
	if incident, ended := a.status.Note(now, a.fleet.AnyUp()); ended && incident.BonusDays > 0 {
		a.compensate(incident)
	}
}

// compensate gives the days back without anyone having to ask. Lifetime and
// paused subscriptions lost nothing, so only running ones count.
func (a *App) compensate(incident Incident) {
	length := time.Duration(incident.EndMs-incident.StartMs) * time.Millisecond
	for id, rec := range a.users.Snapshot() {
		if !rec.Active(time.Now()) || rec.Lifetime() {
			continue
		}
		unlock := a.locks.lock(id)
		_, err := a.grant(id, planOf(rec), time.Duration(incident.BonusDays)*24*time.Hour, false)
		unlock()
		if err != nil {
			log.Printf("compensate %d: %v", id, err)
			continue
		}
		lang := a.langOf(id)
		a.notify(id, "outage_bonus", span(max(int(length.Hours()), 1), lang), span(incident.BonusDays*24, lang))
		time.Sleep(50 * time.Millisecond)
	}
}

// monthReport tells everyone how the last month really went, bad parts included.
func (a *App) monthReport(now time.Time) {
	local := now.In(moscow)
	if local.Day() != 1 || local.Hour() < 12 {
		return
	}
	last := local.AddDate(0, 0, -2)
	key := monthKey(last)
	percent, checks, incidents := a.status.Month(key)
	if checks < 24*60 || !a.status.MarkReported(key) {
		return
	}
	for id, rec := range a.users.Snapshot() {
		if !rec.Active(now) {
			continue
		}
		lang := a.langOf(id)
		lines := ""
		for _, incident := range incidents {
			start := time.UnixMilli(incident.StartMs).In(moscow).Format("02.01 15:04")
			lines += "\n" + plain(lang, "report_line", start, max((incident.EndMs-incident.StartMs)/60000, 1), incident.BonusDays)
		}
		a.notify(id, "month_report", last.Format("01.2006"), trusted(uptimeText(percent)), len(incidents), lines)
		time.Sleep(50 * time.Millisecond)
	}
}

func uptimeText(percent float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", percent), "0"), ".")
}

// handleStatus is public on purpose: anyone may check how we are doing.
func (a *App) handleStatus(w http.ResponseWriter, _ *http.Request) {
	type server struct {
		Name   string `json:"name"`
		NameRu string `json:"name_ru"`
		Up     bool   `json:"up"`
		Week   string `json:"week"` // share of checks passed this week; empty for a new server
	}
	type incident struct {
		Start   string `json:"start"`
		Minutes int64  `json:"minutes"`
		Open    bool   `json:"open"`
		Bonus   int    `json:"bonus_days"`
	}
	percent, checks, _ := a.status.Month(monthKey(time.Now()))
	answer := struct {
		Servers   []server   `json:"servers"`
		Uptime    string     `json:"uptime"`
		Checks    int        `json:"checks"`
		Incidents []incident `json:"incidents"`
	}{Uptime: uptimeText(percent), Checks: checks}
	for _, s := range a.fleet.Health() {
		week := ""
		if percent, known := a.fleet.Uptime(s.Panel, time.Now()); known {
			week = uptimeShown(percent, "en")
		}
		answer.Servers = append(answer.Servers, server{s.Name("en"), s.Name("ru"), s.Up, week})
	}
	for _, i := range a.status.Recent(10) {
		end := i.EndMs
		if end == 0 {
			end = time.Now().UnixMilli()
		}
		answer.Incidents = append(answer.Incidents, incident{
			time.UnixMilli(i.StartMs).In(moscow).Format("02.01.2006 15:04"), max((end-i.StartMs)/60000, 1), i.EndMs == 0, i.BonusDays,
		})
	}
	sendJSON(w, answer)
}

// exitAddresses lists every address our servers reach the internet from.
func (a *App) exitAddresses() map[string]bool {
	found := make(map[string]bool)
	for _, p := range a.fleet.Panels() {
		if parsed, err := url.Parse(p.cfg.URL); err == nil {
			found[parsed.Hostname()] = true
		}
	}
	a.ownAddress.Do(func() {
		parsed, err := url.Parse(a.cfg.PublicURL)
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if hosts, err := net.DefaultResolver.LookupHost(ctx, parsed.Hostname()); err == nil {
			a.ownHosts = hosts
		}
	})
	for _, host := range a.ownHosts {
		found[host] = true
	}
	for _, extra := range strings.Split(os.Getenv("FREEWARD_EXIT_IPS"), ",") {
		if extra = strings.TrimSpace(extra); extra != "" {
			found[extra] = true
		}
	}
	return found
}

// handleProtect tells someone whether this device reaches us through the VPN.
// The address is only compared and shown back, never stored.
func (a *App) handleProtect(w http.ResponseWriter, r *http.Request, _ webUser) {
	ip := clientIP(r)
	sendJSON(w, map[string]any{"protected": a.exitAddresses()[ip], "ip": ip})
}

func (a *App) handlePause(w http.ResponseWriter, r *http.Request, u webUser) {
	var request struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var err error
	switch request.Action {
	case "pause":
		_, err = a.pause(u.ID, time.Now())
	case "resume":
		err = a.resume(u.ID, time.Now())
	default:
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err != nil {
		log.Printf("pause for %d: %v", u.ID, err)
		http.Error(w, "not now", http.StatusConflict)
		return
	}
	sendJSON(w, a.buildMe(u))
}

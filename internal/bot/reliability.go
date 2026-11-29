package main

import (
	"fmt"
	"log"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A subscription lists only the steadiest servers, and at most subscriptionMax
// lines: a long list makes people pick at random, and a server that keeps
// dropping out is worse than one fewer choice.
//
// How steady a server is comes from the minute checks (Fleet.Probe): every
// check moves its score towards 1 (answered) or 0 (did not), and old checks
// fade with a half-life of three days. So a server that failed for an hour last
// week is back near the top, while one that drops out every evening stays low.
// Scores live in server-scores.json so a restart does not forget them.
const (
	subscriptionMax     = 15
	reliabilityHalfLife = 3 * 24 * time.Hour
	newServerScore      = 0.9 // a new server starts below the proven ones
)

// minuteDecay is how much of the old score one minute keeps.
var minuteDecay = math.Pow(0.5, float64(time.Minute)/float64(reliabilityHalfLife))

func (f *Fleet) scorePath() string { return filepath.Join(filepath.Dir(f.path), "server-scores.json") }

// loadScores gives each server its saved score, or the starting one.
func (f *Fleet) loadScores() {
	saved := map[string]float64{}
	if err := readJSON(f.scorePath(), &saved); err != nil {
		log.Printf("server scores: %v", err)
	}
	for _, p := range f.panels {
		p.score = newServerScore
		if s, ok := saved[p.cfg.Name]; ok && s >= 0 && s <= 1 {
			p.score = s
		}
	}
}

// noteCheck moves a server's score after one minute check. Callers hold f.mu.
func (p *PanelClient) noteCheck(ok bool) {
	result := 0.0
	if ok {
		result = 1
	}
	p.score = p.score*minuteDecay + result*(1-minuteDecay)
}

// saveScores writes the scores; called after each round of checks.
func (f *Fleet) saveScores() {
	f.mu.RLock()
	scores := make(map[string]float64, len(f.panels))
	for _, p := range f.panels {
		scores[p.cfg.Name] = math.Round(p.score*1e6) / 1e6
	}
	f.mu.RUnlock()
	if err := writeJSON(f.scorePath(), scores); err != nil {
		log.Printf("server scores: %v", err)
	}
}

// steadiestFirst orders servers by score, keeping the configured order among
// equals so the list does not shuffle for nothing. Callers hold f.mu.
func steadiestFirst(panels []*PanelClient) {
	// Scores are compared in steps of half a percent: tiny differences
	// would otherwise reorder everyone's list every few minutes.
	step := func(p *PanelClient) int { return int(math.Round(p.score * 200)) }
	slices.SortStableFunc(panels, func(a, b *PanelClient) int { return step(b) - step(a) })
}

// What people see is plainer than the score: the share of minute checks a
// server passed over the last week, like "99.8%". It is counted per day in
// server-uptime.json, and kept for a month.
const (
	uptimeDays    = 7
	uptimeKept    = 31
	uptimeMinimum = 60 // under an hour of checks, a server is just "new"
)

type dayCount struct {
	Checks int `json:"checks"`
	Up     int `json:"up"`
}

func dayKey(t time.Time) string { return t.In(moscow).Format("2006-01-02") }

func (f *Fleet) uptimePath() string { return filepath.Join(filepath.Dir(f.path), "server-uptime.json") }

func (f *Fleet) loadUptime() {
	saved := map[string]map[string]dayCount{}
	if err := readJSON(f.uptimePath(), &saved); err != nil {
		log.Printf("server uptime: %v", err)
	}
	for _, p := range f.panels {
		p.days = saved[p.cfg.Name]
		if p.days == nil {
			p.days = map[string]dayCount{}
		}
	}
}

// countCheck adds one minute check to today's count. Callers hold f.mu.
func (p *PanelClient) countCheck(now time.Time, ok bool) {
	if p.days == nil {
		p.days = map[string]dayCount{}
	}
	day := p.days[dayKey(now)]
	day.Checks++
	if ok {
		day.Up++
	}
	p.days[dayKey(now)] = day
	oldest := dayKey(now.AddDate(0, 0, -uptimeKept))
	for key := range p.days {
		if key < oldest {
			delete(p.days, key)
		}
	}
}

// Uptime is the share of checks passed over the last week, in percent, and
// false while there are too few checks to say.
func (f *Fleet) Uptime(p *PanelClient, now time.Time) (float64, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var sum dayCount
	for back := range uptimeDays {
		day := p.days[dayKey(now.AddDate(0, 0, -back))]
		sum.Checks += day.Checks
		sum.Up += day.Up
	}
	if sum.Checks < uptimeMinimum {
		return 0, false
	}
	return 100 * float64(sum.Up) / float64(sum.Checks), true
}

func (f *Fleet) saveUptime() {
	f.mu.RLock()
	all := make(map[string]map[string]dayCount, len(f.panels))
	for _, p := range f.panels {
		all[p.cfg.Name] = maps.Clone(p.days)
	}
	f.mu.RUnlock()
	if err := writeJSON(f.uptimePath(), all); err != nil {
		log.Printf("server uptime: %v", err)
	}
}

// uptimeShown is the week's figure as people read it: "99,8 %" in Russian,
// "99.8%" in English, never "100" unless not a single check failed.
func uptimeShown(percent float64, lang string) string {
	text := fmt.Sprintf("%.1f", math.Floor(percent*10)/10)
	text = strings.TrimSuffix(text, ".0")
	if lang == "ru" {
		return strings.ReplaceAll(text, ".", ",") + "%"
	}
	return text + "%"
}

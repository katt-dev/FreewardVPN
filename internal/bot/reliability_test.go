package main

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A server that keeps dropping out goes below steady ones, and stays there
// for a while after it comes back.
func TestTheSteadiestServerComesFirst(t *testing.T) {
	a := newTestApp(t, "L", "L")
	shaky, steady := a.fleet.Panels()[0], a.fleet.Panels()[1]
	if first := a.fleet.ForTier(LITE)[0]; first != shaky {
		t.Fatal("equal servers should keep their configured order")
	}

	// Every evening for a few days, the first server drops out for an hour.
	a.fleet.mu.Lock()
	for day := 0; day < 3; day++ {
		for minute := 0; minute < 24*60; minute++ {
			shaky.noteCheck(minute >= 60)
			steady.noteCheck(true)
		}
	}
	a.fleet.mu.Unlock()
	if first := a.fleet.ForTier(LITE)[0]; first != steady {
		t.Fatalf("the shaky server still comes first: %.3f vs %.3f", shaky.score, steady.score)
	}

	// The scores outlive a restart.
	a.fleet.saveScores()
	again, err := LoadFleet(a.cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Panels()[0].score; got != shaky.score && got-shaky.score > 1e-6 {
		t.Errorf("score after restart %.6f, was %.6f", got, shaky.score)
	}
}

func TestASubscriptionHasAtMostFifteenLines(t *testing.T) {
	tiers := make([]string, 20)
	for i := range tiers {
		tiers[i] = "L"
	}
	a := newTestApp(t, tiers...)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	w := a.request(http.MethodGet, "/sub/"+rec.Devices[0].SubToken, "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("subscription: %d %s", w.Code, w.Body.String())
	}
	raw, err := base64.StdEncoding.DecodeString(w.Body.String())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != subscriptionMax {
		t.Errorf("%d lines, want %d", len(lines), subscriptionMax)
	}
	if !strings.HasSuffix(lines[0], "#server-0") {
		t.Errorf("first line %q: equal servers should keep their order", lines[0])
	}
}

// People see how steadily each server worked this week, in the bot and on
// the public status page; a server with under an hour of checks is "new".
func TestPeopleSeeEachServersWeek(t *testing.T) {
	a := newTestApp(t, "L")
	p := a.fleet.Panels()[0]
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "status")
	if said := a.tg.said(); !strings.Contains(said, "новый сервер") {
		t.Fatalf("a fresh server is not called new: %s", said)
	}

	now := time.Now()
	a.fleet.mu.Lock()
	for minute := 0; minute < 1000; minute++ {
		p.countCheck(now, minute != 0) // one failed check out of a thousand
	}
	a.fleet.mu.Unlock()
	a.tg.reset()
	a.tap(1, "status")
	if said := a.tg.said(); !strings.Contains(said, "99,9% времени за неделю") {
		t.Errorf("the week is not shown in the bot: %s", said)
	}
	if body := a.request(http.MethodGet, "/api/status", "", "").Body.String(); !strings.Contains(body, `"week":"99.9%"`) {
		t.Errorf("the status page does not get the week: %s", body)
	}

	// The count survives a restart.
	a.fleet.saveUptime()
	again, err := LoadFleet(a.cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	if percent, known := again.Uptime(again.Panels()[0], now); !known || percent < 99.8 {
		t.Errorf("after a restart: %.2f %v", percent, known)
	}
}

func TestUptimeIsNeverRoundedUp(t *testing.T) {
	for in, want := range map[float64]string{100: "100%", 99.99: "99,9%", 99.95: "99,9%", 98: "98%"} {
		if got := uptimeShown(in, "ru"); got != want {
			t.Errorf("%v: %q, want %q", in, got, want)
		}
	}
}

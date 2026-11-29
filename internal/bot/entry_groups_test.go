package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestEntryGroupsBalanceWithoutSellingDuplicateCountries(t *testing.T) {
	a := newTestApp(t, "L", "L", "L")
	first, second, exit := a.fleet.Panels()[0], a.fleet.Panels()[1], a.fleet.Panels()[2]
	first.cfg.EntryGroup, second.cfg.EntryGroup = "moscow", "moscow"
	first.cfg.Ports = map[string]PortLabel{"443": {Name: "Netherlands"}, "8443": {Name: "Finland"}, "8444": {Name: "France"}}
	second.cfg.Ports = first.cfg.Ports
	exit.cfg.Exit = true
	if got := a.fleet.Count(LITE); got != 3 {
		t.Fatalf("countries counted %d, want 3", got)
	}
	counts := map[*PanelClient]int{}
	for i := 0; i < 1000; i++ {
		device := fmt.Sprint(i)
		selected := a.fleet.ForDevice(LITE, device)
		if len(selected) != 1 || selected[0] == exit {
			t.Fatal("duplicate or direct-exit subscription", selected)
		}
		counts[selected[0]]++
		if a.fleet.ForDevice(LITE, device)[0] != selected[0] {
			t.Fatal("device assignment changed")
		}
		a.fleet.panels[0], a.fleet.panels[1] = a.fleet.panels[1], a.fleet.panels[0]
		if a.fleet.ForDevice(LITE, device)[0] != selected[0] {
			t.Fatal("reordering configuration moved the device")
		}
	}
	if counts[first] < 400 || counts[second] < 400 {
		t.Fatal("unbalanced assignment", counts)
	}
	first.down = true
	for i := 0; i < 100; i++ {
		if a.fleet.ForDevice(LITE, fmt.Sprint(i))[0] != second {
			t.Fatal("dead entry was served")
		}
	}
	second.down = true
	if len(a.fleet.ForDevice(LITE, "fallback")) != 1 {
		t.Fatal("both entries down wiped subscription")
	}
}

func TestSubscriptionUsesOnlyAssignedHealthyEntry(t *testing.T) {
	a := newTestApp(t, "L", "L")
	first, second := a.fleet.Panels()[0], a.fleet.Panels()[1]
	first.cfg.EntryGroup, second.cfg.EntryGroup = "moscow", "moscow"
	first.cfg.LinkTemplate = "vless://{UUID}@192.0.2.1:443?type=tcp"
	second.cfg.LinkTemplate = "vless://{UUID}@192.0.2.2:443?type=tcp"
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	device := rec.Devices[0]
	selected := a.fleet.ForDevice(LITE, device.ID)[0]
	check := func(want string) {
		t.Helper()
		w := a.request(http.MethodGet, "/sub/"+device.SubToken, "", "")
		raw, err := base64.StdEncoding.DecodeString(w.Body.String())
		if w.Code != 200 || err != nil || strings.Count(string(raw), "vless://") != 1 || !strings.Contains(string(raw), want) {
			t.Fatalf("subscription %d %s: %v", w.Code, raw, err)
		}
	}
	if selected == first {
		check("192.0.2.1")
		first.down = true
		check("192.0.2.2")
	} else {
		check("192.0.2.2")
		second.down = true
		check("192.0.2.1")
	}
}

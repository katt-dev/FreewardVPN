package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestHappCountryKeepsBothEntriesAndProbesTheWholePath(t *testing.T) {
	a := newTestApp(t, "L", "L")
	for i, p := range a.fleet.Panels() {
		p.cfg.EntryGroup = "moscow"
		address := []string{"192.0.2.1", "192.0.2.2"}[i]
		p.cfg.LinkTemplate = "vless://{UUID}@" + address + ":443?security=reality&type=tcp&flow=xtls-rprx-vision&sni=example.com&fp=firefox&pbk=4RtTI4MGJkxKiJ_59_Nuicmvz2ecK4mV3cOxzCy2gC0&sid=40bde7fcc42acea5"
		p.cfg.Ports = map[string]PortLabel{"443": {Name: "Netherlands", NameRu: "Netherlands"}}
	}
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	// A node excluded by the server-side probe must remain in the profile, so
	// the phone can recover it without waiting for the next subscription update.
	a.fleet.Panels()[0].down = true
	r := httptest.NewRequest("GET", "/sub/"+rec.Devices[0].SubToken, nil)
	r.SetPathValue("token", rec.Devices[0].SubToken)
	r.Header.Set("User-Agent", "Happ/5")
	r.Header.Set("Accept-Language", "ru")
	w := httptest.NewRecorder()
	a.handleSub(w, r)
	if got := w.Header().Get("Subscriptions-Sort-Type"); got != "ping" {
		t.Fatalf("Happ JSON subscription sort type = %q, want ping", got)
	}
	var profiles []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &profiles); w.Code != 200 || err != nil || len(profiles) != 2 {
		t.Fatalf("profile response %d %s: %v", w.Code, w.Body.String(), err)
	}
	p := profiles[1]
	if len(p["outbounds"].([]any)) != 3 {
		t.Fatal("a country's backup is missing")
	}
	if p["remarks"] != "Netherlands" {
		t.Fatal("country selection changed", p["remarks"])
	}
	obs := p["observatory"].(map[string]any)
	if obs["probeInterval"] != "5s" || obs["enableConcurrency"] != true {
		t.Fatal("unexpected failure detection settings", obs)
	}
	routing := p["routing"].(map[string]any)
	balancer := routing["balancers"].([]any)[0].(map[string]any)
	if balancer["strategy"].(map[string]any)["type"] != "leastLoad" {
		t.Fatal("not adaptive")
	}
	for _, o := range p["outbounds"].([]any) {
		if o.(map[string]any)["protocol"] != "vless" && o.(map[string]any)["protocol"] != "loopback" {
			t.Fatal("traffic can bypass Moscow")
		}
	}
	r.Header.Set("X-Device-Os", "iOS")
	w = httptest.NewRecorder()
	a.handleSub(w, r)
	var iosProfiles []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &iosProfiles); w.Code != 200 || err != nil || len(iosProfiles) != len(profiles) {
		t.Fatalf("iOS subscription status %d: %v", w.Code, err)
	}
	if !reflect.DeepEqual(iosProfiles[1:], profiles[1:]) {
		t.Fatal("manual profiles changed on iOS")
	}
	iosObservation := iosProfiles[0]["observatory"].(map[string]any)
	if iosObservation["enableConcurrency"] != false || iosObservation["probeInterval"] != "2s" {
		t.Fatal("iOS Auto must probe one route at a time", iosObservation)
	}
	iosProfiles[0]["observatory"] = profiles[0]["observatory"]
	if !reflect.DeepEqual(iosProfiles[0], profiles[0]) {
		t.Fatal("iOS Auto changed beyond probe scheduling")
	}
	iosProfiles[0]["observatory"] = iosObservation
	if dir := os.Getenv("FREEWARD_XRAY_TEST_DIR"); dir != "" {
		raw, _ := json.MarshalIndent(p, "", "  ")
		if err := os.WriteFile(filepath.Join(dir, "balanced.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		raw, err := json.MarshalIndent(iosProfiles[0], "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "auto-ios.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHappTransportTrialUsesOnlyExistingOwnerRoutes(t *testing.T) {
	a := newTestApp(t, "L", "L")
	const reality = "&security=reality&sni=example.com&pbk=4RtTI4MGJkxKiJ_59_Nuicmvz2ecK4mV3cOxzCy2gC0&sid=40bde7fcc42acea5"
	for i, p := range a.fleet.Panels() {
		p.cfg.EntryGroup = "moscow"
		address := []string{"192.0.2.1", "192.0.2.2"}[i]
		prefix := "vless://{UUID}@" + address
		p.cfg.LinkTemplate = prefix + ":443?type=tcp&flow=xtls-rprx-vision" + reality + "\n" +
			prefix + ":443?type=xhttp&path=%2Fsync&mode=auto" + reality + "\n" +
			prefix + ":8443?type=xhttp&path=%2Fother" + reality
		p.cfg.Ports = map[string]PortLabel{"443": {Name: "Netherlands", NameRu: "Netherlands"}}
	}
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	token := rec.Devices[0].SubToken
	fetch := func(query string) []map[string]any {
		t.Helper()
		r := httptest.NewRequest("GET", "/sub/"+token+query, nil)
		r.SetPathValue("token", token)
		r.Header.Set("User-Agent", "FreewardCheck Happ")
		r.Header.Set("X-Device-Os", "iOS")
		w := httptest.NewRecorder()
		a.handleSub(w, r)
		var profiles []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &profiles); w.Code != 200 || err != nil {
			t.Fatalf("subscription status %d, %d profiles: %v", w.Code, len(profiles), err)
		}
		return profiles
	}
	a.cfg.AdminID = 1
	normal := fetch("")
	trial := fetch("?transport=trial")
	if len(normal) != 2 || len(trial) != 4 {
		t.Fatalf("want two standard profiles plus two owner probes, got %d and %d", len(normal), len(trial))
	}
	if reflect.DeepEqual(trial[0]["remarks"], normal[0]["remarks"]) || !reflect.DeepEqual(trial[1:len(normal)], normal[1:]) {
		t.Fatal("the standard country profile changed in the trial")
	}
	outbounds := trial[0]["outbounds"].([]any)
	if len(outbounds) != 6 || !reflect.DeepEqual(outbounds[:3], normal[0]["outbounds"]) {
		t.Fatal("trial should retain the standard TCP routes and ad blocker and add two XHTTP routes and a loopback")
	}
	for _, outbound := range outbounds[3:5] {
		stream := outbound.(map[string]any)["streamSettings"].(map[string]any)
		if stream["network"] != "xhttp" || stream["xhttpSettings"].(map[string]any)["path"] != "/sync" {
			t.Fatal("XHTTP should reuse the configured path on the existing endpoint")
		}
	}
	for i, profile := range trial[len(normal):] {
		if _, ok := profile["routing"]; ok {
			t.Fatal("a direct probe should not wait for routing or a balancer")
		}
		if _, ok := profile["observatory"]; ok || !reflect.DeepEqual(profile["outbounds"], []any{outbounds[i+3]}) {
			t.Fatal("a direct probe should use exactly one existing XHTTP route")
		}
	}
	observation := trial[0]["observatory"].(map[string]any)
	if observation["enableConcurrency"] != false || !reflect.DeepEqual(observation["subjectSelector"], []any{"entry-", "xhttp-"}) {
		t.Fatal("all trial routes should be probed sequentially on iOS")
	}
	balancers := trial[0]["routing"].(map[string]any)["balancers"].([]any)
	if balancers[0].(map[string]any)["fallbackTag"] != "transport-reserve" ||
		!reflect.DeepEqual(balancers[1].(map[string]any)["selector"], []any{"xhttp-"}) {
		t.Fatal("TCP should fall back to the XHTTP balancer")
	}
	a.cfg.AdminID = 999
	if !reflect.DeepEqual(fetch("?transport=trial"), normal) {
		t.Fatal("a non-owner received experimental routes")
	}
}

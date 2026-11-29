package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutoIncludesAllCountriesWithUniqueRoutesAndKeepsManualChoices(t *testing.T) {
	var lines []string
	names := []string{"Netherlands", "Finland", "France"}
	ports := []int{443, 8443, 8444}
	for _, host := range []string{"192.0.2.1", "192.0.2.2"} {
		for i, name := range names {
			lines = append(lines, fmt.Sprintf("vless://11111111-1111-4111-8111-111111111111@%s:%d?security=reality&type=tcp&flow=xtls-rprx-vision&sni=example.com&fp=firefox&pbk=4RtTI4MGJkxKiJ_59_Nuicmvz2ecK4mV3cOxzCy2gC0&sid=40bde7fcc42acea5#%s", host, ports[i], url.PathEscape(name)))
		}
	}
	profiles, err := balancedProfiles(lines, "ru")
	if err != nil || len(profiles) != 4 {
		t.Fatalf("profiles %d: %v", len(profiles), err)
	}
	auto := profiles[0]
	if auto["remarks"] != "⚡ Автовыбор" {
		t.Fatal("Auto is not first", auto["remarks"])
	}
	description := auto["meta"].(map[string]any)["serverDescription"].(string)
	if description != "Стабильное подключение" || strings.Contains(description, "?") {
		t.Fatal("broken description", description)
	}
	ways := auto["outbounds"].([]map[string]any)
	if len(ways) != 7 || ways[6]["tag"] != "ad-block" || ways[6]["protocol"] != "blackhole" {
		t.Fatal("Auto should have six VPN routes and an ad blocker")
	}
	tags := map[string]bool{}
	addresses := map[string]bool{}
	for _, way := range ways[:6] {
		tag := way["tag"].(string)
		if tags[tag] {
			t.Fatal("duplicate Auto tag", tag)
		}
		tags[tag] = true
		if way["protocol"] != "vless" {
			t.Fatal("Auto bypasses Moscow")
		}
		node := way["settings"].(map[string]any)["vnext"].([]any)[0].(map[string]any)
		addresses[fmt.Sprintf("%s:%d", node["address"], node["port"])] = true
	}
	if len(addresses) != 6 {
		t.Fatal("a country or entry is missing")
	}
	routing := auto["routing"].(map[string]any)
	balancers := routing["balancers"].([]any)
	primary := balancers[0].(map[string]any)
	if len(balancers) != 1 || primary["selector"].([]string)[0] != "entry-" || primary["fallbackTag"] != "entry-0" ||
		primary["strategy"].(map[string]any)["type"] != "leastPing" {
		t.Fatal("Auto should pick the fastest live route and use a VPN route until probes answer", primary)
	}
	rules := routing["rules"].([]any)
	if rules[0].(map[string]any)["outboundTag"] != "ad-block" || rules[1].(map[string]any)["balancerTag"] != "auto" {
		t.Fatal("Auto should filter ad domains before selecting a VPN route", rules)
	}
	for i, name := range names {
		manual := profiles[i+1]
		if manual["remarks"] != name {
			t.Fatal("manual countries changed order")
		}
		countryWays := manual["outbounds"].([]map[string]any)
		if len(countryWays) != 3 {
			t.Fatal("country backup lost")
		}
		for j := 0; j < 2; j++ {
			if countryWays[j]["tag"] != fmt.Sprintf("entry-%d", j) {
				t.Fatal("Auto mutated country routes")
			}
			node := countryWays[j]["settings"].(map[string]any)["vnext"].([]any)[0].(map[string]any)
			if node["port"] != ports[i] {
				t.Fatal("manual country can change")
			}
		}
	}
	en, err := balancedProfiles(lines, "en")
	if err != nil || en[0]["remarks"] != "⚡ Auto" || en[0]["meta"].(map[string]any)["serverDescription"] != "Stable connection" {
		t.Fatal("English Auto description missing")
	}
	if dir := os.Getenv("FREEWARD_XRAY_TEST_DIR"); dir != "" {
		raw, _ := json.MarshalIndent(auto, "", "  ")
		if err := os.WriteFile(filepath.Join(dir, "auto.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

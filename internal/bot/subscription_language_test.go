package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestBotLanguageImmediatelyChangesSubscriptionDespitePhoneLanguage(t *testing.T) {
	a := newTestApp(t, "L", "L")
	t.Cleanup(func() { a.phoneRuns.Wait() })
	for i, p := range a.fleet.Panels() {
		p.cfg.EntryGroup = "moscow"
		p.cfg.LinkTemplate = "vless://{UUID}@" + []string{"192.0.2.1", "192.0.2.2"}[i] + ":443?security=reality&type=tcp&flow=xtls-rprx-vision&sni=example.com&pbk=4RtTI4MGJkxKiJ_59_Nuicmvz2ecK4mV3cOxzCy2gC0&sid=40bde7fcc42acea5"
		p.cfg.Ports = map[string]PortLabel{"443": {Name: "Netherlands", NameRu: "Нидерланды"}}
	}
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	token := rec.Devices[0].SubToken
	for _, lang := range []string{"ru", "en", "ru"} {
		a.tap(1, "lang:"+lang)
		if a.langOf(1) != lang {
			t.Fatal("bot language did not change")
		}
		opposite := "en-US"
		wantAuto := "⚡ Автовыбор"
		wantCountry := "Нидерланды"
		wantCountryDescription := "Два маршрута"
		if lang == "en" {
			opposite = "ru-RU"
			wantAuto = "⚡ Auto"
			wantCountry = "Netherlands"
			wantCountryDescription = "Two routes"
		}
		for _, ua := range []string{"Happ/5.6", "Incy/1.0 iOS", "FreewardApp/1.0"} {
			r := httptest.NewRequest("GET", "/sub/"+token, nil)
			r.SetPathValue("token", token)
			r.Header.Set("User-Agent", ua)
			r.Header.Set("Accept-Language", opposite)
			w := httptest.NewRecorder()
			a.handleSub(w, r)
			if w.Code != 200 || w.Header().Get("Content-Language") != lang || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("language/cache response %d: %v", w.Code, w.Header())
			}
			if strings.HasPrefix(ua, "Happ") || strings.HasPrefix(ua, "Incy") {
				var profiles []map[string]any
				if err := json.Unmarshal(w.Body.Bytes(), &profiles); err != nil {
					t.Fatal(err)
				}
				if profiles[0]["remarks"] != wantAuto || profiles[1]["remarks"] != wantCountry {
					t.Fatalf("old subscription language after %s: %v", lang, profiles)
				}
				if profiles[0]["meta"].(map[string]any)["serverDescription"] != profileDescription(lang, true) {
					t.Fatal("description language did not change")
				}
				if got := profiles[1]["meta"].(map[string]any)["serverDescription"]; got != wantCountryDescription {
					t.Fatalf("country description = %q, want %q", got, wantCountryDescription)
				}
			} else {
				raw, err := base64.StdEncoding.DecodeString(w.Body.String())
				if err != nil {
					t.Fatal(err)
				}
				line, err := url.Parse(strings.TrimSpace(string(raw)))
				if err != nil || line.Fragment != wantCountry {
					t.Fatalf("legacy language after %s: %s", lang, raw)
				}
			}
		}
		again, _ := a.users.Get(1)
		if again.Devices[0].SubToken != token {
			t.Fatal("language change replaced the subscription link")
		}
	}
}

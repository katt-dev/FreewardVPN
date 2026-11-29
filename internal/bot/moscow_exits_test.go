package main

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestNewExitIsPublishedThroughBothMoscowEntries(t *testing.T) {
	a := newTestApp(t, "L", "L", "C")
	panels := a.fleet.Panels()
	calls := 0
	for _, entry := range panels[:2] {
		entry.cfg.EntryGroup = "moscow"
		entry.ward = &wardAgent{run: func(command string) (string, error) {
			words := strings.Fields(command)
			if len(words) != 2 || words[0] != "addexit" {
				t.Fatalf("unexpected Ward command %s", words[0])
			}
			raw, err := base64.URLEncoding.DecodeString(words[1])
			var config struct {
				ListenPort int    `json:"listen_port"`
				Host       string `json:"host"`
			}
			if err != nil || json.Unmarshal(raw, &config) != nil || config.ListenPort != 8445 || config.Host != "192.0.2.20" {
				t.Fatal("wrong exit wiring")
			}
			calls++
			return "ok", nil
		}}
	}
	exit := panels[2]
	exit.cfg.LinkTemplate = "vless://{UUID}@192.0.2.20:443?security=reality&pbk=example&sni=example.com&sid=abcd"
	if err := a.fleet.prepareMoscowExit(exit); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || !exit.cfg.Exit || exit.cfg.MoscowPort != 8445 {
		t.Fatal("exit was not attached to both Moscow entries")
	}
	for _, entry := range []string{"192.0.2.1", "192.0.2.2"} {
		input := []string{"vless://device@" + entry + ":443?security=reality&pbk=entry-key#main"}
		if len(a.fleet.moscowExitLines(input, "en", LITE)) != 0 {
			t.Fatal("paid exit was advertised to Lite")
		}
		lines := a.fleet.moscowExitLines(input, "en", CORE)
		if len(lines) != 1 {
			t.Fatal("expected one line per Moscow entry")
		}
		line, err := url.Parse(lines[0])
		if err != nil || line.Host != entry+":8445" || line.User.Username() != "device" || line.Query().Get("pbk") != "entry-key" {
			t.Fatal("subscription bypasses the Moscow entry")
		}
	}
}

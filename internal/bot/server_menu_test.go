package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestAdminMenuShowsCountryAndPhysicalEntries(test *testing.T) {
	a := newTestApp(test, "L", "L", "L")
	panels := a.fleet.Panels()
	for i := 0; i < 2; i++ {
		panels[i].cfg.EntryGroup = "moscow"
		panels[i].cfg.Ports = map[string]PortLabel{"443": {Name: "Netherlands", NameRu: "Нидерланды"}}
	}
	a.fleet.health = []ServerHealth{{panels[0], false}, {panels[1], true}, {panels[2], true}}
	a.fleet.healthAt = time.Now()
	for _, lang := range []string{"ru", "en"} {
		c := a.chatFor(context.Background(), 999)
		c.lang = lang
		screen := c.serversView()
		parts := strings.Split(screen.text, t(lang, "srv_infrastructure"))
		if len(parts) != 2 {
			test.Fatal("missing infrastructure heading")
		}
		country := panels[0].Title(lang)
		if strings.Count(parts[0], country) != 1 {
			test.Fatalf("country missing or duplicated: %s", parts[0])
		}
		if !strings.Contains(parts[0], plain(lang, "server_up", country)) {
			test.Fatal("healthy alternative not reflected")
		}
		for i := 0; i < 2; i++ {
			label := screen.kb.InlineKeyboard[i][0].Text
			if !strings.Contains(label, country) || !strings.Contains(label, panels[i].AdminTitle(lang)) {
				test.Fatalf("entry loses its country: %s", label)
			}
		}
	}
}

func TestPortfolioAttributionPersistsOnDirectReturn(test *testing.T) {
	a := newTestApp(test)
	a.text(7, "/start src_portfolio")
	rec, _ := a.users.Get(7)
	if rec.Source != "portfolio" || rec.ReferredBy != 0 || rec.Balance != 0 {
		test.Fatalf("wrong attribution or reward: %+v", rec)
	}
	a.text(7, "/start")
	a.text(7, "/start src_other")
	rec, _ = a.users.Get(7)
	if rec.Source != "portfolio" {
		test.Fatal("first source was overwritten")
	}
	a.text(8, "/start")
	rec, _ = a.users.Get(8)
	if rec.Source != "" {
		test.Fatal("unknown direct arrival was guessed")
	}
	if sourceName("ru", "portfolio") != "портфолио" {
		test.Fatal("portfolio source is not localized")
	}
}

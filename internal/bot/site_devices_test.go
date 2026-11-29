package main

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestPagesAndAppLinksFollowBotLanguage(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	for _, lang := range []string{"ru", "en"} {
		a.tap(1, "lang:"+lang)
		for _, path := range []string{"/c/", "/f/"} {
			req := httptest.NewRequest("GET", path+rec.Devices[0].SubToken, nil)
			req.SetPathValue("token", rec.Devices[0].SubToken)
			opposite := "en-US"
			if lang == "en" {
				opposite = "ru-RU"
			}
			req.Header.Set("Accept-Language", opposite)
			w := httptest.NewRecorder()
			if path == "/c/" {
				a.handleConnect(w, req)
			} else {
				a.handleFamily(w, req)
			}
			if w.Code != 200 || !strings.Contains(w.Body.String(), `lang="`+lang+`"`) {
				t.Fatalf("%s did not follow bot language %s", path, lang)
			}
		}
		c := a.chatFor(t.Context(), 1)
		u, err := url.Parse(c.appRow()[0].WebApp.URL)
		if err != nil || u.Query().Get("lang") != lang {
			t.Fatal("app link loses bot language")
		}
	}
}

func TestDeviceAccessActionsBelongOnlyToChosenDevice(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	_, err := a.users.Update(1, func(r *UserRecord) error {
		r.Devices[0].Name = "Phone"
		r.Devices = append(r.Devices, Device{Slot: "d2", Name: "Laptop", Email: "tg_1_d2"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c := a.chatFor(t.Context(), 1)
	list := c.devicesView()
	if !strings.Contains(list.text, "1. Phone") || !strings.Contains(list.text, "2. Laptop") {
		t.Fatal("list and card numbers are unclear")
	}
	card := c.deviceView("d2")
	if !strings.Contains(card.text, "2. Laptop") {
		t.Fatal("missing selected device heading")
	}
	for _, row := range card.kb.InlineKeyboard {
		for _, b := range row {
			if strings.HasPrefix(b.CallbackData, "dev_off:") || strings.HasPrefix(b.CallbackData, "dev_new:") {
				t.Fatal("destructive controls clutter the device card")
			}
		}
	}
	manage := c.deviceManageView("d2")
	found := map[string]bool{}
	for _, row := range manage.kb.InlineKeyboard {
		for _, b := range row {
			found[b.CallbackData] = true
			if strings.Contains(b.CallbackData, ":d1") {
				t.Fatal("another device's controls are mixed in")
			}
		}
	}
	if !found["dev_off:d2"] || !found["dev_new:d2"] || !found["dev_card:d2"] {
		t.Fatal("device access controls lost")
	}
}

package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestOwnerConnectsYooMoneyFromThePhone(t *testing.T) {
	a := newTestApp(t)
	a.cfg.SetYooMoney("", "")
	a.text(999, "/start")
	a.tap(999, "ym_on")
	if said := a.tg.said(); !strings.Contains(said, "https://sub.test/yoomoney/notify") {
		t.Fatalf("the owner is not told where notices go: %s", said)
	}
	a.text(999, "just-a-secret-without-wallet")
	if !strings.Contains(a.tg.said(), "начинается с 4100") || a.cfg.CardEnabled() {
		t.Fatal("a message without the wallet was taken")
	}
	a.text(999, "S3cretFromYooMoney123 4100123456789012") // the other way round is fine
	if wallet, secret := a.cfg.YooMoney(); wallet != "4100123456789012" || secret != "S3cretFromYooMoney123" {
		t.Fatalf("saved %q %q", wallet, secret)
	}

	// It survives a restart.
	again := &App{cfg: &Config{DataDir: a.cfg.DataDir}}
	again.loadYooMoney()
	if wallet, _ := again.cfg.YooMoney(); wallet != "4100123456789012" {
		t.Error("the wallet was lost on restart")
	}

	// YooMoney's test button reaches the owner.
	form := url.Values{"notification_type": {"p2p-incoming"}, "test_notification": {"true"}, "label": {""}}
	form.Set("sign", yooMoneySign(form, "S3cretFromYooMoney123"))
	req := httptest.NewRequest(http.MethodPost, "/yoomoney/notify", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	a.tg.reset()
	rec := httptest.NewRecorder()
	a.handleYooMoney(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(a.tg.said(), "Проверка от ЮMoney") {
		t.Errorf("test notice: %d %s", rec.Code, a.tg.said())
	}

	a.tap(999, "ym_off")
	if a.cfg.CardEnabled() {
		t.Error("cards stayed on")
	}
	again = &App{cfg: &Config{DataDir: a.cfg.DataDir, YooMoneyWallet: "4100", YooMoneySecret: "from-env"}}
	again.loadYooMoney()
	if wallet, _ := again.cfg.YooMoney(); wallet != "" {
		t.Error("turned off in the bot, but the old setting came back after a restart")
	}
}

func TestAStrangerCannotSetTheWallet(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "ym_on")
	a.text(1, "4100999999999999 stranger-secret-1")
	if wallet, _ := a.cfg.YooMoney(); wallet == "4100999999999999" {
		t.Fatal("a customer redirected card payments to their own wallet")
	}
}

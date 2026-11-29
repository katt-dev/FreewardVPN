package main

import (
	"context"
	"strings"
	"testing"
)

func noCards(a *testApp) {
	a.cfg.YooMoneyWallet, a.cfg.YooKassaShopID = "", ""
}

func TestCheckoutSaysRublesAreComing(t *testing.T) {
	a := newTestApp(t)
	noCards(a)
	c := a.chatFor(context.Background(), 1)
	plan, _ := ParsePlan(planOf(UserRecord{}).Code())
	if v := c.checkoutView("b", plan); !strings.Contains(v.text, "совсем скоро") {
		t.Errorf("no rubles note: %s", v.text)
	}
	a.cfg.YooKassaShopID, a.cfg.YooKassaKey, a.cfg.PublicURL = "123", "test_key000000000000000000", "https://x"
	if v := c.checkoutView("b", plan); strings.Contains(v.text, "совсем скоро") || strings.Contains(a.tg.said(), "rub_wait") {
		t.Error("the note stays after card payments are on")
	}
}

// Someone who came to pay by card and cannot is offered the free trial first,
// so they start using the VPN instead of leaving.
func TestNoCardsOffersTheTrialFirst(t *testing.T) {
	a := newTestApp(t)
	noCards(a)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "build:b:LLL")
	said := a.tg.said()
	trial, stars := strings.Index(said, `"callback_data":"trial"`), strings.Index(said, "pay:stars")
	if trial < 0 || stars < 0 || trial > stars {
		t.Fatalf("the trial is not offered above the stars: %s", said)
	}
	if !strings.Contains(said, "rub_wait:b:LLL") {
		t.Error("no way to ask for card payments")
	}
}

func TestPeopleWhoAskedHearWhenCardsWork(t *testing.T) {
	a := newTestApp(t)
	noCards(a)
	a.text(1, "/start")
	a.tap(1, "rub_wait:b:LLL")
	if rec, _ := a.users.Get(1); !rec.WaitRub {
		t.Fatal("the wish was not kept")
	}
	if !strings.Contains(a.tg.said(), "Напишу вам") {
		t.Error("the screen does not confirm it")
	}

	a.tellCardsWork() // cards still off: nobody hears anything
	if rec, _ := a.users.Get(1); !rec.WaitRub {
		t.Fatal("told before cards work")
	}
	a.cfg.YooKassaShopID, a.cfg.YooKassaKey, a.cfg.PublicURL = "123", "test_key000000000000000000", "https://x"
	a.tg.reset()
	a.tellCardsWork()
	if !strings.Contains(a.tg.said(), "заработала") {
		t.Errorf("not told: %s", a.tg.said())
	}
	a.tg.reset()
	a.tellCardsWork()
	if strings.Contains(a.tg.said(), "заработала") {
		t.Error("told twice")
	}
}

package main

import (
	"strings"
	"testing"
	"time"
)

// Coming back from the bank app, the person sees the answer at once: the bot
// asks YooKassa that moment instead of waiting for a notice or a timer.
func TestComingBackFromTheBankShowsThePaymentAtOnce(t *testing.T) {
	a := newTestApp(t)
	yk := withYooKassa(t, a)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)
	if _, err := a.yooKassaLink(t.Context(), o, "ru"); err != nil {
		t.Fatal(err)
	}
	stored, _ := a.orders.Get(o.ID)

	a.tg.reset()
	a.text(1, "/start paid_"+o.ID) // back before the bank confirmed
	if said := a.tg.said(); !strings.Contains(said, "Проверяем оплату") {
		t.Fatalf("no waiting screen: %s", said)
	}

	a.text(2, "/start")
	a.tg.reset()
	a.text(2, "/start paid_"+o.ID) // someone else's order
	if strings.Contains(a.tg.said(), "Проверяем оплату") {
		t.Error("another person looked at this order")
	}

	yk.succeed(stored.Ref, "59.00")
	a.tg.reset()
	a.tap(1, "paid:"+o.ID)
	if said := a.tg.said(); !strings.Contains(said, "Оплата прошла") {
		t.Fatalf("the paid order was not shown as paid: %s", said)
	}
	if rec, _ := a.users.Get(1); !rec.Active(time.Now()) {
		t.Error("shown as paid, but no subscription")
	}
	if !strings.Contains(a.paidLink(o), "?start=paid_"+o.ID) {
		t.Errorf("payment pages send people to %q", a.paidLink(o))
	}
}

// The thank-you after a payment edits the one message the chat is built on.
func TestThePaymentResultEditsTheOneMessage(t *testing.T) {
	a := newTestApp(t)
	a.feedOff.Store(true) // count the customer's chat only
	yk := withYooKassa(t, a)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)
	if _, err := a.yooKassaLink(t.Context(), o, "ru"); err != nil {
		t.Fatal(err)
	}
	stored, _ := a.orders.Get(o.ID)
	yk.succeed(stored.Ref, "59.00")
	a.tg.reset()
	a.checkYooKassa(t.Context())
	if n := a.tg.count("sendPhoto") + a.tg.count("sendMessage"); n != 0 {
		t.Errorf("%d new messages after the payment: %s", n, a.tg.said())
	}
	if !strings.Contains(a.tg.said(), "Оплата прошла") {
		t.Errorf("no thank-you: %s", a.tg.said())
	}
}

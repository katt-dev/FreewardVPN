package main

import (
	"testing"
	"time"
)

// A notice from YooKassa can be lost, or its address refused. The bot asks
// about open SBP payments itself, so the money still turns into days.
func TestAnSBPPaymentArrivesWithoutTheNotice(t *testing.T) {
	a := newTestApp(t)
	yk := withYooKassa(t, a)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)
	if _, err := a.yooKassaLink(t.Context(), o, "ru"); err != nil {
		t.Fatal(err)
	}
	stored, _ := a.orders.Get(o.ID)

	a.checkYooKassa(t.Context()) // not paid yet
	if rec, _ := a.users.Get(1); rec.Active(time.Now()) {
		t.Fatal("days before the money")
	}

	yk.succeed(stored.Ref, "59.00")
	a.checkYooKassa(t.Context())
	a.checkYooKassa(t.Context()) // a second look must not pay twice
	rec, _ := a.users.Get(1)
	if !rec.Active(time.Now()) {
		t.Fatal("the paid SBP order was not delivered")
	}
	if n, _ := a.payments.Total(); n != 1 {
		t.Errorf("%d payments recorded for one", n)
	}
}

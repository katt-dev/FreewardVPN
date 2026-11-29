package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
)

func TestPricesMatchTheAgreedTable(t *testing.T) {
	cfg := &Config{Tiers: defaultTiers, StarRub: 1.3, RefPercent: 50, RefMaxRub: 150}
	cases := map[string]int{"LLL": 59, "CCC": 252, "WWW": 624, "TLT": 948, "TTT": 1668}
	for code, want := range cases {
		plan, err := ParsePlan(code)
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Price(plan); got != want {
			t.Errorf("%s costs %d, want %d", code, got, want)
		}
	}
	if got := cfg.Stars(59); got != 46 {
		t.Errorf("59 rub is %d stars", got)
	}
}

func TestForgedPlanCodesAreRefused(t *testing.T) {
	for _, code := range []string{"", "L", "LL", "LLLL", "XYZ", "L;L", "../"} {
		if _, err := ParsePlan(code); err == nil {
			t.Errorf("accepted %q", code)
		}
	}
}

func TestReferralRewardNeverPaysMoreThanItCosts(t *testing.T) {
	cfg := &Config{RefPercent: 50, RefMaxRub: 150}
	for _, paid := range []int{1, 59, 147, 300, 2000} {
		if reward := cfg.RefReward(paid); reward >= paid || reward > 150 {
			t.Errorf("paying %d earns %d", paid, reward)
		}
	}
}

func TestNewcomerGetsTrialFromOneButton(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")

	rec, _ := a.users.Get(1)
	if !rec.TrialUsed || len(rec.Devices) != 1 {
		t.Fatalf("no trial: %+v", rec)
	}
	client, ok := a.panels[0].client("tg_1_d1")
	if !ok || client.UUID != rec.Devices[0].ID {
		t.Fatalf("panel has %+v", client)
	}
	if !near(time.UnixMilli(client.ExpiryTime), time.Now().Add(72*time.Hour)) {
		t.Errorf("expiry %v", time.UnixMilli(client.ExpiryTime))
	}
}

func TestDoubleTapGivesOneTrial(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { a.tap(1, "trial") })
	}
	wg.Wait()
	if got := a.panels[0].count(); got != 1 {
		t.Errorf("%d clients on the panel", got)
	}
}

func TestTrialCannotBeTakenTwice(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	if _, err := a.users.Update(1, func(r *UserRecord) error {
		r.ExpiresMs = time.Now().Add(-time.Hour).UnixMilli()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := a.users.Get(1)
	a.tap(1, "trial")
	after, _ := a.users.Get(1)
	if after.ExpiresMs != before.ExpiresMs {
		t.Error("a second trial was granted")
	}
}

func TestPanelFailureLeavesNoGhostRecord(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.panels[0].setBroken(true)
	a.tap(1, "trial")
	if rec, _ := a.users.Get(1); rec.TrialUsed || len(rec.Devices) != 0 {
		t.Fatalf("record written without a working key: %+v", rec)
	}
	a.panels[0].setBroken(false)
	a.tap(1, "trial")
	if rec, _ := a.users.Get(1); !rec.Active(time.Now()) {
		t.Fatal("retry did not work")
	}
}

func TestStarsPurchaseExtendsOnce(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)

	a.paid(1, o, "charge-1")
	first, _ := a.users.Get(1)
	if !near(time.UnixMilli(first.ExpiresMs), time.Now().Add(720*time.Hour)) {
		t.Fatalf("expiry %v", time.UnixMilli(first.ExpiresMs))
	}
	a.paid(1, o, "charge-1")
	second, _ := a.users.Get(1)
	if second.ExpiresMs != first.ExpiresMs {
		t.Error("the same charge extended twice")
	}
	if count, rub := a.payments.Total(); count != 1 || rub != 59 {
		t.Errorf("books show %d payments, %d rub", count, rub)
	}
}

func TestRenewalAddsToRemainingTime(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	a.paid(1, a.mustOrder(t, 1, "LLL", false), "c1")
	rec, _ := a.users.Get(1)
	if !near(time.UnixMilli(rec.ExpiresMs), time.Now().Add(792*time.Hour)) {
		t.Errorf("days were lost: %v", time.UnixMilli(rec.ExpiresMs))
	}
}

func TestRenewScreenPromisesTheDateThePaymentGives(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	a.paid(1, a.mustOrder(t, 1, "LLL", false), "c1")
	if _, err := a.users.Update(1, func(r *UserRecord) error {
		r.ReferredBy, r.RefPaid = 2, false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.tg.reset()
	a.tap(1, "menu")
	if !strings.Contains(a.tg.said(), "Продлить подписку") {
		t.Errorf("renewing should be one tap away with a month left: %s", a.tg.said())
	}
	a.tg.reset()
	a.tap(1, "renew")
	screen := a.tg.said()
	if !strings.Contains(screen, "не пропадут") || !strings.Contains(screen, "build:b:CLL") {
		t.Errorf("renew screen: %s", screen)
	}
	a.tg.reset()
	a.tap(1, "build:b:LLL")
	check := a.tg.said()
	if !strings.Contains(check, "не пропадут") {
		t.Errorf("price screen: %s", check)
	}
	a.paid(1, a.mustOrder(t, 1, "LLL", false), "c2")
	rec, _ := a.users.Get(1)
	if want := date(rec.ExpiresMs)[:10]; !strings.Contains(check, want) {
		t.Errorf("paid until %s, promised: %s", want, check)
	}
	if want := shortDate(rec.ExpiresMs); !strings.Contains(screen, want) {
		t.Errorf("paid until %s, promised: %s", want, screen)
	}
}

func TestPreCheckoutRefusesForgedInvoices(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "TTT", false)
	check := func(from int64, stars int, payload string) string {
		a.tg.reset()
		a.onUpdate(context.Background(), nil, &models.Update{PreCheckoutQuery: &models.PreCheckoutQuery{
			ID: "p", From: &models.User{ID: from}, Currency: "XTR", TotalAmount: stars, InvoicePayload: payload,
		}})
		return a.tg.said()
	}
	refused := "Этот счёт больше не действует"
	if said := check(1, o.Stars, invoicePrefix+o.ID); strings.Contains(said, refused) {
		t.Error("the honest invoice was refused")
	}
	if !strings.Contains(check(1, 1, invoicePrefix+o.ID), refused) {
		t.Error("one star bought the top plan")
	}
	if !strings.Contains(check(2, o.Stars, invoicePrefix+o.ID), refused) {
		t.Error("a stranger paid someone else's order")
	}
	if !strings.Contains(check(1, o.Stars, invoicePrefix+"nope"), refused) {
		t.Error("an unknown order was accepted")
	}
}

func TestPaymentForTheWrongAmountDeliversNothing(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "TTT", false)
	o.Stars = 1
	a.paid(1, o, "fake")
	if rec, _ := a.users.Get(1); rec.Active(time.Now()) {
		t.Error("a forged amount activated a subscription")
	}
}

func TestStuckPaymentIsDeliveredByRetry(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)
	a.panels[0].setBroken(true)
	a.paid(1, o, "c1")
	if rec, _ := a.users.Get(1); rec.Active(time.Now()) {
		t.Fatal("nothing should work while the panel is down")
	}
	a.panels[0].setBroken(false)
	a.retryOrders()
	if rec, _ := a.users.Get(1); !rec.Active(time.Now()) {
		t.Fatal("the paid order was lost")
	}
	if len(a.orders.Stuck()) != 0 {
		t.Error("order still marked stuck")
	}
}

func TestReferralRewardsOnlyTheFirstRealPayment(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.text(2, "/start ref_1")

	inviter, _ := a.users.Get(1)
	if inviter.RefCount != 1 {
		t.Fatalf("count %d", inviter.RefCount)
	}
	a.paid(2, a.mustOrder(t, 2, "LLL", false), "c1")
	inviter, _ = a.users.Get(1)
	if inviter.Balance != 29 {
		t.Errorf("balance %d, want half of 59", inviter.Balance)
	}
	friend, _ := a.users.Get(2)
	if !near(time.UnixMilli(friend.ExpiresMs), time.Now().Add((720+7*24)*time.Hour)) {
		t.Errorf("friend bonus missing: %v", time.UnixMilli(friend.ExpiresMs))
	}
	a.paid(2, a.mustOrder(t, 2, "LLL", false), "c2")
	inviter, _ = a.users.Get(1)
	if inviter.Balance != 29 {
		t.Errorf("rewarded twice: %d", inviter.Balance)
	}
}

func TestReferralCannotBeGamed(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start ref_1")
	if rec, _ := a.users.Get(1); rec.ReferredBy != 0 {
		t.Error("referred themselves")
	}
	a.text(2, "/start")
	a.text(2, "/start ref_1")
	if rec, _ := a.users.Get(2); rec.ReferredBy != 0 {
		t.Error("an existing user attached a referrer later")
	}
	a.text(3, "/start ref_404")
	if rec, _ := a.users.Get(3); rec.ReferredBy != 0 {
		t.Error("an unknown referrer was recorded")
	}
	a.text(4, "/start ref_abc")
	a.text(5, "/start ref_1")
	a.tap(5, "trial")
	if rec, _ := a.users.Get(1); rec.Balance != 0 {
		t.Error("a free trial paid out a reward")
	}
}

func TestBalanceCoversThePurchase(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	if _, err := a.users.Update(1, func(r *UserRecord) error {
		r.Balance = 100
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.tap(1, "pay:free:b:LLL")
	rec, _ := a.users.Get(1)
	if !rec.Active(time.Now()) || rec.Balance != 41 {
		t.Fatalf("active=%v balance=%d", rec.Active(time.Now()), rec.Balance)
	}
}

func TestGiftByUsernameReachesAKnownPersonAtOnce(t *testing.T) {
	a := newTestApp(t)
	a.named(5, "Friend_One", "/start")
	a.text(999, "/gift @friend_one")
	rec, _ := a.users.Get(5)
	if !rec.Lifetime() {
		t.Fatalf("no gift: %+v", rec)
	}
	if !strings.Contains(a.tg.said(), "@friend_one now has it") {
		t.Errorf("owner not told: %s", a.tg.said())
	}
}

func TestGiftWaitsForSomeoneNewAndOnlyForThem(t *testing.T) {
	a := newTestApp(t)
	a.text(999, "/gift @newcomer")
	said := a.tg.said()
	_, rest, found := strings.Cut(said, "start=gift_")
	if !found {
		t.Fatalf("no link: %s", said)
	}
	code := rest[:26]

	a.named(6, "stranger", "/start gift_"+code)
	if rec, _ := a.users.Get(6); rec.Active(time.Now()) {
		t.Fatal("a stranger took someone else's gift")
	}
	a.named(7, "NewComer", "/start")
	if rec, _ := a.users.Get(7); !rec.Lifetime() {
		t.Fatalf("the gift did not arrive: %+v", rec)
	}
	if _, waiting := a.gifts.WaitingFor("newcomer"); waiting {
		t.Error("the gift can be used again")
	}
}

func TestOnlyTheOwnerGivesByUsername(t *testing.T) {
	a := newTestApp(t)
	a.named(5, "friend_one", "/start")
	a.text(1, "/start")
	a.text(1, "/gift @friend_one")
	if rec, _ := a.users.Get(5); rec.Active(time.Now()) {
		t.Error("a stranger gave a lifetime subscription")
	}
}

func TestBadUsernameIsRefused(t *testing.T) {
	a := newTestApp(t)
	a.text(999, "/gift @x")
	if len(a.gifts.gifts) != 0 {
		t.Errorf("gift created for a bad name: %v", a.gifts.gifts)
	}
}

func TestGiftWorksOnce(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	code, err := a.gifts.Create(Gift{Plan: "LLL"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for id := int64(10); id < 18; id++ {
		a.text(id, "/start")
		wg.Go(func() { a.text(id, "/start gift_"+code) })
	}
	wg.Wait()
	winners := 0
	for id := int64(10); id < 18; id++ {
		if rec, _ := a.users.Get(id); rec.Active(time.Now()) {
			winners++
		}
	}
	if winners != 1 {
		t.Errorf("%d people redeemed one gift", winners)
	}
}

func TestGiftSurvivesAPanelFailure(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	code, _ := a.gifts.Create(Gift{Plan: "LLL"})
	a.panels[0].setBroken(true)
	a.text(1, "/start gift_"+code)
	a.panels[0].setBroken(false)
	a.text(1, "/start gift_"+code)
	if rec, _ := a.users.Get(1); !rec.Active(time.Now()) {
		t.Error("the link burned without delivering")
	}
}

func TestLifetimeIsOwnerOnlyAndShowsItsName(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.text(1, "/gift")
	if strings.Contains(a.tg.said(), "gift_") {
		t.Fatal("a stranger created a gift")
	}
	a.text(999, "/start")
	a.tg.reset()
	a.text(999, "/gift")
	said := a.tg.said()
	_, rest, found := strings.Cut(said, "start=gift_")
	if !found {
		t.Fatalf("owner got no link: %s", said)
	}
	code := rest[:26]
	a.text(1, "/start gift_"+code)
	rec, _ := a.users.Get(1)
	if !rec.Lifetime() {
		t.Fatalf("not lifetime: %+v", rec)
	}
	if client, _ := a.panels[0].client("tg_1_d1"); client.ExpiryTime != 0 {
		t.Error("panel still has an end date")
	}
	a.tg.reset()
	a.tap(1, "menu")
	if !strings.Contains(a.tg.said(), "SPECIAL") {
		t.Error("the plan name is not shown")
	}
}

func TestOwnerCommandsAreInvisibleToOthers(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	for _, command := range []string{"/stats", "/broadcast hello", "/addserver abc"} {
		a.tg.reset()
		a.text(1, command)
		if said := a.tg.said(); strings.Contains(said, "Users:") || strings.Contains(said, "Usage") || strings.Contains(said, "hello") {
			t.Errorf("%s leaked: %s", command, said)
		}
	}
}

func TestDevicesRespectThePlanLimit(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	a.tap(1, "dev_add")
	if rec, _ := a.users.Get(1); len(rec.Devices) != 1 {
		t.Fatalf("Lite got %d devices", len(rec.Devices))
	}
	a.paid(1, a.mustOrder(t, 1, "LCL", false), "c1")
	a.tap(1, "dev_add")
	a.tap(1, "dev_add")
	a.tap(1, "dev_add")
	if rec, _ := a.users.Get(1); len(rec.Devices) != 3 {
		t.Fatalf("Core has %d devices", len(rec.Devices))
	}
}

func TestDisconnectOnlyTouchesYourOwnDevices(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	a.text(2, "/start")
	a.tap(2, "trial")

	a.tap(2, "dev_kill:d9")
	if _, ok := a.panels[0].client("tg_1_d1"); !ok {
		t.Fatal("someone else's device was touched")
	}
	a.tap(1, "dev_kill:d1")
	if _, ok := a.panels[0].client("tg_1_d1"); ok {
		t.Error("the panel still has the device")
	}
	if rec, _ := a.users.Get(1); len(rec.Devices) != 0 {
		t.Error("the record still has the device")
	}
	if _, ok := a.panels[0].client("tg_2_d1"); !ok {
		t.Error("another person lost their key")
	}
}

func TestNamesCannotInjectMarkup(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	a.tap(1, "dev_ren:d1")
	a.text(1, `<b>x</b><a href="evil">`)
	a.tg.reset()
	a.tap(1, "dev")
	said := a.tg.said()
	if strings.Contains(said, `<a href=\"evil`) || strings.Contains(said, "<b>x</b>") {
		t.Errorf("markup got through: %s", said)
	}
}

func TestForeignButtonsAreIgnored(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	for _, data := range []string{"", "nope", "build:x", "build:b:ZZZ", "build:b:LLLL", "pay:stars", "pay:stars:b:ZZZ", "os:plan9", "lang:xx", "dev_kill:", "dev_off:../", "qr:d99"} {
		a.tap(1, data)
	}
	if rec, _ := a.users.Get(1); rec.Lang != "ru" {
		t.Errorf("language became %q", rec.Lang)
	}
}

func TestRepairsOldRecordsFromThePanel(t *testing.T) {
	a := newTestApp(t)
	panel := a.panels[0]
	panel.clients["tg_7"] = Client{Email: "tg_7", UUID: "key-7", ExpiryTime: 0}
	panel.clients["tg_8"] = Client{Email: "tg_8", UUID: "key-8", ExpiryTime: time.Now().Add(time.Hour).UnixMilli()}
	if _, err := a.users.Update(7, func(r *UserRecord) error {
		r.Devices, r.ExpiresMs = []Device{{Slot: "d1", ID: "key-7", Email: "tg_7"}}, 43200000000000
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.users.Update(6, func(r *UserRecord) error {
		r.Devices, r.ExpiresMs = []Device{{Slot: "d1", ID: "gone", Email: "tg_6"}}, 43200000000000
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.reconcile()
	if rec, _ := a.users.Get(7); rec.ExpiresMs != 0 {
		t.Errorf("broken date survived: %d", rec.ExpiresMs)
	}
	if rec, _ := a.users.Get(8); len(rec.Devices) != 1 || rec.Devices[0].ID != "key-8" {
		t.Errorf("panel client not adopted: %+v", rec)
	}
	if rec, _ := a.users.Get(6); len(rec.Devices) != 0 {
		t.Errorf("dead key kept: %+v", rec)
	}
}

func TestReminderStagesFireOnceEach(t *testing.T) {
	now := time.Now()
	at := func(left time.Duration, reminded int) UserRecord {
		return UserRecord{Devices: []Device{{}}, ExpiresMs: now.Add(left).UnixMilli(), Reminded: reminded}
	}
	cases := []struct {
		rec  UserRecord
		want string
	}{
		{at(72*time.Hour, 0), ""},
		{at(47*time.Hour, 0), "remind_2"},
		{at(47*time.Hour, remindedSoon), ""},
		{at(23*time.Hour, remindedSoon), "remind_1"},
		{at(-time.Hour, remindedTomorrow), "remind_0"},
		{at(-time.Hour, remindedEnded), ""},
		{at(-80*time.Hour, remindedEnded), "remind_back"},
		{at(-80*time.Hour, remindedComeBack), ""},
		{UserRecord{Devices: []Device{{}}}, ""},
		{UserRecord{}, ""},
	}
	for i, c := range cases {
		if _, key := nextReminder(c.rec, now); key != c.want {
			t.Errorf("case %d: got %q, want %q", i, key, c.want)
		}
	}
}

func TestConnectedMessageComesOnce(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	a.panels[0].online = []string{"tg_1_d1"}
	a.tg.reset()
	a.watchConnections()
	if !strings.Contains(a.tg.said(), "всё работает") {
		t.Fatalf("no confirmation: %s", a.tg.said())
	}
	a.tg.reset()
	a.watchConnections()
	if strings.Contains(a.tg.said(), "всё работает") {
		t.Error("confirmed twice")
	}
}

func TestMenuFollowsThePersonsState(t *testing.T) {
	a := newTestApp(t)
	buttons := func() string {
		a.tg.reset()
		a.tap(1, "menu")
		return a.tg.said()
	}
	hasKey := func(said string) bool {
		return strings.Contains(said, `"callback_data\":\"key\"`) || strings.Contains(said, `"callback_data":"key"`)
	}
	hasStart := func(said string) bool {
		return strings.Contains(said, `"callback_data\":\"connect\"`) || strings.Contains(said, `"callback_data":"connect"`)
	}

	a.text(1, "/start")
	if fresh := buttons(); !hasStart(fresh) || hasKey(fresh) {
		t.Errorf("newcomer menu: %s", fresh)
	}
	a.tap(1, "trial")
	active := buttons()
	if hasKey(active) || !hasStart(active) || !strings.Contains(active, "Подключиться") {
		t.Errorf("subscriber menu: %s", active)
	}
	if !strings.Contains(active, `renew`) || !strings.Contains(active, "Продлить подписку") {
		t.Errorf("a trial ending soon should offer renewal first: %s", active)
	}
	if _, err := a.users.Update(1, func(r *UserRecord) error {
		r.ExpiresMs = time.Now().Add(-time.Hour).UnixMilli()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if lapsed := buttons(); hasKey(lapsed) || hasStart(lapsed) || !strings.Contains(lapsed, "renew") {
		t.Errorf("lapsed menu: %s", lapsed)
	}
}

func TestKeyScreenShowsTheKey(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	a.tg.reset()
	a.tap(1, "key")
	if !strings.Contains(a.tg.said(), rec.Devices[0].SubToken) {
		t.Errorf("no key: %s", a.tg.said())
	}
}

func TestTermsAreLinkedBeforePayment(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "build:b:LLL")
	if !strings.Contains(a.tg.said(), "terms.html") || !strings.Contains(a.tg.said(), "privacy.html") {
		t.Errorf("terms and privacy must both be linked: %s", a.tg.said())
	}
	for _, name := range []string{"webapp/terms.html", "webapp/privacy.html"} {
		if _, err := webappFiles.ReadFile(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTopShowsTheHeaviestKeyToTheOwnerOnly(t *testing.T) {
	a := newTestApp(t)
	heavy := Client{Email: "tg_5_d1"}
	heavy.Traffic.Down = 500 << 30
	a.panels[0].clients["tg_5_d1"] = heavy
	a.text(1, "/start")
	a.tg.reset()
	a.text(1, "/top")
	if strings.Contains(a.tg.said(), "500.0 GB") {
		t.Fatal("a stranger saw the traffic list")
	}
	a.text(999, "/start")
	a.tg.reset()
	a.text(999, "/top")
	if !strings.Contains(a.tg.said(), "tg_5_d1: 500.0 GB") {
		t.Errorf("no report: %s", a.tg.said())
	}
}

func (f *fakeTelegram) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.method == method {
			n++
		}
	}
	return n
}

func TestChatStaysOneMessage(t *testing.T) {
	a := newTestApp(t)
	a.feedOff.Store(true) // this counts the customer's chat; the owner's notes go elsewhere
	a.text(1, "/start")
	a.tg.reset()

	for _, step := range []func(){
		func() { a.text(1, "/start") },
		func() { a.text(1, "anything at all") },
		func() { a.tap(1, "connect") },
		func() { a.tap(1, "trial") },
		func() { a.tap(1, "key") },
		func() { a.tap(1, "ref") },
		func() { a.tap(1, "ref_qr") },
		func() { a.tap(1, "dev_add") },
		func() { a.tap(1, "dev_ren:d1") },
		func() { a.tap(1, "pay:stars:b:LLL") },
		func() { a.tap(1, "doctor") },
	} {
		step()
	}
	if n := a.tg.count("sendPhoto") + a.tg.count("sendMessage") + a.tg.count("sendInvoice"); n != 0 {
		t.Errorf("%d new messages appeared: %s", n, a.tg.said())
	}
	if a.tg.count("deleteMessage") == 0 {
		t.Error("the person's own messages stayed in the chat")
	}
}

func TestNotificationReplacesTheMenu(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.notify(1, "pay_delayed")
	if a.tg.count("sendPhoto") != 1 || a.tg.count("deleteMessage") != 0 && a.tg.count("sendPhoto") != 1 {
		t.Errorf("a notification must arrive as a new message: %s", a.tg.said())
	}
}

func TestPaymentButtonNeedsNoInvoiceMessage(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "pay:stars:b:LLL")
	if a.tg.count("createInvoiceLink") != 1 || !strings.Contains(a.tg.said(), "t.me/$invoice") {
		t.Errorf("no payment button: %s", a.tg.said())
	}
}

func TestConnectNeverStartsTheTrialByItself(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "connect")
	if rec, _ := a.users.Get(1); rec.TrialUsed || len(rec.Devices) != 0 {
		t.Fatalf("trial started without asking: %+v", rec)
	}
	if a.panels[0].count() != 0 {
		t.Error("a key was created without asking")
	}
	said := a.tg.said()
	if !strings.Contains(said, "build:b") || !strings.Contains(said, "trial") {
		t.Errorf("both choices should be offered: %s", said)
	}
}

func TestTiersHaveTheirOwnIcons(t *testing.T) {
	seen := map[string]bool{}
	for _, look := range tierLook {
		if Emoji[look.icon] == "" || seen[look.icon] {
			t.Errorf("icon %q", look.icon)
		}
		seen[look.icon] = true
	}
}

func TestServerStepShowsOnlyWhatExists(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "build:b:LL")
	said := a.tg.said()
	if !strings.Contains(said, "build:b:LLL") || strings.Contains(said, "build:b:LLC") || strings.Contains(said, "build:b:LLT") {
		t.Errorf("with one server only Lite belongs here: %s", said)
	}
}

func TestMainScreenStaysShort(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	rows := func() int {
		rec, _ := a.users.Get(1)
		return len(a.chatFor(context.Background(), 1).mainKeyboard(rec).InlineKeyboard)
	}
	if got := rows(); got != 2 {
		t.Errorf("newcomer has %d rows", got)
	}
	a.tap(1, "trial")
	if got := rows(); got != 5 {
		t.Errorf("a trial ending soon has %d rows", got)
	}
}

func TestSectionsHoldTheirButtons(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	for section, wanted := range map[string][]string{
		"help":     {"doctor", "connect", "status"},
		"settings": {"lang", "why", "terms.html", "privacy.html"},
		"ref":      {"ref_qr", "build:g"},
	} {
		a.tg.reset()
		a.tap(1, section)
		for _, data := range wanted {
			if !strings.Contains(a.tg.said(), data) {
				t.Errorf("%s is missing %s", section, data)
			}
		}
	}
}

func TestPriceScreenSpeaksPlainly(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "build:b:TLL")
	said := a.tg.said()
	if strings.Contains(said, "Ваш тариф: ") || !strings.Contains(said, "Изменить срок") {
		t.Errorf("price screen: %s", said)
	}
}

func TestPrintFileStaysInTheSameMessage(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "ref_print:white")
	if a.tg.count("sendDocument")+a.tg.count("sendPhoto") != 0 || a.tg.count("editMessageMedia") != 1 {
		t.Errorf("print file: %s", a.tg.said()[:min(len(a.tg.said()), 300)])
	}
}

func TestChangingOnePartKeepsTheRest(t *testing.T) {
	a := newTestApp(t, "L", "C")
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "build:b:LCL")
	checkout := a.tg.said()
	for _, data := range []string{"change:b:LCL:0", "change:b:LCL:1", "change:b:LCL:2"} {
		if !strings.Contains(checkout, data) {
			t.Errorf("no %s on the price screen: %s", data, checkout)
		}
	}
	a.tg.reset()
	a.tap(1, "change:b:LCL:0")
	if said := a.tg.said(); !strings.Contains(said, "build:b:TCL") || !strings.Contains(said, "build:b:WCL") {
		t.Errorf("term options lost the other letters: %s", said)
	}
	a.tg.reset()
	a.tap(1, "change:b:LCL:1")
	if said := a.tg.said(); !strings.Contains(said, "build:b:LTL") {
		t.Errorf("device options: %s", said)
	}
	a.tg.reset()
	a.tap(1, "change:b:LCL:2")
	if said := a.tg.said(); !strings.Contains(said, "build:b:LCC") {
		t.Errorf("server options: %s", said)
	}
}

func TestServerChangeIsHiddenWhenThereIsNothingToChoose(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "build:b:LLL")
	if strings.Contains(a.tg.said(), "change:b:LLL:2") {
		t.Error("offered a server choice with one server")
	}
}

func TestForgedChangeButtonsAreIgnored(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	for _, data := range []string{"change:", "change:b:ZZZ:0", "change:b:LLL:9", "change:b:LLL:-1", "change:x:LLL:0", "change:b:LLL:a"} {
		a.tap(1, data)
	}
	if a.tg.count("editMessageMedia")+a.tg.count("sendPhoto") != 0 {
		t.Errorf("a forged button drew a screen: %s", a.tg.said())
	}
}

func TestDeviceScreenSaysPlainlyWhatEachButtonDoes(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	a.tg.reset()
	a.tap(1, "dev")
	if list := a.tg.said(); !strings.Contains(list, "dev_card:d1") || strings.Contains(list, "dev_off:") {
		t.Errorf("the list should only name devices: %s", list)
	}
	a.tg.reset()
	a.tap(1, "dev_card:d1")
	said := a.tg.said()
	for _, words := range []string{"Подключить это устройство", "Дать другое название", "Управление доступом"} {
		if !strings.Contains(said, words) {
			t.Errorf("no %q: %s", words, said)
		}
	}
	if strings.Contains(said, "dev_off:") || strings.Contains(said, "dev_new:") {
		t.Error("destructive actions clutter the device card")
	}
	a.tg.reset()
	a.tap(1, "dev_manage:d1")
	access := a.tg.said()
	for _, data := range []string{"dev_off:d1", "dev_new:d1", "dev_card:d1"} {
		if !strings.Contains(access, data) {
			t.Errorf("access page missing %s", data)
		}
	}
}

func TestOldKeysLoseTheAddressLimit(t *testing.T) {
	a := newTestApp(t)
	a.panels[0].clients["tg_5_d1"] = Client{Email: "tg_5_d1", UUID: "u", Enable: true, LimitIP: 2}
	a.panels[0].clients["me"] = Client{Email: "me", UUID: "v", Enable: true, LimitIP: 1}
	before := a.panels[0].calls
	a.liftIPLimits()
	if a.panels[0].calls < before+2 {
		t.Errorf("nothing was updated: %d calls", a.panels[0].calls-before)
	}
	if deviceIPLimit != 0 {
		t.Error("a limit makes the panel block whole homes through fail2ban")
	}
}

func TestOnlyTheOwnerSeesAndUsesServerButtons(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "menu")
	a.tap(1, "srv")
	a.tap(1, "srv_add")
	if said := a.tg.said(); strings.Contains(said, "srv_add") || strings.Contains(said, "Новый сервер") {
		t.Errorf("a customer reached the server screens: %s", said)
	}
	a.text(1, "my server")
	if _, waiting := a.drafts.Load(int64(1)); waiting {
		t.Error("a customer started adding a server")
	}
}

func TestOwnerGetsAOneTimeSetupCommand(t *testing.T) {
	a := newTestApp(t)
	a.text(999, "/start")
	a.tap(999, "srv_add")
	a.text(999, "🇩🇪 Германия")
	a.tg.reset()
	a.tap(999, "srv_tier:C")
	said := a.tg.said()
	if !strings.Contains(said, "curl -fsSL") || !strings.Contains(said, "/setup/") {
		t.Fatalf("no command: %s", said)
	}
	found := 0
	a.setups.Range(func(_, value any) bool {
		setup := value.(serverSetup)
		if setup.Name == "🇩🇪 Германия" && setup.Tier == "C" {
			found++
		}
		return true
	})
	if found != 1 {
		t.Errorf("%d setups", found)
	}
}

func (a *testApp) giftOrder(t *testing.T, buyer int64, friend, charge string) {
	t.Helper()
	o := a.mustOrder(t, buyer, "LLL", true)
	o.GiftFor = friend
	if err := a.orders.Put(o); err != nil {
		t.Fatal(err)
	}
	a.paid(buyer, o, charge)
}

func TestBoughtGiftReachesAFriendWhoKnowsTheBot(t *testing.T) {
	a := newTestApp(t)
	a.named(5, "friend_one", "/start")
	a.text(1, "/start")
	a.giftOrder(t, 1, "friend_one", "c1")
	if rec, _ := a.users.Get(5); !rec.Active(time.Now()) {
		t.Fatalf("no gift: %+v", rec)
	}
	if rec, _ := a.users.Get(1); rec.Active(time.Now()) {
		t.Error("the buyer got the gift")
	}
}

func TestBoughtGiftWaitsForANewcomerAndNobodyElse(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.giftOrder(t, 1, "newcomer", "c1")
	if !strings.Contains(a.tg.said(), "@newcomer") {
		t.Errorf("the buyer was not told: %s", a.tg.said())
	}
	code, waiting := a.gifts.WaitingFor("newcomer")
	if !waiting {
		t.Fatal("nothing is waiting")
	}
	a.named(6, "stranger", "/start gift_"+code)
	if rec, _ := a.users.Get(6); rec.Active(time.Now()) {
		t.Fatal("a stranger took the gift")
	}
	a.named(7, "newcomer", "/start")
	if rec, _ := a.users.Get(7); !rec.Active(time.Now()) {
		t.Fatalf("the friend got nothing: %+v", rec)
	}
}

func TestBoughtGiftStartsAtFirstBotStartEvenAfterMiniApp(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.ensureUser(7, "newcomer", "ru", 0, sourceMiniApp)
	a.named(7, "newcomer", "/info")
	a.giftOrder(t, 1, "newcomer", "after-mini-app")
	pending, _ := a.users.Get(7)
	if pending.startedBot() || len(pending.Devices) != 0 || pending.ExpiresMs != 0 {
		t.Fatal("the gift started before /start")
	}
	before := time.Now()
	a.named(7, "newcomer", "/start paid_unknown")
	redeemed, _ := a.users.Get(7)
	want := before.Add(a.duration(Plan{LITE, LITE, LITE}))
	if !redeemed.startedBot() || !near(time.UnixMilli(redeemed.ExpiresMs), want) {
		t.Fatal("the first /start should activate the full gift term")
	}
	a.named(7, "newcomer", "/start")
	again, _ := a.users.Get(7)
	if again.ExpiresMs != redeemed.ExpiresMs {
		t.Fatal("repeating /start changed the gifted term")
	}
}

func TestGiftTellsTheBuyerTheSameWhoeverTheFriendIs(t *testing.T) {
	a := newTestApp(t)
	a.named(5, "friend_one", "/start")
	a.text(1, "/start")
	for friend, charge := range map[string]string{"friend_one": "c1", "somebody": "c2"} {
		a.tg.reset()
		a.giftOrder(t, 1, friend, charge)
		if !strings.Contains(a.tg.said(), "Если друг уже пользуется ботом") {
			t.Errorf("the buyer of a gift for %s saw another message", friend)
		}
	}
}

func TestFriendsGiftingEachOtherDoNotHang(t *testing.T) {
	a := newTestApp(t)
	a.named(5, "friend_one", "/start")
	a.named(6, "friend_two", "/start")
	first := a.mustOrder(t, 5, "LLL", true)
	first.GiftFor = "friend_two"
	second := a.mustOrder(t, 6, "LLL", true)
	second.GiftFor = "friend_one"
	done := make(chan error, 2)
	go func() { done <- a.fulfil(first) }()
	go func() { done <- a.fulfil(second) }()
	for range 2 {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("deadlock")
		}
	}
}

func TestLongOutageGivesDaysBackWithoutAsking(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	before, _ := a.users.Get(1)
	now := time.Now()
	a.status.Note(now, false)
	incident, ended := a.status.Note(now.Add(3*time.Hour), true)
	if !ended || incident.BonusDays != 1 {
		t.Fatalf("%+v %v", incident, ended)
	}
	a.tg.reset()
	a.compensate(incident)
	after, _ := a.users.Get(1)
	if time.Duration(after.ExpiresMs-before.ExpiresMs)*time.Millisecond != 24*time.Hour {
		t.Errorf("gave %d ms", after.ExpiresMs-before.ExpiresMs)
	}
	if !strings.Contains(a.tg.said(), "Извините за сбой") {
		t.Errorf("not told: %s", a.tg.said())
	}
}

func TestShortHiccupCostsNothing(t *testing.T) {
	a := newTestApp(t)
	now := time.Now()
	a.status.Note(now, false)
	if incident, ended := a.status.Note(now.Add(10*time.Minute), true); !ended || incident.BonusDays != 0 {
		t.Errorf("%+v", incident)
	}
}

func TestMonthReportGoesOutOnceAndTellsTheTruth(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	october := time.Date(2026, 10, 10, 12, 0, 0, 0, moscow)
	for i := range 2000 {
		a.status.Note(october.Add(time.Duration(i)*time.Minute), i != 700)
	}
	nov := time.Date(2026, 11, 1, 13, 0, 0, 0, moscow)
	if _, err := a.users.Update(1, func(r *UserRecord) error { r.ExpiresMs = nov.Add(time.Hour).UnixMilli(); return nil }); err != nil {
		t.Fatal(err)
	}
	a.tg.reset()
	a.monthReport(nov)
	said := a.tg.said()
	if !strings.Contains(said, "99.95") || !strings.Contains(said, "10.2026") {
		t.Errorf("report: %s", said)
	}
	a.tg.reset()
	a.monthReport(nov.Add(time.Hour))
	if a.tg.count("sendPhoto") != 0 {
		t.Error("the report went out twice")
	}
}

func TestPauseFreezesTimeAndCutsTheKey(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	start := time.Now()
	before, _ := a.users.Get(1)
	left, err := a.pause(1, start)
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := a.users.Get(1)
	if rec.Active(start.Add(time.Second)) || !rec.Paused() {
		t.Fatalf("still running: %+v", rec)
	}
	if stage, _ := nextReminder(rec, start.Add(time.Hour)); stage != 0 {
		t.Error("a paused subscription got a reminder")
	}
	if _, err := a.pause(1, start.Add(time.Hour)); err == nil {
		t.Error("paused twice")
	}
	later := start.Add(10 * 24 * time.Hour)
	if err := a.resume(1, later); err != nil {
		t.Fatal(err)
	}
	rec, _ = a.users.Get(1)
	if !rec.Active(later) || rec.ExpiresMs != later.UnixMilli()+left.Milliseconds() {
		t.Errorf("before %d after %d left %v", before.ExpiresMs, rec.ExpiresMs, left)
	}
	if _, err := a.pause(1, later); err == nil {
		t.Error("a second pause within 30 days")
	}
}

func TestPauseWaitsForManualResumePastTheOldDeadline(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	start := time.Now()
	left, err := a.pause(1, start)
	if err != nil {
		t.Fatal(err)
	}
	// Old versions persisted a date. Loading that record should keep the
	// remainder frozen, even when its old deadline is in the past.
	var old map[string]map[string]any
	if err := readJSON(a.users.path, &old); err != nil {
		t.Fatal(err)
	}
	old["1"]["paused_until_ms"] = start.Add(pauseCooldown).UnixMilli()
	if err := writeJSON(a.users.path, old); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewUserStore(a.users.path)
	if err != nil {
		t.Fatal(err)
	}
	a.users = reopened
	later := start.Add(90 * 24 * time.Hour)
	rec, _ := a.users.Get(1)
	if rec.Active(later) || !rec.Paused() || rec.PausedLeftMs != left.Milliseconds() {
		t.Fatal("legacy pause did not preserve the remaining time")
	}
	if err := a.resume(1, later); err != nil {
		t.Fatal(err)
	}
	if rec, _ = a.users.Get(1); rec.Paused() || rec.ExpiresMs != later.UnixMilli()+left.Milliseconds() {
		t.Fatal("manual resume did not restore the full remaining term")
	}
}

func TestBuyingDuringAPauseAddsTimeWithoutResuming(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	start := time.Now()
	left, err := a.pause(1, start)
	if err != nil {
		t.Fatal(err)
	}
	a.paid(1, a.mustOrder(t, 1, "LLL", false), "c1")
	rec, _ := a.users.Get(1)
	if !rec.Paused() || rec.Active(time.Now()) || rec.PausedLeftMs != (left+720*time.Hour).Milliseconds() {
		t.Fatal("renewal should add the purchased days and keep the pause")
	}
	me := a.buildMe(webUser{ID: 1})
	if !me.Paused || me.Active || me.PausedLeftMs != rec.PausedLeftMs || me.Options[0].Until != "" {
		t.Fatal("mini app is not showing the new time as paused")
	}
}

func TestLifetimeGiftDuringAPauseWaitsForResume(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	a.named(1, "friend_one", "/start")
	start := time.Now()
	if _, err := a.pause(1, start); err != nil {
		t.Fatal(err)
	}
	a.text(a.cfg.AdminID, "/gift @friend_one")
	rec, _ := a.users.Get(1)
	if !rec.Paused() || !rec.PausedLifetime || rec.Active(time.Now()) {
		t.Fatal("lifetime gift resumed a paused subscription")
	}
	if err := a.resume(1, start.Add(45*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	rec, _ = a.users.Get(1)
	if !rec.Lifetime() || rec.Paused() {
		t.Fatal("manual resume should restore lifetime access")
	}
}

func TestLifetimeCannotBePaused(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	if _, err := a.users.Update(1, func(r *UserRecord) error { r.ExpiresMs = 0; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := a.pause(1, time.Now()); err == nil {
		t.Error("a lifetime subscription was paused")
	}
}

func TestThreePayingFriendsGiveAFreeMonthOnce(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	before, _ := a.users.Get(1)
	for i, friend := range []int64{11, 12, 13} {
		a.text(friend, "/start ref_1")
		a.paid(friend, a.mustOrder(t, friend, "LLL", false), fmt.Sprintf("c%d", i))
	}
	rec, _ := a.users.Get(1)
	if rec.RefFriends != 3 || rec.RefLevel != 1 {
		t.Fatalf("%+v", rec)
	}
	if got := time.Duration(rec.ExpiresMs-before.ExpiresMs) * time.Millisecond; got != 30*24*time.Hour {
		t.Errorf("gave %v", got)
	}
	a.rewardMilestones(1)
	if again, _ := a.users.Get(1); again.ExpiresMs != rec.ExpiresMs {
		t.Error("the reward came twice")
	}
}

func TestGiftComesAsACardToForward(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.paid(1, a.mustOrder(t, 1, "LLL", true), "c1")
	said := a.tg.said()
	if !strings.Contains(said, "freeward.png") || !strings.Contains(said, "t.me/share") {
		t.Errorf("no card: %.300s", said)
	}
}

func TestPublicTextsPromiseNoOpenCode(t *testing.T) {
	for _, phrases := range texts {
		for key, phrase := range phrases {
			if key != "btn_source" && (strings.Contains(phrase, "Код открыт") || strings.Contains(phrase, "Открытый код") ||
				strings.Contains(phrase, "code is open") || strings.Contains(phrase, "Open source")) {
				t.Errorf("%s claims open source before the code is published", key)
			}
		}
	}
}

func (a *testApp) paying(t *testing.T, id int64) {
	t.Helper()
	a.text(id, "/start")
	a.paid(id, a.mustOrder(t, id, "LLL", false), fmt.Sprintf("pay%d", id))
}

func TestDaysMoveFromOneFriendToAnother(t *testing.T) {
	a := newTestApp(t)
	a.text(5, "/start")
	a.tap(5, "trial")
	a.named(5, "friend_one", "/start")
	friend, _ := a.users.Get(5)
	a.paying(t, 1)
	before, _ := a.users.Get(1)
	if err := a.giveDays(1, "friend_one", 7, time.Now()); err != nil {
		t.Fatal(err)
	}
	after, _ := a.users.Get(1)
	got, _ := a.users.Get(5)
	week := (7 * 24 * time.Hour).Milliseconds()
	if before.ExpiresMs-after.ExpiresMs != week || got.ExpiresMs-friend.ExpiresMs != week {
		t.Errorf("giver lost %d, friend gained %d", before.ExpiresMs-after.ExpiresMs, got.ExpiresMs-friend.ExpiresMs)
	}
}

func TestTrialDaysCannotBeGiven(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	if err := a.giveDays(1, "friend_one", 1, time.Now()); err == nil {
		t.Error("free days moved between accounts")
	}
}

func TestGiverKeepsADayAndCannotGiveToThemselves(t *testing.T) {
	a := newTestApp(t)
	a.paying(t, 1)
	a.named(1, "me_myself", "/start")
	rec, _ := a.users.Get(1)
	most := giveMax(rec, time.Now())
	if most < 1 || most > giveMaxDays {
		t.Fatalf("max %d", most)
	}
	if err := a.giveDays(1, "friend_one", most+1, time.Now()); err == nil {
		t.Error("gave too much")
	}
	if err := a.giveDays(1, "me_myself", 1, time.Now()); err == nil {
		t.Error("gave days to themselves")
	}
}

func TestDaysWaitForAFriendWhoIsNotHereYet(t *testing.T) {
	a := newTestApp(t)
	a.paying(t, 1)
	if err := a.giveDays(1, "newcomer", 3, time.Now()); err != nil {
		t.Fatal(err)
	}
	a.named(7, "newcomer", "/start")
	if rec, _ := a.users.Get(7); !rec.Active(time.Now()) {
		t.Fatalf("%+v", rec)
	}
}

func TestTelevisionScreenTakesACodeFromAMessage(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	a.tg.reset()
	a.tap(1, "connect")
	if !strings.Contains(a.tg.said(), "Телевизор") {
		t.Fatalf("no button: %.200s", a.tg.said())
	}
	a.tap(1, "tv")
	a.tg.reset()
	a.text(1, "abc")
	if !strings.Contains(a.tg.said(), "5 цифр") {
		t.Errorf("bad code accepted: %.200s", a.tg.said())
	}
}

func TestReferralLinkHidesTheTelegramID(t *testing.T) {
	a := newTestApp(t)
	a.text(123456789, "/start")
	link := a.refLink(123456789)
	if strings.Contains(link, "123456789") {
		t.Fatalf("the id is on show: %s", link)
	}
	if a.refLink(123456789) != link {
		t.Error("the link changed")
	}
	_, code, _ := strings.Cut(link, "start=")
	a.text(5, "/start "+code)
	if rec, _ := a.users.Get(5); rec.ReferredBy != 123456789 {
		t.Errorf("friend not linked: %+v", rec)
	}
}

func TestQRTellsPeopleHowToEarnAndOffersPosters(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "ref_qr")
	said := a.tg.said()
	for _, words := range []string{"Зарабатывайте", "ref_print"} {
		if !strings.Contains(said, words) {
			t.Errorf("no %q", words)
		}
	}
}

func TestOwnerHearsOnceAboutAKeyPullingTooMuch(t *testing.T) {
	a := newTestApp(t)
	a.cfg.HeavyGB = 100
	put := func(gb int64) {
		c := Client{Email: "tg_5_d1", UUID: "u", Enable: true}
		c.Traffic.Down = gb << 30
		a.panels[0].clients["tg_5_d1"] = c
	}
	put(10)
	day := time.Date(2026, 11, 2, 12, 0, 0, 0, moscow)
	a.watchHeavy(day)
	put(50)
	a.tg.reset()
	a.watchHeavy(day.Add(time.Hour))
	if strings.Contains(a.tg.said(), "tg_5_d1") {
		t.Error("warned about ordinary use")
	}
	put(130)
	a.watchHeavy(day.Add(2 * time.Hour))
	said := a.tg.said()
	if !strings.Contains(said, "tg_5_d1") || !strings.Contains(said, "120 GB") {
		t.Errorf("no warning: %s", said)
	}
	a.tg.reset()
	put(200)
	a.watchHeavy(day.Add(3 * time.Hour))
	if strings.Contains(a.tg.said(), "tg_5_d1") {
		t.Error("warned twice in a day")
	}
}

func TestOnlyTheOwnerCanMoveAServer(t *testing.T) {
	a := newTestApp(t)
	before := a.fleet.Panels()[0].cfg.URL
	a.text(1, "/start")
	a.tap(1, "srv_ip:0")
	a.text(1, "203.0.113.5")
	if a.fleet.Panels()[0].cfg.URL != before {
		t.Error("a customer moved a server")
	}
	if _, waiting := a.ipWait.Load(int64(1)); waiting {
		t.Error("a customer reached the address step")
	}
}

func TestOwnerIsToldWhenAnAddressLooksWrong(t *testing.T) {
	a := newTestApp(t)
	a.text(999, "/start")
	a.tap(999, "srv_card:0")
	if !strings.Contains(a.tg.said(), "srv_ip:0") {
		t.Fatalf("no button: %.200s", a.tg.said())
	}
	a.tap(999, "srv_ip:0")
	a.tg.reset()
	a.text(999, "not an ip")
	if !strings.Contains(a.tg.said(), "не похоже на IP") {
		t.Errorf("%.300s", a.tg.said())
	}
}

func TestServerInstallsFromAPhone(t *testing.T) {
	a := newTestApp(t)
	got := make(chan string, 1)
	a.install = func(address, password, command string) (string, error) {
		got <- address + " " + password + " " + command
		return "", nil
	}
	token := a.newSetup("🇩🇪 Германия", CORE)
	a.text(999, "/start")
	a.tap(999, "srv_auto:"+token)
	a.tg.reset()
	a.text(999, "только пароль")
	if !strings.Contains(a.tg.said(), "через пробел") {
		t.Errorf("bad input accepted: %.200s", a.tg.said())
	}
	a.tg.reset()
	a.text(999, "203.0.113.7 s3cret")
	select {
	case call := <-got:
		if !strings.Contains(call, "203.0.113.7 s3cret bash <(curl -fsSL") || !strings.Contains(call, token) {
			t.Errorf("%s", call)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the install never started")
	}
	if strings.Contains(a.tg.said(), "s3cret\"") {
		t.Error("the password came back in a message")
	}
	if a.tg.count("deleteMessage") == 0 {
		t.Error("the message with the password stayed in the chat")
	}
}

func TestCustomersCannotReachTheInstall(t *testing.T) {
	a := newTestApp(t)
	called := false
	a.install = func(_, _, _ string) (string, error) {
		called = true
		return "", nil
	}
	token := a.newSetup("x", CORE)
	a.text(1, "/start")
	a.tap(1, "srv_auto:"+token)
	a.text(1, "203.0.113.7 s3cret")
	time.Sleep(50 * time.Millisecond)
	if called {
		t.Error("a customer started an install")
	}
}

func TestHealthDoesNotHangOnADeadServer(t *testing.T) {
	a := newTestApp(t)
	a.panels[0].srv.Close()
	began := time.Now()
	report := a.fleet.Health()
	if time.Since(began) > healthWait+time.Second {
		t.Errorf("took %v", time.Since(began))
	}
	if len(report) != 1 || report[0].Up {
		t.Errorf("%+v", report)
	}
}

func TestOnlyTheOwnerCanRouteAServer(t *testing.T) {
	a := newTestApp(t, "L", "L")
	a.text(1, "/start")
	a.tap(1, "srv_attach_yes:1")
	if a.fleet.Panels()[1].cfg.Exit || a.panels[0].restarts != 0 {
		t.Error("a customer rerouted a server")
	}
}

func TestOwnerHearsAboutEveryNewPersonOnce(t *testing.T) {
	a := newTestApp(t)
	a.tg.reset()
	a.text(5, "/start")
	a.text(5, "/start")
	if got := strings.Count(a.tg.said(), "Новый человек в боте"); got != 1 {
		t.Errorf("owner told %d times: %s", got, a.tg.said())
	}
}

func TestReissuedKeyReplacesTheOldOneEverywhere(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	before, _ := a.users.Get(1)
	old := before.Devices[0]
	a.tap(1, "dev_new_yes:"+old.Slot)
	after, _ := a.users.Get(1)
	fresh := after.Devices[0]
	if fresh.ID == old.ID || fresh.SubToken == old.SubToken || fresh.Email != old.Email {
		t.Fatalf("not reissued: %+v -> %+v", old, fresh)
	}
	if _, _, _, found := a.users.FindDevice(old.SubToken); found {
		t.Error("the old link still works")
	}
	for _, p := range a.panels {
		if got := p.uuidOf(old.Email); got != fresh.ID {
			t.Errorf("server has %q, want the new key %q", got, fresh.ID)
		}
	}
	if after.ExpiresMs != before.ExpiresMs {
		t.Error("the subscription changed")
	}
}

func TestForgetMeLeavesNothing(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	a.tap(1, "forget_yes")
	if left, _ := a.users.Get(1); len(left.Devices) != 0 || left.ExpiresMs != 0 || !left.TrialUsed {
		t.Fatalf("left behind: %+v", left)
	}
	a.tap(1, "trial")
	if again, _ := a.users.Get(1); again.Active(time.Now()) {
		t.Error("deleting the data gave a second trial")
	}
	for _, p := range a.panels {
		if p.uuidOf(rec.Devices[0].Email) != "" {
			t.Error("the key is still on a server")
		}
	}
}

func TestDailyBackupStaysOnTheServer(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	start := time.Date(2026, 1, 1, 4, 0, 0, 0, moscow)
	for day := range backupsKept + 5 {
		if err := a.backup(t.Context(), start.AddDate(0, 0, day), false); err != nil {
			t.Fatal(err)
		}
	}
	copies, _ := filepath.Glob(filepath.Join(a.backupDir(), "*.tar.gz"))
	if len(copies) != backupsKept || !strings.Contains(copies[len(copies)-1], "2026-01-19") {
		t.Fatalf("%d copies: %v", len(copies), copies)
	}
	if strings.Contains(a.tg.said(), "Backup") {
		t.Error("the daily copy was sent to Telegram")
	}
}

func TestOldOrdersAndPaymentsGo(t *testing.T) {
	a := newTestApp(t)
	a.paying(t, 1)
	open := a.mustOrder(t, 1, "LLL", false)
	later := time.Now().Add(72 * time.Hour)
	a.forgetOld(later)
	if _, ok := a.orders.Get(open.ID); ok {
		t.Error("an unpaid order outlived two days")
	}
	if len(a.orders.Filter(func(Order) bool { return true })) != 0 {
		t.Error("a finished order outlived a day")
	}
	a.forgetOld(time.Now().Add(31 * 24 * time.Hour))
	if count, _ := a.payments.Total(); count != 0 {
		t.Errorf("%d payment lines outlived a month", count)
	}
	data, _ := os.ReadFile(a.payments.path)
	if strings.Contains(string(data), "user") {
		t.Errorf("a payment says who paid: %s", data)
	}
}

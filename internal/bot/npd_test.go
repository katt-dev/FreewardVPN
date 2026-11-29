package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeNalog behaves like the «Мой налог» website closely enough for the bot:
// a sign-in by INN and password, a session that runs out, receipts, and the list of incomes.
type fakeNalog struct {
	mu       sync.Mutex
	srv      *httptest.Server
	incomes  []map[string]any
	logins   int
	loseNext bool // make the next receipt but lose the answer
	refuse   bool // every session is refused, as after "sign out everywhere"
}

func newFakeNalog(t *testing.T) *fakeNalog {
	t.Helper()
	f := &fakeNalog{}
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, status int, v any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	session := map[string]any{
		"token": "tok", "tokenExpireIn": time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano),
		"refreshToken": "ref", "profile": map[string]any{"inn": "770000000001", "displayName": "Иванов Иван"},
	}
	mux.HandleFunc("POST /v1/auth/lkfl", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Username, Password string
			DeviceInfo         map[string]any
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Username != "770000000001" || body.Password != "my pass 1" || body.DeviceInfo["sourceDeviceId"] == "" {
			reply(w, 422, map[string]string{"code": "authentication.failed", "message": "Неверный ИНН или пароль"})
			return
		}
		f.mu.Lock()
		f.logins++
		f.mu.Unlock()
		reply(w, 200, session)
	})
	mux.HandleFunc("POST /v1/auth/token", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, session)
	})
	authed := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			refuse := f.refuse
			f.mu.Unlock()
			if refuse || r.Header.Get("Authorization") != "Bearer tok" {
				reply(w, 401, map[string]string{"message": "Unauthorized"})
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("POST /v1/income", authed(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		uuid := "r" + string(rune('a'+len(f.incomes)))
		body["approvedReceiptUuid"] = uuid
		f.incomes = append(f.incomes, body)
		if f.loseNext {
			f.loseNext = false
			reply(w, 502, nil) // made, but the answer never arrives
			return
		}
		reply(w, 200, map[string]string{"approvedReceiptUuid": uuid})
	}))
	mux.HandleFunc("GET /v1/incomes", authed(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		reply(w, 200, map[string]any{"content": f.incomes, "hasMore": false})
	}))
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeNalog) made() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.incomes...)
}

// withNalog connects receipts the way the owner does: INN and password.
func withNalog(t *testing.T, a *testApp) *fakeNalog {
	t.Helper()
	f := newFakeNalog(t)
	a.npd.api = f.srv.URL
	a.text(999, "/start")
	a.tap(999, "npd_on")
	a.text(999, "770000000001 my pass 1")
	if !a.npd.on() {
		t.Fatalf("receipts did not connect: %s", a.tg.said())
	}
	return f
}

func TestOwnerConnectsReceiptsWithINNAndPassword(t *testing.T) {
	a := newTestApp(t)
	f := newFakeNalog(t)
	a.npd.api = f.srv.URL
	a.text(999, "/start")
	a.tap(999, "npd_on")
	a.text(999, "my pass 1")
	if !strings.Contains(a.tg.said(), "12 цифр") {
		t.Fatal("a message without the INN was not caught")
	}
	a.text(999, "770000000001 wrong")
	if said := a.tg.said(); !strings.Contains(said, "Неверный ИНН или пароль") {
		t.Fatalf("a wrong password was not explained: %s", said)
	}
	a.text(999, "770000000001 my pass 1")
	if !a.npd.on() {
		t.Fatal("the right password did not connect receipts")
	}
	if said := a.tg.said(); !strings.Contains(said, "Иванов Иван") {
		t.Errorf("the owner does not see whose receipts they are: %s", said)
	}

	// The session survives a restart, and the password is kept nowhere.
	again := newNpdBook(a.cfg.DataDir)
	if s := again.who(); s.Refresh != "ref" || s.INN != "770000000001" || s.Device == "" {
		t.Errorf("session after restart: %+v", s)
	}
	entries, _ := os.ReadDir(a.cfg.DataDir)
	for _, e := range entries {
		data, _ := os.ReadFile(filepath.Join(a.cfg.DataDir, e.Name()))
		if strings.Contains(string(data), "my pass 1") {
			t.Errorf("the password is saved in %s", e.Name())
		}
	}

	a.tap(999, "npd_off")
	if a.npd.on() || newNpdBook(a.cfg.DataDir).on() {
		t.Error("receipts stayed on after turning them off")
	}
}

func TestAStrangerCannotConnectReceipts(t *testing.T) {
	a := newTestApp(t)
	f := newFakeNalog(t)
	a.npd.api = f.srv.URL
	a.text(1, "/start")
	a.tap(1, "npd_on")
	a.text(1, "770000000001 my pass 1")
	if a.npd.on() || f.logins != 0 {
		t.Fatal("a customer signed the bot in to «Мой налог»")
	}
}

// paidYooKassaOrder makes an order, pays it through the fake YooKassa, and
// delivers the webhook, so the receipt path runs just as in production.
func paidYooKassaOrder(t *testing.T, a *testApp, yk *fakeYooKassa, user int64) Order {
	o := a.mustOrder(t, user, "LLL", false)
	if _, err := a.yooKassaLink(t.Context(), o, "ru"); err != nil {
		t.Fatal(err)
	}
	stored, _ := a.orders.Get(o.ID)
	yk.succeed(stored.Ref, "59.00")
	a.request(http.MethodPost, "/yookassa/notify", "", ykNotice(stored.Ref))
	return stored
}

func TestAConfirmedPaymentGetsOneReceipt(t *testing.T) {
	a := newTestApp(t)
	f := withNalog(t, a)
	yk := withYooKassa(t, a)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)
	if _, err := a.yooKassaLink(t.Context(), o, "ru"); err != nil {
		t.Fatal(err)
	}
	stored, _ := a.orders.Get(o.ID)
	a.request(http.MethodPost, "/yookassa/notify", "", ykNotice(stored.Ref)) // still pending
	a.npdRuns.Wait()
	if len(f.made()) != 0 {
		t.Fatal("a receipt before the money was seen")
	}

	a.tg.reset()
	yk.succeed(stored.Ref, "59.00")
	a.request(http.MethodPost, "/yookassa/notify", "", ykNotice(stored.Ref))
	a.npdRuns.Wait()
	made := f.made()
	if len(made) != 1 {
		t.Fatalf("%d receipts, want 1", len(made))
	}
	if made[0]["totalAmount"] != npdAmount(o.DueRub*100) {
		t.Errorf("receipt for %v, the payment was %s", made[0]["totalAmount"], npdAmount(o.DueRub*100))
	}
	service, _ := json.Marshal(made[0]["services"])
	if !strings.Contains(string(service), npdMarker(o.ID)) {
		t.Errorf("the receipt does not name the order: %s", service)
	}
	said := a.tg.said()
	if strings.Contains(said, "/ra/print") {
		t.Errorf("the receipt must wait for the button, not come by itself: %s", said)
	}
	if !strings.Contains(said, "Получить чек") {
		t.Errorf("the thank-you has no receipt button: %s", said)
	}
	a.tg.reset()
	a.tap(1, "receipts")
	if said := a.tg.said(); !strings.Contains(said, "/v1/receipt/770000000001/ra/print") {
		t.Errorf("the button did not show the receipt: %s", said)
	}

	a.issueReceipts(context.Background())
	if len(f.made()) != 1 {
		t.Error("a second receipt for the same payment")
	}
	if a.npd.waiting() != 0 {
		t.Error("a made receipt is still waiting")
	}
}

func TestALostAnswerNeverMakesASecondReceipt(t *testing.T) {
	a := newTestApp(t)
	f := withNalog(t, a)
	yk := withYooKassa(t, a)
	f.loseNext = true
	a.text(1, "/start")
	paidYooKassaOrder(t, a, yk, 1)
	a.npdRuns.Wait()
	if a.npd.waiting() != 1 {
		t.Fatal("the bot took the lost answer for a receipt")
	}
	a.tg.reset()
	a.issueReceipts(context.Background())
	if n := len(f.made()); n != 1 {
		t.Fatalf("%d receipts for one payment", n)
	}
	if a.npd.waiting() != 0 {
		t.Error("the receipt that was made is still waiting")
	}
	a.tap(1, "receipts")
	if said := a.tg.said(); !strings.Contains(said, "/ra/print") {
		t.Errorf("the receipt found is not offered: %s", said)
	}
}

func TestASignedOutSessionKeepsReceiptsAndTellsTheOwnerOnce(t *testing.T) {
	a := newTestApp(t)
	f := withNalog(t, a)
	yk := withYooKassa(t, a)
	f.refuse = true
	a.text(1, "/start")
	a.tg.reset()
	paidYooKassaOrder(t, a, yk, 1)
	a.npdRuns.Wait()
	a.issueReceipts(context.Background())
	if n := strings.Count(a.tg.said(), "отключил бота"); n != 1 {
		t.Errorf("the owner was told %d times", n)
	}
	if a.npd.waiting() != 1 {
		t.Fatal("the receipt was dropped")
	}

	// Signing in again sends what waited.
	f.refuse = false
	a.tap(999, "npd_on")
	a.text(999, "770000000001 my pass 1")
	a.npdRuns.Wait()
	a.issueReceipts(context.Background())
	if len(f.made()) != 1 || a.npd.waiting() != 0 {
		t.Errorf("after signing in again: %d made, %d waiting", len(f.made()), a.npd.waiting())
	}
}

func TestStarsAndBalanceNeedNoReceiptHere(t *testing.T) {
	a := newTestApp(t)
	f := withNalog(t, a)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)
	a.paid(1, o, "stars-charge")
	a.npdRuns.Wait()
	a.issueReceipts(context.Background())
	if len(f.made()) != 0 || a.npd.waiting() != 0 {
		t.Error("a receipt for a payment in stars")
	}
}

func TestLoginMessageIsRead(t *testing.T) {
	for in, want := range map[string][2]string{
		"770000000001 secret":          {"770000000001", "secret"},
		"  770000000001   two words  ": {"770000000001", "two words"},
		"secret":                       {"", ""},
		"7700000000 secret":            {"", ""},
		"770000000001":                 {"", ""},
	} {
		inn, password, ok := npdLogin(in)
		if inn != want[0] || password != want[1] || ok != (want[0] != "") {
			t.Errorf("%q: %q %q %v", in, inn, password, ok)
		}
	}
}

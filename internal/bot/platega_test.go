package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestOwnerConnectsPlategaFromBot(t *testing.T) {
	a := newTestApp(t)
	const merchant = "11111111-2222-4333-8444-555555555555"
	const secret = "private-fixture-key"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/balance/all" {
			t.Error("setup must use the read-only balance endpoint")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("X-MerchantId") != merchant || r.Header.Get("X-Secret") != secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, "[]")
	}))
	defer srv.Close()
	oldAPI := plategaAPI
	plategaAPI = srv.URL
	defer func() { plategaAPI = oldAPI }()

	owner := a.cfg.AdminID
	a.text(owner, "/start")
	a.tap(1, "platega_on")
	a.text(1, merchant+" "+secret)
	if a.cfg.plategaConfigured() {
		t.Fatal("non-owner configured Platega")
	}
	a.tap(owner, "srv_pay")
	if !strings.Contains(a.tg.said(), "Подключить Platega") {
		t.Fatal("owner cannot start setup from the payment methods menu")
	}
	a.tap(owner, "platega_on")
	if !strings.Contains(a.tg.said(), a.cfg.PublicURL+"/platega/notify") {
		t.Fatal("setup does not show the webhook URL")
	}
	a.text(owner, merchant+" wrong-key")
	if a.cfg.plategaConfigured() {
		t.Fatal("rejected credentials were applied")
	}
	a.tg.reset()
	a.text(owner, merchant+" "+secret)
	said := a.tg.said()
	if !strings.HasPrefix(said, "deleteMessage:") || strings.Contains(said, secret) {
		t.Fatal("the bot did not delete the credential message first or echoed the secret")
	}
	if !a.cfg.plategaAvailable(owner, 59) || a.cfg.plategaAvailable(1, 59) {
		t.Fatal("Platega was not enabled for the owner alone")
	}
	if _, err := os.Stat(a.plategaPath()); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewApp(&Config{DataDir: a.cfg.DataDir, AdminID: owner})
	if err != nil {
		t.Fatal(err)
	}
	if got := restarted.cfg.plategaCredentials(); got.MerchantID != merchant || got.Secret != secret {
		t.Fatal("the saved credentials were not loaded after a restart")
	}
}

func TestPlategaCheckoutAndConfirmation(t *testing.T) {
	a := newTestApp(t)
	a.cfg.PlategaMerchantID = "11111111-2222-4333-8444-555555555555"
	a.cfg.PlategaSecret = "fixture-secret"
	const paymentID = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	owner := a.cfg.AdminID
	a.text(owner, "/start")
	a.text(1, "/start")
	o := a.mustOrder(t, owner, "LLL", false)
	var mu sync.Mutex
	status, currency, due := "PENDING", "RUB", o.DueRub
	setStatus := func(s, c string, amount int) {
		mu.Lock()
		defer mu.Unlock()
		status, currency, due = s, c, amount
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-MerchantId") != a.cfg.PlategaMerchantID || r.Header.Get("X-Secret") != a.cfg.PlategaSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /transaction/process":
			var body struct {
				PaymentMethod  int
				PaymentDetails struct {
					Amount   int
					Currency string
				}
				Payload  string
				Return   string
				Metadata map[string]string
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.PaymentMethod != 2 ||
				body.PaymentDetails.Amount != o.DueRub || body.PaymentDetails.Currency != "RUB" ||
				body.Payload != o.ID || body.Return != a.paidLink(o) ||
				body.Metadata["userId"] != strconv.FormatInt(owner, 10) ||
				body.Metadata["user_email"] != body.Metadata["userId"]+"@telegram.org" {
				t.Error("wrong checkout request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fmt.Fprintf(w, `{"transactionId":%q,"redirect":"https://pay.platega.io/test"}`, paymentID)
		case "GET /transaction/" + paymentID:
			mu.Lock()
			defer mu.Unlock()
			fmt.Fprintf(w, `{"id":%q,"status":%q,"payload":%q,"paymentDetails":{"amount":%d,"currency":%q}}`, paymentID, status, o.ID, due, currency)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldAPI := plategaAPI
	plategaAPI = srv.URL
	defer func() { plategaAPI = oldAPI }()

	if me := a.buildMe(webUser{ID: 1}); me.PlategaMin != 0 {
		t.Fatal("customer saw the owner-only payment option")
	}
	if me := a.buildMe(webUser{ID: owner}); me.PlategaMin != 1 || me.PlategaMax != PaymentMaxRub {
		t.Fatal("owner cannot try Platega")
	}
	other := a.mustOrder(t, 1, "LLL", false)
	if page, err := a.checkoutPage(t.Context(), other, "platega", "ru"); page != "" || err != nil {
		t.Fatal("customer bypassed the owner-only checkout")
	}
	if page, err := a.checkoutPage(t.Context(), o, "platega", "ru"); page != "https://pay.platega.io/test" || err != nil {
		t.Fatalf("cannot create checkout: %q %v", page, err)
	}

	notify := func(secret string) int {
		body := fmt.Sprintf(`{"id":%q,"payload":%q,"status":"CONFIRMED"}`, paymentID, o.ID)
		r := httptest.NewRequest(http.MethodPost, "/platega/notify", strings.NewReader(body))
		r.Header.Set("X-MerchantId", a.cfg.PlategaMerchantID)
		r.Header.Set("X-Secret", secret)
		w := httptest.NewRecorder()
		a.handlePlatega(w, r)
		return w.Code
	}
	checkUnpaid := func() {
		t.Helper()
		order, _ := a.orders.Get(o.ID)
		if order.PaidMs != 0 || a.payments.Has("platega:"+paymentID) {
			t.Fatal("unverified payment was applied")
		}
	}
	if code := notify("bad-secret"); code != http.StatusUnauthorized {
		t.Fatalf("wrong password accepted: %d", code)
	}
	if code := notify(a.cfg.PlategaSecret); code != http.StatusOK {
		t.Fatalf("pending status: %d", code)
	}
	checkUnpaid()
	setStatus("CONFIRMED", "RUB", o.DueRub-1)
	a.checkPlatega(t.Context())
	checkUnpaid()
	setStatus("CONFIRMED", "USD", o.DueRub)
	a.checkPlatega(t.Context())
	checkUnpaid()
	setStatus("CONFIRMED", "RUB", o.DueRub)
	var checks sync.WaitGroup
	checks.Go(func() {
		if code := notify(a.cfg.PlategaSecret); code != http.StatusOK {
			t.Errorf("confirmed callback: %d", code)
		}
	})
	checks.Go(func() { a.checkPlatega(t.Context()) })
	checks.Wait()
	first, _ := a.users.Get(owner)
	if first.ExpiresMs == 0 {
		t.Fatal("verified payment did not grant access")
	}
	notify(a.cfg.PlategaSecret)
	second, _ := a.users.Get(owner)
	if count, amount := a.payments.Total(); count != 1 || amount != o.DueRub || first.ExpiresMs != second.ExpiresMs {
		t.Fatal("payment was not applied exactly once")
	}
	a.cfg.PlategaPublic = true
	a.cfg.PlategaMinRub = 60
	if me := a.buildMe(webUser{ID: 1}); me.PlategaMin != 60 || a.cfg.plategaAvailable(1, 59) {
		t.Fatal("public checkout ignores the configured minimum")
	}
}

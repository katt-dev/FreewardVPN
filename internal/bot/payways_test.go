package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeYooKassa plays the YooKassa API: it keeps payments and lets a test mark
// one succeeded, so the webhook path can be checked end to end.
type fakeYooKassa struct {
	mu       sync.Mutex
	payments map[string]map[string]any
	srv      *httptest.Server
}

func withYooKassa(t *testing.T, a *testApp) *fakeYooKassa {
	f := &fakeYooKassa{payments: map[string]map[string]any{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth != "Basic "+base64.StdEncoding.EncodeToString([]byte("shop:test_key000000000000000000")) &&
			auth != "Basic "+base64.StdEncoding.EncodeToString([]byte("1527615:live_key000000000000000000")) {
			http.Error(w, `{"type":"error"}`, http.StatusUnauthorized)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/payments":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			id := fmt.Sprintf("pay%d", len(f.payments)+1)
			meta, _ := body["metadata"].(map[string]any)
			amount, _ := body["amount"].(map[string]any)
			f.payments[id] = map[string]any{
				"id": id, "status": "pending",
				"amount":   map[string]any{"value": amount["value"], "currency": "RUB"},
				"metadata": meta,
			}
			resp := map[string]any{"id": id, "status": "pending",
				"confirmation": map[string]any{"type": "redirect", "confirmation_url": "https://yoomoney.ru/checkout/payments/" + id}}
			json.NewEncoder(w).Encode(resp)
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			json.NewEncoder(w).Encode(map[string]any{"account_id": "1527615", "test": false, "payment_methods": []string{"sbp"}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/payments/"):
			id := strings.TrimPrefix(r.URL.Path, "/payments/")
			if p, ok := f.payments[id]; ok {
				json.NewEncoder(w).Encode(p)
			} else {
				http.Error(w, `{"type":"error"}`, http.StatusNotFound)
			}
		}
	}))
	t.Cleanup(f.srv.Close)
	yooKassaAPI = f.srv.URL + "/"
	t.Cleanup(func() { yooKassaAPI = "https://api.yookassa.ru/v3/" })
	a.cfg.YooKassaShopID, a.cfg.YooKassaKey, a.cfg.PublicURL = "shop", "test_key000000000000000000", "https://x"
	return f
}

// succeed marks a payment paid for the given amount, as YooKassa would.
func (f *fakeYooKassa) succeed(id, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.payments[id]["status"] = "succeeded"
	f.payments[id]["amount"] = map[string]any{"value": value, "currency": "RUB"}
}

func ykNotice(id string) string { return `{"event":"payment.succeeded","object":{"id":"` + id + `"}}` }

func TestYooKassaCreatesAnSbpPayment(t *testing.T) {
	a := newTestApp(t)
	withYooKassa(t, a)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)
	page, err := a.yooKassaLink(t.Context(), o, "ru")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(page, "https://yoomoney.ru/checkout/payments/") {
		t.Errorf("bad page %q", page)
	}
	stored, _ := a.orders.Get(o.ID)
	if stored.Via != "sbp" || stored.Ref == "" {
		t.Errorf("order does not remember its payment: %+v", stored)
	}
}

func TestYooKassaNoticeIsVerifiedByReadingThePaymentBack(t *testing.T) {
	a := newTestApp(t)
	f := withYooKassa(t, a)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)
	if _, err := a.yooKassaLink(t.Context(), o, "ru"); err != nil {
		t.Fatal(err)
	}
	id, _ := a.orders.Get(o.ID)

	// A notice for a payment that is still pending grants nothing.
	a.request(http.MethodPost, "/yookassa/notify", "", ykNotice(id.Ref))
	if rec, _ := a.users.Get(1); rec.Active(time.Now()) {
		t.Fatal("a pending payment gave a subscription")
	}
	// Paid, but for less than the price.
	f.succeed(id.Ref, "10.00")
	a.request(http.MethodPost, "/yookassa/notify", "", ykNotice(id.Ref))
	if rec, _ := a.users.Get(1); rec.Active(time.Now()) {
		t.Fatal("paying 10 rub bought a 59 rub plan")
	}
	// Paid in full.
	f.succeed(id.Ref, "59.00")
	w := a.request(http.MethodPost, "/yookassa/notify", "", ykNotice(id.Ref))
	first, _ := a.users.Get(1)
	if !first.Active(time.Now()) || w.Code != http.StatusOK {
		t.Fatalf("a real payment did nothing: %d %s", w.Code, w.Body)
	}
	// A repeated notice never extends twice.
	a.request(http.MethodPost, "/yookassa/notify", "", ykNotice(id.Ref))
	if second, _ := a.users.Get(1); second.ExpiresMs != first.ExpiresMs {
		t.Error("a repeated notice extended twice")
	}
}

// fakeCryptoPay plays @CryptoBot: it keeps invoices and lets a test mark one paid.
type fakeCryptoPay struct {
	mu       sync.Mutex
	invoices map[int64]*cryptoInvoice
	srv      *httptest.Server
}

func withCrypto(t *testing.T, a *testApp) *fakeCryptoPay {
	f := &fakeCryptoPay{invoices: map[int64]*cryptoInvoice{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Crypto-Pay-API-Token") != "crypto-token" {
			fmt.Fprint(w, `{"ok":false,"error":{"name":"UNAUTHORIZED"}}`)
			return
		}
		var p map[string]any
		json.NewDecoder(r.Body).Decode(&p)
		f.mu.Lock()
		defer f.mu.Unlock()
		var result any
		switch r.URL.Path {
		case "/createInvoice":
			id := int64(len(f.invoices) + 1)
			f.invoices[id] = &cryptoInvoice{ID: id, Status: "active", Fiat: p["fiat"].(string),
				Amount: p["amount"].(string), Payload: p["payload"].(string), BotURL: fmt.Sprintf("https://t.me/CryptoBot?start=IV%d", id)}
			result = f.invoices[id]
		case "/getInvoices":
			var items []cryptoInvoice
			for _, id := range strings.Split(p["invoice_ids"].(string), ",") {
				for _, inv := range f.invoices {
					if fmt.Sprint(inv.ID) == id && inv.Status == p["status"] {
						items = append(items, *inv)
					}
				}
			}
			result = map[string]any{"items": items}
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}))
	t.Cleanup(f.srv.Close)
	a.cfg.CryptoToken, a.cfg.CryptoAPI, a.cfg.CryptoAssets = "crypto-token", f.srv.URL+"/", "USDT"
	return f
}

func (f *fakeCryptoPay) pay(id int64, amount string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invoices[id].Status = "paid"
	f.invoices[id].Amount = amount
}

func TestCryptoPaymentIsCheckedWithCryptoBot(t *testing.T) {
	a := newTestApp(t)
	f := withCrypto(t, a)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "pay:crypto:b:LLL")
	if !strings.Contains(a.tg.said(), "t.me/CryptoBot?start=IV1") {
		t.Fatalf("no invoice button: %s", a.tg.said())
	}
	a.checkCrypto(t.Context())
	if rec, _ := a.users.Get(1); rec.Active(time.Now()) {
		t.Fatal("an unpaid invoice gave a subscription")
	}
	f.pay(1, "59")
	a.checkCrypto(t.Context())
	first, _ := a.users.Get(1)
	if !first.Active(time.Now()) {
		t.Fatal("a paid invoice did nothing")
	}
	a.checkCrypto(t.Context())
	if second, _ := a.users.Get(1); second.ExpiresMs != first.ExpiresMs {
		t.Error("one invoice extended twice")
	}
}

func TestCryptoInvoiceForLessIsNotAccepted(t *testing.T) {
	a := newTestApp(t)
	f := withCrypto(t, a)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)
	if _, err := a.cryptoLink(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	f.pay(1, "1")
	a.checkCrypto(t.Context())
	if rec, _ := a.users.Get(1); rec.Active(time.Now()) {
		t.Fatal("1 rub bought a 59 rub plan")
	}
	if len(a.orders.Waiting("crypto", 0)) != 0 {
		t.Error("a mismatched invoice would be asked about forever")
	}
}

func TestMiniAppOffersTheNewWays(t *testing.T) {
	a := newTestApp(t)
	withYooKassa(t, a)
	withCrypto(t, a)
	a.cfg.YooMoneyWallet, a.cfg.YooMoneySecret = "", "" // card off, to check SBP and crypto alone
	auth := initData(5, time.Now())
	var me meResponse
	json.Unmarshal(a.request(http.MethodGet, "/api/me", auth, "").Body.Bytes(), &me)
	if !me.SBP || !me.Crypto || me.Card {
		t.Errorf("wrong buttons: sbp %v crypto %v card %v", me.SBP, me.Crypto, me.Card)
	}
	for method, want := range map[string]string{"sbp": "https://yoomoney.ru/checkout", "crypto": "https://t.me/CryptoBot"} {
		var answer struct{ Page string }
		json.Unmarshal(a.request(http.MethodPost, "/api/invoice", auth, `{"plan":"LLL","method":"`+method+`"}`).Body.Bytes(), &answer)
		if !strings.HasPrefix(answer.Page, want) {
			t.Errorf("%s: got page %q", method, answer.Page)
		}
	}
}

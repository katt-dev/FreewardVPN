package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"html/template"
	"log"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

var payPage = template.Must(template.New("pay").Parse(`<!doctype html>
<html><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Freeward VPN</title></head><body>
<form method="POST" action="https://yoomoney.ru/quickpay/confirm">
<input type="hidden" name="receiver" value="{{.Wallet}}">
<input type="hidden" name="quickpay-form" value="button">
<input type="hidden" name="paymentType" value="AC">
<input type="hidden" name="sum" value="{{.Sum}}">
<input type="hidden" name="label" value="{{.Label}}">
<input type="hidden" name="successURL" value="{{.Back}}">
<button>{{.Button}}</button>
</form>
<script>` + payAutoSubmit + `</script></body></html>`))

// payAutoSubmit sends the form by itself, so people go straight to the
// payment and never see this page. The button stays for a browser without
// scripts. The policy allows exactly this script and nothing else.
const payAutoSubmit = `document.forms[0].submit()`

var payScriptHash = func() string {
	sum := sha256.Sum256([]byte(payAutoSubmit))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}()

// handlePay shows the card form. The sum comes from the stored order.
func (a *App) handlePay(w http.ResponseWriter, r *http.Request) {
	o, ok := a.orders.Get(r.PathValue("order"))
	if !ok || o.PaidMs != 0 || o.DueRub <= 0 || !a.cfg.CardEnabled() {
		http.NotFound(w, r)
		return
	}
	wallet, _ := a.cfg.YooMoney()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action https://yoomoney.ru; script-src "+payScriptHash)
	err := payPage.Execute(w, struct {
		Wallet, Label, Back, Button string
		Sum                         int
	}{wallet, o.ID, a.paidLink(o),
		plain(a.langOf(o.UserID), "pay_button", o.DueRub), o.DueRub})
	if err != nil {
		log.Printf("pay page: %v", err)
	}
}

// yooMoneySign computes the seal on a notification: all fields except sign, by
// name, values percent encoded, joined with &, then HMAC-SHA256 in hex.
func yooMoneySign(form url.Values, secret string) string {
	names := make([]string, 0, len(form))
	for name := range form {
		if name != "sign" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	pairs := make([]string, len(names))
	for i, name := range names {
		value := strings.ReplaceAll(url.QueryEscape(form.Get(name)), "+", "%20")
		pairs[i] = name + "=" + value
	}
	return hex.EncodeToString(seal([]byte(secret), []byte(strings.Join(pairs, "&"))))
}

func kopecks(amount string) (int, error) {
	value, err := strconv.ParseFloat(amount, 64)
	if err != nil {
		return 0, err
	}
	return int(math.Round(value * 100)), nil
}

// handleYooMoney accepts payment notices. Without a valid seal nothing here
// runs, so nobody can post a fake "paid" and get a subscription for free. The
// success page proves nothing, which is why only this notice extends anything.
func (a *App) handleYooMoney(w http.ResponseWriter, r *http.Request) {
	if !a.cfg.CardEnabled() {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	form := r.PostForm
	_, secret := a.cfg.YooMoney()
	want := yooMoneySign(form, secret)
	if !hmac.Equal([]byte(want), []byte(strings.ToLower(form.Get("sign")))) {
		log.Print("yoomoney: bad sign")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if form.Get("test_notification") == "true" {
		log.Print("yoomoney: test notification, sign is valid")
		a.alertHTML(t(a.langOf(a.cfg.AdminID), "ym_test_ok"))
		return
	}
	o, ok := a.orders.Get(form.Get("label"))
	if !ok {
		a.alert("Card payment with an unknown order, check it by hand: " + form.Get("operation_id"))
		return
	}
	paid, err := kopecks(form.Get("withdraw_amount"))
	if err != nil || paid < o.DueRub*100 {
		a.alert("Card payment below the order price, check it by hand: " + form.Get("operation_id"))
		return
	}
	if err := a.settle(o, "ym:"+form.Get("operation_id"), o.DueRub, 0); err != nil {
		log.Printf("yoomoney settle: %v", err)
	}
}

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// YooKassa (ЮKassa) takes SBP payments. The owner connects it from the phone,
// as with YooMoney and @CryptoBot: the shop id and the secret key go to the bot
// in one message, which is deleted at once. They are kept in the data folder,
// readable only by the bot, and win over FREEWARD_YOOKASSA_* in the env.
//
// The bot asks the API to create a payment and sends the person to the page it
// returns, where SBP shows a QR and the choice of bank. Money is never trusted
// from the webhook body: a notice only tells the bot which payment to read
// back, and the payment, fetched with the secret key, is what settles an order.

// yooKassaAPI is a var so tests can point it at a fake server.
var yooKassaAPI = "https://api.yookassa.ru/v3/"

type yooKassaSaved struct {
	ShopID string `json:"shop_id"`
	Key    string `json:"key"`
}

func (a *App) yooKassaPath() string { return a.cfg.DataDir + "/yookassa.json" }

func (a *App) loadYooKassa() {
	data, err := os.ReadFile(a.yooKassaPath())
	if err != nil {
		return
	}
	var saved yooKassaSaved
	if err := json.Unmarshal(data, &saved); err != nil {
		log.Printf("yookassa settings: %v", err)
		return
	}
	a.cfg.SetYooKassa(saved.ShopID, saved.Key)
}

func (a *App) saveYooKassa(saved yooKassaSaved) error {
	if err := writeJSON(a.yooKassaPath(), saved); err != nil {
		return err
	}
	a.cfg.SetYooKassa(saved.ShopID, saved.Key)
	return nil
}

// A shop id is a string of digits; the secret key starts with live_ or test_.
var (
	yooShopShape = regexp.MustCompile(`^\d{4,}$`)
	yooKeyShape  = regexp.MustCompile(`^(live|test)_[A-Za-z0-9_-]{20,}$`)
)

func parseYooKassa(text string) (yooKassaSaved, bool) {
	fields := strings.Fields(text)
	if len(fields) != 2 {
		return yooKassaSaved{}, false
	}
	shopID, key := fields[0], fields[1]
	if yooKeyShape.MatchString(shopID) && yooShopShape.MatchString(key) {
		shopID, key = key, shopID // sent the other way round
	}
	if !yooShopShape.MatchString(shopID) || !yooKeyShape.MatchString(key) {
		return yooKassaSaved{}, false
	}
	return yooKassaSaved{ShopID: shopID, Key: key}, true
}

// yooKassaRequest calls the API with the shop's Basic auth. A POST carries a
// fresh idempotence key, so a repeat never charges twice.
func (a *App) yooKassaRequest(ctx context.Context, shopID, key, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, yooKassaAPI+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(shopID+":"+key)))
	req.Header.Set("Content-Type", "application/json")
	if method == http.MethodPost {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return err
		}
		req.Header.Set("Idempotence-Key", hex.EncodeToString(raw[:]))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("yookassa %s %s: %s %s", method, path, resp.Status, data)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// yooKassaLink creates an SBP payment and returns the page to send the person
// to, where the QR and the choice of bank are shown.
func (a *App) yooKassaLink(ctx context.Context, o Order, _ string) (string, error) {
	shopID, key := a.cfg.YooKassa()
	body := map[string]any{
		"amount":              map[string]string{"value": fmt.Sprintf("%d.00", o.DueRub), "currency": "RUB"},
		"capture":             true,
		"confirmation":        map[string]string{"type": "redirect", "return_url": a.paidLink(o)},
		"description":         "Freeward VPN",
		"metadata":            map[string]string{"order": o.ID},
		"payment_method_data": map[string]string{"type": "sbp"},
	}
	var resp struct {
		ID           string `json:"id"`
		Confirmation struct {
			ConfirmationURL string `json:"confirmation_url"`
		} `json:"confirmation"`
	}
	if err := a.yooKassaRequest(ctx, shopID, key, http.MethodPost, "payments", body, &resp); err != nil {
		return "", err
	}
	if resp.Confirmation.ConfirmationURL == "" {
		return "", fmt.Errorf("yookassa: no confirmation url for order %s", o.ID)
	}
	o.Via, o.Ref = "sbp", resp.ID
	if err := a.orders.Put(o); err != nil {
		return "", err
	}
	return resp.Confirmation.ConfirmationURL, nil
}

// handleYooKassa accepts payment notices. The body is only a hint: the bot
// reads the payment back with the secret key and trusts that, so a forged
// "paid" gets nothing.
func (a *App) handleYooKassa(w http.ResponseWriter, r *http.Request) {
	if !a.cfg.SBPEnabled() {
		http.NotFound(w, r)
		return
	}
	var note struct {
		Event  string `json:"event"`
		Object struct {
			ID string `json:"id"`
		} `json:"object"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&note); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if note.Object.ID == "" {
		w.WriteHeader(http.StatusOK)
		return
	}
	log.Printf("yookassa notice %s %s", note.Event, note.Object.ID)
	if a.yooKassaCheck(r.Context(), note.Object.ID) {
		http.Error(w, "try again", http.StatusInternalServerError) // YooKassa repeats the notice
		return
	}
	w.WriteHeader(http.StatusOK)
}

// yooKassaCheck reads one payment back with the secret key and settles its
// order when the money is there. It reports whether to try again later.
func (a *App) yooKassaCheck(ctx context.Context, paymentID string) (again bool) {
	shopID, key := a.cfg.YooKassa()
	var p struct {
		Status   string `json:"status"`
		Amount   struct{ Value string `json:"value"` } `json:"amount"`
		Metadata struct{ Order string `json:"order"` } `json:"metadata"`
	}
	if err := a.yooKassaRequest(ctx, shopID, key, http.MethodGet, "payments/"+paymentID, nil, &p); err != nil {
		log.Printf("yookassa read %s: %v", paymentID, err)
		return true
	}
	if p.Status != "succeeded" {
		return false // pending, waiting_for_capture or canceled: nothing to grant
	}
	charge := "yk:" + paymentID
	if a.payments.Has(charge) {
		return false
	}
	o, ok := a.orders.Get(p.Metadata.Order)
	if !ok {
		a.alert("SBP payment with an unknown order, check it by hand: " + paymentID)
		return false
	}
	paid, err := kopecks(p.Amount.Value)
	if err != nil || paid < o.DueRub*100 {
		a.alert("SBP payment below the order price, check it by hand: " + paymentID)
		o.Via = "sbp-mismatch" // asked once, not on every check
		if err := a.orders.Put(o); err != nil {
			log.Printf("yookassa mismatch: %v", err)
		}
		return false
	}
	if err := a.settle(o, charge, o.DueRub, 0); err != nil {
		log.Printf("yookassa settle: %v", err)
		return !a.payments.Has(charge)
	}
	return false
}

// yooKassaLife is how long an unpaid SBP payment is still looked at.
const yooKassaLife = 2 * time.Hour

// checkYooKassa asks about every SBP payment still open. The notice from
// YooKassa is the fast path; this makes a payment arrive even when a notice
// is lost or never sent, for example if the notice address is refused.
func (a *App) checkYooKassa(ctx context.Context) {
	if !a.cfg.SBPEnabled() {
		return
	}
	since := time.Now().Add(-yooKassaLife).UnixMilli()
	for _, o := range a.orders.Waiting("sbp", since) {
		a.yooKassaCheck(ctx, o.Ref)
	}
}

// ---------- Connecting it from the phone ----------

func (c *chat) askYooKassa() {
	c.a.ykWait.Store(c.id, true)
	notify := c.a.cfg.PublicURL + "/yookassa/notify"
	c.show(view{"status", t(c.lang, "yk_ask", notify), keyboard(
		row(copyText(plain(c.lang, "btn_yk_copy"), notify, "copy")),
		row(link(plain(c.lang, "btn_yk_settings"), "https://yookassa.ru/my/integration/http-notifications", "settings")),
		row(c.back("srv_pay")),
	)})
}

// onYooKassa saves what the owner sent and turns SBP on at once. The message
// holding the key is deleted by onMessage straight after this returns.
func (c *chat) onYooKassa(text string) {
	saved, ok := parseYooKassa(text)
	if !ok {
		c.a.ykWait.Store(c.id, true)
		c.show(view{"status", t(c.lang, "yk_bad"), keyboard(row(c.back("srv_pay")))})
		return
	}
	shop, err := c.a.yooKassaShop(c.ctx, saved)
	if err != nil {
		log.Printf("yookassa keys: %v", err)
		c.a.ykWait.Store(c.id, true)
		c.show(view{"status", t(c.lang, "yk_rejected"), keyboard(row(c.back("srv_pay")))})
		return
	}
	if err := c.a.saveYooKassa(saved); err != nil {
		c.fail("save yookassa", err)
		return
	}
	note := t(c.lang, "yk_on_done")
	if shop.Test {
		note += t(c.lang, "yk_test_shop")
	}
	if len(shop.PaymentMethods) > 0 && !slices.Contains(shop.PaymentMethods, "sbp") {
		note += t(c.lang, "yk_no_sbp")
	}
	c.show(c.paySettingsView(note))
}

// yooKassaInfo is what YooKassa says about a shop (GET /me).
type yooKassaInfo struct {
	AccountID      string   `json:"account_id"`
	Test           bool     `json:"test"`
	PaymentMethods []string `json:"payment_methods"`
}

// yooKassaShop asks YooKassa whose keys these are, so a typo shows up when the
// owner sends them, not when the first customer tries to pay.
func (a *App) yooKassaShop(ctx context.Context, saved yooKassaSaved) (yooKassaInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var shop yooKassaInfo
	err := a.yooKassaRequest(ctx, saved.ShopID, saved.Key, http.MethodGet, "me", nil, &shop)
	return shop, err
}

func (c *chat) yooKassaOff() {
	if err := c.a.saveYooKassa(yooKassaSaved{}); err != nil {
		c.fail("yookassa off", err)
		return
	}
	c.show(c.paySettingsView(t(c.lang, "yk_off_done")))
}

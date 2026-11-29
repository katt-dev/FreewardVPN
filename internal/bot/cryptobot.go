package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// cryptoInvoiceLife is how long a crypto invoice can be paid. The bot keeps
// asking about an order a little longer than that.
const cryptoInvoiceLife = time.Hour

// cryptoInvoice is the part of a Crypto Pay invoice the bot reads.
type cryptoInvoice struct {
	ID      int64  `json:"invoice_id"`
	Status  string `json:"status"`
	Fiat    string `json:"fiat"`
	Amount  string `json:"amount"`
	Payload string `json:"payload"`
	BotURL  string `json:"bot_invoice_url"`
}

var cryptoClient = &http.Client{Timeout: 15 * time.Second}

// cryptoCall sends one Crypto Pay request and unpacks its result.
func (a *App) cryptoCall(ctx context.Context, method string, params, result any) error {
	token, api := a.cfg.Crypto()
	return cryptoRequest(ctx, api, token, method, params, result)
}

func cryptoRequest(ctx context.Context, api, token, method string, params, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, api+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Crypto-Pay-API-Token", token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := cryptoClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var answer struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  struct {
			Name string `json:"name"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		return fmt.Errorf("crypto %s: %s", method, resp.Status)
	}
	if !answer.OK {
		return fmt.Errorf("crypto %s: %s", method, answer.Error.Name)
	}
	return json.Unmarshal(answer.Result, result)
}

// cryptoLink opens an invoice in rubles. @CryptoBot turns it into coins at
// its own rate, so the price stays the same as by card.
func (a *App) cryptoLink(ctx context.Context, o Order) (string, error) {
	var inv cryptoInvoice
	err := a.cryptoCall(ctx, "createInvoice", map[string]any{
		"currency_type":   "fiat",
		"fiat":            "RUB",
		"amount":          strconv.Itoa(o.DueRub),
		"accepted_assets": a.cfg.CryptoAssets,
		"description":     "Freeward VPN",
		"payload":         o.ID,
		"expires_in":      int(cryptoInvoiceLife.Seconds()),
		"paid_btn_name":   "openBot",
		"paid_btn_url":    "https://t.me/" + a.username,
		"allow_comments":  false,
	}, &inv)
	if err != nil {
		return "", err
	}
	if inv.BotURL == "" {
		return "", errors.New("crypto invoice without a link")
	}
	o.Via, o.Ref = "crypto", strconv.FormatInt(inv.ID, 10)
	return inv.BotURL, a.orders.Put(o)
}

// checkCrypto asks @CryptoBot about every open crypto order at once. Asking
// instead of waiting for a notice means nothing can be forged from outside.
func (a *App) checkCrypto(ctx context.Context) {
	if !a.cfg.CryptoEnabled() {
		return
	}
	since := time.Now().Add(-cryptoInvoiceLife - 10*time.Minute).UnixMilli()
	waiting := a.orders.Waiting("crypto", since)
	if len(waiting) == 0 {
		return
	}
	byRef := make(map[string]Order, len(waiting))
	ids := make([]string, 0, len(waiting))
	for _, o := range waiting {
		byRef[o.Ref] = o
		ids = append(ids, o.Ref)
	}
	var found struct {
		Items []cryptoInvoice `json:"items"`
	}
	if err := a.cryptoCall(ctx, "getInvoices", map[string]any{
		"invoice_ids": strings.Join(ids, ","), "status": "paid",
	}, &found); err != nil {
		log.Printf("crypto check: %v", err)
		return
	}
	for _, inv := range found.Items {
		o, ok := byRef[strconv.FormatInt(inv.ID, 10)]
		if !ok || inv.Status != "paid" {
			continue
		}
		paid, err := kopecks(inv.Amount)
		if inv.Payload != o.ID || inv.Fiat != "RUB" || err != nil || paid < o.DueRub*100 {
			a.alert(fmt.Sprintf("Crypto invoice %d does not match its order, check it by hand.", inv.ID))
			o.Via = "crypto-mismatch" // asked once, not every 20 seconds
			if err := a.orders.Put(o); err != nil {
				log.Printf("crypto mismatch: %v", err)
			}
			continue
		}
		if err := a.settle(o, "crypto:"+o.Ref, o.DueRub, 0); err != nil {
			log.Printf("crypto settle: %v", err)
		}
	}
}

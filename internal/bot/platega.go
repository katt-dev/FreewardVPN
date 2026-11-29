package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var plategaAPI = "https://app.platega.io"

// The API key is in custom headers. Never forward it across an HTTP redirect.
var plategaHTTP = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (c *Config) plategaConfigured() bool {
	return c.plategaCredentials().valid()
}

func (c *Config) plategaAvailable(userID int64, rub int) bool {
	return c.plategaConfigured() && (c.PlategaPublic || c.AdminID != 0 && userID == c.AdminID) &&
		rub >= max(1, c.PlategaMinRub) && rub <= PaymentMaxRub
}

func plategaRequest(ctx context.Context, credentials plategaCredentials, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, plategaAPI+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-MerchantId", credentials.MerchantID)
	req.Header.Set("X-Secret", credentials.Secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := plategaHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("platega %s: HTTP %d", method, resp.StatusCode)
	}
	if out == nil {
		_, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return err
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(out)
}

func (a *App) plategaLink(ctx context.Context, o Order) (string, error) {
	a.cfg.plategaMu.RLock()
	defer a.cfg.plategaMu.RUnlock()
	credentials := plategaCredentials{a.cfg.PlategaMerchantID, a.cfg.PlategaSecret}
	buyer := strconv.FormatInt(o.UserID, 10)
	body := map[string]any{
		"paymentMethod":  2, // SBP QR
		"paymentDetails": map[string]any{"amount": o.DueRub, "currency": "RUB"},
		"description":    "Freeward VPN",
		"return":         a.paidLink(o), "failedUrl": a.paidLink(o),
		"payload":  o.ID,
		"metadata": map[string]string{"userId": buyer, "user_email": buyer + "@telegram.org"},
	}
	var result struct {
		ID       uuid.UUID `json:"transactionId"`
		Redirect string    `json:"redirect"`
	}
	if err := plategaRequest(ctx, credentials, http.MethodPost, "/transaction/process", body, &result); err != nil {
		return "", err
	}
	page, err := url.Parse(result.Redirect)
	if err != nil || result.ID == uuid.Nil || page.Scheme != "https" || page.Host == "" || page.User != nil {
		return "", fmt.Errorf("platega: invalid checkout response")
	}
	o.Via, o.Ref = "platega", result.ID.String()
	if err := a.orders.Put(o); err != nil {
		return "", err
	}
	return page.String(), nil
}

func (a *App) handlePlatega(w http.ResponseWriter, r *http.Request) {
	credentials := a.cfg.plategaCredentials()
	if !credentials.valid() {
		http.NotFound(w, r)
		return
	}
	if !strings.EqualFold(r.Header.Get("X-MerchantId"), credentials.MerchantID) ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Secret")), []byte(credentials.Secret)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var note struct {
		ID      uuid.UUID `json:"id"`
		Status  string    `json:"status"`
		Payload string    `json:"payload"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&note); err != nil || note.ID == uuid.Nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	o, ok := a.orders.Get(note.Payload)
	if !ok || o.Via != "platega" || o.Ref != note.ID.String() {
		w.WriteHeader(http.StatusOK)
		return
	}
	switch note.Status {
	case "CONFIRMED":
		if err := a.plategaCheck(r.Context(), o); err != nil {
			log.Printf("platega callback order %s: %v", o.ID, err)
			http.Error(w, "try again", http.StatusServiceUnavailable)
			return
		}
	case "CHARGEBACKED", "PARTIALLY_REFUNDED", "DISPUTED":
		log.Printf("platega %s: review order %s", note.Status, o.ID)
	}
	w.WriteHeader(http.StatusOK)
}

// The notification can trigger a check. Only the authenticated transaction
// record, matching the saved order, can grant access.
func (a *App) plategaCheck(ctx context.Context, o Order) error {
	credentials := a.cfg.plategaCredentials()
	if !credentials.valid() || o.Via != "platega" || o.Ref == "" || o.PaidMs != 0 {
		return nil
	}
	var tx struct {
		ID             uuid.UUID
		Status         string
		Payload        string
		PaymentDetails struct {
			Amount   float64
			Currency string
		}
	}
	if err := plategaRequest(ctx, credentials, http.MethodGet, "/transaction/"+url.PathEscape(o.Ref), nil, &tx); err != nil {
		return err
	}
	if tx.Status != "CONFIRMED" {
		return nil
	}
	// Prices are whole rubles and exactly representable as JSON numbers here.
	if tx.ID.String() != o.Ref || tx.Payload != o.ID || tx.PaymentDetails.Currency != "RUB" ||
		tx.PaymentDetails.Amount != float64(o.DueRub) {
		return fmt.Errorf("platega: confirmed transaction does not match the order")
	}
	unlock := a.plategaLocks.lock(o.UserID)
	defer unlock()
	current, ok := a.orders.Get(o.ID)
	if !ok || current.PaidMs != 0 || current.Via != o.Via || current.Ref != o.Ref {
		return nil
	}
	charge := "platega:" + o.Ref
	if a.payments.Has(charge) {
		// Recover a saved payment whose order write failed before delivery.
		return a.deliverPayment(current, charge, current.DueRub, 0)
	}
	return a.settle(current, charge, current.DueRub, 0)
}

func (a *App) watchPlatega(ctx context.Context) {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			a.checkPlatega(ctx)
		}
	}
}

func (a *App) checkPlatega(ctx context.Context) {
	if !a.cfg.plategaConfigured() {
		return
	}
	since := time.Now().Add(-2 * time.Hour).UnixMilli()
	for _, o := range a.orders.Waiting("platega", since) {
		if ctx.Err() != nil {
			return
		}
		if err := a.plategaCheck(ctx, o); err != nil {
			log.Printf("platega check order %s: %v", o.ID, err)
		}
	}
}

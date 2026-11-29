package main

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

type plategaCredentials struct {
	MerchantID string `json:"merchant_id"`
	Secret     string `json:"secret"`
}

func (p plategaCredentials) valid() bool {
	shop, err := uuid.Parse(p.MerchantID)
	return err == nil && shop != uuid.Nil && shop.String() == p.MerchantID && p.Secret != ""
}

func (c *Config) plategaCredentials() plategaCredentials {
	c.plategaMu.RLock()
	defer c.plategaMu.RUnlock()
	return plategaCredentials{c.PlategaMerchantID, c.PlategaSecret}
}

func (a *App) plategaPath() string { return filepath.Join(a.cfg.DataDir, "platega.json") }

func (a *App) loadPlatega() {
	var saved plategaCredentials
	if err := readJSON(a.plategaPath(), &saved); err == nil && saved.valid() {
		a.cfg.PlategaMerchantID, a.cfg.PlategaSecret = saved.MerchantID, saved.Secret
	}
}

var errPlategaOrdersOpen = errors.New("unpaid Platega orders for the current merchant")

func (a *App) savePlatega(saved plategaCredentials) error {
	cfg := a.cfg
	cfg.plategaMu.Lock()
	defer cfg.plategaMu.Unlock()
	if cfg.PlategaMerchantID != saved.MerchantID &&
		len(a.orders.Waiting("platega", time.Now().Add(-orderUnpaidKept).UnixMilli())) > 0 {
		return errPlategaOrdersOpen
	}
	if err := writeJSON(a.plategaPath(), saved); err != nil {
		return err
	}
	cfg.PlategaMerchantID, cfg.PlategaSecret = saved.MerchantID, saved.Secret
	return nil
}

func (c *chat) askPlatega(note string) {
	c.a.plategaWait.Store(c.id, true)
	notify := c.a.cfg.PublicURL + "/platega/notify"
	c.show(view{"status", note + t(c.lang, "platega_ask", notify), keyboard(
		row(copyText(plain(c.lang, "btn_platega_copy"), notify, "copy")),
		row(link(plain(c.lang, "btn_platega_dashboard"), "https://platega.io/", "settings")),
		row(c.back("srv_pay")),
	)})
}

func (c *chat) onPlatega(text string) {
	fields := strings.Fields(text)
	if len(fields) != 2 {
		c.askPlatega(t(c.lang, "platega_bad"))
		return
	}
	saved := plategaCredentials{strings.ToLower(fields[0]), fields[1]}
	if !saved.valid() {
		c.askPlatega(t(c.lang, "platega_bad"))
		return
	}
	// A read-only API call verifies the pair without opening a payment.
	if err := plategaRequest(c.ctx, saved, http.MethodGet, "/balance/all", nil, nil); err != nil {
		c.askPlatega(t(c.lang, "platega_rejected"))
		return
	}
	err := c.a.savePlatega(saved)
	switch {
	case errors.Is(err, errPlategaOrdersOpen):
		c.show(c.paySettingsView(t(c.lang, "platega_open_orders")))
	case err != nil:
		c.fail("save platega", err)
	default:
		c.show(c.paySettingsView(t(c.lang, "platega_saved")))
	}
}

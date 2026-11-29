package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"regexp"
	"strings"
	"time"
)

// Crypto Pay lives at two addresses: real money, and a test network where the
// owner can pay with play coins from @CryptoTestnetBot.
const (
	cryptoMainAPI = "https://pay.crypt.bot/api/"
	cryptoTestAPI = "https://testnet-pay.crypt.bot/api/"
)

// cryptoTokenShape is what a Crypto Pay token looks like: the app number, a
// colon and a long key. Anything else is a slip, not worth asking about.
var cryptoTokenShape = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]{20,}$`)

// cryptoSaved is the token the owner sent from the phone. It is kept in the
// data folder, readable only by the bot, and wins over the setting in
// /etc/freeward.env: the owner may not have a terminal at hand to change it.
type cryptoSaved struct {
	Token   string `json:"token"`
	Testnet bool   `json:"testnet,omitempty"`
	Name    string `json:"name,omitempty"` // the app name in @CryptoBot
}

func (a *App) cryptoPath() string { return a.cfg.DataDir + "/crypto.json" }

// loadCrypto applies a token saved from the bot, if there is one.
func (a *App) loadCrypto() {
	data, err := os.ReadFile(a.cryptoPath())
	if err != nil {
		return
	}
	var saved cryptoSaved
	if err := json.Unmarshal(data, &saved); err != nil {
		log.Printf("crypto settings: %v", err)
		return
	}
	api := a.cryptoAPIs[0]
	if saved.Testnet {
		api = a.cryptoAPIs[1]
	}
	a.cfg.SetCrypto(saved.Token, api)
}

func (a *App) saveCrypto(saved cryptoSaved) error {
	if err := writeJSON(a.cryptoPath(), saved); err != nil {
		return err
	}
	api := a.cryptoAPIs[0]
	if saved.Testnet {
		api = a.cryptoAPIs[1]
	}
	a.cfg.SetCrypto(saved.Token, api)
	return nil
}

// checkCryptoToken asks Crypto Pay who the token belongs to, first with real
// money and then on the test network, so the owner never has to say which.
func (a *App) checkCryptoToken(ctx context.Context, token string) (cryptoSaved, bool) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for i, api := range a.cryptoAPIs {
		var app struct {
			Name string `json:"name"`
		}
		if err := cryptoRequest(ctx, api, token, "getMe", map[string]any{}, &app); err == nil {
			return cryptoSaved{Token: token, Testnet: i == 1, Name: app.Name}, true
		}
	}
	return cryptoSaved{}, false
}

// paySettingsView shows the owner which ways to pay are on.
func (c *chat) paySettingsView(note string) view {
	l, cfg := c.lang, c.a.cfg
	lines := []string{t(l, "pay_set_title"), t(l, "pay_set_stars")}
	if cfg.SBPEnabled() {
		lines = append(lines, t(l, "pay_set_sbp_on"))
	} else {
		lines = append(lines, t(l, "pay_set_sbp_off"))
	}
	if cfg.CardEnabled() {
		lines = append(lines, t(l, "pay_set_cards_on"))
	} else {
		lines = append(lines, t(l, "pay_set_cards_off"))
	}
	switch {
	case !cfg.plategaConfigured():
		lines = append(lines, t(l, "pay_set_platega_off"))
	case cfg.PlategaPublic:
		lines = append(lines, t(l, "pay_set_platega_on"))
	default:
		lines = append(lines, t(l, "pay_set_platega_test"))
	}
	_, api := cfg.Crypto()
	switch {
	case !cfg.CryptoEnabled():
		lines = append(lines, t(l, "pay_set_crypto_off"))
	case api == c.a.cryptoAPIs[1]:
		lines = append(lines, t(l, "pay_set_crypto_test"))
	default:
		lines = append(lines, t(l, "pay_set_crypto_on"))
	}
	if s := c.a.npd.who(); s.Refresh != "" {
		lines = append(lines, t(l, "pay_set_npd_on", cmpOr(s.Name, s.INN)))
		if n := c.a.npd.waiting(); n > 0 {
			lines = append(lines, t(l, "pay_set_npd_waiting", n))
		}
	} else {
		lines = append(lines, t(l, "pay_set_npd_off"))
	}
	if note != "" {
		lines = append(lines, "", note)
	}
	var rows [][]button
	if cfg.SBPEnabled() {
		rows = append(rows, row(action(plain(l, "btn_yk_replace"), "yk_on", "key"), action(plain(l, "btn_yk_off"), "yk_off", "x_circle")))
	} else {
		rows = append(rows, row(styled(action(plain(l, "btn_yk_on"), "yk_on", "card"), "success")))
	}
	if cfg.CryptoEnabled() {
		rows = append(rows, row(action(plain(l, "btn_crypto_replace"), "srv_crypto", "key")),
			row(action(plain(l, "btn_crypto_off"), "srv_crypto_off", "x_circle")))
	} else {
		rows = append(rows, row(styled(action(plain(l, "btn_crypto_on"), "srv_crypto", "coins"), "success")))
	}
	if cfg.CardEnabled() {
		rows = append(rows, row(action(plain(l, "btn_ym_replace"), "ym_on", "key"), action(plain(l, "btn_ym_off"), "ym_off", "x_circle")))
	} else {
		rows = append(rows, row(styled(action(plain(l, "btn_ym_on"), "ym_on", "card"), "success")))
	}
	plategaButton := "btn_platega_connect"
	if cfg.plategaConfigured() {
		plategaButton = "btn_platega_replace"
	}
	rows = append(rows, row(action(plain(l, plategaButton), "platega_on", "key")))
	if c.a.npd.on() {
		rows = append(rows, row(action(plain(l, "btn_npd_off"), "npd_off", "x_circle")))
	} else {
		rows = append(rows, row(styled(action(plain(l, "btn_npd_on"), "npd_on", "receipt"), "success")))
	}
	rows = append(rows, row(c.back("srv")))
	return view{"status", strings.Join(lines, "\n"), keyboard(rows...)}
}

func (c *chat) askCryptoToken() {
	c.a.cryptoWait.Store(c.id, true)
	c.show(view{"status", t(c.lang, "crypto_ask"), keyboard(row(c.back("srv_pay")))})
}

// onCryptoToken checks the token the owner sent and turns crypto on at once.
// The message holding it is deleted by onMessage straight after this returns.
func (c *chat) onCryptoToken(text string) {
	token := strings.TrimSpace(text)
	again := keyboard(row(c.back("srv_pay")))
	if !cryptoTokenShape.MatchString(token) {
		c.a.cryptoWait.Store(c.id, true)
		c.show(view{"status", t(c.lang, "crypto_bad"), again})
		return
	}
	saved, ok := c.a.checkCryptoToken(c.ctx, token)
	if !ok {
		c.a.cryptoWait.Store(c.id, true)
		c.show(view{"status", t(c.lang, "crypto_refused"), again})
		return
	}
	if err := c.a.saveCrypto(saved); err != nil {
		c.fail("save crypto", err)
		return
	}
	note := t(c.lang, "crypto_on_done")
	if saved.Testnet {
		note = t(c.lang, "crypto_test_done")
	}
	c.show(c.paySettingsView(note))
}

func (c *chat) cryptoOff() {
	if err := c.a.saveCrypto(cryptoSaved{}); err != nil {
		c.fail("crypto off", err)
		return
	}
	c.show(c.paySettingsView(t(c.lang, "crypto_off_done")))
}

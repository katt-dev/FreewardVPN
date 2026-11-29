package main

import (
	"encoding/json"
	"log"
	"os"
	"regexp"
	"strings"
)

// The owner connects YooMoney from the phone, as with @CryptoBot: the wallet
// number and the notification secret go to the bot in one message, which is
// deleted at once. They are kept in the data folder, readable only by the
// bot, and win over FREEWARD_YOOMONEY_* in /etc/freeward.env.

type yooMoneySaved struct {
	Wallet string `json:"wallet"`
	Secret string `json:"secret"`
}

func (a *App) yooMoneyPath() string { return a.cfg.DataDir + "/yoomoney.json" }

func (a *App) loadYooMoney() {
	data, err := os.ReadFile(a.yooMoneyPath())
	if err != nil {
		return
	}
	var saved yooMoneySaved
	if err := json.Unmarshal(data, &saved); err != nil {
		log.Printf("yoomoney settings: %v", err)
		return
	}
	a.cfg.SetYooMoney(saved.Wallet, saved.Secret)
}

// yooMoneyNotify is where YooMoney sends its "money came" notices.
func (a *App) yooMoneyNotify() string { return a.cfg.PublicURL + "/yoomoney/notify" }

// A wallet number is 41001 and some ten more digits; the secret YooMoney
// shows is a long string without spaces.
var (
	yooWalletShape = regexp.MustCompile(`^41\d{9,18}$`)
	yooSecretShape = regexp.MustCompile(`^\S{12,128}$`)
)

func parseYooMoney(text string) (yooMoneySaved, bool) {
	fields := strings.Fields(text)
	if len(fields) != 2 {
		return yooMoneySaved{}, false
	}
	wallet, secret := fields[0], fields[1]
	if yooSecretShape.MatchString(wallet) && yooWalletShape.MatchString(secret) {
		wallet, secret = secret, wallet // sent the other way round
	}
	if !yooWalletShape.MatchString(wallet) || !yooSecretShape.MatchString(secret) {
		return yooMoneySaved{}, false
	}
	return yooMoneySaved{Wallet: wallet, Secret: secret}, true
}

func (c *chat) askYooMoney() {
	c.a.ymWait.Store(c.id, true)
	notify := c.a.yooMoneyNotify()
	c.show(view{"status", t(c.lang, "ym_ask", notify), keyboard(
		row(copyText(plain(c.lang, "btn_ym_copy"), notify, "copy")),
		row(link(plain(c.lang, "btn_ym_settings"), "https://yoomoney.ru/transfer/myservices/http-notification", "settings")),
		row(c.back("srv_pay")),
	)})
}

// onYooMoney saves what the owner sent and turns card payments on at once.
// The message holding the secret is deleted by onMessage straight after.
func (c *chat) onYooMoney(text string) {
	saved, ok := parseYooMoney(text)
	if !ok {
		c.a.ymWait.Store(c.id, true)
		c.show(view{"status", t(c.lang, "ym_bad"), keyboard(row(c.back("srv_pay")))})
		return
	}
	if err := writeJSON(c.a.yooMoneyPath(), saved); err != nil {
		c.fail("save yoomoney", err)
		return
	}
	c.a.cfg.SetYooMoney(saved.Wallet, saved.Secret)
	c.show(c.paySettingsView(t(c.lang, "ym_on_done")))
}

func (c *chat) yooMoneyOff() {
	if err := writeJSON(c.a.yooMoneyPath(), yooMoneySaved{}); err != nil {
		c.fail("yoomoney off", err)
		return
	}
	c.a.cfg.SetYooMoney("", "")
	c.show(c.paySettingsView(t(c.lang, "ym_off_done")))
}

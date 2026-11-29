package main

import (
	"time"

	"github.com/go-telegram/bot/models"
)

type button = models.InlineKeyboardButton

func keyboard(rows ...[]button) *models.InlineKeyboardMarkup {
	kept := make([][]button, 0, len(rows))
	for _, row := range rows {
		if len(row) > 0 {
			kept = append(kept, row)
		}
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: kept}
}

func row(buttons ...button) []button { return buttons }

// action is a button that calls back into the bot.
func action(text, data, icon string) button {
	return button{Text: text, CallbackData: data, IconCustomEmojiID: Emoji[icon]}
}

// link is a button that opens an address.
func link(text, url, icon string) button {
	return button{Text: text, URL: url, IconCustomEmojiID: Emoji[icon]}
}

// styled colours a button for the one action a screen is really about.
func styled(b button, style string) button {
	b.Style = style
	return b
}

// webApp opens the Mini App. It stays optional because Telegram accepts only
// https addresses, and there is no address until a domain exists.
func webApp(text, url, icon string) button {
	return button{Text: text, WebApp: &models.WebAppInfo{URL: url}, IconCustomEmojiID: Emoji[icon]}
}

// copyText puts text on the clipboard with one tap, no selecting required.
func copyText(text, value, icon string) button {
	return button{Text: text, CopyText: &models.CopyTextButton{Text: value}, IconCustomEmojiID: Emoji[icon]}
}

// tierLook is how each tier appears on buttons.
var tierLook = [tierCount]struct{ icon, style string }{
	LITE:  {"tag", ""},
	CORE:  {"star", "success"},
	WARD:  {"hourglass", ""},
	TOTAL: {"logo", "primary"},
}

func tierButton(t TierType, text, data string) button {
	return styled(action(text, data, tierLook[t].icon), tierLook[t].style)
}

func (c *chat) back(data string) button {
	return action(plain(c.lang, "btn_back"), data, "arrow_left")
}

// renewSoon is when the main screen starts offering renewal first.
const renewSoon = 72 * time.Hour

// mainKeyboard shows only what fits this person right now, with one obvious
// first button. Everything else sits in a few sections named for what people
// come looking for, so nothing has to be hunted for.
func (c *chat) mainKeyboard(rec UserRecord) *models.InlineKeyboardMarkup {
	l := c.lang
	help := action(plain(l, "btn_help"), "help", "support")
	settings := action(plain(l, "btn_settings"), "settings", "settings")
	now := time.Now()
	switch {
	case rec.Active(now):
		var urgent, renew []button
		if !rec.Lifetime() {
			renew = row(action(plain(l, "btn_renew_now"), "renew", "refresh"))
			if time.UnixMilli(rec.ExpiresMs).Sub(now) < renewSoon {
				urgent, renew = row(styled(renew[0], "danger")), nil
			}
		}
		return keyboard(urgent,
			row(styled(action(plain(l, "btn_connect"), "connect", "power"), "success")),
			renew,
			row(action(plain(l, "btn_sub"), "sub", "calendar"), action(plain(l, "btn_devices"), "dev", "devices")),
			row(action(plain(l, "btn_friends"), "ref", "users"), help),
			row(settings),
			c.ownerRow(),
		)
	case rec.Paused():
		return keyboard(
			row(styled(action(plain(l, "btn_resume"), "resume", "power"), "success")),
			row(help, settings),
			c.ownerRow(),
		)
	case rec.TrialUsed || len(rec.Devices) > 0:
		return keyboard(
			row(styled(action(plain(l, "btn_renew_now"), "renew", "refresh"), "success")),
			row(help, settings),
			c.ownerRow(),
		)
	}
	return keyboard(
		row(styled(action(plain(l, "btn_connect"), "connect", "power"), "success")),
		row(help, settings),
		c.ownerRow(),
	)
}

// ownerRow is seen by one account only.
func (c *chat) ownerRow() []button {
	if !c.owner() || c.a.cfg.PublicURL == "" {
		return nil
	}
	return row(action(plain(c.lang, "btn_servers"), "srv", "server"))
}

func (c *chat) appRow() []button {
	if c.a.cfg.PublicURL == "" {
		return nil
	}
	return row(webApp(plain(c.lang, "btn_app"), languageURL(c.a.cfg.PublicURL+"/app/", c.lang), "phone"))
}

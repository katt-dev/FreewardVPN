package main

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

//go:embed media
var mediaFiles embed.FS

var moscow = time.FixedZone("MSK", 3*60*60)

// view is one screen: a banner, a caption and buttons.
type view struct {
	photo string
	text  string
	kb    *models.InlineKeyboardMarkup
}

// chat is one conversation with one person. Screens are built on it, so every
// function already knows who is asking and in which language.
type chat struct {
	a     *App
	ctx   context.Context
	id    int64
	lang  string
	msgID int // the message to redraw; zero sends a new one

	image []byte // replaces the banner of the next screen, for generated pictures
}

func (a *App) chatFor(ctx context.Context, id int64) *chat {
	return &chat{a: a, ctx: ctx, id: id, lang: a.langOf(id)}
}

func mediaPath(lang, name string) string { return "media/" + lang + "/" + name + ".png" }

// show draws a screen. The whole chat lives in one message: a screen edits it,
// and only when that is impossible, or when c.msgID is zero because the person
// must get a notification, a new message takes its place and the old one goes.
func (c *chat) show(v view) {
	if appOnly(c.id) {
		return // lives in the phone app, which has no chat
	}
	path := mediaPath(c.lang, v.photo)
	if c.msgID != 0 {
		if err := c.edit(path, v); err == nil {
			c.remember(c.msgID)
			return
		}
	}
	input := c.a.photoInput(path)
	if c.image != nil {
		input = &models.InputFileUpload{Filename: "freeward.png", Data: bytes.NewReader(c.image)}
	}
	msg, err := c.a.bot.SendPhoto(c.ctx, &bot.SendPhotoParams{
		ChatID:      c.id,
		Photo:       input,
		Caption:     v.text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: v.kb,
	})
	if err != nil {
		log.Printf("send photo: %v", err)
		c.say(v.text, v.kb)
		return
	}
	if c.image == nil {
		c.a.rememberPhoto(path, msg)
	}
	c.msgID = msg.ID
	c.remember(msg.ID)
}

// remember makes this message the chat's only menu and removes the previous one.
func (c *chat) remember(id int) {
	rec, _ := c.a.users.Get(c.id)
	if rec.MenuMsg == id {
		return
	}
	if rec.MenuMsg != 0 {
		c.delete(rec.MenuMsg)
	}
	if _, err := c.a.users.Update(c.id, func(r *UserRecord) error {
		r.MenuMsg = id
		return nil
	}); err != nil {
		log.Printf("remember menu of %d: %v", c.id, err)
	}
}

// delete removes a message. Telegram refuses after 48 hours, which is harmless:
// the screen has moved on either way.
func (c *chat) delete(id int) {
	if _, err := c.a.bot.DeleteMessage(c.ctx, &bot.DeleteMessageParams{ChatID: c.id, MessageID: id}); err != nil {
		log.Printf("delete message: %v", err)
	}
}

func (c *chat) edit(path string, v view) error {
	media := &models.InputMediaPhoto{Caption: v.text, ParseMode: models.ParseModeHTML}
	if id, ok := c.a.photos.Load(path); ok && c.image == nil {
		media.Media = id
	} else if c.image != nil {
		media.Media = "attach://freeward.png"
		media.MediaAttachment = bytes.NewReader(c.image)
	} else {
		data, err := mediaFiles.ReadFile(path)
		if err != nil {
			return err
		}
		media.Media = "attach://banner.png"
		media.MediaAttachment = bytes.NewReader(data)
	}
	msg, err := c.a.bot.EditMessageMedia(c.ctx, &bot.EditMessageMediaParams{
		ChatID: c.id, MessageID: c.msgID, Media: media, ReplyMarkup: v.kb,
	})
	if err != nil {
		if strings.Contains(err.Error(), "message is not modified") {
			return nil
		}
		return err
	}
	if c.image == nil {
		c.a.rememberPhoto(path, msg)
	}
	return nil
}

// photoInput prefers Telegram's file id: a banner is uploaded once and then
// reused, which makes every later screen open instantly.
func (a *App) photoInput(path string) models.InputFile {
	if id, ok := a.photos.Load(path); ok {
		return &models.InputFileString{Data: id}
	}
	data, err := mediaFiles.ReadFile(path)
	if err != nil {
		log.Printf("banner %s: %v", path, err)
		return &models.InputFileString{}
	}
	return &models.InputFileUpload{Filename: "banner.png", Data: bytes.NewReader(data)}
}

func (a *App) rememberPhoto(path string, msg *models.Message) {
	if msg != nil && len(msg.Photo) > 0 {
		a.photos.Store(path, msg.Photo[len(msg.Photo)-1].FileID)
	}
}

// say sends a plain text message.
func (c *chat) say(text string, kb *models.InlineKeyboardMarkup) {
	if appOnly(c.id) {
		return
	}
	params := &bot.SendMessageParams{ChatID: c.id, Text: text, ParseMode: models.ParseModeHTML}
	if kb != nil {
		params.ReplyMarkup = kb
	}
	if _, err := c.a.bot.SendMessage(c.ctx, params); err != nil {
		log.Printf("send message to %d: %v", c.id, err)
		// Telegram refused the markup. Plain words still beat silence.
		params.Text, params.ParseMode = emojiFree(text), ""
		if _, err := c.a.bot.SendMessage(c.ctx, params); err != nil {
			log.Printf("send plain message to %d: %v", c.id, err)
		}
	}
}

// fail tells the person something broke and keeps the reason in the log. It
// never shows the error itself, which could reveal server details.
func (c *chat) fail(where string, err error) {
	log.Printf("%s for %d: %v", where, c.id, err)
	c.show(view{"help", t(c.lang, "error"), keyboard(row(c.back("menu")))})
}

// notify tells someone about an event outside any conversation. A new message
// replaces the menu: an edit would change the chat without a notification.
func (a *App) notify(id int64, key string, args ...any) {
	c := a.chatFor(context.Background(), id)
	c.show(view{"main", t(c.lang, key, args...), keyboard(row(action(plain(c.lang, "btn_menu"), "menu", "home")))})
}

// giftCard sends the picture a friend can scan, with a button to pass it on.
func (a *App) giftCard(id int64, address, key string, args ...any) {
	c := a.chatFor(context.Background(), id)
	data, err := renderQR(address, c.lang, qrGift)
	if err != nil {
		log.Printf("gift card: %v", err)
	}
	c.image = data
	c.show(view{"main", t(c.lang, key, args...), keyboard(
		row(styled(link(plain(c.lang, "btn_share"), shareURL(address, plain(c.lang, "gift_share")), "send"), "success")),
		row(action(plain(c.lang, "btn_menu"), "menu", "home")),
	)})
	c.image = nil
}

// alert tells the owner about something that needs attention.
func (a *App) alert(text string) {
	if a.cfg.AdminID == 0 || a.bot == nil {
		log.Println(text)
		return
	}
	if _, err := a.bot.SendMessage(context.Background(), &bot.SendMessageParams{ChatID: a.cfg.AdminID, Text: text}); err != nil {
		log.Printf("alert: %v", err)
	}
}

// alertHTML tells the owner something with formatting.
func (a *App) alertHTML(text string) {
	if a.cfg.AdminID == 0 || a.bot == nil {
		log.Println(text)
		return
	}
	if _, err := a.bot.SendMessage(context.Background(), &bot.SendMessageParams{
		ChatID: a.cfg.AdminID, Text: text, ParseMode: models.ParseModeHTML,
	}); err != nil {
		log.Printf("alert: %v", err)
	}
}

func date(ms int64) string { return time.UnixMilli(ms).In(moscow).Format("02.01.2006 15:04") }

// shortDate fits on a button next to a name and a price.
func shortDate(ms int64) string { return time.UnixMilli(ms).In(moscow).Format("02.01.06") }

// expiryText is one sentence about when a subscription ends.
func (a *App) expiryText(rec UserRecord, lang string) trusted {
	if rec.Paused() {
		return trusted(t(lang, "until_paused", pausedTime(rec, lang)))
	}
	if rec.Lifetime() {
		return trusted(t(lang, "until_ever"))
	}
	return trusted(t(lang, "until", date(rec.ExpiresMs)))
}

func pausedTime(rec UserRecord, lang string) string {
	if rec.PausedLifetime {
		return plain(lang, "paused_lifetime")
	}
	return span(max(int(time.Duration(rec.PausedLeftMs)*time.Millisecond/time.Hour), 1), lang)
}

// span turns hours into words: 12 ч, 3 дня, 6 мес.
func span(hours int, lang string) string {
	type unit struct{ one, few, many string }
	units := map[string][3]unit{
		"ru": {
			{"месяц", "месяца", "месяцев"},
			{"день", "дня", "дней"},
			{"час", "часа", "часов"},
		},
		"en": {
			{"month", "months", "months"},
			{"day", "days", "days"},
			{"hour", "hours", "hours"},
		},
	}
	names, ok := units[lang]
	if !ok {
		names = units["en"]
	}
	n, u := hours, names[2]
	switch {
	case hours >= 720:
		n, u = hours/720, names[0]
	case hours >= 24:
		n, u = hours/24, names[1]
	}
	return fmt.Sprintf("%d %s", n, plural(n, u.one, u.few, u.many))
}

// plural picks the Russian word form; English passes its two forms through.
func plural(n int, one, few, many string) string {
	tens, ones := n%100, n%10
	switch {
	case tens >= 11 && tens <= 14:
		return many
	case ones == 1:
		return one
	case ones >= 2 && ones <= 4:
		return few
	}
	return many
}

// statusLine is the single line about the subscription on the main screen.
func (c *chat) statusLine(rec UserRecord) string {
	switch {
	case rec.Paused():
		return t(c.lang, "status_paused")
	case rec.Lifetime():
		return t(c.lang, "status_ever", c.a.cfg.LifetimeName)
	case rec.Active(time.Now()):
		return t(c.lang, "status_on", date(rec.ExpiresMs))
	case len(rec.Devices) > 0:
		return t(c.lang, "status_gone")
	}
	return t(c.lang, "status_off")
}

func (c *chat) mainView() view {
	rec, _ := c.a.users.Get(c.id)
	return view{"main", t(c.lang, "more_title") + "\n\n" + c.statusLine(rec), c.mainKeyboard(rec)}
}

// keyView puts the key one tap from the main menu.
func (c *chat) keyView() view {
	l := c.lang
	rec, _ := c.a.users.Get(c.id)
	d, ok := pickDevice(rec, "")
	if !ok || !rec.Active(time.Now()) {
		return c.mainView()
	}
	key := c.a.subLink(d)
	return view{"connect", t(l, "key_title", key), keyboard(
		row(styled(copyText(plain(l, "btn_key_copy"), key, "copy"), "success")),
		row(action(plain(l, "btn_qr"), "qr", "qr")),
		row(c.back("connect")),
	)}
}

func (c *chat) subView() view {
	rec, _ := c.a.users.Get(c.id)
	lines := []string{t(c.lang, "sub_title")}
	var primary []button
	var pause []button
	switch {
	case rec.Paused():
		lines = append(lines, t(c.lang, "sub_paused"), t(c.lang, "sub_left", pausedTime(rec, c.lang)))
		primary = row(styled(action(plain(c.lang, "btn_resume"), "resume", "power"), "success"))
	case rec.Lifetime():
		lines = append(lines, t(c.lang, "sub_active"), t(c.lang, "sub_forever", c.a.cfg.LifetimeName))
	case rec.Active(time.Now()):
		left := max(time.Until(time.UnixMilli(rec.ExpiresMs)).Hours(), 1)
		lines = append(lines, t(c.lang, "sub_active"),
			t(c.lang, "sub_until", date(rec.ExpiresMs)),
			t(c.lang, "sub_left", span(int(left), c.lang)))
		primary = row(styled(action(plain(c.lang, "btn_renew_now"), "renew", "refresh"), "success"))
		pause = row(action(plain(c.lang, "btn_pause"), "pause", "clock"))
	default:
		lines = append(lines, t(c.lang, "sub_inactive"), t(c.lang, "sub_hint"))
		primary = row(styled(action(plain(c.lang, "btn_subscribe"), "build:b", "card"), "success"))
	}
	if rec.Active(time.Now()) {
		lines = append(lines, t(c.lang, "sub_plan", c.planWords(rec)),
			t(c.lang, "sub_devices", len(rec.Devices), c.a.maxDevices(rec)))
	}
	if rec.Balance > 0 {
		lines = append(lines, t(c.lang, "sub_balance", rec.Balance))
	}
	var devices []button
	if len(rec.Devices) > 0 {
		devices = row(action(plain(c.lang, "btn_devices"), "dev", "devices"))
	}
	return view{"subscription", strings.Join(lines, "\n"), keyboard(primary, devices, pause, row(c.back("menu")))}
}

// amount writes a count with its word in the right form: 3 устройства.
func amount(lang string, n int, word string) string {
	forms := strings.Split(tpl(lang, "word_"+word), "|")
	return fmt.Sprintf("%d %s", n, plural(n, forms[0], forms[1], forms[2]))
}

// surcharge writes what an option adds to the monthly price.
func surcharge(lang string, rub int) string {
	if rub == 0 {
		return plain(lang, "opt_free")
	}
	return plain(lang, "opt_add", rub)
}

// planWords says what a subscription includes, in words anyone can read.
func (c *chat) planWords(rec UserRecord) string {
	if rec.Lifetime() {
		return c.a.cfg.LifetimeName
	}
	plan := planOf(rec)
	return amount(c.lang, c.a.cfg.Tiers[plan.Users].Users, "device") + ", " +
		amount(c.lang, c.a.fleet.Count(plan.Servers), "server")
}

// connectView starts the simple path: pick a device, follow three steps.
func (c *chat) connectView(slot string) view {
	suffix := ""
	if slot != "" {
		suffix = ":" + slot
	}
	l := c.lang
	return view{"connect", t(l, "connect_title"), keyboard(
		row(action(plain(l, "device_word_ios"), "os:ios"+suffix, "phone"),
			action(plain(l, "device_word_android"), "os:android"+suffix, "phone")),
		row(action(plain(l, "device_word_windows"), "os:windows"+suffix, "laptop"),
			action(plain(l, "device_word_mac"), "os:mac"+suffix, "laptop")),
		row(action(plain(l, "btn_tv"), "tv"+suffix, "tv")),
		row(action(plain(l, "connect_other"), "qr"+suffix, "qr")),
		row(action(plain(l, "btn_key"), "key", "key")),
		row(c.back("menu")),
	)}
}

// Happ download addresses, as published by its authors.
var appLinks = map[string]map[string]string{
	// No country in the address: the App Store opens it in the person's own
	// region. Happ is gone from the Russian store (checked through Apple's
	// lookup on 2026-11-16) but stays in others, Kazakhstan among them.
	"ios":     {"en": "https://apps.apple.com/app/id6504287215"},
	"android": {"en": "https://play.google.com/store/apps/details?id=com.happproxy"},
	"windows": {"en": "https://github.com/Happ-proxy/happ-desktop/releases/latest/download/setup-Happ.x64.exe"},
	"mac":     {"en": "https://github.com/Happ-proxy/happ-desktop/releases/latest/download/Happ.macOS.universal.dmg"},
}

func appLink(system, lang string) string {
	return cmpOr(appLinks[system][lang], appLinks[system]["en"])
}

// pickDevice chooses which key to set up: the named slot, or the first device
// that has never connected, because that is the one someone is setting up now.
func pickDevice(rec UserRecord, slot string) (Device, bool) {
	if d, ok := rec.Device(slot); ok {
		return d, true
	}
	for _, d := range rec.Devices {
		if d.FirstSeenMs == 0 {
			return d, true
		}
	}
	if len(rec.Devices) > 0 {
		return rec.Devices[0], true
	}
	return Device{}, false
}

// stepsView is the three step guide. With a domain the second step is one tap;
// without one, Telegram's copy button still saves selecting a long link.
func (c *chat) stepsView(system, slot string) (view, bool) {
	rec, _ := c.a.users.Get(c.id)
	d, ok := pickDevice(rec, slot)
	if _, known := appLinks[system]; !ok || !known {
		return view{}, false
	}
	l := c.lang
	title := plain(l, "device_word_"+system)
	download := styled(link(plain(l, "btn_download"), appLink(system, l), "download"), "primary")
	if connect := c.a.connectURL(d); connect != "" {
		return view{"connect", t(l, "steps_auto", title), keyboard(
			row(download),
			row(styled(link(plain(l, "btn_oneclick"), connect, "power"), "success")),
			row(c.back("connect")),
		)}, true
	}
	return view{"connect", t(l, "steps_copy", title), keyboard(
		row(download),
		row(styled(copyText(plain(l, "btn_copy"), c.a.subLink(d), "copy"), "success")),
		row(c.back("connect")),
	)}, true
}

// buildView walks through the plan one question at a time. All choices so far
// travel inside the button data, so two people can build at once without
// sharing any state, and Back is simply the same screen with one letter less.
func (c *chat) buildView(mode, picked string) view {
	l, cfg := c.lang, c.a.cfg
	title := t(l, "build_title")
	if mode == "g" {
		title = t(l, "gift_title")
	}
	field := planField(len(picked))
	var rows [][]button
	if rec, _ := c.a.users.Get(c.id); field == fieldDuration && mode == "b" && !rec.TrialUsed && len(rec.Devices) == 0 {
		rows = append(rows, row(action(plain(l, "btn_trial", span(cfg.TrialHours, l)), "trial", "gift")))
	}
	rows = append(rows, c.tierRows(field, func(t TierType) string {
		return "build:" + mode + ":" + picked + t.Letter()
	})...)
	back := "build:" + mode
	switch field {
	case fieldDuration:
		back = map[string]string{"b": "menu", "g": "ref"}[mode]
	case fieldServers:
		back += ":" + picked[:1]
	}
	rows = append(rows, row(c.back(back)))
	return view{fieldScreens[field].photo, title + t(l, fieldScreens[field].step), keyboard(rows...)}
}

// renewView answers what people want to know before paying again: what each
// term gives them and what happens to the days they still have. The plan stays
// as it is, so renewing takes two taps, and changing it is one button away.
func (c *chat) renewView() view {
	l, cfg := c.lang, c.a.cfg
	rec, _ := c.a.users.Get(c.id)
	if rec.Lifetime() || rec.PausedLifetime {
		return c.subView()
	}
	text := t(l, "renew_title") + t(l, "renew_plan", c.planWords(rec))
	if rec.Paused() {
		text += t(l, "renew_paused", pausedTime(rec, l))
	} else if left := paidLeft(rec, time.Now()); left > 0 {
		text += t(l, "renew_left", span(max(int(left.Hours()), 1), l), date(extendedUntil(rec, 0)))
	} else {
		text += t(l, "renew_over")
	}
	plan := planOf(rec)
	plan.Servers = c.a.fleet.FitServers(plan.Servers)
	var rows [][]button
	for term := range tierCount {
		plan.Duration = term
		price := cfg.Price(plan)
		label := plain(l, "opt_renew_paused", term.Name(), cfg.Months(plan), price)
		if !rec.Paused() {
			until := extendedUntil(rec, c.a.paidLength(rec, plan, price-rec.Balance))
			label = plain(l, "opt_renew", term.Name(), cfg.Months(plan), shortDate(until), price)
		}
		rows = append(rows, row(tierButton(term, label, "build:b:"+plan.Code())))
	}
	rows = append(rows, row(action(plain(l, "btn_change"), "build:b", "card")), row(c.back("menu")))
	return view{"subscription", text, keyboard(rows...)}
}

// planField is one of the three choices that make up a plan, numbered in the
// order its letters appear in the plan code.
type planField int

const (
	fieldDuration planField = iota
	fieldUsers
	fieldServers
)

var fieldScreens = [...]struct{ photo, step, button, icon string }{
	fieldDuration: {"duration", "step_dur", "btn_edit_dur", "clock"},
	fieldUsers:    {"devices", "step_users", "btn_edit_users", "devices"},
	fieldServers:  {"servers", "step_servers", "btn_edit_servers", "server"},
}

// tierRows lists the options of one choice. Where each button leads is up to
// the caller, so building a plan and changing one part of it share this list.
func (c *chat) tierRows(field planField, target func(TierType) string) [][]button {
	l, cfg := c.lang, c.a.cfg
	var rows [][]button
	switch field {
	case fieldDuration:
		for t := range tierCount {
			spec := cfg.Tiers[t]
			rows = append(rows, row(tierButton(t, plain(l, "opt_dur", t.Name(), span(spec.Hours, l), spec.DurationPrice), target(t))))
		}
	case fieldUsers:
		for t := range tierCount {
			spec := cfg.Tiers[t]
			rows = append(rows, row(tierButton(t, plain(l, "opt_line", t.Name(), amount(l, spec.Users, "device"), surcharge(l, spec.UsersPrice)), target(t))))
		}
	case fieldServers:
		for _, t := range c.a.fleet.ServerTiers() {
			rows = append(rows, row(tierButton(t, plain(l, "opt_line", t.Name(), amount(l, c.a.fleet.Count(t), "server"), surcharge(l, cfg.Tiers[t].ServersPrice)), target(t))))
		}
	}
	return rows
}

// changeView replaces one letter of a plan and returns to the price screen, so
// someone renewing can adjust a single thing without building it all again.
func (c *chat) changeView(mode string, plan Plan, field planField) view {
	code := plan.Code()
	rows := c.tierRows(field, func(t TierType) string {
		return "build:" + mode + ":" + code[:field] + t.Letter() + code[field+1:]
	})
	rows = append(rows, row(c.back("build:"+mode+":"+code)))
	return view{fieldScreens[field].photo, t(c.lang, "change_title") + t(c.lang, fieldScreens[field].step), keyboard(rows...)}
}

// checkoutView shows the final price. The server recomputes it from the plan
// code, so a forged button cannot change what is charged.
func (c *chat) checkoutView(mode string, plan Plan) view {
	l, cfg := c.lang, c.a.cfg
	rec, _ := c.a.users.Get(c.id)
	price := cfg.Price(plan)
	spec := cfg.Tiers[plan.Users]
	text := t(l, "check_title") + t(l, "check_lines",
		span(cfg.Tiers[plan.Duration].Hours, l), spec.Users, c.a.fleet.Count(plan.Servers), price, cfg.MonthlyPrice(plan))

	balance := min(rec.Balance, price)
	due := price - balance
	if balance > 0 {
		text += t(l, "check_balance", balance, due)
	}
	if mode == "b" && !rec.Lifetime() {
		text += c.checkUntil(rec, plan, due)
	}
	platega := cfg.plategaAvailable(c.id, due)
	rubOff := due > 0 && !cfg.SBPEnabled() && !cfg.CardEnabled() && !platega
	// Someone who cannot pay by card yet is offered the trial first: once the
	// VPN works for them, they come back to pay instead of leaving now.
	trial := rubOff && mode == "b" && !rec.TrialUsed && len(rec.Devices) == 0
	if rubOff {
		text += t(l, "check_rub_soon")
		if trial {
			text += t(l, "check_rub_trial", span(cfg.TrialHours, l))
		}
		if rec.WaitRub {
			text += t(l, "check_rub_wait")
		}
	}
	if cfg.PublicURL != "" {
		text += t(l, "check_terms", c.a.termsURL(), c.a.privacyURL())
	}
	if due > PaymentMaxRub {
		text += t(l, "pay_over_limit", PaymentMaxRub)
	}
	code := mode + ":" + plan.Code()
	var pay [][]button
	if due > PaymentMaxRub {
		// A single payment above the provider's limit is never offered;
		// support can arrange a longer term by hand.
		pay = append(pay, row(styled(link(plain(l, "btn_support"), "https://t.me/"+cfg.Support, "support"), "success")))
	} else if due == 0 {
		pay = append(pay, row(styled(action(plain(l, "btn_free"), "pay:free:"+code, "wallet"), "success")))
	} else {
		if trial {
			pay = append(pay, row(styled(action(plain(l, "btn_trial", span(cfg.TrialHours, l)), "trial", "gift"), "success")))
		}
		if cfg.SBPEnabled() || cfg.CardEnabled() || platega {
			pay = append(pay, row(action(plain(l, "btn_stars", cfg.Stars(due)), "pay:stars:"+code, "star")))
		} else {
			pay = append(pay, row(styled(action(plain(l, "btn_stars", cfg.Stars(due)), "pay:stars:"+code, "star"), "success")))
		}
		if cfg.SBPEnabled() {
			pay = append(pay, row(styled(action(plain(l, "btn_sbp", due), "pay:sbp:"+code, "card"), "success")))
		}
		if cfg.CardEnabled() {
			pay = append(pay, row(action(plain(l, "btn_card", due), "pay:card:"+code, "card")))
		}
		if platega {
			button := action(plain(l, "btn_platega", due), "pay:platega:"+code, "card")
			if !cfg.SBPEnabled() && !cfg.CardEnabled() {
				button = styled(button, "success")
			}
			pay = append(pay, row(button))
		}
		if cfg.CryptoEnabled() {
			pay = append(pay, row(action(plain(l, "btn_crypto", due), "pay:crypto:"+code, "coins")))
		}
		if rubOff && !rec.WaitRub {
			pay = append(pay, row(action(plain(l, "btn_rub_wait"), "rub_wait:"+code, "bell")))
		}
	}
	pay = append(pay, row(c.changeButton(code, fieldDuration)), row(c.changeButton(code, fieldUsers)))
	if len(c.a.fleet.ServerTiers()) > 1 {
		pay = append(pay, row(c.changeButton(code, fieldServers)))
	}
	back := "menu"
	if mode == "b" && len(rec.Devices) > 0 {
		back = "renew"
	}
	pay = append(pay, row(c.back(back)))
	return view{"checkout", text, keyboard(pay...)}
}

// checkUntil says on the price screen how the new term joins the days left.
func (c *chat) checkUntil(rec UserRecord, plan Plan, due int) string {
	l := c.lang
	if rec.Paused() {
		return t(l, "check_paused")
	}
	until := date(extendedUntil(rec, c.a.paidLength(rec, plan, due)))
	left := paidLeft(rec, time.Now())
	if left <= 0 {
		return t(l, "check_until", until)
	}
	text := t(l, "check_stack", span(max(int(left.Hours()), 1), l), until)
	if now := planOf(rec); now.Users != plan.Users || now.Servers != plan.Servers {
		text += t(l, "check_replan")
	}
	return text
}

func (c *chat) changeButton(code string, field planField) button {
	screen := fieldScreens[field]
	return action(plain(c.lang, screen.button), fmt.Sprintf("change:%s:%d", code, field), screen.icon)
}

func (c *chat) inviteView() view {
	l, cfg := c.lang, c.a.cfg
	rec, _ := c.a.users.Get(c.id)
	ref := c.a.refLink(c.id)
	text := t(l, "invite_title", ref, cfg.RefBonusDays, cfg.RefPercent, cfg.RefMaxRub, rec.RefCount, rec.RefEarned, rec.Balance) +
		t(l, "invite_levels", rec.RefFriends)
	return view{"invite", text, keyboard(
		row(styled(link(plain(l, "btn_share"), shareURL(ref, plain(l, "share_text")), "send"), "success")),
		row(action(plain(l, "btn_ref_qr"), "ref_qr", "qr"), copyText(plain(l, "btn_ref_copy"), ref, "copy")),
		row(action(plain(l, "btn_gift"), "build:g", "gift")),
		row(c.back("menu")),
	)}
}

func (c *chat) devicesView() view {
	l := c.lang
	rec, _ := c.a.users.Get(c.id)
	if len(rec.Devices) == 0 {
		return view{"devices", t(l, "devices_none"), keyboard(
			row(styled(action(plain(l, "btn_connect"), "connect", "power"), "success")),
			row(c.back("menu")),
		)}
	}
	online, last := c.a.fleet.Presence()
	lines := []string{t(l, "devices_title", len(rec.Devices), c.a.maxDevices(rec))}
	var rows [][]button
	for _, d := range rec.Devices {
		name := c.deviceLabel(d)
		lines = append(lines, t(l, "device_line", name, trusted(c.deviceState(d, online, last))))
		rows = append(rows, row(action(name, "dev_card:"+d.Slot, "phone")))
	}
	lines = append(lines, t(l, "devices_hint"))
	if len(rec.Devices) < c.a.maxDevices(rec) {
		rows = append(rows, row(styled(action(plain(l, "btn_add"), "dev_add", "plus"), "success")))
	}
	rows = append(rows, row(action(plain(l, "btn_refresh"), "dev", "refresh"), c.back("menu")))
	return view{"devices", strings.Join(lines, "\n"), keyboard(rows...)}
}

// familyRow sends one device to someone close, who needs neither the bot nor
// any account: the link alone sets up their phone.
func (c *chat) familyRow(d Device) []button {
	address := c.a.familyURL(d)
	if address == "" {
		return nil
	}
	return row(link(plain(c.lang, "btn_send_family"), shareURL(address, plain(c.lang, "family_share")), "send"))
}

// deviceState says in a few words what a device is doing right now.
func (c *chat) deviceState(d Device, online map[string]bool, last map[string]int64) string {
	switch {
	case online[d.Email]:
		return t(c.lang, "device_online")
	case last[d.Email] > 0:
		return t(c.lang, "device_seen", time.UnixMilli(last[d.Email]).In(moscow).Format("02.01 15:04"))
	}
	return t(c.lang, "device_never")
}

// deviceView keeps each device's actions on its own screen, so a long list of
// devices stays one short column of names.
// deviceLabel keeps list buttons and their cards easy to match, even for twins.
func (c *chat) deviceLabel(d Device) string {
	return strings.TrimPrefix(d.Slot, "d") + ". " + c.deviceName(d)
}

func (c *chat) deviceView(slot string) view {
	l := c.lang
	rec, _ := c.a.users.Get(c.id)
	d, ok := rec.Device(slot)
	if !ok {
		return c.devicesView()
	}
	online, last := c.a.fleet.Presence()
	text := t(l, "device_title", c.deviceLabel(d), trusted(c.deviceState(d, online, last)))
	return view{"devices", text, keyboard(
		row(styled(action(plain(l, "btn_setup"), "os_pick:"+slot, "power"), "success")),
		row(action(plain(l, "btn_rename"), "dev_ren:"+slot, "edit")),
		c.familyRow(d),
		row(action(plain(l, "btn_device_access"), "dev_manage:"+slot, "settings")),
		row(c.back("dev")),
	)}
}

func (c *chat) deviceManageView(slot string) view {
	l := c.lang
	rec, _ := c.a.users.Get(c.id)
	d, ok := rec.Device(slot)
	if !ok {
		return c.devicesView()
	}
	online, last := c.a.fleet.Presence()
	text := t(l, "device_title", c.deviceLabel(d), trusted(c.deviceState(d, online, last))) + "\n\n" + t(l, "device_access_hint", c.deviceName(d))
	phones, kick := c.phoneLines(d)
	if phones != "" {
		text += "\n\n" + phones
	}
	rows := kick
	rows = append(rows,
		row(action(plain(l, "btn_reissue"), "dev_new:"+slot, "refresh")),
		row(styled(action(plain(l, "btn_off"), "dev_off:"+slot, "x"), "danger")),
		row(c.back("dev_card:"+slot)),
	)
	return view{"devices", text, keyboard(rows...)}
}

func (c *chat) deviceName(d Device) string {
	if d.Name != "" {
		return d.Name
	}
	return plain(c.lang, "device_n", strings.TrimPrefix(d.Slot, "d"))
}

// doctorView answers "why does it not work?" by looking instead of guessing,
// and offers the one next step that fits.
func (c *chat) doctorView() view {
	l := c.lang
	key := c.doctorKey()
	primary := styled(action(plain(l, "btn_reconnect"), "connect", "power"), "success")
	switch key {
	case "doctor_none":
		primary = styled(action(plain(l, "btn_connect"), "connect", "power"), "success")
	case "doctor_expired":
		primary = styled(action(plain(l, "btn_renew_now"), "renew", "refresh"), "success")
	case "doctor_paused":
		primary = styled(action(plain(l, "btn_resume"), "resume", "power"), "success")
	}
	support := link(plain(l, "btn_support"), "https://t.me/"+c.a.cfg.Support, "support")
	return view{"help", t(l, "doctor_title") + t(l, key), keyboard(row(primary), row(support), row(c.back("help")))}
}

// doctorKey finds the phrase that fits this person's situation.
func (c *chat) doctorKey() string {
	rec, _ := c.a.users.Get(c.id)
	switch {
	case len(rec.Devices) == 0:
		return "doctor_none"
	case rec.Paused():
		return "doctor_paused"
	case !rec.Active(time.Now()):
		return "doctor_expired"
	}
	healthy := false
	for _, s := range c.a.fleet.Health() {
		healthy = healthy || s.Up
	}
	if !healthy {
		return "doctor_servers"
	}
	online, _ := c.a.fleet.Presence()
	for _, d := range rec.Devices {
		if online[d.Email] {
			return "doctor_online"
		}
	}
	return "doctor_offline"
}

// helpView gathers everything for when something is wrong.
func (c *chat) helpView() view {
	l := c.lang
	return view{"help", t(l, "help_title"), keyboard(
		row(styled(action(plain(l, "btn_doctor"), "doctor", "wrench"), "success")),
		row(action(plain(l, "btn_howto"), "connect", "rocket")),
		row(link(plain(l, "btn_write_us"), "https://t.me/"+c.a.cfg.Support, "support")),
		row(action(plain(l, "btn_status"), "status", "server")),
		row(c.back("menu")),
	)}
}

// settingsView gathers everything about the service itself.
func (c *chat) settingsView() view {
	l, cfg := c.lang, c.a.cfg
	var channel, source, terms, privacy []button
	if cfg.ChannelURL != "" {
		channel = row(link(plain(l, "btn_channel"), cfg.ChannelURL, "megaphone"))
	}
	if cfg.SourceURL != "" {
		source = row(link(plain(l, "btn_source"), cfg.SourceURL, "code"))
	}
	if cfg.PublicURL != "" {
		terms = row(link(plain(l, "btn_terms"), languageURL(c.a.termsURL(), l), "book"))
		privacy = row(link(plain(l, "btn_privacy"), languageURL(c.a.privacyURL(), l), "lock"))
	}
	var receipts []button
	if c.a.npd.on() || len(c.a.npd.forUser(c.id)) > 0 {
		receipts = row(action(plain(l, "btn_receipts"), "receipts", "receipt"))
	}
	var forget []button
	if !c.owner() {
		forget = row(action(plain(l, "btn_forget"), "forget", "trash"))
	}
	return view{"about", t(l, "settings_title"), keyboard(
		row(action(plain(l, "btn_lang"), "lang", "globe")),
		c.appRow(),
		row(action(plain(l, "btn_why"), "why", "bulb")),
		receipts,
		channel, source, terms, privacy,
		forget,
		row(c.back("menu")),
	)}
}

func (c *chat) statusView() view {
	var page []button
	if c.a.cfg.PublicURL != "" {
		page = row(link(plain(c.lang, "btn_status_page"), languageURL(c.a.cfg.PublicURL+"/status", c.lang), "chart"))
	}
	lines := []string{t(c.lang, "status_title")}
	for _, s := range c.a.fleet.PublicHealth() {
		key := "server_up"
		if !s.Up {
			key = "server_down"
		}
		lines = append(lines, t(c.lang, key, s.Name(c.lang))+c.uptimeNote(s.Panel))
	}
	return view{"status", strings.Join(lines, "\n"), keyboard(
		page,
		row(action(plain(c.lang, "btn_refresh"), "status", "refresh"), c.back("help")),
	)}
}

// uptimeNote is how steadily a server worked over the last week.
func (c *chat) uptimeNote(p *PanelClient) string {
	if percent, known := c.a.fleet.Uptime(p, time.Now()); known {
		return t(c.lang, "server_week", uptimeShown(percent, c.lang))
	}
	return t(c.lang, "server_new")
}

func (c *chat) whyView() view {
	return view{"about", t(c.lang, "why_title"), keyboard(row(c.back("settings")))}
}

func (c *chat) supportView() view {
	return view{"help", t(c.lang, "support_text", c.a.cfg.Support), keyboard(
		row(styled(link(plain(c.lang, "btn_support"), "https://t.me/"+c.a.cfg.Support, "support"), "success")),
		row(c.back("menu")),
	)}
}

func (c *chat) langView() view {
	return view{"about", t(c.lang, "lang_title"), keyboard(
		row(action("🇷🇺 Русский", "lang:ru", ""), action("🇬🇧 English", "lang:en", "")),
		row(c.back("settings")),
	)}
}

// renderError hides panel details from people while keeping them in the log.
func renderError(err error) string {
	switch {
	case errors.Is(err, errGiftUsed):
		return "gift_used"
	case errors.Is(err, errGiftForOther):
		return "gift_other"
	}
	return "error"
}

// payerName is how the owner recognises who said they paid.
func payerName(u models.User) string {
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if u.Username != "" {
		name += " (@" + u.Username + ")"
	}
	return name
}

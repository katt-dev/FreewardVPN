package main

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const invoicePrefix = "order:"

// onUpdate sorts what Telegram sends. Payment questions have no message and
// must be answered within seconds, so they are handled first.
func (a *App) onUpdate(ctx context.Context, _ *bot.Bot, u *models.Update) {
	switch {
	case u.PreCheckoutQuery != nil:
		a.onPreCheckout(ctx, u.PreCheckoutQuery)
	case u.CallbackQuery != nil:
		a.onCallback(ctx, u.CallbackQuery)
	case u.Message != nil:
		a.onMessage(ctx, u.Message)
	case u.BusinessMessage != nil:
		a.onBusinessMessage(ctx, u.BusinessMessage)
	}
}

func (a *App) onMessage(ctx context.Context, m *models.Message) {
	if m.From == nil || m.Chat.Type != "private" {
		return
	}
	id := m.From.ID
	parts := strings.Fields(m.Text)
	a.ensureUser(id, m.From.Username, m.From.LanguageCode, a.referrerIn(parts), sourceIn(parts))
	c := a.chatFor(ctx, id)
	rec, _ := a.users.Get(id)
	c.msgID = rec.MenuMsg
	if len(parts) > 0 && c.owner() {
		if _, waiting := a.plategaWait.LoadAndDelete(id); waiting && !strings.HasPrefix(parts[0], "/") {
			c.delete(m.ID)
			c.onPlatega(m.Text)
			return
		}
	}
	defer c.delete(m.ID) // only the menu stays in the chat

	if m.SuccessfulPayment != nil {
		c.onPaid(m.SuccessfulPayment)
		return
	}
	if len(parts) == 0 {
		return
	}
	if slot, waiting := a.renames.LoadAndDelete(id); waiting && !strings.HasPrefix(parts[0], "/") {
		c.rename(slot.(string), m.Text)
		return
	}
	if token, waiting := a.loginWait.LoadAndDelete(id); waiting && !strings.HasPrefix(parts[0], "/") {
		c.onServerLogin(token.(string), m.Text)
		return
	}
	if _, waiting := a.cryptoWait.LoadAndDelete(id); waiting && c.owner() && !strings.HasPrefix(parts[0], "/") {
		c.onCryptoToken(m.Text)
		return
	}
	if _, waiting := a.npdWait.LoadAndDelete(id); waiting && c.owner() && !strings.HasPrefix(parts[0], "/") {
		c.onNpdLogin(m.Text)
		return
	}
	if _, waiting := a.ymWait.LoadAndDelete(id); waiting && c.owner() && !strings.HasPrefix(parts[0], "/") {
		c.onYooMoney(m.Text)
		return
	}
	if _, waiting := a.ykWait.LoadAndDelete(id); waiting && c.owner() && !strings.HasPrefix(parts[0], "/") {
		c.onYooKassa(m.Text)
		return
	}
	if _, waiting := a.supWait.LoadAndDelete(id); waiting && c.owner() && !strings.HasPrefix(parts[0], "/") {
		c.onSupAcc(m.Text)
		return
	}
	if index, waiting := a.ipWait.LoadAndDelete(id); waiting && !strings.HasPrefix(parts[0], "/") {
		c.onServerIP(index.(int), m.Text)
		return
	}
	if slot, waiting := a.tvWait.LoadAndDelete(id); waiting && !strings.HasPrefix(parts[0], "/") {
		c.onTVCode(slot.(string), m.Text)
		return
	}
	if draft, waiting := a.drafts.Load(id); waiting && draft == "" && !strings.HasPrefix(parts[0], "/") {
		c.onServerName(m.Text)
		return
	}
	switch parts[0] {
	case "/start":
		c.start(parts[1:])
	case "/support":
		c.show(c.supportView())
	case "/paysupport":
		c.show(view{"help", t(c.lang, "paysupport", a.cfg.Support), keyboard(row(c.back("menu")))})
	case "/info":
		c.show(c.settingsView())
	case "/id":
		c.say(strconv.FormatInt(id, 10), nil)
	default:
		if !c.admin(m, parts) {
			c.show(c.mainView())
		}
	}
}

// referrerIn reads a shared link. Links with a plain id are still out there.
func (a *App) referrerIn(parts []string) int64 {
	if len(parts) < 2 || parts[0] != "/start" {
		return 0
	}
	raw, found := strings.CutPrefix(parts[1], "ref_")
	if !found {
		return 0
	}
	if id, ok := a.users.FindRefCode(raw); ok {
		return id
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

func (c *chat) start(args []string) {
	rec, _ := c.a.users.Get(c.id)
	if !rec.startedBot() {
		if _, err := c.a.users.Update(c.id, func(r *UserRecord) error {
			started := true
			r.BotStarted = &started
			return nil
		}); err != nil {
			log.Printf("remember bot start: %v", err)
		}
	}
	if len(args) > 0 {
		if code, ok := strings.CutPrefix(args[0], "gift_"); ok {
			c.redeem(code)
			return
		}
		if code, ok := strings.CutPrefix(args[0], "app_"); ok {
			c.claimWaitingGift(rec.Username)
			c.askAppLogin(code)
			return
		}
		if order, ok := paidArg(args[0]); ok {
			c.claimWaitingGift(rec.Username)
			c.checkPaid(order)
			return
		}
	}
	if code, waiting := c.a.gifts.WaitingFor(rec.Username); waiting {
		c.redeem(code)
		return
	}
	c.show(c.mainView())
}

// A start link can have its own destination, so activate the waiting gift
// without replacing the screen the link opened.
func (c *chat) claimWaitingGift(username string) {
	if code, waiting := c.a.gifts.WaitingFor(username); waiting {
		if _, err := c.a.redeemGift(c.id, code); err != nil && !errors.Is(err, errGiftUsed) {
			log.Printf("activate waiting gift: %v", err)
		}
	}
}

func (c *chat) redeem(code string) {
	rec, err := c.a.redeemGift(c.id, code)
	if err != nil {
		if !errors.Is(err, errGiftUsed) && !errors.Is(err, errGiftForOther) {
			log.Printf("redeem gift: %v", err)
		}
		c.show(view{"help", t(c.lang, renderError(err)), keyboard(row(c.back("menu")))})
		return
	}
	if rec.Paused() {
		v := c.subView()
		v.text = t(c.lang, "gift_paused") + "\n\n" + v.text
		c.show(v)
		return
	}
	v := c.connectView("")
	v.text = t(c.lang, "gift_got")
	c.show(v)
}

func (c *chat) rename(slot, text string) {
	name := []rune(strings.TrimSpace(text))
	if err := c.a.renameDevice(c.id, slot, string(name[:min(len(name), 24)])); err != nil {
		c.fail("rename", err)
		return
	}
	c.show(c.devicesView())
}

// onCallback handles every button. The data comes from the outside and can be
// forged, so each branch checks it, and the person is always q.From, never
// anything found inside the data.
func (a *App) onCallback(ctx context.Context, q *models.CallbackQuery) {
	// The answer only stops the spinner on the button, so the screen does not
	// wait for it.
	go func() {
		if _, err := a.bot.AnswerCallbackQuery(context.WithoutCancel(ctx), &bot.AnswerCallbackQueryParams{CallbackQueryID: q.ID}); err != nil {
			log.Printf("answer callback: %v", err)
		}
	}()
	a.ensureUser(q.From.ID, q.From.Username, q.From.LanguageCode, 0, "")
	c := a.chatFor(ctx, q.From.ID)
	if msg := q.Message.Message; msg != nil {
		c.msgID = msg.ID
	}
	cmd, arg, _ := strings.Cut(q.Data, ":")
	switch cmd {
	case "menu":
		c.show(c.mainView())
	case "connect":
		c.connect()
	case "trial":
		c.trial()
	case "key":
		c.show(c.keyView())
	case "os_pick":
		c.show(c.connectView(arg))
	case "os":
		system, slot, _ := strings.Cut(arg, ":")
		if v, ok := c.stepsView(system, slot); ok {
			c.show(v)
		}
	case "qr":
		c.sendDeviceQR(arg)
	case "sub":
		c.show(c.subView())
	case "renew":
		c.show(c.renewView())
	case "build":
		c.build(arg)
	case "change":
		c.change(arg)
	case "pay":
		c.pay(arg)
	case "ref":
		c.show(c.inviteView())
	case "ref_qr":
		c.sendQR(a.refLink(c.id), t(c.lang, "ref_qr_text", a.cfg.RefPercent, a.cfg.RefMaxRub),
			row(action(plain(c.lang, "btn_print"), "ref_print", "download")),
			row(c.back("ref")))
	case "rub_wait":
		c.waitForCards(arg)
	case "ref_print":
		c.sendPrintQR(a.refLink(c.id))
	case "tv":
		c.askTV(arg)
	case "pause":
		c.askPause()
	case "pause_yes":
		c.doPause()
	case "resume":
		c.doResume()
	case "dev":
		c.show(c.devicesView())
	case "dev_manage":
		c.show(c.deviceManageView(arg))
	case "dev_card":
		c.show(c.deviceView(arg))
	case "srv", "srv_add", "srv_tier", "srv_card", "srv_ip", "srv_auto", "srv_attach", "srv_attach_yes",
		"srv_pay", "srv_crypto", "srv_crypto_off", "yk_on", "yk_off", "npd_on", "npd_off", "ym_on", "ym_off",
		"supacc", "supacc_on", "supacc_off", "platega_on":
		if !c.owner() {
			return
		}
		a.cryptoWait.Delete(c.id)
		a.ykWait.Delete(c.id)
		a.plategaWait.Delete(c.id)
		a.npdWait.Delete(c.id)
		a.ymWait.Delete(c.id)
		a.supWait.Delete(c.id)
		switch cmd {
		case "supacc":
			c.show(c.supAccView(""))
		case "supacc_on":
			c.askSupAcc()
		case "supacc_off":
			c.supAccOff()
		case "ym_on":
			c.askYooMoney()
		case "ym_off":
			c.yooMoneyOff()
		case "yk_on":
			c.askYooKassa()
		case "yk_off":
			c.yooKassaOff()
		case "platega_on":
			c.askPlatega("")
		case "npd_on":
			c.askNpdLogin()
		case "npd_off":
			c.npdOff()
		case "srv_pay":
			c.show(c.paySettingsView(""))
		case "srv_crypto":
			c.askCryptoToken()
		case "srv_crypto_off":
			c.cryptoOff()
		case "srv_attach":
			c.askAttach(arg)
		case "srv_attach_yes":
			c.doAttach(arg)
		case "srv_auto":
			c.askServerLogin(arg)
		case "srv_card":
			a.ipWait.Delete(c.id)
			c.serverCard(arg)
		case "srv_ip":
			c.askServerIP(arg)
		case "srv_add":
			c.askServerName()
		case "srv_tier":
			c.showServerCommand(arg)
		default:
			a.drafts.Delete(c.id)
			a.ipWait.Delete(c.id)
			a.loginWait.Delete(c.id)
			c.show(c.serversView())
		}
	case "dev_add":
		c.addDevice()
	case "dev_off":
		c.confirmOff(arg)
	case "dev_kill":
		c.disconnect(arg)
	case "dev_ren":
		c.askName(arg)
	case "dev_new":
		c.confirmReissue(arg)
	case "dev_new_yes":
		c.reissue(arg)
	case "paid":
		c.checkPaid(arg)
	case "receipts":
		c.show(c.receiptsView())
	case "ph_off":
		c.phoneOff(arg)
	case "ph_ok":
		c.phoneMine(arg)
	case "app_ok":
		c.confirmAppLogin(arg, q.From.FirstName)
	case "app_no":
		c.refuseAppLogin(arg)
	case "forget":
		c.confirmForget()
	case "forget_yes":
		c.forgetMe()
	case "doctor":
		c.show(c.doctorView())
	case "support":
		c.show(c.supportView())
	case "help":
		c.show(c.helpView())
	case "settings":
		c.show(c.settingsView())
	case "status":
		c.show(c.statusView())
	case "why":
		c.show(c.whyView())
	case "lang":
		c.setLang(arg)
	}
}

// connect is the one button a new person needs. A working subscription goes to
// setup and everyone else to the plans, where a newcomer also sees the free
// days: an offer, never something done to them.
func (c *chat) connect() {
	rec, _ := c.a.users.Get(c.id)
	switch {
	case rec.Active(time.Now()):
		c.show(c.connectView(""))
	default:
		c.show(c.buildView("b", ""))
	}
}

func (c *chat) askPause() {
	rec, _ := c.a.users.Get(c.id)
	left := max(int(time.Until(time.UnixMilli(rec.ExpiresMs)).Hours()), 1)
	c.show(view{"subscription", t(c.lang, "pause_confirm", span(left, c.lang)), keyboard(
		row(styled(action(plain(c.lang, "btn_pause"), "pause_yes", "clock"), "success")),
		row(c.back("sub")),
	)})
}

func (c *chat) doPause() {
	left, err := c.a.pause(c.id, time.Now())
	switch {
	case errors.Is(err, errPauseRefused):
		c.show(view{"subscription", t(c.lang, "pause_soon"), keyboard(row(c.back("sub")))})
	case err != nil:
		c.fail("pause", err)
	default:
		c.show(view{"subscription", t(c.lang, "pause_on", span(max(int(left.Hours()), 1), c.lang)), keyboard(
			row(styled(action(plain(c.lang, "btn_resume"), "resume", "power"), "success")),
			row(c.back("menu")),
		)})
	}
}

func (c *chat) doResume() {
	if err := c.a.resume(c.id, time.Now()); err != nil && !errors.Is(err, errPauseRefused) {
		c.fail("resume", err)
		return
	}
	v := c.mainView()
	v.text = t(c.lang, "resume_on")
	c.show(v)
}

func (c *chat) trial() {
	// A second tap landing here finds the trial already given, which is fine.
	if _, err := c.a.startTrial(c.id); err != nil && !errors.Is(err, errHasKey) {
		c.fail("trial", err)
		return
	}
	v := c.connectView("")
	v.text = t(c.lang, "trial_given", span(c.a.cfg.TrialHours, c.lang))
	c.show(v)
}

// waitForCards remembers that this person wants to pay by card, and redraws
// the same price screen with the promise on it.
func (c *chat) waitForCards(arg string) {
	mode, code, _ := strings.Cut(arg, ":")
	plan, err := ParsePlan(code)
	if mode != "b" && mode != "g" || err != nil {
		return
	}
	if _, err := c.a.users.Update(c.id, func(r *UserRecord) error {
		r.WaitRub = true
		return nil
	}); err != nil {
		c.fail("wait for cards", err)
		return
	}
	plan.Servers = c.a.fleet.FitServers(plan.Servers)
	c.show(c.checkoutView(mode, plan))
}

// tellCardsWork keeps the promise made on the price screen: once card or SBP
// payments are on, everyone who asked hears about it, once.
func (a *App) tellCardsWork() {
	if !a.cfg.SBPEnabled() && !a.cfg.CardEnabled() && !a.cfg.plategaAvailable(0, PaymentMaxRub) {
		return
	}
	for id, rec := range a.users.Snapshot() {
		if !rec.WaitRub {
			continue
		}
		if _, err := a.users.Update(id, func(r *UserRecord) error {
			r.WaitRub = false
			return nil
		}); err != nil {
			log.Printf("cards work for %d: %v", id, err)
			continue
		}
		a.notify(id, "rub_ready")
		time.Sleep(50 * time.Millisecond)
	}
}

func (c *chat) build(arg string) {
	mode, picked, _ := strings.Cut(arg, ":")
	if mode != "b" && mode != "g" || len(picked) > 3 {
		return
	}
	for i := range len(picked) {
		if _, err := StoT(picked[i : i+1]); err != nil {
			return
		}
	}
	if len(picked) == 3 {
		if plan, err := ParsePlan(picked); err == nil {
			plan.Servers = c.a.fleet.FitServers(plan.Servers)
			c.show(c.checkoutView(mode, plan))
		}
		return
	}
	c.show(c.buildView(mode, picked))
}

func (c *chat) change(arg string) {
	parts := strings.Split(arg, ":")
	if len(parts) != 3 || parts[0] != "b" && parts[0] != "g" {
		return
	}
	plan, err := ParsePlan(parts[1])
	field, fieldErr := strconv.Atoi(parts[2])
	if err != nil || fieldErr != nil || field < 0 || field >= len(fieldScreens) {
		return
	}
	c.show(c.changeView(parts[0], plan, planField(field)))
}

func (c *chat) pay(arg string) {
	parts := strings.Split(arg, ":")
	if len(parts) != 3 {
		return
	}
	method, mode := parts[0], parts[1]
	plan, err := ParsePlan(parts[2])
	if err != nil {
		return
	}
	plan.Servers = c.a.fleet.FitServers(plan.Servers)
	order, err := c.a.newOrder(c.id, plan, mode == "g")
	if err != nil {
		c.fail("order", err)
		return
	}
	switch {
	case order.DueRub == 0:
		if err := c.a.settle(order, "balance:"+order.ID, 0, 0); err != nil {
			log.Printf("balance order: %v", err)
		}
	case method == "stars":
		c.offerInvoice(order, plan)
	default:
		page, err := c.a.checkoutPage(c.ctx, order, method, c.lang)
		if err != nil {
			c.fail("checkout "+method, err)
			return
		}
		if page == "" {
			return
		}
		c.show(view{"checkout", t(c.lang, method+"_link"), keyboard(
			row(styled(link(plain(c.lang, "btn_pay_open"), page, "card"), "success")),
			row(c.back("menu")),
		)})
	}
}

// checkoutPage opens the payment in an outside service and returns where to
// send the person. Empty means that service is not set up.
func (a *App) checkoutPage(ctx context.Context, o Order, method, lang string) (string, error) {
	switch {
	case method == "card" && a.cfg.CardEnabled():
		return a.cfg.PublicURL + "/pay/" + o.ID, nil
	case method == "sbp" && a.cfg.SBPEnabled():
		return a.yooKassaLink(ctx, o, lang)
	case method == "crypto" && a.cfg.CryptoEnabled():
		return a.cryptoLink(ctx, o)
	case method == "platega" && a.cfg.plategaAvailable(o.UserID, o.DueRub):
		return a.plategaLink(ctx, o)
	}
	return "", nil
}

func (c *chat) invoiceText(o Order, plan Plan) (title, text string, prices []models.LabeledPrice) {
	term := span(c.a.cfg.Tiers[plan.Duration].Hours, c.lang)
	title = plain(c.lang, "invoice_title", term)
	text = plain(c.lang, "invoice_text", term, amount(c.lang, c.a.cfg.Tiers[plan.Users].Users, "device"),
		amount(c.lang, c.a.fleet.Count(plan.Servers), "server"))
	if o.Gift {
		text = plain(c.lang, "invoice_gift", term)
	}
	return title, text, []models.LabeledPrice{{Label: title, Amount: o.Stars}}
}

// offerInvoice puts the payment behind a button. A sent invoice would be a
// message of its own, and the chat keeps to one.
func (c *chat) offerInvoice(o Order, plan Plan) {
	title, text, prices := c.invoiceText(o, plan)
	invoice, err := c.a.bot.CreateInvoiceLink(c.ctx, &bot.CreateInvoiceLinkParams{
		Title:       title,
		Description: text,
		Payload:     invoicePrefix + o.ID,
		Currency:    "XTR",
		Prices:      prices,
	})
	if err != nil {
		c.fail("invoice", err)
		return
	}
	c.show(view{"checkout", t(c.lang, "pay_tap"), keyboard(
		row(styled(link(plain(c.lang, "btn_stars", o.Stars), invoice, "star"), "success")),
		row(c.back("menu")),
	)})
}

// onPreCheckout is Telegram asking whether it may take the money. Every field
// is compared with the order stored here, and it answers without touching any
// panel, because Telegram waits only ten seconds.
func (a *App) onPreCheckout(ctx context.Context, q *models.PreCheckoutQuery) {
	id, _ := strings.CutPrefix(q.InvoicePayload, invoicePrefix)
	o, ok := a.orders.Get(id)
	valid := ok && q.From != nil && o.UserID == q.From.ID && o.PaidMs == 0 &&
		q.Currency == "XTR" && q.TotalAmount == o.Stars
	params := &bot.AnswerPreCheckoutQueryParams{PreCheckoutQueryID: q.ID, OK: valid}
	if !valid {
		lang := "en"
		if q.From != nil {
			lang = a.langOf(q.From.ID)
		}
		params.ErrorMessage = plain(lang, "invoice_stale")
	}
	if _, err := a.bot.AnswerPreCheckoutQuery(ctx, params); err != nil {
		log.Printf("pre checkout: %v", err)
	}
}

func (c *chat) onPaid(p *models.SuccessfulPayment) {
	id, _ := strings.CutPrefix(p.InvoicePayload, invoicePrefix)
	o, ok := c.a.orders.Get(id)
	if !ok || o.UserID != c.id || p.Currency != "XTR" || p.TotalAmount != o.Stars {
		c.a.alert("Unmatched payment from user " + strconv.FormatInt(c.id, 10) + ", check it by hand.")
		return
	}
	if err := c.a.settle(o, p.TelegramPaymentChargeID, o.DueRub, p.TotalAmount); err != nil {
		log.Printf("settle: %v", err)
	}
}

func (c *chat) addDevice() {
	d, err := c.a.addDevice(c.id)
	switch {
	case errors.Is(err, errDeviceLimit):
		c.show(view{"devices", t(c.lang, "limit_hit"), keyboard(
			row(action(plain(c.lang, "btn_change"), "build:b", "card")),
			row(c.back("dev")),
		)})
	case err != nil:
		c.fail("add device", err)
	default:
		c.show(c.connectView(d.Slot))
	}
}

func (c *chat) confirmOff(slot string) {
	rec, _ := c.a.users.Get(c.id)
	d, ok := rec.Device(slot)
	if !ok {
		c.show(c.devicesView())
		return
	}
	c.show(view{"devices", t(c.lang, "off_confirm", c.deviceName(d)), keyboard(
		row(styled(action(plain(c.lang, "btn_off_yes"), "dev_kill:"+slot, "check"), "danger")),
		row(c.back("dev")),
	)})
}

func (c *chat) disconnect(slot string) {
	if err := c.a.removeDevice(c.id, slot); err != nil && !errors.Is(err, errNoDevice) {
		c.fail("disconnect", err)
		return
	}
	c.show(c.devicesView())
}

func (c *chat) confirmReissue(slot string) {
	rec, _ := c.a.users.Get(c.id)
	d, ok := rec.Device(slot)
	if !ok {
		c.show(c.devicesView())
		return
	}
	c.show(view{"devices", t(c.lang, "reissue_confirm", c.deviceName(d)), keyboard(
		row(styled(action(plain(c.lang, "btn_reissue_yes"), "dev_new_yes:"+slot, "check"), "danger")),
		row(c.back("dev_card:"+slot)),
	)})
}

func (c *chat) reissue(slot string) {
	if _, err := c.a.reissueDevice(c.id, slot); err != nil {
		if errors.Is(err, errNoDevice) {
			c.show(c.devicesView())
			return
		}
		c.fail("reissue", err)
		return
	}
	v := c.connectView(slot)
	v.text = t(c.lang, "reissue_done")
	c.show(v)
}

func (c *chat) confirmForget() {
	c.show(view{"about", t(c.lang, "forget_confirm"), keyboard(
		row(styled(action(plain(c.lang, "btn_forget_yes"), "forget_yes", "trash"), "danger")),
		row(c.back("settings")),
	)})
}

// forgetMe deletes everything about this person. The last screen is drawn
// without remembering it, because remembering would write a record again.
func (c *chat) forgetMe() {
	if c.owner() {
		return
	}
	if err := c.a.forget(c.id); err != nil {
		c.fail("forget", err)
		return
	}
	v := view{"about", t(c.lang, "forget_done"), nil}
	if c.msgID == 0 || c.edit(mediaPath(c.lang, v.photo), v) != nil {
		if _, err := c.a.bot.SendMessage(c.ctx, &bot.SendMessageParams{ChatID: c.id, Text: v.text, ParseMode: models.ParseModeHTML}); err != nil {
			log.Printf("forget: %v", err)
		}
	}
}

func (c *chat) askName(slot string) {
	rec, _ := c.a.users.Get(c.id)
	d, ok := rec.Device(slot)
	if !ok {
		return
	}
	c.a.renames.Store(c.id, slot)
	c.show(view{"devices", t(c.lang, "ask_name", c.deviceName(d)), keyboard(row(c.back("dev")))})
}

func (c *chat) setLang(code string) {
	if _, known := texts[code]; !known {
		c.show(c.langView())
		return
	}
	if _, err := c.a.users.Update(c.id, func(r *UserRecord) error {
		r.Lang = code
		return nil
	}); err != nil {
		c.fail("language", err)
		return
	}
	c.lang = code
	c.show(c.mainView())
}

func (c *chat) sendDeviceQR(slot string) {
	rec, _ := c.a.users.Get(c.id)
	d, ok := pickDevice(rec, slot)
	if !ok {
		c.show(c.devicesView())
		return
	}
	c.sendQR(c.a.subLink(d), t(c.lang, "qr_caption"), row(c.back("connect")))
}

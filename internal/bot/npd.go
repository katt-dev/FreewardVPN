package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Receipts in «Мой налог». The owner is self-employed: every payment in rubles
// needs a receipt, and the tax is counted from the receipts. The bot makes
// them itself, the way the «Мой налог» website does (lknpd.nalog.ru). The tax
// office publishes no program interface, so this talks to the website's own.
//
// The owner signs in once with the INN and the password of the taxpayer's
// account, as on the website. The password is used for that one request and
// never saved: the bot keeps only the session the tax office gives, in a file
// only the bot can read, and the message with the password is deleted at once.
// (Signing in by SMS needs a captcha on the website, so the bot does not.)
//
// Receipts never get lost: each waits in npd-receipts.json until the tax office
// confirms it, and is tried again every minute. A request that may have reached
// the tax office before the line broke is never simply repeated: the bot first
// looks for the receipt by its order number, so the owner is never taxed twice.

const npdAPI = "https://lknpd.nalog.ru/api"

// The website's own name for itself, sent with every sign-in.
const npdAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"

// npdSession is the sign-in the tax office gave. It is as good as a password
// for the owner's tax account, so it lives in a file only the bot can read.
type npdSession struct {
	INN        string `json:"inn"`
	Name       string `json:"name,omitempty"`
	Device     string `json:"device"` // this bot as one device of the account
	Token      string `json:"token"`
	TokenUntil int64  `json:"token_until_ms"`
	Refresh    string `json:"refresh"`
}

// npdReceipt is one payment that needs, or got, a receipt.
type npdReceipt struct {
	Charge    string `json:"charge"` // the payment it is for: one receipt per payment
	OrderID   string `json:"order"`
	UserID    int64  `json:"user"`
	Kop       int    `json:"kop"`
	Service   string `json:"service"`
	AtMs      int64  `json:"at_ms"`
	UUID      string `json:"uuid,omitempty"` // the tax office's number, once it is made
	Tries     int    `json:"tries,omitempty"`
	Unsure    bool   `json:"unsure,omitempty"` // the last try may have reached the tax office
	LastErr   string `json:"last_err,omitempty"`
	AlertedMs int64  `json:"alerted_ms,omitempty"`
	DoneMs    int64  `json:"done_ms,omitempty"`
}

type npdBook struct {
	mu       sync.Mutex // one sign-in or receipt at a time
	api      string
	client   *http.Client
	session  string // file paths
	receipts string
	s        npdSession
	items    map[string]*npdReceipt
	broken   bool // the session was refused; the owner has been told
}

func newNpdBook(dataDir string) *npdBook {
	b := &npdBook{
		api: npdAPI, client: &http.Client{Timeout: 20 * time.Second},
		session: dataDir + "/npd.json", receipts: dataDir + "/npd-receipts.json",
		items: map[string]*npdReceipt{},
	}
	if err := readJSON(b.session, &b.s); err != nil {
		log.Printf("npd session: %v", err)
	}
	if err := readJSON(b.receipts, &b.items); err != nil {
		log.Printf("npd receipts: %v", err)
	}
	return b
}

func (b *npdBook) on() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.s.Refresh != ""
}

func (b *npdBook) who() npdSession {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.s
}

// waiting counts receipts the tax office has not confirmed yet.
func (b *npdBook) waiting() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, r := range b.items {
		if r.UUID == "" {
			n++
		}
	}
	return n
}

// npdError is the tax office's own answer to a refused request.
type npdError struct {
	status  int
	message string
}

func (e *npdError) Error() string {
	return fmt.Sprintf("«Мой налог» %d: %s", e.status, e.message)
}

// errNpdUnsure: the request went out and no answer came back, so the tax
// office may or may not have done it.
var errNpdUnsure = errors.New("«Мой налог» did not answer")

func (b *npdBook) device() map[string]any {
	return map[string]any{
		"sourceDeviceId": b.s.Device, "sourceType": "WEB", "appVersion": "1.0.0",
		"metaDetails": map[string]string{"userAgent": npdAgent},
	}
}

// call sends one request. With auth it carries the session, renewing it first
// when it is about to run out.
func (b *npdBook) call(ctx context.Context, method, path string, body, out any, auth bool) error {
	if auth {
		if err := b.fresh(ctx); err != nil {
			return err
		}
	}
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, b.api+path, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Referer", "https://lknpd.nalog.ru/")
	req.Header.Set("User-Agent", npdAgent)
	if auth {
		req.Header.Set("Authorization", "Bearer "+b.s.Token)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", errNpdUnsure, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: %v", errNpdUnsure, err)
	}
	if resp.StatusCode >= 500 {
		return fmt.Errorf("%w: %d", errNpdUnsure, resp.StatusCode)
	}
	if resp.StatusCode >= 300 {
		var refusal struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &refusal)
		return &npdError{resp.StatusCode, cmpOr(refusal.Message, strings.TrimSpace(string(data)))}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// npdSignIn is what the tax office answers to a sign-in or a renewal.
type npdSignIn struct {
	Token   string `json:"token"`
	Until   string `json:"tokenExpireIn"`
	Refresh string `json:"refreshToken"`
	Profile struct {
		INN  string `json:"inn"`
		Name string `json:"displayName"`
	} `json:"profile"`
}

func (b *npdBook) keep(in npdSignIn) {
	b.s.Token = in.Token
	b.s.TokenUntil = time.Now().Add(30 * time.Minute).UnixMilli()
	if until, err := time.Parse(time.RFC3339Nano, in.Until); err == nil {
		b.s.TokenUntil = until.UnixMilli()
	}
	if in.Refresh != "" {
		b.s.Refresh = in.Refresh
	}
}

// fresh renews the session a few minutes before it runs out.
func (b *npdBook) fresh(ctx context.Context) error {
	if b.s.Refresh == "" {
		return errors.New("«Мой налог» is not connected")
	}
	if b.s.Token != "" && time.Now().Add(5*time.Minute).UnixMilli() < b.s.TokenUntil {
		return nil
	}
	var in npdSignIn
	if err := b.call(ctx, http.MethodPost, "/v1/auth/token",
		map[string]any{"deviceInfo": b.device(), "refreshToken": b.s.Refresh}, &in, false); err != nil {
		return err
	}
	if in.Token == "" {
		return errors.New("«Мой налог» gave no session")
	}
	b.keep(in)
	return writeJSON(b.session, b.s)
}

// signIn opens a session with the INN and password. The password goes into
// this one request and nowhere else.
func (b *npdBook) signIn(ctx context.Context, inn, password string) (npdSession, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	device := b.s.Device
	if device == "" {
		device = npdDeviceID()
	}
	s := b.s
	b.s = npdSession{Device: device}
	var in npdSignIn
	err := b.call(ctx, http.MethodPost, "/v1/auth/lkfl", map[string]any{
		"username": inn, "password": password, "deviceInfo": b.device(),
	}, &in, false)
	if err == nil && (in.Token == "" || in.Refresh == "" || in.Profile.INN == "") {
		err = errors.New("«Мой налог» gave no session")
	}
	if err != nil {
		b.s = s
		return npdSession{}, err
	}
	b.keep(in)
	b.s.INN, b.s.Name = in.Profile.INN, in.Profile.Name
	b.broken = false
	return b.s, writeJSON(b.session, b.s)
}

// signOut forgets the session. Receipts not made yet stay in the queue.
func (b *npdBook) signOut() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.s = npdSession{Device: b.s.Device}
	b.broken = false
	if err := os.Remove(b.session); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func npdDeviceID() string {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	out := make([]byte, 21)
	for i := range out {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(letters))))
		out[i] = letters[n.Int64()]
	}
	return string(out)
}

// npdLogin reads "INN password" from the owner's message. A personal INN has
// 12 digits; the password is everything after the first space, as typed.
var npdLoginShape = regexp.MustCompile(`^\s*(\d{12})\s+(\S.*?)\s*$`)

func npdLogin(text string) (inn, password string, ok bool) {
	m := npdLoginShape.FindStringSubmatch(text)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// npdMarker is the order's short number, written into the receipt so the bot
// can find a receipt it is unsure about.
func npdMarker(orderID string) string {
	short := strings.ToUpper(strings.ReplaceAll(orderID, "-", ""))
	return "заказ " + short[:min(8, len(short))]
}

// add puts a payment in the queue. A payment already there is left as it is.
func (b *npdBook) add(r npdReceipt) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.items[r.Charge]; ok {
		return nil
	}
	b.items[r.Charge] = &r
	return writeJSON(b.receipts, b.items)
}

// npdTime is how the website writes a moment: Moscow time with its offset.
func npdTime(t time.Time) string { return t.In(moscow).Format("2006-01-02T15:04:05-07:00") }

func npdAmount(kop int) string { return fmt.Sprintf("%d.%02d", kop/100, kop%100) }

// make sends one receipt and returns the tax office's number for it.
func (b *npdBook) make(ctx context.Context, r *npdReceipt) (string, error) {
	var out struct {
		UUID string `json:"approvedReceiptUuid"`
	}
	err := b.call(ctx, http.MethodPost, "/v1/income", map[string]any{
		"paymentType": "CASH", "inn": nil, "ignoreMaxTotalIncomeRestriction": false,
		"client":      map[string]any{"contactPhone": nil, "displayName": nil, "incomeType": "FROM_INDIVIDUAL", "inn": nil},
		"requestTime": npdTime(time.Now()), "operationTime": npdTime(time.UnixMilli(r.AtMs)),
		"services":    []map[string]any{{"name": r.Service, "amount": float64(r.Kop) / 100, "quantity": 1}},
		"totalAmount": npdAmount(r.Kop),
	}, &out, true)
	if err == nil && out.UUID == "" {
		err = fmt.Errorf("%w: no receipt number", errNpdUnsure)
	}
	return out.UUID, err
}

// find looks for a receipt already made for this order, from a try whose
// answer was lost. It returns "" when there is none.
func (b *npdBook) find(ctx context.Context, r *npdReceipt) (string, error) {
	at := time.UnixMilli(r.AtMs)
	query := url.Values{
		"from": {npdTime(at.Add(-48 * time.Hour))}, "to": {npdTime(at.Add(48 * time.Hour))},
		"offset": {"0"}, "sortBy": {"operation_time:desc"}, "limit": {"100"},
	}
	var out struct {
		Content []map[string]any `json:"content"`
	}
	if err := b.call(ctx, http.MethodGet, "/v1/incomes?"+query.Encode(), nil, &out, true); err != nil {
		return "", err
	}
	marker := npdMarker(r.OrderID)
	for _, item := range out.Content {
		raw, _ := json.Marshal(item)
		uuid, _ := item["approvedReceiptUuid"].(string)
		if uuid != "" && strings.Contains(string(raw), marker) {
			return uuid, nil
		}
	}
	return "", nil
}

// link is where anyone can see a receipt.
func (b *npdBook) link(uuid string) string {
	return b.api + "/v1/receipt/" + b.s.INN + "/" + uuid + "/print"
}

// npdMade is a receipt the tax office has just confirmed.
type npdMade struct {
	r    npdReceipt
	link string
}

// work makes every waiting receipt it can. It returns the receipts just made,
// and what the owner should hear about, if anything.
func (b *npdBook) work(ctx context.Context) ([]npdMade, []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.s.Refresh == "" {
		return nil, nil
	}
	var queue []*npdReceipt
	for _, r := range b.items {
		if r.UUID == "" {
			queue = append(queue, r)
		}
	}
	sort.Slice(queue, func(i, j int) bool { return queue[i].AtMs < queue[j].AtMs })

	var made []npdMade
	var notes []string
	now := time.Now()
	for _, r := range queue {
		uuid := ""
		var err error
		if r.Unsure {
			uuid, err = b.find(ctx, r)
		}
		if err == nil && uuid == "" {
			uuid, err = b.make(ctx, r)
		}
		r.Tries++
		if err != nil {
			r.LastErr = err.Error()
			r.Unsure = r.Unsure || errors.Is(err, errNpdUnsure)
			var refused *npdError
			if errors.As(err, &refused) && (refused.status == http.StatusUnauthorized || refused.status == http.StatusForbidden) {
				// The session is gone (signed out on the phone, or expired):
				// nothing will work until the owner signs in again.
				b.s.Token = ""
				if !b.broken {
					b.broken = true
					notes = append(notes, "npd_signed_out")
				}
				break
			}
			if now.Sub(time.UnixMilli(r.AtMs)) > time.Hour && r.AlertedMs == 0 {
				r.AlertedMs = now.UnixMilli()
				notes = append(notes, "npd_stuck")
			}
			continue
		}
		r.UUID, r.Unsure, r.LastErr, r.DoneMs = uuid, false, "", now.UnixMilli()
		made = append(made, npdMade{*r, b.link(uuid)})
	}
	// Made receipts are kept 40 days: long enough to answer any question
	// about a payment, short enough that the file never grows.
	for charge, r := range b.items {
		if r.UUID != "" && now.Sub(time.UnixMilli(r.DoneMs)) > 40*24*time.Hour {
			delete(b.items, charge)
		}
	}
	if err := writeJSON(b.receipts, b.items); err != nil {
		log.Printf("npd receipts: %v", err)
	}
	return made, notes
}

// ---------- The bot's side ----------

// queueReceipt is called for every new payment in rubles that reached the
// owner's own account. Payments through a service that makes its own
// receipts, in stars or in crypto, and from the balance, are not here.
func (a *App) queueReceipt(o Order, charge string) {
	if !a.npd.on() {
		return
	}
	var kop int
	switch {
	case strings.HasPrefix(charge, "ym:"), strings.HasPrefix(charge, "yk:"):
		kop = o.DueRub * 100
	default:
		return
	}
	if kop <= 0 {
		return
	}
	plan, _ := ParsePlan(o.Plan)
	months := a.cfg.Months(plan)
	service := fmt.Sprintf("Подписка на интернет-сервис Freeward, %d мес., %s", months, npdMarker(o.ID))
	if err := a.npd.add(npdReceipt{
		Charge: charge, OrderID: o.ID, UserID: o.UserID, Kop: kop, Service: service, AtMs: time.Now().UnixMilli(),
	}); err != nil {
		log.Printf("npd queue %s: %v", o.ID, err)
		a.alert("Не получилось поставить чек в очередь, выбейте его вручную: " + rubles(kop) + " ₽")
		return
	}
	a.npdRuns.Add(1)
	go func() {
		defer a.npdRuns.Done()
		a.issueReceipts(context.Background())
	}()
}

// issueReceipts makes waiting receipts. Called after each payment and every
// minute. Nobody gets a message: many buyers do not want a receipt, so it waits
// behind a button ("Get receipt" after payment, and Settings → Receipts).
func (a *App) issueReceipts(ctx context.Context) {
	_, notes := a.npd.work(ctx)
	lang := a.langOf(a.cfg.AdminID)
	for _, note := range notes {
		a.alertHTML(t(lang, note))
	}
}

// forUser lists one buyer's receipts, newest first.
func (b *npdBook) forUser(id int64) []npdReceipt {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []npdReceipt
	for _, r := range b.items {
		if r.UserID == id {
			out = append(out, *r)
		}
	}
	slices.SortFunc(out, func(x, y npdReceipt) int { return cmp.Compare(y.AtMs, x.AtMs) })
	return out
}

// hasOrder reports a receipt made or on its way for this order.
func (b *npdBook) hasOrder(orderID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, r := range b.items {
		if r.OrderID == orderID {
			return true
		}
	}
	return false
}

// receiptsView shows the buyer's receipts as buttons. One still being made
// says so, with a button to look again.
func (c *chat) receiptsView() view {
	l := c.lang
	list := c.a.npd.forUser(c.id)
	if len(list) == 0 {
		return view{"about", t(l, "npd_none"), keyboard(row(c.back("settings")))}
	}
	var rows [][]button
	waiting := false
	for _, r := range list[:min(len(list), 8)] {
		day := time.UnixMilli(r.AtMs).In(moscow).Format("02.01.2006")
		if r.UUID == "" {
			waiting = true
			continue
		}
		rows = append(rows, row(link(plain(l, "btn_npd_one", day, rubles(r.Kop)), c.a.npd.link(r.UUID), "receipt")))
	}
	text := t(l, "npd_list")
	if waiting {
		text += t(l, "npd_making")
		rows = append(rows, row(action(plain(l, "btn_refresh"), "receipts", "refresh")))
	}
	rows = append(rows, row(c.back("settings")))
	return view{"about", text, keyboard(rows...)}
}

// paidNotice thanks the buyer and, when a receipt is made for this payment,
// offers it behind a button.
func (a *App) paidNotice(o Order, rec UserRecord) {
	c := a.chatFor(context.Background(), o.UserID)
	menu, _ := a.users.Get(o.UserID)
	c.msgID = menu.MenuMsg // edit in place; a new message only if that fails
	var rows [][]button
	if a.npd.hasOrder(o.ID) {
		rows = append(rows, row(action(plain(c.lang, "btn_npd_get"), "receipts", "receipt")))
	}
	rows = append(rows, row(action(plain(c.lang, "btn_menu"), "menu", "home")))
	c.show(view{"main", t(c.lang, "pay_done", a.expiryText(rec, c.lang)), keyboard(rows...)})
}

// ---------- The owner's screens ----------

func (c *chat) askNpdLogin() {
	c.a.npdWait.Store(c.id, true)
	c.show(view{"status", t(c.lang, "npd_ask_login"), keyboard(row(c.back("srv_pay")))})
}

// onNpdLogin signs in with what the owner sent. The message itself is deleted
// by onMessage straight after this returns; the password is not kept.
func (c *chat) onNpdLogin(text string) {
	again := keyboard(row(c.back("srv_pay")))
	inn, password, ok := npdLogin(text)
	if !ok {
		c.a.npdWait.Store(c.id, true)
		c.show(view{"status", t(c.lang, "npd_bad_login"), again})
		return
	}
	s, err := c.a.npd.signIn(c.ctx, inn, password)
	if err != nil {
		log.Printf("npd sign in: %v", npdReason(err)) // never the password
		c.a.npdWait.Store(c.id, true)
		c.show(view{"status", t(c.lang, "npd_login_failed", npdReason(err)), again})
		return
	}
	c.a.npdRuns.Add(1)
	go func() {
		defer c.a.npdRuns.Done()
		c.a.issueReceipts(context.Background())
	}()
	c.show(c.paySettingsView(t(c.lang, "npd_on_done", cmpOr(s.Name, s.INN))))
}

// npdReason is the tax office's own words, when it said something.
func npdReason(err error) string {
	var refused *npdError
	if errors.As(err, &refused) && refused.message != "" && len(refused.message) < 200 {
		return refused.message
	}
	return "сервис не ответил, попробуйте через минуту"
}

func (c *chat) npdOff() {
	if err := c.a.npd.signOut(); err != nil {
		c.fail("npd off", err)
		return
	}
	c.show(c.paySettingsView(t(c.lang, "npd_off_done")))
}

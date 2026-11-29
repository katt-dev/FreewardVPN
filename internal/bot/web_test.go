package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

func signInitData(token string, values url.Values) string {
	pairs := make([]string, 0, len(values))
	for key := range values {
		pairs = append(pairs, key+"="+values.Get(key))
	}
	sort.Strings(pairs)
	secret := seal([]byte("WebAppData"), []byte(token))
	values.Set("hash", hex.EncodeToString(seal(secret, []byte(strings.Join(pairs, "\n")))))
	return values.Encode()
}

func initData(id int64, at time.Time) string {
	return signInitData(testToken, url.Values{
		"auth_date": {fmt.Sprint(at.Unix())},
		"user":      {fmt.Sprintf(`{"id":%d,"first_name":"C++ <b>","language_code":"ru"}`, id)},
	})
}

func TestInitData(t *testing.T) {
	now := time.Now()
	u, err := checkInitData(initData(5, now), testToken, now)
	if err != nil || u.ID != 5 {
		t.Fatalf("valid data refused: %v", err)
	}
	if _, err := checkInitData(initData(5, now), "other", now); err == nil {
		t.Error("wrong token accepted")
	}
	if _, err := checkInitData(initData(5, now.Add(-25*time.Hour)), testToken, now); err == nil {
		t.Error("old data accepted")
	}
	forged := strings.Replace(initData(5, now), "%3A5%2C", "%3A6%2C", 1)
	if _, err := checkInitData(forged, testToken, now); err == nil {
		t.Error("a changed user id was accepted")
	}
	if _, err := checkInitData("user=x", testToken, now); err == nil {
		t.Error("missing hash accepted")
	}
}

func (a *testApp) request(method, path, auth, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if auth != "" {
		r.Header.Set("Authorization", "tma "+auth)
	}
	if method == http.MethodPost && strings.HasPrefix(path, "/yoomoney") {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sub/{token}", a.handleSub)
	mux.HandleFunc("GET /c/{token}", a.handleConnect)
	mux.HandleFunc("GET /api/me", a.api(a.handleMe))
	mux.HandleFunc("POST /api/trial", a.api(a.handleTrial))
	mux.HandleFunc("POST /api/invoice", a.api(a.handleInvoice))
	mux.HandleFunc("GET /pay/{order}", a.handlePay)
	mux.HandleFunc("POST /yoomoney/notify", a.handleYooMoney)
	mux.HandleFunc("POST /yookassa/notify", a.handleYooKassa)
	mux.HandleFunc("POST /api/device", a.api(a.handleDevice))
	mux.HandleFunc("POST /api/lang", a.api(a.handleLang))
	mux.HandleFunc("GET /f/{token}", a.handleFamily)
	mux.HandleFunc("GET /api/status", a.handleStatus)
	mux.HandleFunc("GET /api/protect", a.api(a.handleProtect))
	mux.HandleFunc("POST /api/pause", a.api(a.handlePause))
	mux.HandleFunc("POST /api/tv", a.api(a.handleTV))
	mux.HandleFunc("GET /api/vote", a.api(a.handleVotes))
	mux.HandleFunc("POST /api/vote", a.api(a.handleVote))
	mux.HandleFunc("POST /api/give", a.api(a.handleGive))
	mux.HandleFunc("GET /setup/{token}", a.handleSetupScript)
	mux.HandleFunc("POST /setup/{token}", a.handleSetupReport)
	secure(mux).ServeHTTP(w, r)
	return w
}

func TestAPIRefusesStrangers(t *testing.T) {
	a := newTestApp(t)
	for _, auth := range []string{"", "user=1&hash=00"} {
		if code := a.request(http.MethodGet, "/api/me", auth, "").Code; code != http.StatusUnauthorized {
			t.Errorf("auth %q: %d", auth, code)
		}
	}
}

func TestAppSeesTheSameAsTheBot(t *testing.T) {
	a := newTestApp(t)
	auth := initData(5, time.Now())
	me := a.request(http.MethodPost, "/api/trial", auth, "")
	if me.Code != http.StatusOK {
		t.Fatalf("trial: %d", me.Code)
	}
	var got meResponse
	if err := json.Unmarshal(me.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Active || !strings.HasPrefix(got.Connect, "https://sub.test/c/") {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(got.Status, "<") {
		t.Errorf("markup in status: %s", got.Status)
	}
	if a.panels[0].count() != 1 {
		t.Error("no key on the panel")
	}
}

func TestOnlyServerTiersThatGiveMoreAreOnSale(t *testing.T) {
	read := func(a *testApp) meResponse {
		var me meResponse
		body := a.request(http.MethodGet, "/api/me", initData(5, time.Now()), "").Body.Bytes()
		if err := json.Unmarshal(body, &me); err != nil {
			t.Fatal(err)
		}
		return me
	}
	sale := func(me meResponse) string {
		letters := ""
		for _, o := range me.Options {
			if o.OnSale {
				letters += o.Letter
			}
		}
		return letters
	}
	if got := sale(read(newTestApp(t, "L"))); got != "L" {
		t.Errorf("one server sells %q", got)
	}
	if got := sale(read(newTestApp(t, "L", "L"))); got != "L" {
		t.Errorf("two equal servers sell %q", got)
	}
	me := read(newTestApp(t, "L", "C", "T"))
	if got := sale(me); got != "LCT" {
		t.Errorf("sells %q", got)
	}
	if me.Options[TOTAL].Servers != "3 сервера" || me.Options[TOTAL].Months != 12 {
		t.Errorf("%+v", me.Options[TOTAL])
	}
}

func TestPayingForAServerTierThatGivesNothingIsImpossible(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tg.reset()
	a.tap(1, "pay:stars:b:TLT")
	if want := a.cfg.Stars(a.cfg.Price(Plan{TOTAL, LITE, LITE})); !strings.Contains(a.tg.said(), fmt.Sprint(want)) {
		t.Errorf("charged for servers that do not exist: %s", a.tg.said())
	}
	auth := initData(5, time.Now())
	a.tg.reset()
	a.request(http.MethodPost, "/api/invoice", auth, `{"plan":"TLT"}`)
	if want := a.cfg.Stars(a.cfg.Price(Plan{TOTAL, LITE, LITE})); !strings.Contains(a.tg.said(), fmt.Sprint(want)) {
		t.Errorf("the app charged for servers that do not exist: %s", a.tg.said())
	}
}

func TestInvoiceTakesNoPriceFromTheClient(t *testing.T) {
	a := newTestApp(t, "L", "C", "W", "T")
	auth := initData(5, time.Now())
	if code := a.request(http.MethodPost, "/api/invoice", auth, `{"plan":"ZZZ"}`).Code; code != http.StatusBadRequest {
		t.Errorf("bad plan answered %d", code)
	}
	w := a.request(http.MethodPost, "/api/invoice", auth, `{"plan":"TTT","price":1,"amount":1}`)
	if !strings.Contains(w.Body.String(), "invoice") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if said := a.tg.said(); !strings.Contains(said, fmt.Sprint(a.cfg.Stars(1668))) {
		t.Errorf("price came from somewhere else: %s", said)
	}
}

func subServers(t *testing.T, body string) []string {
	t.Helper()
	decoded, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("not base64: %q", body)
	}
	return strings.Split(string(decoded), "\n")
}

func TestSubscriptionHidesBadServersAndPromotesCore(t *testing.T) {
	a := newTestApp(t, "L", "L", "C", "C")
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	token := "/sub/" + rec.Devices[0].SubToken

	if lines := subServers(t, a.request(http.MethodGet, token, "", "").Body.String()); len(lines) != 2 {
		t.Fatalf("Lite sees %d servers, want its own 2", len(lines))
	}
	for _, p := range a.panels {
		if p.count() != 1 {
			t.Fatal("the key must wait on every server, even higher tiers")
		}
	}
	for range failuresToHide {
		a.panels[0].setBroken(true)
		a.fleet.Probe()
	}
	lines := subServers(t, a.request(http.MethodGet, token, "", "").Body.String())
	joined := strings.Join(lines, "\n")
	if len(lines) != 2 || strings.Contains(joined, "#server-0") || !strings.Contains(joined, "#server-2") {
		t.Fatalf("expected Core server 2 to step in: %v", lines)
	}
}

func TestProbeDoesNotFlap(t *testing.T) {
	a := newTestApp(t, "L", "L")
	a.panels[0].setBroken(true)
	for i := range failuresToHide - 1 {
		if changed := a.fleet.Probe(); len(changed) != 0 {
			t.Fatalf("hidden after %d failures", i+1)
		}
	}
	if changed := a.fleet.Probe(); len(changed) != 1 || changed[0].Up {
		t.Fatal("not hidden")
	}
	a.panels[0].setBroken(false)
	for range successToShow - 1 {
		if changed := a.fleet.Probe(); len(changed) != 0 {
			t.Fatal("came back too early")
		}
	}
	if changed := a.fleet.Probe(); len(changed) != 1 || !changed[0].Up {
		t.Fatal("did not come back")
	}
}

func TestListIsNeverEmptyWhenEverythingLooksDown(t *testing.T) {
	a := newTestApp(t, "L", "C")
	for _, p := range a.panels {
		p.setBroken(true)
	}
	for range failuresToHide {
		a.fleet.Probe()
	}
	if got := len(a.fleet.ForTier(LITE)); got == 0 {
		t.Fatal("people were left with no servers")
	}
}

func TestSubscriptionLinksAreSecret(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	if code := a.request(http.MethodGet, "/sub/guess", "", "").Code; code != http.StatusNotFound {
		t.Errorf("guess answered %d", code)
	}
	if _, err := a.users.Update(1, func(r *UserRecord) error {
		r.ExpiresMs = time.Now().Add(-time.Hour).UnixMilli()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if code := a.request(http.MethodGet, "/sub/"+rec.Devices[0].SubToken, "", "").Code; code != http.StatusNotFound {
		t.Errorf("expired answered %d", code)
	}
}

func TestDisconnectedDeviceLosesItsLink(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	token := rec.Devices[0].SubToken
	a.tap(1, "dev_kill:d1")
	if code := a.request(http.MethodGet, "/sub/"+token, "", "").Code; code != http.StatusNotFound {
		t.Errorf("answered %d", code)
	}
}

func TestConnectPageOpensTheApp(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	body := a.request(http.MethodGet, "/c/"+rec.Devices[0].SubToken, "", "").Body.String()
	if !strings.Contains(body, "happ://add/https://sub.test/sub/"+rec.Devices[0].SubToken) {
		t.Errorf("no deep link: %s", body)
	}
}

// Happ is often missing from someone's App Store, so the page offers other
// apps that take the same subscription, each with its own store page.
func TestConnectPageOffersSpareApps(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	sub := "https://sub.test/sub/" + rec.Devices[0].SubToken
	page := func(agent string) string {
		req := httptest.NewRequest(http.MethodGet, "/c/"+rec.Devices[0].SubToken, nil)
		req.Header.Set("User-Agent", agent)
		req.SetPathValue("token", rec.Devices[0].SubToken)
		w := httptest.NewRecorder()
		a.handleConnect(w, req)
		return w.Body.String()
	}
	iphone := page("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)")
	for _, want := range []string{"happ://add/" + sub, "incy://import/" + sub, "apps.apple.com/app/id6756943388"} {
		if !strings.Contains(iphone, want) {
			t.Errorf("iPhone page lacks %q", want)
		}
	}
	android := page("Mozilla/5.0 (Linux; Android 14)")
	if !strings.Contains(android, "incy://import/"+sub) || !strings.Contains(android, "id=llc.itdev.incy") || strings.Contains(android, "v2raytun://") {
		t.Errorf("Android page: %s", android)
	}
	if strings.Index(iphone, "happ://") > strings.Index(iphone, "incy://") {
		t.Error("Happ must come first")
	}
}

func yooForm(a *testApp, label, amount, operation string) string {
	form := url.Values{
		"label": {label}, "withdraw_amount": {amount}, "amount": {amount},
		"operation_id": {operation}, "notification_type": {"card-incoming"}, "sender": {""},
	}
	form.Set("sign", yooMoneySign(form, a.cfg.YooMoneySecret))
	return form.Encode()
}

func TestCardPaymentNeedsARealSeal(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)

	forged := url.Values{"label": {o.ID}, "withdraw_amount": {"59.00"}, "operation_id": {"1"}, "sign": {"00"}}
	if code := a.request(http.MethodPost, "/yoomoney/notify", "", forged.Encode()).Code; code != http.StatusUnauthorized {
		t.Errorf("forged notice answered %d", code)
	}
	if rec, _ := a.users.Get(1); rec.Active(time.Now()) {
		t.Fatal("a fake notice gave a subscription")
	}

	a.request(http.MethodPost, "/yoomoney/notify", "", yooForm(a, o.ID, "10.00", "2"))
	if rec, _ := a.users.Get(1); rec.Active(time.Now()) {
		t.Fatal("paying 10 rub bought a 59 rub plan")
	}

	a.request(http.MethodPost, "/yoomoney/notify", "", yooForm(a, o.ID, "59.00", "3"))
	first, _ := a.users.Get(1)
	if !first.Active(time.Now()) {
		t.Fatal("a real payment did nothing")
	}
	a.request(http.MethodPost, "/yoomoney/notify", "", yooForm(a, o.ID, "59.00", "3"))
	if second, _ := a.users.Get(1); second.ExpiresMs != first.ExpiresMs {
		t.Error("a repeated notice extended twice")
	}
}

func TestYooMoneySignEncodesSpaces(t *testing.T) {
	form := url.Values{"b": {"a b"}, "a": {"1:2"}, "sign": {"x"}}
	want := hex.EncodeToString(seal([]byte("s"), []byte("a=1%3A2&b=a%20b")))
	if got := yooMoneySign(form, "s"); got != want {
		t.Errorf("got %s", got)
	}
}

func TestPayPageShowsTheStoredSum(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	o := a.mustOrder(t, 1, "LLL", false)
	body := a.request(http.MethodGet, "/pay/"+o.ID+"?sum=1", "", "").Body.String()
	if !strings.Contains(body, `name="sum" value="59"`) {
		t.Errorf("wrong sum: %s", body)
	}
	if code := a.request(http.MethodGet, "/pay/unknown", "", "").Code; code != http.StatusNotFound {
		t.Errorf("unknown order answered %d", code)
	}
}

func TestClientIPCannotBeSpoofed(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "8.8.8.8:1000"
	r.Header.Set("X-Forwarded-For", "1.1.1.1")
	if got := clientIP(r); got != "8.8.8.8" {
		t.Errorf("trusted a stranger's header: %s", got)
	}
	r.RemoteAddr = "127.0.0.1:1000"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 9.9.9.9")
	if got := clientIP(r); got != "9.9.9.9" {
		t.Errorf("took the client's part of the header: %s", got)
	}
}

func TestRateLimit(t *testing.T) {
	l := newRateLimiter(2)
	now := time.Now()
	if !l.allow("a", now) || !l.allow("a", now) {
		t.Fatal("blocked too early")
	}
	if l.allow("a", now) {
		t.Fatal("not blocked")
	}
	if !l.allow("b", now) {
		t.Fatal("blocked the wrong address")
	}
	if !l.allow("a", now.Add(2*time.Minute)) {
		t.Fatal("never reset")
	}
}

func TestPanelErrorsHideTheSecretPath(t *testing.T) {
	p, err := NewPanelClient(ServerConfig{URL: "http://127.0.0.1:1/very-secret-path", User: "u", Pass: "p", Inbounds: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Login(); err == nil || strings.Contains(err.Error(), "very-secret-path") {
		t.Errorf("leaked: %v", err)
	}
}

func TestEveryPhraseExistsInBothLanguages(t *testing.T) {
	for key := range ru {
		if _, ok := en[key]; !ok {
			t.Errorf("en is missing %s", key)
		}
	}
	for key := range en {
		if _, ok := ru[key]; !ok {
			t.Errorf("ru is missing %s", key)
		}
	}
}

func TestBotProfileTextsFitTelegramLimits(t *testing.T) {
	for lang, dict := range texts {
		if got := len([]rune(dict["bot_about"])); got == 0 || got > 120 {
			t.Errorf("%s about is %d characters", lang, got)
		}
		if got := len([]rune(dict["bot_description"])); got == 0 || got > 512 {
			t.Errorf("%s description is %d characters", lang, got)
		}
	}
}

func TestEveryEmojiTokenHasAFallback(t *testing.T) {
	for _, dict := range texts {
		for key, phrase := range dict {
			for _, match := range emojiToken.FindAllStringSubmatch(phrase, -1) {
				if _, ok := emojiFallback[match[1]]; !ok {
					t.Errorf("%s: no fallback for %s", key, match[1])
				}
			}
		}
	}
}

// Telegram rejects a whole message if a custom emoji falls back to anything
// that is not an emoji, such as the ruble sign.
func TestEveryFallbackIsARealEmoji(t *testing.T) {
	for name, fallback := range emojiFallback {
		first, _ := utf8.DecodeRuneInString(fallback)
		if !unicode.Is(unicode.So, first) {
			t.Errorf("%s falls back to %q", name, fallback)
		}
	}
}

func TestSourceUsesOnlyKnownPhrasesAndBanners(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	phrase := regexp.MustCompile(`\b(?:t|plain)\((?:c\.lang|l|lang|code), "([a-z_0-9]+)"`)
	notify := regexp.MustCompile(`notify\([a-zA-Z.]+, "([a-z_0-9]+)"`)
	banner := regexp.MustCompile(`view\{"([a-z]+)"`)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, re := range []*regexp.Regexp{phrase, notify} {
			for _, match := range re.FindAllStringSubmatch(string(data), -1) {
				if _, ok := ru[match[1]]; !ok && !strings.HasSuffix(match[1], "_") {
					t.Errorf("%s: unknown phrase %s", name, match[1])
				}
			}
		}
		for _, match := range banner.FindAllStringSubmatch(string(data), -1) {
			for lang := range texts {
				if _, err := mediaFiles.ReadFile(mediaPath(lang, match[1])); err != nil {
					t.Errorf("%s: no banner %s for %s", name, match[1], lang)
				}
			}
		}
	}
}

func TestSetupAddsTheServerOnceAndForgetsTheSecret(t *testing.T) {
	a := newTestApp(t)
	second := newFakePanel(t)
	token := a.newSetup("🇩🇪 Германия", CORE)

	script := a.request(http.MethodGet, "/setup/"+token, "", "")
	if script.Code != http.StatusOK || !strings.Contains(script.Body.String(), "FREEWARD_REPORT='") {
		t.Fatalf("%d %s", script.Code, script.Body.String())
	}
	name := base64.StdEncoding.EncodeToString([]byte("🇩🇪 Германия"))
	if !strings.Contains(script.Body.String(), name) || strings.Contains(script.Body.String(), "Германия") {
		t.Error("the name must reach the shell as base64 only")
	}
	if a.request(http.MethodGet, "/setup/wrong", "", "").Code != http.StatusNotFound {
		t.Error("a guessed address got the script")
	}

	before := a.fleet.Count(TOTAL)
	report, _ := json.Marshal(ServerConfig{
		Name: "someone else", URL: second.srv.URL, User: "u", Pass: "p", Inbounds: []int{1},
		MinTier: "L", LinkTemplate: "vless://{UUID}@h:443#x",
	})
	if got := a.request(http.MethodPost, "/setup/"+token, "", string(report)); got.Code != http.StatusOK {
		t.Fatalf("%d %s", got.Code, got.Body.String())
	}
	if a.fleet.Count(TOTAL) != before+1 {
		t.Fatal("the server did not join")
	}
	added := a.fleet.Panels()[before]
	if added.Name() != "🇩🇪 Германия" || added.minTier != CORE {
		t.Errorf("the report chose its own name or tier: %s %v", added.Name(), added.minTier)
	}
	if a.request(http.MethodPost, "/setup/"+token, "", string(report)).Code != http.StatusNotFound {
		t.Error("the secret worked twice")
	}
}

func TestExpiredSetupIsDead(t *testing.T) {
	a := newTestApp(t)
	a.setups.Store("old", serverSetup{"x", "x", "L", time.Now().Add(-time.Minute)})
	if a.request(http.MethodGet, "/setup/old", "", "").Code != http.StatusNotFound {
		t.Error("an expired command still works")
	}
}

func TestHappShowsANoteWithinItsLimit(t *testing.T) {
	a := newTestApp(t)
	now := time.Now()
	for _, rec := range []UserRecord{
		{Lang: "ru", ExpiresMs: now.Add(30 * 24 * time.Hour).UnixMilli()},
		{Lang: "ru", ExpiresMs: now.Add(time.Hour).UnixMilli()},
		{Lang: "en", ExpiresMs: now.Add(time.Hour).UnixMilli()},
	} {
		h := http.Header{}
		a.users.Update(7, func(r *UserRecord) error { r.Lang = rec.Lang; return nil })
		a.dressHapp(h, rec.Lang, rec)
		note := a.happNote(rec.Lang, rec, now)
		if len([]rune(note)) > 200 || !strings.HasPrefix(h.Get("Announce"), "base64:") || h.Get("Hide-Settings") != "1" {
			t.Errorf("%q %v", note, h)
		}
		if h.Get("Providerid") != "" {
			t.Error("no provider id was configured")
		}
	}
}

func TestDeviceActionsStayInsideTheAccount(t *testing.T) {
	a := newTestApp(t)
	a.text(5, "/start")
	a.tap(5, "trial")
	auth := initData(6, time.Now())
	for _, body := range []string{`{"action":"remove","slot":"d1"}`, `{"action":"rename","slot":"d1","name":"x"}`} {
		if got := a.request(http.MethodPost, "/api/device", auth, body); got.Code != http.StatusNotFound {
			t.Errorf("%s reached another account: %d", body, got.Code)
		}
	}
	mine := initData(5, time.Now())
	if got := a.request(http.MethodPost, "/api/device", mine, `{"action":"rename","slot":"d1","name":"Телефон мамы"}`); got.Code != http.StatusOK {
		t.Fatalf("%d", got.Code)
	}
	if rec, _ := a.users.Get(5); rec.Devices[0].Name != "Телефон мамы" {
		t.Errorf("%+v", rec.Devices[0])
	}
	if got := a.request(http.MethodPost, "/api/device", "", `{"action":"remove","slot":"d1"}`); got.Code != http.StatusUnauthorized {
		t.Errorf("no signature got %d", got.Code)
	}
}

func TestAppLanguageSticks(t *testing.T) {
	a := newTestApp(t)
	auth := initData(5, time.Now())
	if got := a.request(http.MethodPost, "/api/lang", auth, `{"lang":"xx"}`); got.Code != http.StatusBadRequest {
		t.Errorf("%d", got.Code)
	}
	if got := a.request(http.MethodPost, "/api/lang", auth, `{"lang":"en"}`); got.Code != http.StatusOK {
		t.Fatalf("%d", got.Code)
	}
	if a.langOf(5) != "en" {
		t.Error("language did not change")
	}
}

func TestAppGiftsByUsernameAndRefusesNonsense(t *testing.T) {
	a := newTestApp(t)
	a.named(5, "friend_one", "/start")
	if _, err := a.users.Update(1, func(r *UserRecord) error { r.Balance = 1000; return nil }); err != nil {
		t.Fatal(err)
	}
	auth := initData(1, time.Now())
	if got := a.request(http.MethodPost, "/api/invoice", auth, `{"plan":"LLL","gift":true,"to":"<b>x"}`); got.Code != http.StatusBadRequest {
		t.Errorf("bad name got %d", got.Code)
	}
	if got := a.request(http.MethodPost, "/api/invoice", auth, `{"plan":"LLL","gift":true,"to":"@Friend_One"}`); got.Code != http.StatusOK {
		t.Fatalf("%d %s", got.Code, got.Body.String())
	}
	if rec, _ := a.users.Get(5); !rec.Active(time.Now()) {
		t.Errorf("the friend got nothing: %+v", rec)
	}
}

func TestStatusPageShowsNoPeople(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	a.status.Note(time.Now(), true)
	got := a.request(http.MethodGet, "/api/status", "", "")
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"uptime":"100"`) {
		t.Fatalf("%d %s", got.Code, got.Body.String())
	}
	for _, private := range []string{"tg_1", a.panels[0].srv.URL} {
		if strings.Contains(got.Body.String(), private) {
			t.Errorf("the public page shows %s", private)
		}
	}
}

func TestFamilyLinkNeedsNoAccountAndDiesWithTheSubscription(t *testing.T) {
	a := newTestApp(t)
	a.text(5, "/start")
	a.tap(5, "trial")
	rec, _ := a.users.Get(5)
	address := "/f/" + rec.Devices[0].SubToken
	page := a.request(http.MethodGet, address, "", "")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "happ://add/") {
		t.Fatalf("%d", page.Code)
	}
	if a.request(http.MethodGet, "/f/wrong", "", "").Code != http.StatusNotFound {
		t.Error("a guessed link worked")
	}
	if _, err := a.users.Update(5, func(r *UserRecord) error { r.ExpiresMs = 1; return nil }); err != nil {
		t.Fatal(err)
	}
	if a.request(http.MethodGet, address, "", "").Code != http.StatusNotFound {
		t.Error("the link outlived the subscription")
	}
}

func TestProtectionCheckComparesTheAddress(t *testing.T) {
	a := newTestApp(t)
	t.Setenv("FREEWARD_EXIT_IPS", "192.0.2.1")
	auth := initData(5, time.Now())
	if body := a.request(http.MethodGet, "/api/protect", auth, "").Body.String(); !strings.Contains(body, `"protected":true`) {
		t.Errorf("%s", body)
	}
	t.Setenv("FREEWARD_EXIT_IPS", "198.51.100.9")
	if body := a.request(http.MethodGet, "/api/protect", auth, "").Body.String(); !strings.Contains(body, `"protected":false`) {
		t.Errorf("%s", body)
	}
}

func TestPlainTextDropsTheFallbackEmoji(t *testing.T) {
	if got := emojiFree(t2("ru", "device_online")); strings.ContainsRune(got, '🟢') || got != "работает сейчас" {
		t.Errorf("%q", got)
	}
}

func t2(lang, key string) string { return t(lang, key) }

func TestAppShipsNoSystemEmoji(t *testing.T) {
	for _, name := range []string{"app.js", "index.html", "status.js", "status.html", "site.html"} {
		data, err := webappFiles.ReadFile("webapp/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range string(data) {
			if r >= 0x1F000 || r == 0x2B50 {
				t.Fatalf("%s holds a system emoji: %q", name, r)
			}
		}
	}
}

func TestTelevisionGetsTheKeyByCode(t *testing.T) {
	var path, data string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		path, data = r.URL.Path, body["data"]
	}))
	defer srv.Close()
	a := newTestApp(t)
	a.tvEndpoint = srv.URL + "/sendtv/"
	auth := initData(5, time.Now())
	if got := a.request(http.MethodPost, "/api/tv", auth, `{"code":"12345"}`); got.Code != http.StatusConflict {
		t.Errorf("no subscription got %d", got.Code)
	}
	a.text(5, "/start")
	a.tap(5, "trial")
	if got := a.request(http.MethodPost, "/api/tv", auth, `{"code":"12a"}`); got.Code != http.StatusBadRequest {
		t.Errorf("bad code got %d", got.Code)
	}
	if got := a.request(http.MethodPost, "/api/tv", auth, `{"code":"12345"}`); got.Code != http.StatusOK {
		t.Fatalf("%d", got.Code)
	}
	rec, _ := a.users.Get(5)
	sent, err := base64.StdEncoding.DecodeString(data)
	if err != nil || path != "/sendtv/12345" || string(sent) != a.subLink(rec.Devices[0]) {
		t.Errorf("%s %q %v", path, sent, err)
	}
}

func TestVotingIsOptionalAndCanBeTakenBack(t *testing.T) {
	a := newTestApp(t)
	auth := initData(5, time.Now())
	if got := a.request(http.MethodPost, "/api/vote", auth, `{"code":"xx"}`); got.Code != http.StatusBadRequest {
		t.Errorf("%d", got.Code)
	}
	if got := a.request(http.MethodPost, "/api/vote", auth, `{"code":"de"}`); !strings.Contains(got.Body.String(), `"mine":"de"`) {
		t.Errorf("%s", got.Body.String())
	}
	if a.tally()["de"] != 1 {
		t.Error("the vote was not counted")
	}
	a.request(http.MethodPost, "/api/vote", auth, `{"code":""}`)
	if a.tally()["de"] != 0 {
		t.Error("the vote stayed")
	}
}

func TestServerNamesFollowTheLanguage(t *testing.T) {
	en, ru := splitNames("🇩🇪 Германия - Франкфурт / Germany - Frankfurt")
	if en != "🇩🇪 Germany - Frankfurt" || ru != "🇩🇪 Германия - Франкфурт" {
		t.Errorf("%q %q", en, ru)
	}
	if en, ru := splitNames("🇩🇪 Germany"); en != ru {
		t.Errorf("one name must stand for both: %q %q", en, ru)
	}
	p, err := NewPanelClient(ServerConfig{Name: "Netherlands - Amsterdam", NameRu: "Нидерланды - Амстердам", URL: "https://x", User: "u", Pass: "p", Inbounds: []int{1}, LinkTemplate: "vless://{UUID}@h:1#old"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Title("ru") != "Нидерланды - Амстердам" || p.Title("en") != "Netherlands - Amsterdam" {
		t.Errorf("%s %s", p.Title("ru"), p.Title("en"))
	}
	lines, err := p.SubLines(context.Background(), "id", "ru")
	if err != nil || len(lines) != 1 || !strings.HasSuffix(lines[0], "#"+url.PathEscape("Нидерланды - Амстердам")) {
		t.Errorf("%v %v", lines, err)
	}
}

func TestSetupCommandSurvivesARestart(t *testing.T) {
	a := newTestApp(t)
	token := a.newSetup("🇩🇪 Германия - Франкфурт / Germany - Frankfurt", TOTAL)
	a.setups.Delete(token)
	if err := a.loadSetups(); err != nil {
		t.Fatal(err)
	}
	setup, ok := a.setupFor(token)
	if !ok || setup.Name != "🇩🇪 Germany - Frankfurt" || setup.Tier != "T" {
		t.Errorf("%+v %v", setup, ok)
	}
}

func TestTheDevicesLanguageWinsOverTheAccounts(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if got := requestLang(r, "ru"); got != "ru" {
		t.Errorf("no header: %s", got)
	}
	r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	if got := requestLang(r, "ru"); got != "en" {
		t.Errorf("english phone: %s", got)
	}
	r.Header.Set("Accept-Language", "ru-RU")
	if got := requestLang(r, "en"); got != "ru" {
		t.Errorf("russian phone: %s", got)
	}
}

func TestPublicPagesCarryBothLanguages(t *testing.T) {
	for name, words := range map[string][]string{"site.html": {"Без лишнего."}, "site.js": {"Less friction."}, "status.js": {"How we're doing", "Как мы работаем"}} {
		data, err := webappFiles.ReadFile("webapp/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for _, word := range words {
			if !strings.Contains(string(data), word) {
				t.Errorf("%s has no %q", name, word)
			}
		}
	}
}

func TestEveryPhraseExistsInBothLanguagesWithTheSameBlanks(t *testing.T) {
	verbs := regexp.MustCompile(`%[dsv]`)
	for key, phrase := range ru {
		other, ok := en[key]
		if !ok {
			t.Errorf("%s has no English", key)
			continue
		}
		if len(verbs.FindAllString(phrase, -1)) != len(verbs.FindAllString(other, -1)) {
			t.Errorf("%s has different blanks", key)
		}
	}
	for key := range en {
		if _, ok := ru[key]; !ok {
			t.Errorf("%s has no Russian", key)
		}
	}
}

func TestServerMovesToANewAddress(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.fleet.ChangeAddress(0, "localhost"); err != nil {
		t.Fatal(err)
	}
	p := a.fleet.Panels()[0]
	if !strings.Contains(p.cfg.URL, "localhost") || !strings.Contains(p.cfg.LinkTemplate, "localhost") {
		t.Errorf("%+v", p.cfg)
	}
	reloaded, err := LoadFleet(a.cfg.DataDir)
	if err != nil || !strings.Contains(reloaded.Panels()[0].cfg.URL, "localhost") {
		t.Errorf("not saved: %v", err)
	}
}

func TestDeadAddressKeepsTheOldOne(t *testing.T) {
	a := newTestApp(t)
	before := a.fleet.Panels()[0].cfg.URL
	if _, err := a.fleet.ChangeAddress(0, "192.0.2.1:1"); err == nil {
		t.Fatal("moved to a dead address")
	}
	if a.fleet.Panels()[0].cfg.URL != before {
		t.Error("the working address was lost")
	}
}

func TestGamesStayOutsideTheTunnelOnWindows(t *testing.T) {
	a := newTestApp(t)
	h := http.Header{}
	a.dressHapp(h, "ru", UserRecord{ExpiresMs: time.Now().Add(time.Hour).UnixMilli()})
	if list := h.Get("Per-App-Proxy-List-Windows-Set"); h.Get("Per-App-Proxy-Mode-Windows") != "bypass" || !strings.Contains(list, "cs2.exe") || strings.Contains(list, "Fortnite") {
		t.Errorf("%v", h)
	}
	if h.Get("Mux-Enable") != "0" {
		t.Errorf("long game sessions would lag: %v", h)
	}
}

// Unlimited mode helps long games on a computer but makes iOS kill the VPN
// on a phone, leaving it "on" with nothing getting through.
func TestUnlimitedModeOnlyOnComputers(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	token := rec.Devices[0].SubToken
	for _, c := range []struct {
		agent, system, want string
	}{
		{"Happ/3.1.0", "iOS", "0"},
		{"Happ/3.1.0", "Android", "0"},
		{"Happ/2.0.1 Windows", "Windows", "1"},
		{"Happ/2.0.1", "macOS", "1"},
		{"Happ/3.1.0", "", "0"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/sub/"+token, nil)
		req.Header.Set("User-Agent", c.agent)
		if c.system != "" {
			req.Header.Set("X-Device-Os", c.system)
		}
		req.SetPathValue("token", token)
		w := httptest.NewRecorder()
		a.handleSub(w, req)
		if got := w.Header().Get("No-Limit-Enabled"); got != c.want {
			t.Errorf("%s %s: unlimited mode %q, want %q", c.agent, c.system, got, c.want)
		}
	}
}

const exitTemplate = "vless://{UUID}@203.0.113.9:443?type=tcp&security=reality&pbk=KEY&fp=firefox&sni=www.example.com&sid=abcd#x"

func chainApp(t *testing.T) *testApp {
	t.Helper()
	a := newTestApp(t, "L", "L")
	exit := a.fleet.Panels()[1]
	exit.cfg.LinkTemplate = exitTemplate
	exit.cfg.Name, exit.cfg.NameRu = "Finland - Helsinki", "Финляндия - Хельсинки"
	return a
}

func TestExitGoesThroughTheEntry(t *testing.T) {
	a := chainApp(t)
	a.cfg.AdminID = 999
	a.text(999, "/start")
	a.tap(999, "trial")
	a.text(1, "/start")
	a.tap(1, "trial")
	if err := a.attachExit(1); err != nil {
		t.Fatal(err)
	}
	entry, exit := a.fleet.Panels()[0], a.fleet.Panels()[1]
	if !exit.cfg.Exit || entry.cfg.Ports["8443"].Name != "Finland - Helsinki" || len(entry.cfg.Inbounds) != 2 {
		t.Fatalf("%+v %+v", entry.cfg, exit.cfg)
	}
	saved := a.panels[0].xray
	for _, want := range []string{`"exit-8443"`, "203.0.113.9", `"in-8443-tcp"`, "KEY", "firefox", "dialerProxy"} {
		if !strings.Contains(saved, want) {
			t.Errorf("no %s in %s", want, saved)
		}
	}
	if !strings.Contains(strings.Join(a.panels[0].ports, ","), "8443") || a.panels[0].restarts != 1 {
		t.Errorf("ports %v restarts %d", a.panels[0].ports, a.panels[0].restarts)
	}
	if !strings.Contains(a.fakeRelay(t), "relay-8443") {
		t.Error("the exit has no relay key")
	}
	for _, email := range []string{"tg_999_d1", "tg_1_d1"} {
		if got := a.panels[0].clients[email].InboundIDs; len(got) != 2 {
			t.Errorf("%s is on %v", email, got)
		}
	}
	if servers := a.fleet.ForTier(LITE); len(servers) != 1 || servers[0] != entry {
		t.Errorf("customers would still see the exit directly: %v", len(servers))
	}
	if a.fleet.Count(LITE) != 2 {
		t.Errorf("count %d", a.fleet.Count(LITE))
	}
	reloaded, err := LoadFleet(a.cfg.DataDir)
	if err != nil || !reloaded.Panels()[1].cfg.Exit {
		t.Errorf("not saved: %v", err)
	}
}

func (a *testApp) fakeRelay(t *testing.T) string {
	t.Helper()
	names := ""
	for email := range a.panels[1].clients {
		names += email + " "
	}
	return names
}

func TestOwnersKeyStopsTheJobBeforeCustomers(t *testing.T) {
	a := chainApp(t)
	a.cfg.AdminID = 999
	a.text(999, "/start")
	a.tap(999, "trial")
	a.text(1, "/start")
	a.tap(1, "trial")
	a.panels[0].failUpdate = "tg_999_d1"
	if err := a.attachExit(1); err == nil {
		t.Fatal("no error")
	}
	entry, exit := a.fleet.Panels()[0], a.fleet.Panels()[1]
	if exit.cfg.Exit || len(entry.cfg.Inbounds) != 1 || len(entry.cfg.Ports) != 0 {
		t.Errorf("the record was not taken back: %+v", entry.cfg)
	}
	if a.panels[0].restarts != 0 {
		t.Error("the VPN restarted after a failure")
	}
	if got := a.panels[0].clients["tg_1_d1"].InboundIDs; len(got) > 1 {
		t.Errorf("a customer was touched: %v", got)
	}
}

func TestKeysThatMissedAPortCatchUpAtStartup(t *testing.T) {
	a := chainApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	entry := a.fleet.Panels()[0]
	entry.cfg.Inbounds = []int{1, 7}
	a.spreadAllKeys()
	if got := a.panels[0].clients["tg_1_d1"].InboundIDs; len(got) != 2 {
		t.Fatalf("still on %v", got)
	}
	before := a.panels[0].attaches
	a.spreadAllKeys()
	if a.panels[0].attaches != before {
		t.Error("a repeat run changed something")
	}
}

func TestEntryLinesNameTheirCountry(t *testing.T) {
	p, err := NewPanelClient(ServerConfig{Name: "Netherlands - Amsterdam", NameRu: "Нидерланды - Амстердам", URL: "https://x", User: "u", Pass: "p",
		Inbounds: []int{1}, LinkTemplate: "https://x/{UUID}", Ports: map[string]PortLabel{"8443": {"Finland - Helsinki", "Финляндия - Хельсинки"}}})
	if err != nil {
		t.Fatal(err)
	}
	lines := p.labelled([]string{"vless://a@h:443?x=1#old", "vless://a@h:8443?x=1#old"}, "ru")
	if !strings.HasSuffix(lines[0], url.PathEscape("Нидерланды - Амстердам")) || !strings.HasSuffix(lines[1], url.PathEscape("Финляндия - Хельсинки")) {
		t.Errorf("%v", lines)
	}
}

func TestOwnerChecksAnAddressAgainstTheWhitelist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "ipwhitelist.txt") {
			fmt.Fprintln(w, "198.51.100.7")
			return
		}
		fmt.Fprintln(w, "203.0.113.0/24")
	}))
	defer srv.Close()
	a := newTestApp(t)
	a.whitelistBase = srv.URL + "/"
	c := a.chatFor(context.Background(), 999)
	c.lang = "ru"
	for address, want := range map[string]string{"198.51.100.7": "есть", "203.0.113.9": "есть", "192.0.2.1": "нет", "nonsense": "не похоже"} {
		if got := c.listedText(address); !strings.Contains(got, want) {
			t.Errorf("%s: %s", address, got)
		}
	}
}

func TestExitPrefersTheStraightRoad(t *testing.T) {
	a := chainApp(t)
	a.panels[0].straight = true
	if err := a.attachExit(1); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(a.panels[0].xray, "dialerProxy") {
		t.Errorf("went the long way: %s", a.panels[0].xray)
	}
}

func TestExitMovesToItsNewAddress(t *testing.T) {
	a := chainApp(t)
	if err := a.attachExit(1); err != nil {
		t.Fatal(err)
	}
	if got := a.exitHost(1); got != "203.0.113.9" {
		t.Fatalf("host %q", got)
	}
	a.panels[0].straight = true
	straight, err := a.moveExit("203.0.113.9", "203.0.113.10")
	if err != nil || !straight {
		t.Fatalf("straight %v, %v", straight, err)
	}
	saved := a.panels[0].xray
	if !strings.Contains(saved, "203.0.113.10") || strings.Contains(saved, "203.0.113.9\"") {
		t.Errorf("%s", saved)
	}
	if strings.Contains(saved, "dialerProxy") {
		t.Error("the new address is reachable but the old detour stayed")
	}
	if a.panels[0].restarts != 2 {
		t.Errorf("restarts %d", a.panels[0].restarts)
	}
	a.panels[0].straight = false
	if straight, err = a.moveExit("203.0.113.10", "203.0.113.11"); err != nil || straight {
		t.Fatalf("straight %v, %v", straight, err)
	}
	if !strings.Contains(a.panels[0].xray, `"dialerProxy":"n1"`) {
		t.Errorf("no detour for a blocked address: %s", a.panels[0].xray)
	}
	if _, err = a.moveExit("198.51.100.1", "203.0.113.12"); err == nil {
		t.Error("moved a way out that does not exist")
	}
}

func TestGamesGetTheirOwnLaneAbroad(t *testing.T) {
	catchAll := map[string]any{"type": "field", "inboundTag": []any{"in-443-tcp"}, "outboundTag": "n1"}
	setting := map[string]any{
		"outbounds": []any{
			map[string]any{"tag": "direct", "protocol": "freedom"},
			map[string]any{"tag": "n1", "protocol": "vless", "streamSettings": map[string]any{
				"network": "xhttp", "xhttpSettings": map[string]any{"path": "/"}}},
		},
		"routing": map[string]any{"rules": []any{
			map[string]any{"ip": []any{"geoip:ru"}, "outboundTag": "direct"},
			catchAll,
		}},
	}
	lane, changed := gameLane(setting)
	if !changed || lane["tag"] != gameTag {
		t.Fatalf("no lane: %v", lane)
	}
	xhttp := lane["streamSettings"].(map[string]any)["xhttpSettings"].(map[string]any)
	if xhttp["xmux"] == nil || xhttp["path"] != "/" {
		t.Errorf("lane shares its connections: %v", xhttp)
	}
	rules := setting["routing"].(map[string]any)["rules"].([]any)
	if len(rules) != 3 || rules[1].(map[string]any)["network"] != "udp" || rules[1].(map[string]any)["outboundTag"] != gameTag {
		t.Errorf("Russian addresses must still go straight, then games: %v", rules)
	}
	n1 := setting["outbounds"].([]any)[1].(map[string]any)
	if n1["streamSettings"].(map[string]any)["xhttpSettings"].(map[string]any)["xmux"] != nil {
		t.Error("the shared way out was changed too")
	}
	if _, again := gameLane(setting); again {
		t.Error("a repeat run would restart the VPN for nothing")
	}
}

// Happ gets its settings again as "#key: value" lines on top of a plain
// list; every other app keeps the usual base64 subscription.
func TestHappGetsItsSettingsInTheBodyToo(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	get := func(agent string) string {
		req := httptest.NewRequest(http.MethodGet, "/sub/"+rec.Devices[0].SubToken, nil)
		req.Header.Set("User-Agent", agent)
		req.SetPathValue("token", rec.Devices[0].SubToken)
		w := httptest.NewRecorder()
		a.handleSub(w, req)
		return w.Body.String()
	}
	happ := get("Happ/2.5.0")
	if !strings.HasPrefix(happ, "#") || !strings.Contains(happ, "#ping-type: proxy-head") ||
		!strings.Contains(happ, "#proxy-ping-mode: keepalive") || !strings.Contains(happ, "#subscriptions-sort-type: ping") ||
		!strings.Contains(happ, "\nvless://") {
		t.Errorf("Happ body: %q", happ)
	}
	other := get("v2rayTun/5.20")
	decoded, err := base64.StdEncoding.DecodeString(other)
	if err != nil || !strings.HasPrefix(string(decoded), "vless://") {
		t.Errorf("other apps must keep base64 links: %q", other)
	}
}

func TestHappRefreshesTheListWhenOpened(t *testing.T) {
	a := newTestApp(t)
	a.cfg.HappProviderID = "prov"
	h := http.Header{}
	a.dressHapp(h, "ru", UserRecord{ExpiresMs: time.Now().Add(time.Hour).UnixMilli()})
	if h.Get("Subscription-Auto-Update-Open-Enable") != "1" || h.Get("Subscription-Auto-Update-Enable") != "1" ||
		h.Get("Profile-Update-Interval") != "1" {
		t.Errorf("the list would go stale: %v", h)
	}
	if lines := strings.Join(happBodyLines(h), "\n"); !strings.Contains(lines, "#subscription-auto-update-open-enable: 1") {
		t.Errorf("body lines miss the setting: %s", lines)
	}
}

// With the VPN on, everyone on a server comes from its address; they must
// not share one allowance, or Happ cannot add a subscription while connected.
func TestOurServersPassTheRateLimit(t *testing.T) {
	a := newTestApp(t)
	a.ownIPs.Store(map[string]bool{"203.0.113.9": true})
	ok := 0
	handler := a.limited(func(w http.ResponseWriter, r *http.Request) { ok++ })
	for range 500 {
		req := httptest.NewRequest(http.MethodGet, "/sub/x", nil)
		req.RemoteAddr = "203.0.113.9:4000"
		handler(httptest.NewRecorder(), req)
	}
	if ok != 500 {
		t.Errorf("our server got %d of 500 through", ok)
	}
	stranger := 0
	strangerHandler := a.limited(func(w http.ResponseWriter, r *http.Request) { stranger++ })
	for range 500 {
		req := httptest.NewRequest(http.MethodGet, "/sub/x", nil)
		req.RemoteAddr = "198.51.100.7:4000"
		strangerHandler(httptest.NewRecorder(), req)
	}
	if stranger >= 500 {
		t.Error("a stranger is not limited")
	}
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// fakePanel behaves like 3x-ui closely enough for the bot: it demands a login,
// a session cookie and the CSRF token, exactly like the real one.
type fakePanel struct {
	xray       string // the configuration last saved
	ports      []string
	restarts   int
	failUpdate string // this email is refused, to test the safety stop
	attaches   int
	straight   bool // the entry reaches exits without a detour

	mu      sync.Mutex
	clients map[string]Client
	online  []string
	broken  bool
	calls   int
	srv     *httptest.Server
}

func newFakePanel(t *testing.T) *fakePanel {
	t.Helper()
	p := &fakePanel{clients: make(map[string]Client)}
	mux := http.NewServeMux()
	page := func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<meta name="csrf-token" content="tok">`)
	}
	mux.HandleFunc("GET /{$}", page)
	mux.HandleFunc("GET /panel/{$}", page)
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "ok", Path: "/"})
		p.reply(w, true, "", nil)
	})
	mux.HandleFunc("POST /panel/api/clients/add", p.authed(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Client struct {
				Email      string `json:"email"`
				ID         string `json:"id"`
				ExpiryTime int64  `json:"expiryTime"`
			} `json:"client"`
			InboundIDs []int `json:"inboundIds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, dup := p.clients[body.Client.Email]; dup {
			p.reply(w, false, "email exists", nil)
			return
		}
		p.clients[body.Client.Email] = Client{Email: body.Client.Email, UUID: body.Client.ID, ExpiryTime: body.Client.ExpiryTime, InboundIDs: body.InboundIDs}
		p.reply(w, true, "", nil)
	}))
	mux.HandleFunc("POST /panel/api/clients/update/{email}", p.authed(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID         string `json:"id"`
			ExpiryTime int64  `json:"expiryTime"`
			InboundIDs []int  `json:"inboundIds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		email := r.PathValue("email")
		if email == p.failUpdate {
			p.reply(w, false, "no", nil)
			return
		}
		p.clients[email] = Client{Email: email, UUID: body.ID, ExpiryTime: body.ExpiryTime, InboundIDs: p.clients[email].InboundIDs}
		p.reply(w, true, "", nil)
	}))
	mux.HandleFunc("POST /fake-attach/{email}", p.authed(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			InboundIDs []int `json:"inboundIds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		email := r.PathValue("email")
		if email == p.failUpdate {
			p.reply(w, false, "no", nil)
			return
		}
		client := p.clients[email]
		client.InboundIDs = append(client.InboundIDs, body.InboundIDs...)
		p.clients[email] = client
		p.attaches++
		p.reply(w, true, "", nil)
	}))
	mux.HandleFunc("POST /panel/api/xray/", p.authed(func(w http.ResponseWriter, r *http.Request) {
		var setting any = map[string]any{
			"outbounds": []any{map[string]any{"tag": "direct"}, map[string]any{"tag": "n1", "protocol": "vless"}},
			"routing": map[string]any{"rules": []any{
				map[string]any{"domain": []any{"geosite:youtube"}, "outboundTag": "n1"},
				map[string]any{"inboundTag": []any{"in-443-tcp"}, "outboundTag": "n1"},
			}},
		}
		if p.xray != "" {
			setting = p.xray
		}
		saved, _ := json.Marshal(map[string]any{"outboundTestUrl": "http://test", "xraySetting": setting})
		p.reply(w, true, "", string(saved))
	}))
	mux.HandleFunc("POST /panel/api/xray/testOutbound", p.authed(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		detour := strings.Contains(r.PostForm.Get("outbound"), "dialerProxy")
		p.reply(w, true, "", map[string]any{"success": p.straight || detour})
	}))
	mux.HandleFunc("POST /panel/api/xray/update", p.authed(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.xray = r.PostForm.Get("xraySetting")
		p.reply(w, true, "", nil)
	}))
	mux.HandleFunc("GET /panel/api/inbounds/get/{id}", p.authed(func(w http.ResponseWriter, r *http.Request) {
		p.reply(w, true, "", map[string]any{"streamSettings": `{"security":"reality"}`, "sniffing": `{"enabled":true}`})
	}))
	mux.HandleFunc("POST /panel/api/inbounds/add", p.authed(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.ports = append(p.ports, r.PostForm.Get("port"))
		p.reply(w, true, "", map[string]int{"id": 7})
	}))
	mux.HandleFunc("POST /panel/api/server/restartXrayService", p.authed(func(w http.ResponseWriter, r *http.Request) {
		p.restarts++
		p.reply(w, true, "", nil)
	}))
	mux.HandleFunc("POST /panel/api/clients/del/{email}", p.authed(func(w http.ResponseWriter, r *http.Request) {
		delete(p.clients, r.PathValue("email"))
		p.reply(w, true, "", nil)
	}))
	mux.HandleFunc("GET /panel/api/clients/get/{email}", p.authed(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := p.clients[r.PathValue("email")]; !ok {
			p.reply(w, false, "not found", nil)
			return
		}
		p.reply(w, true, "", map[string]any{})
	}))
	mux.HandleFunc("GET /panel/api/clients/list", p.authed(func(w http.ResponseWriter, r *http.Request) {
		list := make([]Client, 0, len(p.clients))
		for _, c := range p.clients {
			list = append(list, c)
		}
		p.reply(w, true, "", list)
	}))
	mux.HandleFunc("POST /panel/api/clients/onlines", p.authed(func(w http.ResponseWriter, r *http.Request) {
		p.reply(w, true, "", p.online)
	}))
	mux.HandleFunc("POST /panel/api/clients/lastOnline", p.authed(func(w http.ResponseWriter, r *http.Request) {
		p.reply(w, true, "", map[string]int64{})
	}))
	mux.HandleFunc("GET /panel/api/server/status", p.authed(func(w http.ResponseWriter, r *http.Request) {
		p.reply(w, true, "", map[string]any{"xray": map[string]string{"state": "running"}})
	}))
	// The router refuses this path next to /clients/update/{email}, so it is
	// rewritten on the way in.
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if email, ok := strings.CutSuffix(r.URL.Path, "/attach"); ok {
			r.URL.Path = "/fake-attach/" + strings.TrimPrefix(email, "/panel/api/clients/")
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakePanel) reply(w http.ResponseWriter, ok bool, msg string, obj any) {
	data, _ := json.Marshal(obj)
	_ = json.NewEncoder(w).Encode(panelResponse{Success: ok, Msg: msg, Obj: data})
}

func (p *fakePanel) authed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.calls++
		cookie, err := r.Cookie("session")
		if p.broken || err != nil || cookie.Value != "ok" || r.Method == http.MethodPost && r.Header.Get("X-CSRF-Token") != "tok" {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

func (p *fakePanel) setBroken(broken bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.broken = broken
}

func (p *fakePanel) client(email string) (Client, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, ok := p.clients[email]
	return c, ok
}

// uuidOf is the key a client has on this server, or nothing.
func (p *fakePanel) uuidOf(email string) string {
	c, _ := p.client(email)
	return c.UUID
}

func (p *fakePanel) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.clients)
}

// sent is one call the bot made to Telegram.
type sent struct {
	method string
	body   string
}

// fakeTelegram records what the bot says and answers every call with success.
type fakeTelegram struct {
	mu    sync.Mutex
	calls []sent
	srv   *httptest.Server
}

func newFakeTelegram(t *testing.T) *fakeTelegram {
	t.Helper()
	f := &fakeTelegram{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.calls = append(f.calls, sent{method, string(body)})
		f.mu.Unlock()
		result := `{"message_id":1,"date":0,"chat":{"id":1,"type":"private"}}`
		switch method {
		case "answerCallbackQuery", "answerPreCheckoutQuery", "setMyCommands", "deleteMessage":
			result = "true"
		case "createInvoiceLink":
			result = `"https://t.me/$invoice"`
		}
		fmt.Fprintf(w, `{"ok":true,"result":%s}`, result)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// said joins every text the bot produced, for simple assertions.
func (f *fakeTelegram) said() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all strings.Builder
	for _, c := range f.calls {
		all.WriteString(c.method + ": " + c.body + "\n")
	}
	return all.String()
}

func (f *fakeTelegram) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

// testApp is a complete running service against fakes.
type testApp struct {
	*App
	panels []*fakePanel
	tg     *fakeTelegram
}

const testToken = "123:TEST"

func newTestApp(t *testing.T, tiers ...string) *testApp {
	t.Helper()
	if len(tiers) == 0 {
		tiers = []string{"L"}
	}
	dir := t.TempDir()
	tg := newFakeTelegram(t)
	configs := make([]ServerConfig, len(tiers))
	panels := make([]*fakePanel, len(tiers))
	for i, tier := range tiers {
		panels[i] = newFakePanel(t)
		configs[i] = ServerConfig{
			Name: fmt.Sprintf("server-%d", i), URL: panels[i].srv.URL, User: "u", Pass: "p",
			Inbounds: []int{1}, MinTier: tier,
			LinkTemplate: fmt.Sprintf("vless://{UUID}@%s?type=tcp#s%d", strings.TrimPrefix(panels[i].srv.URL, "http://"), i),
		}
	}
	if err := writeJSON(dir+"/servers.json", configs); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{
		Token: testToken, DataDir: dir, AdminID: 999, Support: "support_user",
		LifetimeName: "SPECIAL", Tiers: defaultTiers, TrialHours: 72, StarRub: 1.3,
		RefPercent: 50, RefMaxRub: 150, RefBonusDays: 7,
		PublicURL: "https://sub.test", YooMoneyWallet: "4100", YooMoneySecret: "ym-secret",
	}
	app, err := NewApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	app.username = "test_bot"
	app.bot, err = bot.New(testToken, bot.WithServerURL(tg.srv.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	return &testApp{app, panels, tg}
}

func (a *testApp) text(id int64, text string) {
	a.onUpdate(context.Background(), nil, &models.Update{Message: &models.Message{
		Text: text,
		From: &models.User{ID: id, LanguageCode: "ru", FirstName: "Test"},
		Chat: models.Chat{ID: id, Type: "private"},
	}})
}

func (a *testApp) named(id int64, username, text string) {
	a.onUpdate(context.Background(), nil, &models.Update{Message: &models.Message{
		Text: text,
		From: &models.User{ID: id, Username: username, LanguageCode: "ru"},
		Chat: models.Chat{ID: id, Type: "private"},
	}})
}

func (a *testApp) tap(id int64, data string) {
	a.onUpdate(context.Background(), nil, &models.Update{CallbackQuery: &models.CallbackQuery{
		ID: "q", Data: data, From: models.User{ID: id, LanguageCode: "ru"},
		Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: 5}},
	}})
}

// paid simulates Telegram confirming a stars payment for the latest order.
func (a *testApp) paid(id int64, o Order, charge string) {
	a.onUpdate(context.Background(), nil, &models.Update{Message: &models.Message{
		From: &models.User{ID: id},
		Chat: models.Chat{ID: id, Type: "private"},
		SuccessfulPayment: &models.SuccessfulPayment{
			Currency: "XTR", TotalAmount: o.Stars, InvoicePayload: invoicePrefix + o.ID,
			TelegramPaymentChargeID: charge,
		},
	}})
}

func (a *testApp) mustOrder(t *testing.T, id int64, code string, gift bool) Order {
	t.Helper()
	plan, err := ParsePlan(code)
	if err != nil {
		t.Fatal(err)
	}
	o, err := a.newOrder(id, plan, gift)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func near(got, want time.Time) bool {
	diff := got.Sub(want)
	return diff > -time.Minute && diff < time.Minute
}

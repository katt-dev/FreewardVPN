package main

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
)

//go:embed webapp
var webappFiles embed.FS

// serveHTTP runs the small site behind Caddy. It listens on localhost only, so
// the outside world reaches it through the encrypted front door or not at all.
func (a *App) serveHTTP(ctx context.Context) {
	site, err := fs.Sub(webappFiles, "webapp")
	if err != nil {
		log.Printf("web: %v", err)
		return
	}
	mux := http.NewServeMux()
	mux.Handle("GET /app/", http.StripPrefix("/app/", appHeaders(http.FileServer(http.FS(site)))))
	mux.Handle("GET /{$}", http.RedirectHandler("/app/site.html", http.StatusFound))
	mux.HandleFunc("GET /sub/{token}", a.limited(a.handleSub))
	mux.HandleFunc("GET /c/{token}", a.limited(a.handleConnect))
	mux.HandleFunc("GET /f/{token}", a.limited(a.handleFamily))
	mux.HandleFunc("GET /api/status", a.limited(a.handleStatus))
	mux.HandleFunc("GET /api/protect", a.api(a.handleProtect))
	mux.HandleFunc("POST /api/pause", a.api(a.handlePause))
	mux.HandleFunc("POST /api/tv", a.api(a.handleTV))
	mux.HandleFunc("GET /api/vote", a.api(a.handleVotes))
	mux.HandleFunc("POST /api/vote", a.api(a.handleVote))
	mux.HandleFunc("POST /api/give", a.api(a.handleGive))
	mux.Handle("GET /status", http.RedirectHandler("/app/status.html", http.StatusFound))
	mux.HandleFunc("GET /api/me", a.api(a.handleMe))
	mux.HandleFunc("POST /api/app/device", a.limited(a.handleAppDevice))
	mux.HandleFunc("POST /api/app/move", a.api(a.handleAppMove))
	mux.HandleFunc("POST /api/app/move/take", a.api(a.handleAppMoveTake))
	mux.HandleFunc("POST /api/app/login", a.limited(a.handleAppLogin))
	mux.HandleFunc("GET /api/app/login/{code}", a.limited(a.handleAppLoginWait))
	mux.HandleFunc("POST /api/app/logout", a.api(a.handleAppLogout))
	mux.HandleFunc("POST /api/trial", a.api(a.handleTrial))
	mux.HandleFunc("POST /api/invoice", a.api(a.handleInvoice))
	mux.HandleFunc("GET /api/live", a.api(a.handleLive))
	mux.HandleFunc("GET /api/doctor", a.api(a.handleDoctor))
	mux.HandleFunc("POST /api/device", a.api(a.handleDevice))
	mux.HandleFunc("POST /api/lang", a.api(a.handleLang))
	mux.HandleFunc("GET /pay/{order}", a.limited(a.handlePay))
	mux.HandleFunc("GET /dl/{name}", a.limited(a.handleDownload))
	mux.HandleFunc("GET /setup/{token}", a.limited(a.handleSetupScript))
	mux.HandleFunc("POST /setup/{token}", a.limited(a.handleSetupReport))
	mux.HandleFunc("POST /yoomoney/notify", a.limited(a.handleYooMoney))
	mux.HandleFunc("POST /yookassa/notify", a.limited(a.handleYooKassa))
	mux.HandleFunc("POST /platega/notify", a.limited(a.handlePlatega))
	mux.HandleFunc("GET /supacc/{token}", a.limited(a.handleSupAccPage))
	mux.HandleFunc("POST /supacc/{token}", a.limited(a.handleSupAccPage))

	server := &http.Server{
		Addr:              a.cfg.HTTPAddr,
		Handler:           secure(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			log.Printf("web shutdown: %v", err)
		}
	}()
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("web: %v", err)
	}
}

// secure adds the headers every response should carry and caps body size.
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		next.ServeHTTP(w, r)
	})
}

func appHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self' https://telegram.org; style-src 'self' 'unsafe-inline'; frame-ancestors https://web.telegram.org https://*.telegram.org")
		next.ServeHTTP(w, r)
	})
}

// rateLimiter counts requests per address per minute. It stops someone from
// hammering the site or guessing links, and costs real users nothing.
type rateLimiter struct {
	mu      sync.Mutex
	limit   int
	counts  map[string]int
	resetAt time.Time
}

func newRateLimiter(perMinute int) *rateLimiter {
	return &rateLimiter{limit: perMinute, counts: make(map[string]int)}
}

func (l *rateLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.After(l.resetAt) {
		clear(l.counts)
		l.resetAt = now.Add(time.Minute)
	}
	l.counts[key]++
	return l.counts[key] <= l.limit
}

// clientIP trusts X-Forwarded-For only from Caddy on this machine, and only
// its last entry, the one Caddy added itself. Anything earlier is client text.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" && net.ParseIP(host).IsLoopback() {
		parts := strings.Split(forwarded, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	return host
}

// ourServer reports a request from one of our own servers. With the VPN on,
// everyone on a server reaches the bot from that server's address, so a limit
// per address would make all of them share one allowance: Happ then fails to
// add or refresh a subscription while connected.
func (a *App) ourServer(ip string) bool {
	own, _ := a.ownIPs.Load().(map[string]bool)
	return own[ip]
}

// watchOwnIPs keeps the list of our servers' addresses fresh.
func (a *App) watchOwnIPs(ctx context.Context) {
	for {
		hosts := a.fleet.Hosts()
		if u, err := url.Parse(a.cfg.PublicURL); err == nil && u.Hostname() != "" {
			hosts = append(hosts, u.Hostname())
		}
		own := map[string]bool{}
		for _, host := range hosts {
			if ip := net.ParseIP(host); ip != nil {
				own[ip.String()] = true
				continue
			}
			lookup, cancel := context.WithTimeout(ctx, 10*time.Second)
			addrs, err := net.DefaultResolver.LookupHost(lookup, host)
			cancel()
			for _, addr := range addrs {
				own[addr] = true
			}
			if err != nil {
				log.Printf("own address %s: %v", host, err)
			}
		}
		a.ownIPs.Store(own)
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Minute):
		}
	}
}

func (a *App) limited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ip := clientIP(r); !a.ourServer(ip) && !a.limiter.allow(ip, time.Now()) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		next(w, r)
	}
}

// api is the common door of the Mini App: rate limit, then the signature
// check. The reason for a refusal goes to the log, never to the caller.
func (a *App) api(next func(http.ResponseWriter, *http.Request, webUser)) http.HandlerFunc {
	return a.limited(func(w http.ResponseWriter, r *http.Request) {
		u, err := a.appUser(r)
		if err != nil {
			log.Printf("api auth: %v", err)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		a.ensureUser(u.ID, u.Username, u.LanguageCode, 0, sourceMiniApp)
		next(w, r, u)
	})
}

func sendJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write json: %v", err)
	}
}

// requestLang prefers the language the device itself asks for. Someone can have
// a Russian Telegram and an English phone, and the phone is what they read.
func requestLang(r *http.Request, account string) string {
	asked := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept-Language")))
	switch {
	case asked == "":
		return account
	case strings.HasPrefix(asked, "ru"):
		return "ru"
	}
	return "en"
}

// handleSub serves the list of servers to the VPN app. The list is built for
// this moment: bad servers are gone and healthy ones fill in, so a client that
// refreshes hourly drifts away from trouble with nobody touching anything.
func (a *App) handleSub(w http.ResponseWriter, r *http.Request) {
	id, rec, d, ok := a.users.FindDevice(r.PathValue("token"))
	if !ok || !rec.Active(time.Now()) {
		http.NotFound(w, r)
		return
	}
	if phone, ok := phoneFrom(r); ok && a.notePhone(id, d, phone, time.Now()) {
		http.NotFound(w, r) // a phone the owner cut off
		return
	}
	// The account choice follows bot language changes even on a phone using
	// another system language. Keep one snapshot for names and descriptions.
	lang := cmpOr(rec.Lang, "ru")
	w.Header().Set("Content-Language", lang)
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var lines []string
	tier := planOf(rec).Servers
	panels := a.fleet.ForDevice(tier, d.ID)
	happ := strings.Contains(strings.ToLower(r.UserAgent()), "happ")
	jsonProfiles := happ || strings.Contains(strings.ToLower(r.UserAgent()), "incy")
	if jsonProfiles {
		panels = a.fleet.withEntryAlternatives(panels)
	}
	for _, p := range panels {
		found, err := p.SubLines(ctx, d.ID, lang)
		if err != nil {
			log.Printf("%s: subscription: %v", p.Name(), err)
			continue
		}
		lines = append(lines, found...)
		if p.cfg.EntryGroup == "moscow" {
			lines = append(lines, a.fleet.moscowExitLines(found, lang, tier)...)
		}
	}
	balanced := jsonProfiles && hasEntryAlternatives(panels)
	if !balanced {
		lines = lines[:min(len(lines), subscriptionMax)] // the steadiest come first
	}
	if len(lines) == 0 {
		// A failure keeps the app on its last good list; an empty one would wipe it.
		http.Error(w, "temporarily unavailable", http.StatusBadGateway)
		return
	}
	a.dressHapp(w.Header(), lang, rec)
	if happ {
		w.Header().Set("Subscriptions-Sort-Type", "ping")
	}
	if onComputer(r) {
		w.Header().Set("No-Limit-Enabled", "1")
	}
	if balanced {
		profiles, err := balancedProfiles(lines, lang)
		if err != nil {
			log.Printf("balanced subscription: %v", err)
			http.Error(w, "temporarily unavailable", http.StatusBadGateway)
			return
		}
		if happ && len(profiles) > 0 {
			if a.cfg.AdminID != 0 && id == a.cfg.AdminID && r.URL.Query().Get("transport") == "trial" {
				profiles = append(profiles, addAutoTransportReserve(profiles[0], panels, d.ID, lang)...)
			}
			if isHappIOS(r) {
				useSequentialAutoProbes(profiles[0])
			}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		sendJSON(w, profiles)
		return
	}
	body := base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))
	if strings.Contains(strings.ToLower(r.UserAgent()), "happ") {
		// Happ also reads its settings from "#key: value" lines at the top of
		// a plain subscription (happ.su dev-docs). Some builds ignore the
		// headers, so the same settings go here too. Only Happ gets this
		// form: other apps receive the usual base64 list.
		body = strings.Join(append(happBodyLines(w.Header()), lines...), "\n")
	}
	if _, err := w.Write([]byte(body)); err != nil {
		log.Printf("write subscription: %v", err)
	}
}

func isHappIOS(r *http.Request) bool {
	system := strings.ToLower(r.Header.Get("X-Device-Os") + " " + r.UserAgent())
	return strings.Contains(system, "ios") || strings.Contains(system, "iphone") || strings.Contains(system, "ipados") || strings.Contains(system, "ipad")
}

// onComputer reports a desktop app, from the system the app names in its
// x-device-os header or its user agent. Unknown counts as a phone.
func onComputer(r *http.Request) bool {
	system := strings.ToLower(r.Header.Get("X-Device-Os") + " " + r.UserAgent())
	if strings.Contains(system, "android") || strings.Contains(system, "ios") || strings.Contains(system, "iphone") {
		return false
	}
	for _, desktop := range []string{"windows", "macos", "mac os", "darwin", "linux"} {
		if strings.Contains(system, desktop) {
			return true
		}
	}
	return false
}

// happBodyLines repeats the app settings already set as headers, in the
// "#key: value" form Happ reads from a subscription body.
func happBodyLines(h http.Header) []string {
	var out []string
	if id := h.Get("Providerid"); id != "" {
		out = append(out, "#providerid "+id)
	}
	for _, key := range []string{"ping-type", "check-url-via-proxy", "proxy-ping-mode", "ping-result",
		"subscriptions-sort-type", "subscription-auto-update-enable", "subscription-auto-update-open-enable"} {
		if value := h.Get(key); value != "" {
			out = append(out, "#"+key+": "+value)
		}
	}
	return out
}

// directGames are started as these programs on Windows. Fortnite is not here:
// its voice chat and much else do not work from Russia without the VPN.
var directGames = []string{"cs2.exe", "dota2.exe", "VALORANT-Win64-Shipping.exe"}

// dressHapp fills in what Happ shows around the server list: our name, buttons
// for support and the bot, the end date, and a note written for this person.
func (a *App) dressHapp(h http.Header, lang string, rec UserRecord) {
	encoded := func(text string) string {
		return "base64:" + base64.StdEncoding.EncodeToString([]byte(text))
	}
	botURL := "https://t.me/" + a.username
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Profile-Title", encoded("Freeward VPN"))
	h.Set("Profile-Update-Interval", "1")
	h.Set("Profile-Web-Page-Url", botURL)
	h.Set("Support-Url", "https://t.me/"+a.cfg.Support)
	h.Set("Announce", encoded(a.happNote(lang, rec, time.Now())))
	h.Set("Hide-Settings", "1")  // nothing to break by accident, and no address to resell
	h.Set("Routing-Enable", "0") // the server decides what goes where
	// Games stay outside the tunnel on Windows. Their UDP suffers inside a TCP
	// tunnel, every extra hop adds delay, and anti-cheat systems dislike VPNs.
	h.Set("Per-App-Proxy-Mode-Windows", "bypass")
	// Set, not Add: Add would never take a game off the list again.
	h.Set("Per-App-Proxy-List-Windows-Set", strings.Join(directGames, ","))
	// Long game sessions lag until a reconnect when every UDP flow shares one
	// connection. Not worth it here.
	h.Set("Mux-Enable", "0")
	// Unlimited mode lifts Happ's own memory cap. Phones keep it off: iOS
	// kills a VPN that outgrows its memory, and the icon stays on while
	// nothing gets through until a reconnect. handleSub turns it on for
	// computers, where long game sessions lagged with the cap.
	h.Set("No-Limit-Enabled", "0")
	// Measure the whole road abroad, as people mean "ping": phone → Moscow →
	// the chosen country → a site there and back. A plain proxy check redoes
	// every handshake on each ping and read 170↔600 ms though the VPN was
	// fast; keepalive reuses one open connection, so the number is the real
	// round trip (about 50–70 ms). Cloudflare answers from a node next to each
	// exit, so the far end adds almost nothing. A TCP check would show only the
	// first hop to Moscow (10–20 ms), which is true but not what people ask.
	h.Set("Ping-Type", "proxy-head")
	h.Set("Proxy-Ping-Mode", "keepalive")
	h.Set("Check-Url-Via-Proxy", "https://cp.cloudflare.com/generate_204")
	h.Set("Ping-Result", "time")
	expire := int64(0)
	if !rec.Lifetime() {
		expire = rec.ExpiresMs / 1000
	}
	h.Set("Subscription-Userinfo", fmt.Sprintf("upload=0; download=0; total=0; expire=%d", expire))
	if a.cfg.HappProviderID == "" {
		return
	}
	h.Set("Providerid", a.cfg.HappProviderID)
	h.Set("Sub-Expire", "1")
	h.Set("Sub-Expire-Button-Link", botURL)
	h.Set("Subscription-Autoconnect", "1")
	h.Set("Subscription-Autoconnect-Type", "lowestdelay") // the fastest server for this person
	h.Set("Notification-Subs-Expire", "1")
	h.Set("Subscription-Ping-Onopen-Enabled", "1")
	h.Set("Subscriptions-Expand-Now", "1")
	// The list refreshes hourly (the shortest Happ allows) and also every
	// time the app is opened, so a change reaches people at once.
	h.Set("Subscription-Auto-Update-Enable", "1")
	h.Set("Subscription-Auto-Update-Open-Enable", "1")
}

// happNote is the announcement line. Happ allows 200 characters.
func (a *App) happNote(lang string, rec UserRecord, now time.Time) string {
	day := time.UnixMilli(rec.ExpiresMs).In(moscow).Format("02.01.2006")
	switch {
	case rec.Lifetime():
		return plain(lang, "happ_ever", a.username)
	case time.UnixMilli(rec.ExpiresMs).Sub(now) < renewSoon:
		return plain(lang, "happ_soon", day, a.username)
	}
	return plain(lang, "happ_active", day, a.username)
}

// connectPage opens a VPN app on a tap: a real gesture is what lets an in-app
// browser (Telegram's above all) hand off to an app's own link scheme. An
// automatic redirect or an intent:// link shows "file not found" there
// instead, so this page never opens anything by itself.
//
// Happ comes first. It is often missing from someone's App Store (it is
// removed by region now and then), so the same subscription can go into Incy
// or v2RayTun instead: each card has "add" and "download", and whichever app
// the person can get will do.
var connectPage = template.Must(template.New("connect").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Freeward VPN</title>
<style>
body{margin:0;min-height:100vh;display:grid;place-items:center;font:17px/1.5 system-ui,sans-serif;background:#fff;color:#0e0e10;text-align:center}
main{box-sizing:border-box;width:100%;max-width:420px;padding:24px}
h1{margin:0 0 8px}
section{margin:18px 0;padding:16px;border-radius:18px;background:#f6f6f8}
h2{margin:0 0 6px;font-size:18px}
a{display:block;box-sizing:border-box;width:100%;padding:16px;border-radius:14px;font-weight:600;text-decoration:none;margin:8px 0 0}
details{margin:18px 0;padding:16px;border-radius:18px;background:#f6f6f8;text-align:left}
summary{font-weight:600;cursor:pointer}
ol{margin:10px 0 0;padding-left:22px}li{margin:6px 0}
.primary{background:#0e0e10;color:#fff}
.ghost{background:#e9e9ee;color:#0e0e10}
p.small{color:#8a8a92;font-size:14px;margin:6px 0 0}
@media(prefers-color-scheme:dark){body{background:#0f0f11;color:#ececef}section,details{background:#18181c}.primary{background:#ececef;color:#0f0f11}.ghost{background:#26262c;color:#ececef}}
</style></head>
<body><main>
<h1>Freeward VPN</h1><p>{{.Hint}}</p>
{{range $i, $app := .Apps}}{{if eq $i 1}}<p class="small">{{$.Other}}</p>{{end}}
<section><h2>{{$app.Name}}</h2>{{if $app.Note}}<p class="small">{{$app.Note}}</p>{{end}}
<a class="{{if eq $i 0}}primary{{else}}ghost{{end}}" href="{{$app.Add}}">{{$app.AddLabel}}</a>
<a class="ghost" href="{{$app.Store}}">{{$app.StoreLabel}}</a>
{{with $app.Second}}<a class="ghost" href="{{.URL}}">{{.Label}}</a>{{end}}</section>
{{end}}
{{if .Region}}<details><summary>{{.RegionTitle}}</summary><ol>{{range .Region}}<li>{{.}}</li>{{end}}</ol></details>{{end}}
<p class="small">{{.Note}}</p>
</main></body></html>`))

// vpnApp is one app the subscription can go into, as a page shows it.
type vpnApp struct {
	Name, AddLabel, StoreLabel, Note string
	Add, Store                       template.URL
	Second                           *vpnLink // another way to download, such as the APK
}

type vpnLink struct {
	Label string
	URL   template.URL
}

// spareApp is the app that takes our subscription when Happ cannot be had.
// Only Incy, by the owner's choice: the other clients are not offered. Its
// add link: docs.incy.cc/deep-links (incy://import/<url>). The App Store
// address carries no country, so it opens in the person's own region.
type spareApp struct {
	name, scheme, store string
	apple               string // App Store id, checked against the Russian store
}

var spareApps = map[string][]spareApp{
	"ios":     {{name: "Incy", scheme: "incy://import/", store: "https://apps.apple.com/app/id6756943388", apple: "6756943388"}},
	"android": {{name: "Incy", scheme: "incy://import/", store: "https://play.google.com/store/apps/details?id=llc.itdev.incy"}},
}

// happApple is Happ's App Store id, and happAPK its own Android build.
const (
	happApple = "6504287215"
	happAPK   = "https://github.com/Happ-proxy/happ-android/releases/latest/download/Happ.apk"
)

// vpnApps lists Happ and then Incy for this system. On iOS an app missing
// from the Russian store says it downloads with an Apple ID of another country.
func (a *App) vpnApps(system, lang, sub string) []vpnApp {
	happ := vpnApp{
		Name: "Happ", AddLabel: plain(lang, "family_add"), StoreLabel: plain(lang, "family_download"),
		Add: template.URL("happ://add/" + sub), Store: template.URL(appLink(cmpOr(system, "android"), lang)),
	}
	switch {
	case system == "ios" && !a.inRussianStore(happApple):
		happ.Note = plain(lang, "app_note_region")
	case system == "android" || system == "":
		happ.Second = &vpnLink{plain(lang, "app_apk"), template.URL(happAPK)}
	}
	apps := []vpnApp{happ}
	for _, spare := range spareApps[system] {
		app := vpnApp{
			Name: spare.name, AddLabel: plain(lang, "app_add", spare.name), StoreLabel: plain(lang, "app_download", spare.name),
			Add: template.URL(spare.scheme + sub), Store: template.URL(spare.store),
		}
		if spare.apple != "" && !a.inRussianStore(spare.apple) {
			app.Note = plain(lang, "app_note_region")
		}
		apps = append(apps, app)
	}
	return apps
}

// regionSteps is the way to another App Store country, shown on iPhones while
// Happ is missing from the Russian one.
func (a *App) regionSteps(system, lang string) []string {
	if system != "ios" || a.inRussianStore(happApple) {
		return nil
	}
	return strings.Split(plain(lang, "region_steps"), "\n")
}

// inRussianStore reports what Apple last said about an app in the Russian
// App Store. Before the first answer every app counts as there.
func (a *App) inRussianStore(id string) bool {
	gone, ok := a.storeGone.Load().(map[string]bool)
	return !ok || !gone[id]
}

// watchAppStore asks Apple every few hours which apps the Russian App Store
// has, so the connect page never sends anyone to a missing app.
func (a *App) watchAppStore(ctx context.Context) {
	ids := []string{happApple}
	for _, spare := range spareApps["ios"] {
		if spare.apple != "" {
			ids = append(ids, spare.apple)
		}
	}
	for {
		if gone, err := a.storeLookup(ctx, ids); err != nil {
			log.Printf("app store lookup: %v", err)
		} else {
			a.storeGone.Store(gone)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(6 * time.Hour):
		}
	}
}

// storeLookup returns the ids Apple does not list in the Russian store.
func (a *App) storeLookup(ctx context.Context, ids []string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		a.storeEndpoint+"?country=ru&id="+strings.Join(ids, ","), nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var found struct {
		Results []struct {
			TrackID int64 `json:"trackId"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&found); err != nil {
		return nil, err
	}
	gone := map[string]bool{}
	for _, id := range ids {
		gone[id] = true
	}
	for _, r := range found.Results {
		delete(gone, strconv.FormatInt(r.TrackID, 10))
	}
	return gone, nil
}

// handleConnect opens the VPN app with the key already filled in. Telegram
// buttons cannot point at an app directly, so this small page makes that last
// hop, and it offers the download when the app is not installed yet.
func (a *App) handleConnect(w http.ResponseWriter, r *http.Request) {
	id, rec, d, ok := a.users.FindDevice(r.PathValue("token"))
	if !ok || !rec.Active(time.Now()) {
		http.NotFound(w, r)
		return
	}
	lang := a.langOf(id)
	page := struct {
		Lang, Hint, Other, Note, RegionTitle string
		Apps                                 []vpnApp
		Region                               []string
	}{
		Lang: lang, Hint: plain(lang, "connect_hint"), Other: plain(lang, "connect_spares"), Note: plain(lang, "connect_note"),
		RegionTitle: plain(lang, "region_title"), Region: a.regionSteps(systemOf(r.UserAgent()), lang),
		// The address is built here from a stored token, never from the request.
		Apps: a.vpnApps(systemOf(r.UserAgent()), lang, a.subLink(d)),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := connectPage.Execute(w, page); err != nil {
		log.Printf("connect page: %v", err)
	}
}

var familyPage = template.Must(template.New("family").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Freeward VPN</title>
<style>
body{margin:0;min-height:100vh;display:grid;place-items:center;font:18px/1.45 system-ui,sans-serif;background:#fff;color:#0e0e10}
main{box-sizing:border-box;width:100%;max-width:440px;padding:24px}
h1{font-size:28px;margin:0 0 20px}
ol{list-style:none;margin:0;padding:0}
li{margin:0 0 22px}
b{display:block;margin-bottom:10px}
a{display:block;padding:18px;border-radius:16px;background:#0e0e10;color:#fff;font-weight:600;text-align:center;text-decoration:none;margin-top:8px}
p{color:#6d6d75;font-size:15px}
@media(prefers-color-scheme:dark){body{background:#0e0e10;color:#fff}a{background:#fff;color:#0e0e10}p{color:#92929b}}
</style></head><body><main>
<h1>{{.Title}}</h1>
<ol>
<li><b>1. {{.Step1}}</b>{{range .Downloads}}<a href="{{.URL}}">{{.Label}}</a>{{end}}</li>
<li><b>2. {{.Step2}}</b><a href="{{.Deep}}">{{.Add}}</a></li>
<li><b>3. {{.Step3}}</b></li>
</ol>
<p>{{.Keep}}</p>
{{if .Spares}}<p>{{.Other}}</p>{{range .Spares}}<b>{{.Name}}</b><a href="{{.Store}}">{{.StoreLabel}}</a><a href="{{.Add}}">{{.AddLabel}}</a>{{end}}{{end}}
</main></body></html>`))

type familyLink struct{ URL, Label string }

// systemOf reads which device opened the page, so one download button is enough.
func systemOf(agent string) string {
	agent = strings.ToLower(agent)
	switch {
	case strings.Contains(agent, "iphone"), strings.Contains(agent, "ipad"):
		return "ios"
	case strings.Contains(agent, "android"):
		return "android"
	case strings.Contains(agent, "windows"):
		return "windows"
	case strings.Contains(agent, "macintosh"):
		return "mac"
	}
	return ""
}

// handleFamily sets up a device for someone with no bot and no account. The
// secret address is the whole permission, like the key it stands for.
func (a *App) handleFamily(w http.ResponseWriter, r *http.Request) {
	id, rec, d, ok := a.users.FindDevice(r.PathValue("token"))
	if !ok || !rec.Active(time.Now()) {
		http.NotFound(w, r)
		return
	}
	// Keep pages opened from the bot in the selected account language.
	lang := a.langOf(id)
	systems := []string{"ios", "android", "windows", "mac"}
	if found := systemOf(r.UserAgent()); found != "" {
		systems = []string{found}
	}
	var downloads []familyLink
	for _, system := range systems {
		label := plain(lang, "family_download")
		if len(systems) > 1 {
			label += ": " + plain(lang, "device_word_"+system)
		}
		downloads = append(downloads, familyLink{appLink(system, lang), label})
	}
	page := struct {
		Lang, Title, Step1, Step2, Step3, Add, Keep, Other string
		Downloads                                          []familyLink
		Deep                                               template.URL
		Spares                                             []vpnApp
	}{
		Lang: lang, Title: plain(lang, "family_title"), Step1: plain(lang, "family_1"), Step2: plain(lang, "family_2"),
		Step3: plain(lang, "family_3"), Add: plain(lang, "family_add"), Keep: plain(lang, "family_keep"),
		Downloads: downloads,
		// The address is built here from a stored token, never from the request.
		Deep:  template.URL("happ://add/" + a.subLink(d)),
		Other: plain(lang, "connect_spares"),
	}
	if len(systems) == 1 {
		page.Spares = a.vpnApps(systems[0], lang, a.subLink(d))[1:] // Happ is already the main steps
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := familyPage.Execute(w, page); err != nil {
		log.Printf("family page: %v", err)
	}
}

type planOption struct {
	Letter    string `json:"letter"`
	Name      string `json:"name"`
	Term      string `json:"term"`
	Until     string `json:"until"`
	Months    int    `json:"months"`
	Price     int    `json:"price"`
	Users     string `json:"users"`
	UserAdd   int    `json:"user_add"`
	Servers   string `json:"servers"`
	ServerAdd int    `json:"server_add"`
	OnSale    bool   `json:"on_sale"` // false: this server tier gives nothing yet
}

type deviceInfo struct {
	Slot    string `json:"slot"`
	Name    string `json:"name"`
	Link    string `json:"link"`
	Connect string `json:"connect"`
	Family  string `json:"family"`
}

type meResponse struct {
	Name         string       `json:"name"`
	Lang         string       `json:"lang"`
	Active       bool         `json:"active"`
	Lifetime     bool         `json:"lifetime"`
	Trial        bool         `json:"trial"`
	TrialText    string       `json:"trial_text"`
	Status       string       `json:"status"`
	Plan         string       `json:"plan"`
	PlanCode     string       `json:"plan_code"`
	Until        string       `json:"until"`
	Left         string       `json:"left"`
	ExpiresMs    int64        `json:"expires_ms,omitempty"` // for the app's countdown
	Percent      int          `json:"percent"`
	Soon         bool         `json:"soon"`
	Paused       bool         `json:"paused"`
	PausedLeft   string       `json:"paused_left"`
	PausedLeftMs int64        `json:"paused_left_ms,omitempty"`
	CanPause     bool         `json:"can_pause"`
	RefFriends   int          `json:"ref_friends"`
	GiveMax      int          `json:"give_max"`
	Link         string       `json:"link"`
	Connect      string       `json:"connect"`
	Devices      []deviceInfo `json:"devices"`
	MaxDevices   int          `json:"max_devices"`
	Ref          string       `json:"ref"`
	RefPercent   int          `json:"ref_percent"`
	RefMax       int          `json:"ref_max"`
	RefBonus     int          `json:"ref_bonus"`
	Friends      int          `json:"friends"`
	Earned       int          `json:"earned"`
	Balance      int          `json:"balance"`
	Options      []planOption `json:"options"`
	Card         bool         `json:"card"`
	SBP          bool         `json:"sbp"`
	PlategaMin   int          `json:"platega_min,omitempty"`
	PlategaMax   int          `json:"platega_max,omitempty"`
	Crypto       bool         `json:"crypto"`
	StarRub      float64      `json:"star_rub"`
	Support      string       `json:"support"`
	Terms        string       `json:"terms"`
	Privacy      string       `json:"privacy"`
	Channel      string       `json:"channel"`
	Source       string       `json:"source"`
}

// buildMe shows the page exactly what the bot would say. The status sentence
// comes from the same place, so the two can never disagree.
func (a *App) buildMe(u webUser) meResponse {
	rec, _ := a.users.Get(u.ID)
	c := a.chatFor(context.Background(), u.ID)
	now := time.Now()
	me := meResponse{
		Name:       u.FirstName,
		Lang:       c.lang,
		Active:     rec.Active(now),
		Lifetime:   rec.Lifetime(),
		Trial:      !rec.TrialUsed && len(rec.Devices) == 0,
		TrialText:  span(a.cfg.TrialHours, c.lang),
		Status:     emojiFree(c.statusLine(rec)),
		Plan:       c.planWords(rec),
		PlanCode:   planOf(rec).Code(),
		Devices:    []deviceInfo{}, // a newcomer gets [], never null: the page reads it as a list
		MaxDevices: a.maxDevices(rec),
		Ref:        a.refLink(u.ID),
		RefPercent: a.cfg.RefPercent,
		RefMax:     a.cfg.RefMaxRub,
		RefBonus:   a.cfg.RefBonusDays,
		Friends:    rec.RefCount,
		Earned:     rec.RefEarned,
		Balance:    rec.Balance,
		Card:       a.cfg.CardEnabled(),
		SBP:        a.cfg.SBPEnabled(),
		Crypto:     a.cfg.CryptoEnabled(),
		StarRub:    a.cfg.StarRub,
		Support:    a.cfg.Support,
		Terms:      languageURL(a.termsURL(), c.lang),
		Privacy:    languageURL(a.privacyURL(), c.lang),
		Channel:    a.cfg.ChannelURL,
		Source:     a.cfg.SourceURL,
	}
	if a.cfg.plategaAvailable(u.ID, PaymentMaxRub) {
		me.PlategaMin = max(1, a.cfg.PlategaMinRub)
		me.PlategaMax = PaymentMaxRub
	}
	if me.Active && !me.Lifetime {
		left := time.UnixMilli(rec.ExpiresMs).Sub(now)
		me.Until = time.UnixMilli(rec.ExpiresMs).In(moscow).Format("02.01.2006")
		me.ExpiresMs = rec.ExpiresMs
		me.Left = span(max(int(left.Hours()), 1), c.lang)
		me.Percent = min(100, int(100*left/max(a.duration(planOf(rec)), time.Hour)))
		me.Soon = left < renewSoon
	}
	me.RefFriends = rec.RefFriends
	me.GiveMax = giveMax(rec, now)
	me.Paused = rec.Paused()
	me.CanPause = me.Active && !me.Lifetime &&
		time.UnixMilli(rec.ExpiresMs).Sub(now) >= pauseMin && now.Sub(time.UnixMilli(rec.LastPauseMs)) >= pauseCooldown
	if me.Paused {
		me.PausedLeft = pausedTime(rec, c.lang)
		me.PausedLeftMs = rec.PausedLeftMs
	}
	if d, ok := pickDevice(rec, ""); ok && me.Active {
		me.Link, me.Connect = a.subLink(d), a.connectURL(d)
	}
	for _, d := range rec.Devices {
		me.Devices = append(me.Devices, deviceInfo{d.Slot, c.deviceName(d), a.subLink(d), a.connectURL(d), a.familyURL(d)})
	}
	plan := planOf(rec)
	for tier := range tierCount {
		spec := a.cfg.Tiers[tier]
		plan.Duration = tier
		until := ""
		if !me.Lifetime && !me.Paused {
			end := extendedUntil(rec, a.paidLength(rec, plan, a.cfg.Price(plan)-rec.Balance))
			until = time.UnixMilli(end).In(moscow).Format("02.01.2006")
		}
		me.Options = append(me.Options, planOption{
			Letter: tier.Letter(), Name: tier.Name(), Term: span(spec.Hours, c.lang), Until: until,
			Months: a.cfg.Months(Plan{Duration: tier}), Price: spec.DurationPrice,
			Users: amount(c.lang, spec.Users, "device"), UserAdd: spec.UsersPrice,
			Servers: amount(c.lang, a.fleet.Count(tier), "server"), ServerAdd: spec.ServersPrice,
			OnSale: slices.Contains(a.fleet.ServerTiers(), tier),
		})
	}
	return me
}

func (a *App) handleMe(w http.ResponseWriter, _ *http.Request, u webUser) {
	sendJSON(w, a.buildMe(u))
}

// handleLive answers separately from /api/me because it has to ask every
// server, and the page should not wait for that before it can appear.
func (a *App) handleLive(w http.ResponseWriter, _ *http.Request, u webUser) {
	type liveDevice struct {
		State  string `json:"state"`
		Online bool   `json:"online"`
	}
	type liveServer struct {
		Name string `json:"name"`
		Up   bool   `json:"up"`
		Week string `json:"week"` // share of checks passed this week; empty for a new server
	}
	answer := struct {
		Devices map[string]liveDevice `json:"devices"`
		Servers []liveServer          `json:"servers"`
	}{Devices: make(map[string]liveDevice), Servers: []liveServer{}}
	rec, _ := a.users.Get(u.ID)
	c := a.chatFor(context.Background(), u.ID)
	online, last := a.fleet.Presence()
	for _, d := range rec.Devices {
		answer.Devices[d.Slot] = liveDevice{emojiFree(c.deviceState(d, online, last)), online[d.Email]}
	}
	for _, s := range a.fleet.PublicHealth() {
		week := ""
		if percent, known := a.fleet.Uptime(s.Panel, time.Now()); known {
			week = uptimeShown(percent, c.lang)
		}
		answer.Servers = append(answer.Servers, liveServer{s.Name(c.lang), s.Up, week})
	}
	sendJSON(w, answer)
}

// handleDoctor runs the same check as the bot's "VPN isn't working" button.
func (a *App) handleDoctor(w http.ResponseWriter, _ *http.Request, u webUser) {
	c := a.chatFor(context.Background(), u.ID)
	key := c.doctorKey()
	sendJSON(w, map[string]string{"key": key, "text": emojiFree(plain(c.lang, key))})
}

// handleDevice adds, renames or deletes a device. The slot is only ever looked
// up in the account of the person asking, so it cannot reach anyone else's.
func (a *App) handleDevice(w http.ResponseWriter, r *http.Request, u webUser) {
	var request struct {
		Action string `json:"action"`
		Slot   string `json:"slot"`
		Name   string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var err error
	switch request.Action {
	case "add":
		_, err = a.addDevice(u.ID)
	case "rename":
		name := []rune(strings.TrimSpace(request.Name))
		if len(name) == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		err = a.renameDevice(u.ID, request.Slot, string(name[:min(len(name), 24)]))
	case "remove":
		err = a.removeDevice(u.ID, request.Slot)
	case "reissue":
		_, err = a.reissueDevice(u.ID, request.Slot)
	default:
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	switch {
	case errors.Is(err, errDeviceLimit):
		http.Error(w, "device limit", http.StatusConflict)
	case errors.Is(err, errNoDevice):
		http.Error(w, "no such device", http.StatusNotFound)
	case err != nil:
		log.Printf("device %s: %v", request.Action, err)
		http.Error(w, "try again later", http.StatusInternalServerError)
	default:
		sendJSON(w, a.buildMe(u))
	}
}

func (a *App) handleLang(w http.ResponseWriter, r *http.Request, u webUser) {
	var request struct {
		Lang string `json:"lang"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if _, known := texts[request.Lang]; !known {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if _, err := a.users.Update(u.ID, func(r *UserRecord) error {
		r.Lang = request.Lang
		return nil
	}); err != nil {
		log.Printf("language for %d: %v", u.ID, err)
		http.Error(w, "try again later", http.StatusInternalServerError)
		return
	}
	sendJSON(w, a.buildMe(u))
}

// handleTrial is POST because a browser may repeat a GET on its own, and a
// repeat must never be able to create anything.
func (a *App) handleTrial(w http.ResponseWriter, _ *http.Request, u webUser) {
	if _, err := a.startTrial(u.ID); err != nil && !errors.Is(err, errHasKey) {
		log.Printf("trial for %d: %v", u.ID, err)
		http.Error(w, "try again later", http.StatusInternalServerError)
		return
	}
	sendJSON(w, a.buildMe(u))
}

// handleInvoice takes only a plan code. The price is worked out here, so a
// modified page cannot pay one star for a year.
func (a *App) handleInvoice(w http.ResponseWriter, r *http.Request, u webUser) {
	var request struct {
		Plan   string `json:"plan"`
		Gift   bool   `json:"gift"`
		To     string `json:"to"`
		Method string `json:"method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	plan, err := ParsePlan(request.Plan)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	friend := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(request.To), "@"))
	if request.Gift && friend != "" && !usernamePattern.MatchString(friend) {
		http.Error(w, "bad username", http.StatusBadRequest)
		return
	}
	plan.Servers = a.fleet.FitServers(plan.Servers)
	order, err := a.newOrder(u.ID, plan, request.Gift)
	if err == nil && request.Gift && friend != "" {
		order.GiftFor = friend
		err = a.orders.Put(order)
	}
	if err != nil {
		log.Printf("order for %d: %v", u.ID, err)
		http.Error(w, "try again later", http.StatusInternalServerError)
		return
	}
	var answer struct {
		Link string `json:"link,omitempty"`
		Page string `json:"page,omitempty"`
		Done bool   `json:"done,omitempty"`
	}
	if order.DueRub == 0 {
		answer.Done = a.settle(order, "balance:"+order.ID, 0, 0) == nil
		sendJSON(w, answer)
		return
	}
	if request.Method != "stars" && request.Method != "" {
		answer.Page, err = a.checkoutPage(r.Context(), order, request.Method, a.langOf(u.ID))
		if err != nil || answer.Page == "" {
			log.Printf("checkout %s: %v", request.Method, err)
			http.Error(w, "try again later", http.StatusInternalServerError)
			return
		}
		sendJSON(w, answer)
		return
	}
	c := a.chatFor(r.Context(), u.ID)
	title, text, prices := c.invoiceText(order, plan)
	answer.Link, err = a.bot.CreateInvoiceLink(r.Context(), &bot.CreateInvoiceLinkParams{
		Title:       title,
		Description: text,
		Payload:     invoicePrefix + order.ID,
		Currency:    "XTR",
		Prices:      prices,
	})
	if err != nil {
		log.Printf("invoice link: %v", err)
		http.Error(w, "try again later", http.StatusInternalServerError)
		return
	}
	sendJSON(w, answer)
}

// languageURL carries the bot language to public pages without exposing identity.
func languageURL(address, lang string) string {
	u, err := url.Parse(address)
	if err != nil || (lang != "ru" && lang != "en") {
		return address
	}
	q := u.Query()
	q.Set("lang", lang)
	u.RawQuery = q.Encode()
	return u.String()
}

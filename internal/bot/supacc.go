package main

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/tg"
)

// The support account answers people through a Business connection, which
// needs Telegram Premium on that account. Without Premium the server signs in
// to the account itself, like one more device, and the agent answers from it.
// The owner gets the app number and key at my.telegram.org once; the login
// code is typed on a web page, because Telegram cancels a code it sees in a
// message.

// supAccSaved is what is kept in the data folder, readable only by the bot.
// The session itself sits next to it in supacc.session.
type supAccSaved struct {
	AppID   int    `json:"app_id"`
	AppHash string `json:"app_hash"`
	Phone   string `json:"phone"`
}

func (a *App) supAccPath() string    { return a.cfg.DataDir + "/supacc.json" }
func (a *App) supAccSession() string { return a.cfg.DataDir + "/supacc.session" }

// telegramService is the account that sends login codes. It is never answered.
const telegramService = 777000

// supAccShape is "app id, key, phone" in one message.
var supAccShape = regexp.MustCompile(`^(\d{4,12})\s+([0-9a-fA-F]{32})\s+(\+?\d[\d\s()-]{8,20})$`)

// supportAccount is the signed in account, or one being signed in.
type supportAccount struct {
	saved  supAccSaved
	ctx    context.Context
	cancel context.CancelFunc
	client *telegram.Client
	ready  chan struct{} // closed once connected to Telegram
	signed chan struct{} // closed once signed in

	mu       sync.Mutex
	hash     string // phone code hash of the code sent last
	needPass bool
	self     int64
	name     string
	online   bool
	tries    int
	sent     map[int64]string // the last reply per chat, so it is not taken for the owner's
}

func (acc *supportAccount) status() (online bool, name string) {
	acc.mu.Lock()
	defer acc.mu.Unlock()
	return acc.online, acc.name
}

// loadSupAcc starts the saved account, if there is one.
func (a *App) loadSupAcc() {
	raw, err := os.ReadFile(a.supAccPath())
	if err != nil {
		return
	}
	var saved supAccSaved
	if json.Unmarshal(raw, &saved) != nil || saved.AppID == 0 {
		return
	}
	a.startSupAcc(saved)
}

// startSupAcc connects to Telegram as the support account and keeps
// reconnecting until stopped.
func (a *App) startSupAcc(saved supAccSaved) *supportAccount {
	a.stopSupAcc(false)
	ctx, cancel := context.WithCancel(context.Background())
	acc := &supportAccount{saved: saved, ctx: ctx, cancel: cancel,
		ready: make(chan struct{}), signed: make(chan struct{}), sent: map[int64]string{}}
	dispatch := tg.NewUpdateDispatcher()
	gaps := updates.New(updates.Config{Handler: dispatch})
	acc.client = telegram.NewClient(saved.AppID, saved.AppHash, telegram.Options{
		SessionStorage: &session.FileStorage{Path: a.supAccSession()},
		UpdateHandler:  gaps,
		Device: telegram.DeviceConfig{
			DeviceModel: "Freeward support", SystemVersion: "server", AppVersion: "1.0",
		},
	})
	dispatch.OnNewMessage(func(_ context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
		if m, ok := u.Message.(*tg.Message); ok {
			var user *tg.User
			if peer, ok := m.PeerID.(*tg.PeerUser); ok {
				user = e.Users[peer.UserID]
			}
			go a.onSupAccMessage(acc, accountWire{acc}, m, user)
		}
		return nil
	})
	a.supMu.Lock()
	a.supAcc = acc
	a.supMu.Unlock()

	go func() {
		var once sync.Once
		for wait := time.Second; ctx.Err() == nil; wait = min(wait*2, 5*time.Minute) {
			err := acc.client.Run(ctx, func(ctx context.Context) error {
				once.Do(func() { close(acc.ready) })
				wait = time.Second
				if s, err := acc.client.Auth().Status(ctx); err == nil && s.Authorized {
					acc.signedIn(s.User)
				}
				select {
				case <-acc.signed:
				case <-ctx.Done():
					return ctx.Err()
				}
				acc.mu.Lock()
				self := acc.self
				acc.mu.Unlock()
				log.Printf("support account online")
				return gaps.Run(ctx, acc.client.API(), self, updates.AuthOptions{})
			})
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, auth.ErrPasswordAuthNeeded) || tgUnauthorized(err) {
				log.Printf("support account signed out: %v", err)
				a.alert("The support account was signed out. Connect it again in Мои серверы → Аккаунт поддержки.")
				a.stopSupAcc(true)
				return
			}
			log.Printf("support account: %v, again in %s", err, wait)
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return
			}
		}
	}()
	return acc
}

// tgUnauthorized reports an error that means the session no longer works.
func tgUnauthorized(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return strings.Contains(text, "AUTH_KEY_UNREGISTERED") || strings.Contains(text, "SESSION_REVOKED") ||
		strings.Contains(text, "USER_DEACTIVATED")
}

func (acc *supportAccount) signedIn(user *tg.User) {
	acc.mu.Lock()
	defer acc.mu.Unlock()
	if acc.online {
		return
	}
	if user != nil {
		acc.self = user.ID
		acc.name = strings.TrimSpace(user.FirstName + " " + user.LastName)
		if user.Username != "" {
			acc.name = "@" + user.Username
		}
	}
	acc.online = true
	close(acc.signed)
}

// stopSupAcc disconnects the account; forget also signs it out and deletes
// what was saved.
func (a *App) stopSupAcc(forget bool) {
	a.supMu.Lock()
	acc := a.supAcc
	a.supAcc = nil
	a.supMu.Unlock()
	if acc != nil {
		if forget {
			if online, _ := acc.status(); online {
				ctx, cancel := context.WithTimeout(acc.ctx, 10*time.Second)
				if _, err := acc.client.API().AuthLogOut(ctx); err != nil {
					log.Printf("support account log out: %v", err)
				}
				cancel()
			}
		}
		acc.cancel()
	}
	if forget {
		for _, path := range []string{a.supAccPath(), a.supAccSession()} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("support account forget: %v", err)
			}
		}
	}
}

func (a *App) currentSupAcc() *supportAccount {
	a.supMu.Lock()
	defer a.supMu.Unlock()
	return a.supAcc
}

// sendCode asks Telegram to send a login code to the account.
func (acc *supportAccount) sendCode(ctx context.Context) error {
	select {
	case <-acc.ready:
	case <-time.After(30 * time.Second):
		return errors.New("Telegram did not answer")
	}
	sent, err := acc.client.Auth().SendCode(ctx, acc.saved.Phone, auth.SendCodeOptions{})
	if err != nil {
		return err
	}
	code, ok := sent.(*tg.AuthSentCode)
	if !ok {
		return errors.New("Telegram did not send a code")
	}
	acc.mu.Lock()
	acc.hash, acc.needPass, acc.tries = code.PhoneCodeHash, false, 0
	acc.mu.Unlock()
	return nil
}

var errNeedPassword = errors.New("2FA password needed")

// signIn finishes the login with the code, and the cloud password when the
// account has one.
func (acc *supportAccount) signIn(ctx context.Context, code, password string) error {
	acc.mu.Lock()
	hash, needPass := acc.hash, acc.needPass
	acc.tries++
	tries := acc.tries
	acc.mu.Unlock()
	if tries > 6 {
		return errors.New("too many tries; start again from the bot")
	}
	var done *tg.AuthAuthorization
	var err error
	if !needPass {
		done, err = acc.client.Auth().SignIn(ctx, acc.saved.Phone, code, hash)
		if errors.Is(err, auth.ErrPasswordAuthNeeded) {
			acc.mu.Lock()
			acc.needPass = true
			acc.mu.Unlock()
			if password == "" {
				return errNeedPassword
			}
			needPass = true
		}
	}
	if needPass {
		if password == "" {
			return errNeedPassword
		}
		done, err = acc.client.Auth().Password(ctx, password)
	}
	if err != nil {
		return err
	}
	user, _ := done.User.(*tg.User)
	acc.signedIn(user)
	return nil
}

// supportSide is what onSupAccMessage needs from the account; tests fake it.
type supportSide interface {
	selfID() int64
	say(ctx context.Context, user *tg.User, text string) error
	typing(ctx context.Context, user *tg.User)
}

type accountWire struct{ acc *supportAccount }

func (w accountWire) selfID() int64 {
	w.acc.mu.Lock()
	defer w.acc.mu.Unlock()
	return w.acc.self
}

func (w accountWire) say(ctx context.Context, user *tg.User, text string) error {
	_, err := message.NewSender(w.acc.client.API()).To(user.AsInputPeer()).Text(ctx, text)
	return err
}

func (w accountWire) typing(ctx context.Context, user *tg.User) {
	_, _ = w.acc.client.API().MessagesSetTyping(ctx, &tg.MessagesSetTypingRequest{
		Peer: user.AsInputPeer(), Action: &tg.SendMessageTypingAction{},
	})
}

// onSupAccMessage handles one message in the support account: from a
// customer it may be answered; from the owner it silences the agent there.
func (a *App) onSupAccMessage(acc *supportAccount, side supportSide, m *tg.Message, user *tg.User) {
	peer, ok := m.PeerID.(*tg.PeerUser)
	if !ok || m.Message == "" {
		return // groups and channels are not support
	}
	id := peer.UserID
	if id == side.selfID() || id == telegramService {
		return
	}
	if m.Out {
		acc.mu.Lock()
		ours := acc.sent[id] == m.Message
		acc.mu.Unlock()
		if !ours {
			a.desk.pause(id, time.Now().Add(humanTakeover))
		}
		return
	}
	if user == nil || user.Bot || user.Support || user.Deleted {
		return
	}
	ctx := acc.ctx
	a.answerSupport(ctx, supportIn{
		id: id, name: user.FirstName, langCode: user.LangCode, text: m.Message,
		say: func(text string) {
			acc.mu.Lock()
			acc.sent[id] = text
			acc.mu.Unlock()
			if err := side.say(ctx, user, text); err != nil {
				log.Printf("support account reply: %v", err)
			}
		},
		typing: func() { side.typing(ctx, user) },
	})
}

// --- the owner's screens -------------------------------------------------

func (c *chat) supAccView(note string) view {
	l := c.lang
	lines := []string{t(l, "supacc_title")}
	var rows [][]button
	if acc := c.a.currentSupAcc(); acc != nil {
		if online, name := acc.status(); online {
			lines = append(lines, t(l, "supacc_on", template.HTMLEscapeString(name)))
		} else {
			lines = append(lines, t(l, "supacc_connecting"))
		}
		rows = append(rows, row(action(plain(l, "btn_supacc_off"), "supacc_off", "x_circle")))
	} else {
		lines = append(lines, t(l, "supacc_off"))
		rows = append(rows, row(styled(action(plain(l, "btn_supacc_on"), "supacc_on", "support"), "success")))
	}
	if note != "" {
		lines = append(lines, "", note)
	}
	rows = append(rows, row(c.back("srv")))
	return view{"status", strings.Join(lines, "\n"), keyboard(rows...)}
}

func (c *chat) askSupAcc() {
	c.a.supWait.Store(c.id, true)
	c.show(view{"status", t(c.lang, "supacc_ask"), keyboard(
		row(link(plain(c.lang, "btn_supacc_site"), "https://my.telegram.org/apps", "settings")),
		row(c.back("supacc")),
	)})
}

// onSupAcc takes "app id, key, phone", connects and has Telegram send a code.
// The message holding them is deleted by onMessage straight after this returns.
func (c *chat) onSupAcc(text string) {
	again := keyboard(row(c.back("supacc")))
	parts := supAccShape.FindStringSubmatch(strings.TrimSpace(text))
	if parts == nil {
		c.a.supWait.Store(c.id, true)
		c.show(view{"status", t(c.lang, "supacc_bad"), again})
		return
	}
	appID, _ := strconv.Atoi(parts[1])
	phone := "+" + strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, parts[3])
	if len(phone) == 12 && strings.HasPrefix(phone, "+8") {
		phone = "+7" + phone[2:] // 8 900 … is how Russian numbers are often written
	}
	saved := supAccSaved{AppID: appID, AppHash: strings.ToLower(parts[2]), Phone: phone}
	_ = os.Remove(c.a.supAccSession()) // a new sign-in starts clean
	acc := c.a.startSupAcc(saved)
	ctx, cancel := context.WithTimeout(c.ctx, 40*time.Second)
	defer cancel()
	if err := acc.sendCode(ctx); err != nil {
		log.Printf("support account code: %v", err)
		c.a.stopSupAcc(true)
		c.show(view{"status", t(c.lang, "supacc_refused", template.HTMLEscapeString(err.Error())), again})
		return
	}
	if err := writePrivateJSON(c.a.supAccPath(), saved); err != nil {
		c.fail("save support account", err)
		return
	}
	token := newToken()
	c.a.supLogins.Store(token, time.Now().Add(15*time.Minute))
	page := c.a.cfg.PublicURL + "/supacc/" + token
	c.show(view{"status", t(c.lang, "supacc_code"), keyboard(
		row(styled(link(plain(c.lang, "btn_supacc_code"), page, "key"), "success")),
		row(c.back("supacc")),
	)})
}

func writePrivateJSON(path string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// --- the code page ---------------------------------------------------------

var supAccPage = template.Must(template.New("supacc").Parse(`<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Аккаунт поддержки</title>
<style>
body{margin:0;font:16px/1.5 system-ui,sans-serif;background:#f4f5f7;color:#16181d}
main{max-width:420px;margin:0 auto;padding:32px 16px}
h1{font-size:22px;margin:0 0 8px}p{margin:0 0 16px;color:#4a4f5a}
label{display:block;font-weight:600;margin:16px 0 6px}
input{box-sizing:border-box;width:100%;padding:12px;font-size:18px;border:1px solid #c9ced8;border-radius:10px;background:#fff;color:inherit}
button{margin-top:20px;width:100%;padding:14px;font-size:17px;font-weight:600;border:0;border-radius:10px;background:#2a7de1;color:#fff}
.note{margin-top:16px;padding:12px;border-radius:10px;background:#fff3d6}
.ok{background:#dcf5e3}
@media (prefers-color-scheme:dark){body{background:#15171c;color:#eceef2}p{color:#a5abb8}input{background:#1f232b;border-color:#3a404c}.note{background:#3a3220}.ok{background:#1f3a29}}
</style></head><body><main>
<h1>Аккаунт поддержки</h1>
{{if .Done}}<p class="note ok">Готово: аккаунт подключён. Можно закрыть страницу и вернуться в бота.</p>
{{else}}<p>Telegram прислал код в аккаунт поддержки. Введите его здесь.</p>
{{if .Note}}<p class="note">{{.Note}}</p>{{end}}
<form method="post">
<label for="code">Код из Telegram</label>
<input id="code" name="code" inputmode="numeric" autocomplete="one-time-code" {{if .NeedPass}}placeholder="уже введён"{{else}}required{{end}}>
<label for="password">Облачный пароль{{if not .NeedPass}}, если он есть{{end}}</label>
<input id="password" name="password" type="password" autocomplete="current-password" {{if .NeedPass}}required{{end}}>
<button type="submit">Подключить</button>
</form>{{end}}
</main></body></html>`))

func (a *App) handleSupAccPage(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	until, ok := a.supLogins.Load(token)
	acc := a.currentSupAcc()
	if !ok || time.Now().After(until.(time.Time)) || acc == nil {
		http.Error(w, "Ссылка устарела. Начните заново в боте.", http.StatusGone)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
	w.Header().Set("Cache-Control", "no-store")
	data := struct {
		Done, NeedPass bool
		Note           string
	}{}
	acc.mu.Lock()
	data.NeedPass = acc.needPass
	acc.mu.Unlock()
	if r.Method == http.MethodPost {
		code := strings.TrimSpace(r.FormValue("code"))
		password := r.FormValue("password")
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		err := acc.signIn(ctx, code, password)
		cancel()
		switch {
		case err == nil:
			a.supLogins.Delete(token)
			data.Done = true
			go a.tellSupAccOn()
		case errors.Is(err, errNeedPassword):
			data.NeedPass = true
			data.Note = "У аккаунта включён облачный пароль. Введите его."
		case errors.Is(err, auth.ErrPasswordInvalid):
			data.NeedPass = true
			data.Note = "Пароль не подошёл. Попробуйте ещё раз."
		default:
			log.Printf("support account sign in: %v", err)
			data.Note = "Не получилось: " + friendlyTgError(err)
		}
	}
	if err := supAccPage.Execute(w, data); err != nil {
		log.Printf("support account page: %v", err)
	}
}

func friendlyTgError(err error) string {
	text := err.Error()
	switch {
	case strings.Contains(text, "PHONE_CODE_INVALID"):
		return "код неверный. Проверьте и введите ещё раз."
	case strings.Contains(text, "PHONE_CODE_EXPIRED"):
		return "код устарел. Начните заново в боте."
	case strings.Contains(text, "FLOOD"):
		return "Telegram просит подождать. Попробуйте позже."
	}
	return text
}

// tellSupAccOn redraws the owner's menu once the account is connected.
func (a *App) tellSupAccOn() {
	if a.cfg.AdminID == 0 || a.bot == nil {
		return
	}
	c := a.chatFor(context.Background(), a.cfg.AdminID)
	rec, _ := a.users.Get(a.cfg.AdminID)
	c.msgID = rec.MenuMsg
	c.show(c.supAccView(t(c.lang, "supacc_done")))
}

func (c *chat) supAccOff() {
	c.a.stopSupAcc(true)
	c.show(c.supAccView(t(c.lang, "supacc_off_done")))
}

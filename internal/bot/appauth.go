package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// The phone app signs in through the bot, so no password ever exists:
//
//  1. The app asks for a login code and opens t.me/<bot>?start=app_<code>.
//  2. The bot shows "Sign in to the app on <device>?" with one button.
//  3. The app keeps asking about its code and receives a session token once.
//
// Only a hash of each token is stored, so the data file alone opens nothing.
// The app then calls the same API as the Mini App with "Authorization: app".

const (
	appLoginLife   = 10 * time.Minute
	appSessionsMax = 10 // per person; the oldest is signed out first
)

type appLogin struct {
	created time.Time
	device  string
	userID  int64 // set once the person confirms in the bot
	name    string
	token   string
}

type appSession struct {
	UserID    int64  `json:"user_id"`
	Name      string `json:"name,omitempty"`
	Device    string `json:"device,omitempty"`
	Phone     string `json:"phone,omitempty"` // phone key, for phone accounts
	CreatedMs int64  `json:"created_ms"`
}

type appSessionStore struct {
	mu   sync.Mutex
	path string
	byID map[string]appSession // token hash to session
}

func loadAppSessions(dir string) (*appSessionStore, error) {
	s := &appSessionStore{path: filepath.Join(dir, "app-sessions.json"), byID: make(map[string]appSession)}
	if err := readJSON(s.path, &s.byID); err != nil {
		return nil, err
	}
	if s.byID == nil {
		s.byID = make(map[string]appSession)
	}
	return s, nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *appSessionStore) find(token string) (appSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	got, ok := s.byID[tokenHash(token)]
	return got, ok
}

func (s *appSessionStore) add(token string, session appSession) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var mine []string
	for key, got := range s.byID {
		if got.UserID == session.UserID {
			mine = append(mine, key)
		}
	}
	slices.SortFunc(mine, func(a, b string) int { return int(s.byID[a].CreatedMs - s.byID[b].CreatedMs) })
	for len(mine) >= appSessionsMax {
		delete(s.byID, mine[0])
		mine = mine[1:]
	}
	s.byID[tokenHash(token)] = session
	return writeJSON(s.path, s.byID)
}

func (s *appSessionStore) drop(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byID, tokenHash(token))
	return writeJSON(s.path, s.byID)
}

// dropUser signs a person out of every phone, for "Delete my data".
func (s *appSessionStore) dropUser(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for key, got := range s.byID {
		if got.UserID == id {
			delete(s.byID, key)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return writeJSON(s.path, s.byID)
}

// loginCode is what fits in a Telegram start parameter: letters and digits.
var loginCode = regexp.MustCompile(`^[A-Z2-7]{26}$`)

// deviceLabel keeps what the app says about itself short and printable, since
// the bot shows it to the person.
func deviceLabel(raw string) string {
	clean := strings.Map(func(r rune) rune {
		if r < ' ' || r == '<' || r == '>' || r == '&' {
			return -1
		}
		return r
	}, strings.TrimSpace(raw))
	runes := []rune(clean)
	return string(runes[:min(len(runes), 40)])
}

// handleAppLogin starts a sign in and hands the app its bot link.
func (a *App) handleAppLogin(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Device string `json:"device"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&request)
	a.pruneAppLogins(time.Now())
	code := newToken()
	a.appLogins.Store(code, &appLogin{created: time.Now(), device: deviceLabel(request.Device)})
	sendJSON(w, map[string]any{
		"code":    code,
		"link":    "https://t.me/" + a.username + "?start=app_" + code,
		"tg":      "tg://resolve?domain=" + a.username + "&start=app_" + code,
		"expires": int(appLoginLife.Seconds()),
	})
}

// handleAppLoginWait answers 202 until the person confirms, then hands out
// the token exactly once.
func (a *App) handleAppLoginWait(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	value, ok := a.appLogins.Load(code)
	if !ok {
		http.NotFound(w, r)
		return
	}
	login := value.(*appLogin)
	a.appLoginMu.Lock()
	userID, token := login.userID, login.token
	a.appLoginMu.Unlock()
	if time.Since(login.created) > appLoginLife {
		a.appLogins.Delete(code)
		http.NotFound(w, r)
		return
	}
	if userID == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if _, taken := a.appLogins.LoadAndDelete(code); !taken {
		http.NotFound(w, r)
		return
	}
	sendJSON(w, map[string]string{"token": token})
}

func (a *App) handleAppLogout(w http.ResponseWriter, r *http.Request, _ webUser) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "app ")
	if err := a.appSessions.drop(token); err != nil {
		log.Printf("app logout: %v", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) pruneAppLogins(now time.Time) {
	a.appLogins.Range(func(key, value any) bool {
		if now.Sub(value.(*appLogin).created) > appLoginLife {
			a.appLogins.Delete(key)
		}
		return true
	})
}

// appSessionUser is the API caller behind an app token.
func (a *App) appSessionUser(token string) (webUser, error) {
	got, ok := a.appSessions.find(token)
	if !ok {
		return webUser{}, errors.New("unknown app session")
	}
	rec, _ := a.users.Get(got.UserID)
	return webUser{ID: got.UserID, FirstName: got.Name, Username: rec.Username, LanguageCode: rec.Lang}, nil
}

// askAppLogin is the bot screen behind the app's link. It warns plainly,
// because a stranger could send someone this link to borrow their account.
func (c *chat) askAppLogin(code string) {
	value, ok := c.a.appLogins.Load(code)
	if !ok || time.Since(value.(*appLogin).created) > appLoginLife {
		c.show(view{"help", t(c.lang, "app_gone"), keyboard(row(c.back("menu")))})
		return
	}
	device := value.(*appLogin).device
	if device == "" {
		device = plain(c.lang, "app_unknown")
	}
	c.show(view{"help", t(c.lang, "app_ask", device), keyboard(
		row(styled(action(plain(c.lang, "btn_app_ok"), "app_ok:"+code, "check"), "success")),
		row(action(plain(c.lang, "btn_app_no"), "app_no:"+code, "x")),
	)})
}

func (c *chat) confirmAppLogin(code, firstName string) {
	value, ok := c.a.appLogins.Load(code)
	if !loginCode.MatchString(code) || !ok || time.Since(value.(*appLogin).created) > appLoginLife {
		c.show(view{"help", t(c.lang, "app_gone"), keyboard(row(c.back("menu")))})
		return
	}
	login := value.(*appLogin)
	c.a.appLoginMu.Lock()
	if login.userID != 0 {
		c.a.appLoginMu.Unlock()
		c.show(view{"help", t(c.lang, "app_done"), keyboard(row(c.back("menu")))})
		return
	}
	token := newToken() + newToken()
	err := c.a.appSessions.add(token, appSession{UserID: c.id, Name: firstName, Device: login.device, CreatedMs: time.Now().UnixMilli()})
	if err == nil {
		login.userID, login.name, login.token = c.id, firstName, token
	}
	c.a.appLoginMu.Unlock()
	if err != nil {
		c.fail("app login", err)
		return
	}
	c.show(view{"help", t(c.lang, "app_done"), keyboard(row(c.back("menu")))})
}

func (c *chat) refuseAppLogin(code string) {
	c.a.appLogins.Delete(code)
	c.show(c.mainView())
}

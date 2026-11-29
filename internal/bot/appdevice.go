package main

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The phone app needs no Telegram and has no sign in screen: on its first
// start it sends the phone's own id (Android's id for this app, or a random
// id the iPhone keeps in its Keychain, which survives reinstalling) and gets
// an account named after the phone. The
// same phone always lands in the same account, so reinstalling neither loses
// a subscription nor gives a second free trial.
//
// Such accounts get ids far above any Telegram id, so nothing can confuse
// them with a person or a group, and the bot never tries to message them.

const (
	appIDBase      = int64(1) << 60
	appNewPerIPDay = 5 // new phone accounts from one address per day
)

// appOnly reports an account that lives only in the phone app.
func appOnly(id int64) bool { return id >= appIDBase }

// phoneKey is how a phone's id is stored: hashed, so the file alone tells
// nobody which phone is whose.
func phoneKey(phoneID string) string { return tokenHash("phone:" + phoneID) }

type appDeviceStore struct {
	mu    sync.Mutex
	path  string
	byID  map[string]int64 // phone key to the account
	fresh map[string][]time.Time
}

func loadAppDevices(dir string) (*appDeviceStore, error) {
	s := &appDeviceStore{path: filepath.Join(dir, "app-devices.json"), byID: map[string]int64{}, fresh: map[string][]time.Time{}}
	if err := readJSON(s.path, &s.byID); err != nil {
		return nil, err
	}
	if s.byID == nil {
		s.byID = map[string]int64{}
	}
	return s, nil
}

// account finds the phone's account or makes one. It refuses a new account
// when one address has made too many today, which stops a script from
// collecting free trials with made-up phone ids.
func (s *appDeviceStore) account(key, ip string, taken func(int64) bool, now time.Time) (id int64, created, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, found := s.byID[key]; found {
		return id, false, true
	}
	recent := s.fresh[ip][:0]
	for _, at := range s.fresh[ip] {
		if now.Sub(at) < 24*time.Hour {
			recent = append(recent, at)
		}
	}
	if len(recent) >= appNewPerIPDay {
		s.fresh[ip] = recent
		return 0, false, false
	}
	for {
		var b [8]byte
		_, _ = rand.Read(b[:])
		id = appIDBase + int64(binary.BigEndian.Uint64(b[:])>>4) // stays below 2^61
		if _, mine := s.keyOf(id); !taken(id) && !mine {
			break
		}
	}
	s.byID[key] = id
	if err := writeJSON(s.path, s.byID); err != nil {
		delete(s.byID, key)
		log.Printf("save phone account: %v", err)
		return 0, false, false
	}
	s.fresh[ip] = append(recent, now)
	return id, true, true
}

func (s *appDeviceStore) keyOf(id int64) (string, bool) {
	for key, got := range s.byID {
		if got == id {
			return key, true
		}
	}
	return "", false
}

// swap gives the account of one phone to another. The phones trade
// accounts instead of the old one getting nothing, so moving back and forth
// never makes a new account and never a second free trial.
func (s *appDeviceStore) swap(newKey string, moving int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	oldKey, found := s.keyOf(moving)
	current, mine := s.byID[newKey]
	if !found || !mine {
		return errors.New("not a phone account")
	}
	s.byID[newKey], s.byID[oldKey] = moving, current
	if err := writeJSON(s.path, s.byID); err != nil {
		s.byID[newKey], s.byID[oldKey] = current, moving
		return err
	}
	return nil
}

// dropUser forgets which phone an account belonged to, for "Delete my data".
func (s *appDeviceStore) dropUser(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for key, got := range s.byID {
		if got == id {
			delete(s.byID, key)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return writeJSON(s.path, s.byID)
}

// handleAppDevice signs the app in by the phone alone and hands it a token.
func (a *App) handleAppDevice(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Phone string `json:"phone"`
		Name  string `json:"device"`
		Lang  string `json:"lang"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	phone := strings.TrimSpace(request.Phone)
	if len(phone) < 16 || len(phone) > 128 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	key := phoneKey(phone)
	id, created, ok := a.appDevices.account(key, clientIP(r), func(id int64) bool {
		_, known := a.users.Get(id)
		return known
	}, time.Now())
	if !ok {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	if created {
		// The app then offers the choice: the free days, or buy at once.
		a.ensureUser(id, "", cmpOr(request.Lang, requestLang(r, "")), 0, sourcePhoneApp)
	}
	token, err := a.phoneSession(id, key, request.Name)
	if err != nil {
		log.Printf("phone session: %v", err)
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	sendJSON(w, map[string]any{"token": token, "new": created})
}

// phoneSession signs a phone into an account. The account takes the phone's
// own name, e.g. "Galaxy S23", so the person recognises it later.
func (a *App) phoneSession(id int64, key, name string) (string, error) {
	label := deviceLabel(name)
	token := newToken() + newToken()
	return token, a.appSessions.add(token, appSession{UserID: id, Name: label, Device: label, Phone: key, CreatedMs: time.Now().UnixMilli()})
}

// Moving to a new phone, made for anyone to manage:
//
//  1. The old phone asks for a code and shows six digits in big type.
//  2. The new phone (which already has its own account) types them in.
//  3. The phones trade accounts. The old phone is signed out and its keys
//     are replaced, so the subscription works only on the new phone.

const (
	appMoveLife    = 15 * time.Minute
	appMoveTries   = 10 // wrong codes from one address before a pause
	appMovePenalty = time.Hour
)

type appMove struct {
	userID  int64
	created time.Time
}

type appMoveMisses struct {
	count int
	since time.Time
}

var errMoveCode = errors.New("no such code")

// handleAppMove gives the old phone a code to type into the new one.
func (a *App) handleAppMove(w http.ResponseWriter, _ *http.Request, u webUser) {
	if !appOnly(u.ID) {
		http.Error(w, "telegram account", http.StatusConflict)
		return
	}
	now := time.Now()
	a.appMoves.Range(func(key, value any) bool {
		if m := value.(appMove); now.Sub(m.created) > appMoveLife || m.userID == u.ID {
			a.appMoves.Delete(key)
		}
		return true
	})
	var code string
	for {
		var b [4]byte
		_, _ = rand.Read(b[:])
		code = fmt.Sprintf("%06d", binary.BigEndian.Uint32(b[:])%1000000)
		if _, taken := a.appMoves.LoadOrStore(code, appMove{userID: u.ID, created: now}); !taken {
			break
		}
	}
	sendJSON(w, map[string]any{"code": code, "expires": int(appMoveLife.Seconds())})
}

// handleAppMoveTake is the new phone typing the code in.
func (a *App) handleAppMoveTake(w http.ResponseWriter, r *http.Request, u webUser) {
	var request struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&request)
	ip := clientIP(r)
	if a.moveBlocked(ip, time.Now()) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	code := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, request.Code)
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "app ")
	fresh, err := a.takeMove(code, token, u.ID)
	if errors.Is(err, errMoveCode) {
		a.moveMissed(ip, time.Now())
		http.Error(w, "wrong code", http.StatusNotFound)
		return
	}
	if err != nil {
		log.Printf("move to a new phone: %v", err)
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	sendJSON(w, map[string]string{"token": fresh})
}

func (a *App) takeMove(code, token string, caller int64) (string, error) {
	value, ok := a.appMoves.Load(code)
	if !ok || len(code) != 6 || time.Since(value.(appMove).created) > appMoveLife {
		return "", errMoveCode
	}
	moving := value.(appMove).userID
	session, ok := a.appSessions.find(token)
	if !ok || session.Phone == "" || moving == caller {
		return "", errMoveCode
	}
	if _, taken := a.appMoves.LoadAndDelete(code); !taken {
		return "", errMoveCode
	}
	if err := a.appDevices.swap(session.Phone, moving); err != nil {
		return "", err
	}
	// The old phone is signed out, and so is this phone's own account here.
	if err := a.appSessions.dropUser(moving); err != nil {
		return "", err
	}
	if err := a.appSessions.drop(token); err != nil {
		return "", err
	}
	// New keys, so the old phone's saved settings stop working too.
	rec, _ := a.users.Get(moving)
	for _, d := range rec.Devices {
		if _, err := a.reissueDevice(moving, d.Slot); err != nil {
			log.Printf("new key after moving %d: %v", moving, err)
		}
	}
	return a.phoneSession(moving, session.Phone, session.Device)
}

func (a *App) moveBlocked(ip string, now time.Time) bool {
	a.appMoveMu.Lock()
	defer a.appMoveMu.Unlock()
	m, found := a.appMoveMisses[ip]
	if !found {
		return false
	}
	if now.Sub(m.since) > appMovePenalty {
		delete(a.appMoveMisses, ip)
		return false
	}
	return m.count >= appMoveTries
}

func (a *App) moveMissed(ip string, now time.Time) {
	a.appMoveMu.Lock()
	defer a.appMoveMu.Unlock()
	if a.appMoveMisses == nil {
		a.appMoveMisses = map[string]appMoveMisses{}
	}
	m := a.appMoveMisses[ip]
	if now.Sub(m.since) > appMovePenalty {
		m = appMoveMisses{since: now}
	}
	m.count++
	a.appMoveMisses[ip] = m
}

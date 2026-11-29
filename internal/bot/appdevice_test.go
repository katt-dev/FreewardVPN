package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func phoneCall(a *testApp, method, path, auth, body, ip string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = ip + ":5000"
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/app/device", a.limited(a.handleAppDevice))
	mux.HandleFunc("GET /api/me", a.api(a.handleMe))
	mux.HandleFunc("POST /api/trial", a.api(a.handleTrial))
	mux.HandleFunc("POST /api/app/move", a.api(a.handleAppMove))
	mux.HandleFunc("POST /api/app/move/take", a.api(a.handleAppMoveTake))
	mux.ServeHTTP(w, r)
	return w
}

func phoneSignIn(t *testing.T, a *testApp, phone, ip string) (token string, created bool) {
	t.Helper()
	w := phoneCall(a, "POST", "/api/app/device", "", `{"phone":"`+phone+`","device":"Pixel 8"}`, ip)
	var got struct {
		Token string
		New   bool
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Token == "" {
		t.Fatalf("no token: %d %s", w.Code, w.Body)
	}
	return got.Token, got.New
}

// A phone gets an account with no Telegram at all, takes the trial, and
// reinstalling lands it in the same account instead of a second trial.
func TestPhoneGetsItsOwnAccount(t *testing.T) {
	a := newTestApp(t)
	token, created := phoneSignIn(t, a, "android-1234567890abcdef", "10.0.0.1")
	if !created {
		t.Fatal("first start did not make an account")
	}
	if w := phoneCall(a, "POST", "/api/trial", "app "+token, "", "10.0.0.1"); w.Code != http.StatusOK {
		t.Fatalf("trial: %d %s", w.Code, w.Body)
	}
	session, _ := a.appSessions.find(token)
	if !appOnly(session.UserID) {
		t.Fatalf("phone account %d looks like a Telegram id", session.UserID)
	}
	rec, _ := a.users.Get(session.UserID)
	if !rec.TrialUsed || len(rec.Devices) == 0 {
		t.Fatalf("trial not given: %+v", rec)
	}
	if said := a.tg.said(); strings.Contains(said, strconv.FormatInt(session.UserID, 10)) {
		t.Fatalf("the bot tried to message a phone account: %s", said)
	}

	again, created := phoneSignIn(t, a, "android-1234567890abcdef", "10.0.0.2")
	if created {
		t.Fatal("reinstall made a second account")
	}
	if s, _ := a.appSessions.find(again); s.UserID != session.UserID {
		t.Fatalf("reinstall landed in %d, not %d", s.UserID, session.UserID)
	}
	if err := a.forget(session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, created := phoneSignIn(t, a, "android-1234567890abcdef", "10.0.0.3"); created {
		t.Fatal("deleting the account gave the phone a second trial")
	}
}

func TestPhoneAccountsAreLimitedPerAddress(t *testing.T) {
	a := newTestApp(t)
	for i := range appNewPerIPDay {
		phoneSignIn(t, a, "made-up-phone-id-000"+strconv.Itoa(i), "10.0.0.9")
	}
	w := phoneCall(a, "POST", "/api/app/device", "", `{"phone":"made-up-phone-id-0099"}`, "10.0.0.9")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("a script can make endless accounts: %d", w.Code)
	}
	if w := phoneCall(a, "POST", "/api/app/device", "", `{"phone":"short"}`, "10.0.0.8"); w.Code != http.StatusBadRequest {
		t.Fatalf("a short phone id was taken: %d", w.Code)
	}
}

// Moving to a new phone: six digits on the old phone, typed into the new
// one. The phones trade accounts, the old phone is signed out and its keys
// stop working.
func TestPhoneMovesToANewPhone(t *testing.T) {
	a := newTestApp(t)
	oldToken, _ := phoneSignIn(t, a, "android-old-phone-0000001", "10.0.1.1")
	newToken, _ := phoneSignIn(t, a, "android-new-phone-0000002", "10.0.1.2")
	oldSession, _ := a.appSessions.find(oldToken)
	newSession, _ := a.appSessions.find(newToken)
	if rec, _ := a.users.Get(oldSession.UserID); len(rec.Devices) != 0 {
		t.Fatal("free days started without the person choosing them")
	}
	phoneCall(a, "POST", "/api/trial", "app "+oldToken, "", "10.0.1.1")
	before, _ := a.users.Get(oldSession.UserID)
	if len(before.Devices) == 0 {
		t.Fatal("the free days did not start")
	}

	w := phoneCall(a, "POST", "/api/app/move", "app "+oldToken, "", "10.0.1.1")
	var move struct{ Code string }
	if err := json.Unmarshal(w.Body.Bytes(), &move); err != nil || len(move.Code) != 6 {
		t.Fatalf("no move code: %d %s", w.Code, w.Body)
	}
	wrong := "000000"
	if move.Code == wrong {
		wrong = "111111"
	}
	if w := phoneCall(a, "POST", "/api/app/move/take", "app "+newToken, `{"code":"`+wrong+`"}`, "10.0.1.2"); w.Code != http.StatusNotFound {
		t.Fatalf("a wrong code was taken: %d", w.Code)
	}
	w = phoneCall(a, "POST", "/api/app/move/take", "app "+newToken, `{"code":"`+move.Code[:3]+" "+move.Code[3:]+`"}`, "10.0.1.2")
	var got struct{ Token string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Token == "" {
		t.Fatalf("move failed: %d %s", w.Code, w.Body)
	}
	if s, _ := a.appSessions.find(got.Token); s.UserID != oldSession.UserID {
		t.Fatalf("new phone is in %d, not the moved account %d", s.UserID, oldSession.UserID)
	}
	for _, token := range []string{oldToken, newToken} {
		if me := phoneCall(a, "GET", "/api/me", "app "+token, "", "10.0.1.3"); me.Code != http.StatusUnauthorized {
			t.Fatalf("an old sign in still works after moving: %d", me.Code)
		}
	}
	after, _ := a.users.Get(oldSession.UserID)
	if after.Devices[0].ID == before.Devices[0].ID {
		t.Fatal("the old phone's key still works after moving")
	}
	if again := phoneCall(a, "POST", "/api/app/move/take", "app "+got.Token, `{"code":"`+move.Code+`"}`, "10.0.1.2"); again.Code != http.StatusNotFound {
		t.Fatalf("a used code works twice: %d", again.Code)
	}

	// The old phone starts again and finds the new phone's former account.
	back, created := phoneSignIn(t, a, "android-old-phone-0000001", "10.0.1.1")
	if s, _ := a.appSessions.find(back); created || s.UserID != newSession.UserID {
		t.Fatalf("old phone landed in %d (new account: %v), want %d", s.UserID, created, newSession.UserID)
	}
}

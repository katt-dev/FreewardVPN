package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func appCall(a *testApp, method, path, auth, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/app/login", a.limited(a.handleAppLogin))
	mux.HandleFunc("GET /api/app/login/{code}", a.limited(a.handleAppLoginWait))
	mux.HandleFunc("POST /api/app/logout", a.api(a.handleAppLogout))
	mux.HandleFunc("GET /api/me", a.api(a.handleMe))
	mux.ServeHTTP(w, r)
	return w
}

func startAppLogin(t *testing.T, a *testApp) string {
	t.Helper()
	w := appCall(a, "POST", "/api/app/login", "", `{"device":"Pixel <b>8</b>"}`)
	var got struct{ Code, Link string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Code == "" {
		t.Fatalf("no login code: %s", w.Body)
	}
	if got.Link != "https://t.me/test_bot?start=app_"+got.Code {
		t.Fatalf("link %q", got.Link)
	}
	return got.Code
}

// The whole sign in: the app asks, the person confirms in the bot, the app
// gets a token once and then reads its own account with it.
func TestAppSignsInThroughTheBot(t *testing.T) {
	a := newTestApp(t)
	code := startAppLogin(t, a)

	if w := appCall(a, "GET", "/api/app/login/"+code, "", ""); w.Code != http.StatusAccepted {
		t.Fatalf("before confirming: %d", w.Code)
	}
	a.text(7, "/start app_"+code)
	said := a.tg.said()
	if !strings.Contains(said, "app_ok:"+code) || strings.Contains(said, "<b>8</b>") {
		t.Fatalf("confirm screen is wrong: %s", said)
	}
	a.tap(7, "app_ok:"+code)

	w := appCall(a, "GET", "/api/app/login/"+code, "", "")
	var got struct{ Token string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Token == "" {
		t.Fatalf("no token: %d %s", w.Code, w.Body)
	}
	if again := appCall(a, "GET", "/api/app/login/"+code, "", ""); again.Code != http.StatusNotFound {
		t.Fatalf("the token was handed out twice: %d", again.Code)
	}
	if me := appCall(a, "GET", "/api/me", "app "+got.Token, ""); me.Code != http.StatusOK {
		t.Fatalf("token does not open the account: %d", me.Code)
	}
	if bad := appCall(a, "GET", "/api/me", "app "+got.Token+"x", ""); bad.Code != http.StatusUnauthorized {
		t.Fatalf("a wrong token works: %d", bad.Code)
	}

	appCall(a, "POST", "/api/app/logout", "app "+got.Token, "")
	if me := appCall(a, "GET", "/api/me", "app "+got.Token, ""); me.Code != http.StatusUnauthorized {
		t.Fatalf("still signed in after logout: %d", me.Code)
	}
}

func TestAppLoginRefusedGivesNothing(t *testing.T) {
	a := newTestApp(t)
	code := startAppLogin(t, a)
	a.text(7, "/start app_"+code)
	a.tap(7, "app_no:"+code)
	if w := appCall(a, "GET", "/api/app/login/"+code, "", ""); w.Code != http.StatusNotFound {
		t.Fatalf("refused login still waits: %d", w.Code)
	}
}

func TestForgettingSignsOutOfApps(t *testing.T) {
	a := newTestApp(t)
	code := startAppLogin(t, a)
	a.text(7, "/start app_"+code)
	a.tap(7, "app_ok:"+code)
	var got struct{ Token string }
	_ = json.Unmarshal(appCall(a, "GET", "/api/app/login/"+code, "", "").Body.Bytes(), &got)
	if err := a.forget(7); err != nil {
		t.Fatal(err)
	}
	if me := appCall(a, "GET", "/api/me", "app "+got.Token, ""); me.Code != http.StatusUnauthorized {
		t.Fatalf("app still signed in after delete: %d", me.Code)
	}
}

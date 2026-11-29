package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// webUser is who opened the Mini App, taken only from signed data.
type webUser struct {
	ID           int64  `json:"id"`
	FirstName    string `json:"first_name"`
	Username     string `json:"username"`
	LanguageCode string `json:"language_code"`
}

func seal(key, text []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(text)
	return h.Sum(nil)
}

// checkInitData verifies the signature Telegram puts on the Mini App launch
// data. Only Telegram and this server know the token, so a request that passes
// really comes from the person it names. Old data is refused too, otherwise a
// stolen string would work forever.
func checkInitData(initData, token string, now time.Time) (webUser, error) {
	values, err := url.ParseQuery(initData)
	if err != nil {
		return webUser{}, err
	}
	hash := values.Get("hash")
	if hash == "" {
		return webUser{}, errors.New("no hash")
	}
	values.Del("hash")

	pairs := make([]string, 0, len(values))
	for key, vals := range values {
		pairs = append(pairs, key+"="+vals[0])
	}
	sort.Strings(pairs)

	secret := seal([]byte("WebAppData"), []byte(token))
	want := hex.EncodeToString(seal(secret, []byte(strings.Join(pairs, "\n"))))
	if !hmac.Equal([]byte(want), []byte(hash)) {
		return webUser{}, errors.New("bad hash")
	}

	seconds, err := strconv.ParseInt(values.Get("auth_date"), 10, 64)
	if err != nil {
		return webUser{}, errors.New("no auth date")
	}
	if now.Sub(time.Unix(seconds, 0)) > 24*time.Hour {
		return webUser{}, errors.New("expired")
	}

	var u webUser
	if err := json.Unmarshal([]byte(values.Get("user")), &u); err != nil {
		return webUser{}, err
	}
	if u.ID == 0 {
		return webUser{}, errors.New("no user")
	}
	return u, nil
}

// appUser identifies the caller of an API address. Nothing else in a request
// is ever used to decide who someone is.
func (a *App) appUser(r *http.Request) (webUser, error) {
	if token, found := strings.CutPrefix(r.Header.Get("Authorization"), "app "); found {
		return a.appSessionUser(token)
	}
	data, found := strings.CutPrefix(r.Header.Get("Authorization"), "tma ")
	if !found {
		return webUser{}, errors.New("no init data")
	}
	return checkInitData(data, a.cfg.Token, time.Now())
}

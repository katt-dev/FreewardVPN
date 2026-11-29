package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeCryptoNets plays both Crypto Pay networks: each knows one token.
func fakeCryptoNets(t *testing.T, a *testApp, mainToken, testToken string) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("Crypto-Pay-API-Token")
		ok := strings.HasPrefix(r.URL.Path, "/main/") && token == mainToken ||
			strings.HasPrefix(r.URL.Path, "/test/") && token == testToken
		if !ok {
			fmt.Fprint(w, `{"ok":false,"error":{"name":"UNAUTHORIZED"}}`)
			return
		}
		fmt.Fprint(w, `{"ok":true,"result":{"name":"Freeward"}}`)
	}))
	t.Cleanup(srv.Close)
	a.cryptoAPIs = []string{srv.URL + "/main/", srv.URL + "/test/"}
	a.cfg.SetCrypto("", a.cryptoAPIs[0])
}

func (f *fakeTelegram) called(method string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c.method == method {
			return true
		}
	}
	return false
}

const (
	realToken = "111:AAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	playToken = "222:BBBBBBBBBBBBBBBBBBBBBBBBBBBB"
)

func TestOwnerTurnsOnCryptoFromThePhone(t *testing.T) {
	a := newTestApp(t)
	fakeCryptoNets(t, a, realToken, playToken)
	a.text(999, "/start")
	a.tap(999, "srv_pay")
	a.tap(999, "srv_crypto")

	a.text(999, "hello")
	if !strings.Contains(a.tg.said(), "не похоже на токен") || a.cfg.CryptoEnabled() {
		t.Fatal("a stray word was taken for a token")
	}
	a.text(999, "333:CCCCCCCCCCCCCCCCCCCCCCCCCCCC")
	if !strings.Contains(a.tg.said(), "не принял") || a.cfg.CryptoEnabled() {
		t.Fatal("a token @CryptoBot refused was kept")
	}
	a.tg.reset()
	a.text(999, realToken)
	if !a.cfg.CryptoEnabled() || !strings.Contains(a.tg.said(), "уже появилась") {
		t.Fatalf("crypto did not turn on: %s", a.tg.said())
	}
	if !a.tg.called("deleteMessage") {
		t.Error("the message with the token stayed in the chat")
	}

	// A restart keeps it, without anything in the environment.
	b := &App{cfg: &Config{DataDir: a.cfg.DataDir}, cryptoAPIs: a.cryptoAPIs}
	b.loadCrypto()
	if token, api := b.cfg.Crypto(); token != realToken || api != a.cryptoAPIs[0] {
		t.Errorf("lost after a restart: %q %q", token, api)
	}

	a.tap(999, "srv_crypto_off")
	if a.cfg.CryptoEnabled() {
		t.Error("crypto stayed on")
	}
}

func TestATestnetTokenIsRecognised(t *testing.T) {
	a := newTestApp(t)
	fakeCryptoNets(t, a, realToken, playToken)
	a.text(999, "/start")
	a.tap(999, "srv_crypto")
	a.text(999, playToken)
	if token, api := a.cfg.Crypto(); token != playToken || api != a.cryptoAPIs[1] {
		t.Fatalf("testnet token not used on the testnet: %q %q", token, api)
	}
	if !strings.Contains(a.tg.said(), "тестовая сеть") {
		t.Error("the owner is not told it is play money")
	}
}

func TestOnlyTheOwnerSetsTheCryptoToken(t *testing.T) {
	a := newTestApp(t)
	fakeCryptoNets(t, a, realToken, playToken)
	a.text(1, "/start")
	a.tap(1, "srv_crypto")
	a.text(1, realToken)
	if a.cfg.CryptoEnabled() {
		t.Fatal("a stranger turned on crypto")
	}
}

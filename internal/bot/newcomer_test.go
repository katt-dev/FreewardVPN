package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Someone who opens the Mini App for the very first time has no devices yet.
// The page reads the list with .map and .length, so null instead of an empty
// list broke it into a white screen for every newcomer.
func TestANewcomerGetsAListNotNull(t *testing.T) {
	a := newTestApp(t)
	answer := a.request(http.MethodGet, "/api/me", initData(77, time.Now()), "")
	if answer.Code != http.StatusOK {
		t.Fatalf("status %d", answer.Code)
	}
	body := answer.Body.String()
	if strings.Contains(body, ":null") {
		t.Errorf("the page cannot read null lists: %s", body)
	}
	if !strings.Contains(body, `"devices":[]`) {
		t.Errorf("no empty device list: %s", body)
	}
}

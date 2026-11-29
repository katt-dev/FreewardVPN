package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fetchAs asks for the subscription the way a VPN app on a phone does.
func (a *testApp) fetchAs(token, agent, hwid, model string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/sub/"+token, nil)
	req.Header.Set("User-Agent", agent)
	if hwid != "" {
		req.Header.Set("X-Hwid", hwid)
		req.Header.Set("X-Device-Os", "Android")
		req.Header.Set("X-Ver-Os", "14")
		req.Header.Set("X-Device-Model", model)
	}
	req.SetPathValue("token", token)
	w := httptest.NewRecorder()
	a.handleSub(w, req)
	a.phoneRuns.Wait()
	return w
}

func TestASecondPhoneOnOneKeyIsReported(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	token := rec.Devices[0].SubToken

	a.tg.reset()
	a.fetchAs(token, "Happ/3.1.0", "owner-phone", "Pixel 8")
	a.fetchAs(token, "Happ/3.1.0", "owner-phone", "Pixel 8")
	if strings.Contains(a.tg.said(), "Новое устройство") {
		t.Fatal("the owner's own phone was reported as new")
	}
	a.fetchAs(token, "TelegramBot (like TwitterBot)", "", "")
	if strings.Contains(a.tg.said(), "Новое устройство") {
		t.Fatal("a link preview is not a device")
	}

	a.fetchAs(token, "Happ/3.1.0", "friend-phone", "SM-A515F")
	said := a.tg.said()
	if !strings.Contains(said, "Новое устройство") || !strings.Contains(said, "SM-A515F · Android 14 · Happ") {
		t.Fatalf("the friend's phone was not reported: %s", said)
	}
	a.tg.reset()
	a.fetchAs(token, "Happ/3.1.0", "friend-phone", "SM-A515F")
	if strings.Contains(a.tg.said(), "Новое устройство") {
		t.Error("the same phone was reported twice")
	}
	rec, _ = a.users.Get(1)
	if got := len(rec.Devices[0].Phones); got != 2 {
		t.Errorf("phones kept: %d", got)
	}
	if strings.Contains(a.tg.said()+string(mustJSON(t, rec)), "friend-phone") {
		t.Error("the phone's own id must never be stored or shown")
	}
}

func TestACutOffPhoneLosesTheKeyAndTheOwnerKeepsIt(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	d := rec.Devices[0]
	a.fetchAs(d.SubToken, "Happ/3.1.0", "owner-phone", "Pixel 8")
	a.fetchAs(d.SubToken, "Happ/3.1.0", "friend-phone", "SM-A515F")
	rec, _ = a.users.Get(1)
	friend := rec.Devices[0].Phones[1]

	a.tap(1, "ph_off:"+d.Slot+"."+friend.Key)
	if !strings.Contains(a.tg.said(), "больше не работает") {
		t.Fatalf("no confirmation: %s", a.tg.said())
	}
	rec, _ = a.users.Get(1)
	now := rec.Devices[0]
	if now.ID == d.ID || now.SubToken != d.SubToken {
		t.Fatalf("the key must change and the link stay: id %v, link %v", now.ID != d.ID, now.SubToken == d.SubToken)
	}
	if got := a.panels[0].uuidOf(d.Email); got != now.ID {
		t.Errorf("server still has the old key: %q", got)
	}
	if w := a.fetchAs(d.SubToken, "Happ/3.1.0", "friend-phone", "SM-A515F"); w.Code != http.StatusNotFound {
		t.Errorf("the cut off phone still gets the list: %d", w.Code)
	}
	w := a.fetchAs(d.SubToken, "Happ/3.1.0", "owner-phone", "Pixel 8")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), now.ID) {
		t.Errorf("the owner's phone did not get the new key: %d %q", w.Code, w.Body.String())
	}
}

func TestOnlyTheOwnerCanCutAPhoneOff(t *testing.T) {
	a := newTestApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	d := rec.Devices[0]
	a.fetchAs(d.SubToken, "Happ/3.1.0", "owner-phone", "Pixel 8")
	a.fetchAs(d.SubToken, "Happ/3.1.0", "friend-phone", "SM-A515F")
	rec, _ = a.users.Get(1)
	friend := rec.Devices[0].Phones[1]

	a.text(2, "/start")
	a.tap(2, "ph_off:"+d.Slot+"."+friend.Key)
	after, _ := a.users.Get(1)
	if after.Devices[0].ID != d.ID || after.Devices[0].Phones[1].Blocked {
		t.Error("another account changed this key")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

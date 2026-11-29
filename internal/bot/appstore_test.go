package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The Russian App Store as Apple described it on 2026-11-16: Karing and
// Shadowrocket are there; Happ, Streisand, Incy and v2RayTun are not.
func russianStoreToday(t *testing.T, a *testApp) {
	t.Helper()
	apple := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("country") != "ru" {
			t.Errorf("asked about %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"resultCount":2,"results":[{"trackId":6472431552},{"trackId":932747118}]}`))
	}))
	t.Cleanup(apple.Close)
	a.storeEndpoint = apple.URL
	gone, err := a.storeLookup(t.Context(), []string{happApple, "6472431552", "932747118", "6450534064", "6756943388", "6476628951"})
	if err != nil {
		t.Fatal(err)
	}
	a.storeGone.Store(gone)
}

func connectPageFor(t *testing.T, a *testApp, agent string) string {
	t.Helper()
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	req := httptest.NewRequest(http.MethodGet, "/c/"+rec.Devices[0].SubToken, nil)
	req.SetPathValue("token", rec.Devices[0].SubToken)
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept-Language", "ru")
	w := httptest.NewRecorder()
	a.handleConnect(w, req)
	return w.Body.String()
}

func TestIPhonePageOffersHappAndIncyWithTheRegionSteps(t *testing.T) {
	a := newTestApp(t)
	russianStoreToday(t, a)
	page := connectPageFor(t, a, "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)")
	for _, other := range []string{"Karing", "Shadowrocket", "Streisand", "v2RayTun", "/ru/app/", "id6799917773"} {
		if strings.Contains(page, other) {
			t.Errorf("the page offers %s", other)
		}
	}
	for _, want := range []string{"apps.apple.com/app/id6504287215", "apps.apple.com/app/id6756943388", "incy://import/",
		"Убран из российского App Store", "<li>Выберите «Казахстан»"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

func TestRegionStepsHideWhenHappIsBackInRussia(t *testing.T) {
	a := newTestApp(t)
	a.storeGone.Store(map[string]bool{})
	page := connectPageFor(t, a, "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)")
	if strings.Contains(page, "Казахстан") {
		t.Error("region steps shown while Happ is in the Russian store")
	}
}

func TestAndroidPageHasTheHappAPKAndIncy(t *testing.T) {
	a := newTestApp(t)
	page := connectPageFor(t, a, "Mozilla/5.0 (Linux; Android 14)")
	for _, want := range []string{happAPK, "play.google.com/store/apps/details?id=com.happproxy", "id=llc.itdev.incy"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if strings.Contains(page, "v2rayng") {
		t.Error("v2rayNG is offered")
	}
}

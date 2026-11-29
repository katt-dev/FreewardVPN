package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The owner puts the deploy key on a server by password from the phone; the
// message is deleted and the password never shows up anywhere.
func TestOwnerAddsTheKeyByPassword(t *testing.T) {
	a := newTestApp(t)
	got := make(chan string, 1)
	a.install = func(address, password, command string) (string, error) {
		got <- address + "|" + password + "|" + command
		return "ok\n", nil
	}
	a.text(999, "/sshkey 10.1.2.3 s3cret-pass")
	select {
	case call := <-got:
		if !strings.HasPrefix(call, "10.1.2.3|s3cret-pass|") || !strings.Contains(call, deployKey) {
			t.Fatalf("wrong call: %.200s", call)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the key was not added")
	}
	said := a.tg.said()
	if !strings.Contains(said, "deleteMessage") {
		t.Fatal("the message with the password was not deleted")
	}
	time.Sleep(100 * time.Millisecond)
	if strings.Contains(a.tg.said(), "s3cret-pass\"") || strings.Count(a.tg.said(), "s3cret-pass") > strings.Count(said, "s3cret-pass") {
		t.Fatal("the password was echoed back")
	}
	a.text(7, "/sshkey 10.1.2.3 x")
	select {
	case <-got:
		t.Fatal("someone else could add a key")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestAppBuildsAreServedButNothingElse(t *testing.T) {
	a := newTestApp(t)
	if err := os.MkdirAll(a.downloads(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.downloads(), "Freeward-arm64.apk"), []byte("apk"), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dl/{name}", a.handleDownload)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if w := get("/dl/Freeward-arm64.apk"); w.Code != 200 || w.Body.String() != "apk" ||
		w.Header().Get("Content-Type") != "application/vnd.android.package-archive" {
		t.Fatalf("build not served: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	for _, bad := range []string{"/dl/users.json", "/dl/..%2Fusers.json", "/dl/missing.apk"} {
		if w := get(bad); w.Code == 200 {
			t.Fatalf("%s was served", bad)
		}
	}
}

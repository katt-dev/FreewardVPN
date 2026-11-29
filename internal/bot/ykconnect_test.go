package main

import (
	"strings"
	"testing"
)

func TestOwnerConnectsYooKassaAndABadKeyIsCaught(t *testing.T) {
	a := newTestApp(t)
	withYooKassa(t, a)
	a.cfg.SetYooKassa("", "")
	a.text(999, "/start")

	a.tap(999, "yk_on")
	a.tg.reset()
	a.text(999, "1527615 live_wrong00000000000000000000")
	if said := a.tg.said(); !strings.Contains(said, "не приняла") {
		t.Fatalf("a wrong key was not caught: %s", said)
	}
	if a.cfg.SBPEnabled() {
		t.Fatal("SBP turned on with a key YooKassa refused")
	}

	a.tg.reset()
	a.text(999, "1527615 live_key000000000000000000")
	if !a.cfg.SBPEnabled() {
		t.Fatalf("SBP did not turn on: %s", a.tg.said())
	}
	if strings.Contains(a.tg.said(), "тестовый") || strings.Contains(a.tg.said(), "не включён") {
		t.Errorf("false warning: %s", a.tg.said())
	}
}

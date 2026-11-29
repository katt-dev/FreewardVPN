package main

import (
	"strings"
	"testing"
)

func TestOwnerSeesWhoComesAndWhatTheyDo(t *testing.T) {
	a := newTestApp(t)
	a.tg.reset()
	a.named(5, "Grandma_Olya", "/start")
	a.tap(5, "trial")
	said := a.tg.said()
	for _, want := range []string{"Новый человек в боте: @grandma_olya", "взял пробный период"} {
		if !strings.Contains(said, want) {
			t.Errorf("owner was not told %q: %s", want, said)
		}
	}

	a.tg.reset()
	a.text(999, "/users")
	if said := a.tg.said(); !strings.Contains(said, ": пробный до") {
		t.Errorf("the list misses the person: %s", said)
	}

	a.text(999, "/feed")
	a.tg.reset()
	a.named(6, "quiet_one", "/start")
	if strings.Contains(a.tg.said(), "quiet_one") {
		t.Error("the feed was turned off but still talks")
	}
}

func TestOnlyTheOwnerSeesTheUsers(t *testing.T) {
	a := newTestApp(t)
	a.named(5, "someone", "/start")
	a.tg.reset()
	a.text(6, "/users")
	if strings.Contains(a.tg.said(), "@someone") {
		t.Error("a customer saw the list of users")
	}
}

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestOwnerSeesWherePeopleComeFrom(t *testing.T) {
	a := newTestApp(t)
	a.text(999, "/link poster")
	if said := a.tg.said(); !strings.Contains(said, "start=src_poster") {
		t.Fatalf("no link for the poster: %s", said)
	}

	a.tg.reset()
	a.onUpdate(context.Background(), nil, &models.Update{Message: &models.Message{
		Text: "/start src_poster",
		From: &models.User{ID: 7, Username: "aram", LanguageCode: "hy"},
		Chat: models.Chat{ID: 7, Type: "private"},
	}})
	if said := a.tg.said(); !strings.Contains(said, "язык армянский, по ссылке «poster»") {
		t.Errorf("the owner did not hear where the person came from: %s", said)
	}

	a.text(8, "/start") // no tag
	a.tg.reset()
	a.text(999, "/sources")
	said := a.tg.said()
	for _, want := range []string{"по ссылке «poster»: 1 · 0 · 0", "напрямую, без метки: 1 · 0 · 0"} {
		if !strings.Contains(said, want) {
			t.Errorf("report misses %q: %s", want, said)
		}
	}

	a.tg.reset()
	a.text(9, "/link poster")
	a.text(9, "/sources")
	if strings.Contains(a.tg.said(), "poster") {
		t.Error("a customer used the owner's commands")
	}
}

func TestOddTagsAreIgnored(t *testing.T) {
	for arg, want := range map[string]string{
		"src_Poster": "poster", "src_<b>x</b>": "", "ref_ABC": sourceFriend, "gift_x": sourceGift, "hello": "",
	} {
		if got := sourceIn([]string{"/start", arg}); got != want {
			t.Errorf("%q: got %q, want %q", arg, got, want)
		}
	}
}

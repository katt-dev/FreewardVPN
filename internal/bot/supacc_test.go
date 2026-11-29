package main

import (
	"context"
	"testing"
	"time"

	"github.com/gotd/td/tg"
)

// fakeSide stands in for the signed in support account.
type fakeSide struct{ said []string }

func (f *fakeSide) selfID() int64 { return 1000 }
func (f *fakeSide) say(_ context.Context, _ *tg.User, text string) error {
	f.said = append(f.said, text)
	return nil
}
func (f *fakeSide) typing(context.Context, *tg.User) {}

func supAccFixture(t *testing.T) (*testApp, *fakeModel, *supportAccount, *fakeSide) {
	a, model := supportApp(t)
	acc := &supportAccount{ctx: t.Context(), sent: map[int64]string{}}
	return a, model, acc, &fakeSide{}
}

func dm(from int64, text string, out bool) *tg.Message {
	return &tg.Message{PeerID: &tg.PeerUser{UserID: from}, Message: text, Out: out}
}

func TestSupportAccountAnswersPeople(t *testing.T) {
	a, model, acc, side := supAccFixture(t)
	a.onSupAccMessage(acc, side, dm(5, "не работает впн", false), &tg.User{ID: 5, FirstName: "Аня"})
	if model.calls != 1 || len(side.said) != 1 || side.said[0] != "Hello!" {
		t.Fatalf("no answer: calls %d, said %v", model.calls, side.said)
	}
	// Our own reply coming back as an outgoing message is not the owner.
	a.onSupAccMessage(acc, side, dm(5, "Hello!", true), nil)
	a.desk.mu.Lock()
	paused := a.desk.chats[5] != nil && a.desk.chats[5].pausedTo.After(time.Now())
	a.desk.mu.Unlock()
	if paused {
		t.Error("the agent's own reply silenced it")
	}
}

func TestSupportAccountSkipsServiceBotsAndItself(t *testing.T) {
	a, model, acc, side := supAccFixture(t)
	a.onSupAccMessage(acc, side, dm(telegramService, "Login code: 12345", false), &tg.User{ID: telegramService})
	a.onSupAccMessage(acc, side, dm(6, "hi", false), &tg.User{ID: 6, Bot: true})
	a.onSupAccMessage(acc, side, dm(1000, "note to self", false), &tg.User{ID: 1000})
	group := &tg.Message{PeerID: &tg.PeerChat{ChatID: 9}, Message: "hi"}
	a.onSupAccMessage(acc, side, group, nil)
	if model.calls != 0 || len(side.said) != 0 {
		t.Errorf("answered where it must not: calls %d, said %v", model.calls, side.said)
	}
}

func TestOwnerReplyInTheSupportAccountSilencesTheAgent(t *testing.T) {
	a, model, acc, side := supAccFixture(t)
	a.onSupAccMessage(acc, side, dm(5, "Сейчас посмотрю", true), nil) // the owner, from the phone
	a.onSupAccMessage(acc, side, dm(5, "спасибо", false), &tg.User{ID: 5})
	if model.calls != 0 {
		t.Error("the agent spoke over the owner")
	}
}

func TestSupportAccountInputShape(t *testing.T) {
	for text, ok := range map[string]bool{
		"1234567 0123456789abcdef0123456789abcdef +79001234567":    true,
		"1234567 0123456789ABCDEF0123456789abcdef 8 900 123-45-67": true,
		"1234567 0123456789abcdef +79001234567":                    false,
		"hello":                                                    false,
	} {
		if got := supAccShape.MatchString(text); got != ok {
			t.Errorf("%q: %v", text, got)
		}
	}
}

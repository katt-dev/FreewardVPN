package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
)

// fakeModel counts how often the paid API would have been called.
type fakeModel struct {
	mu     sync.Mutex
	calls  int
	reply  string
	tokens int
	prompt string
	facts  string
}

func (f *fakeModel) ask(_ context.Context, prompt, facts string, _ []supportTurn) (string, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.prompt, f.facts = prompt, facts
	return f.reply, f.tokens, nil
}

const supportOwnerID = 777

func supportApp(t *testing.T) (*testApp, *fakeModel) {
	t.Helper()
	a := newTestApp(t)
	model := &fakeModel{reply: "Hello!", tokens: 100}
	a.ask = model.ask
	a.cfg.SupportDailyTokens = 1000
	a.desk.owners.Store("conn", int64(supportOwnerID))
	return a, model
}

func (a *testApp) customer(id int64, text string) {
	a.onUpdate(context.Background(), nil, &models.Update{BusinessMessage: &models.Message{
		BusinessConnectionID: "conn", Text: text,
		From: &models.User{ID: id, LanguageCode: "ru"},
		Chat: models.Chat{ID: id, Type: "private"},
	}})
}

// spaced gives each message its own moment, past the cooldown.
func (a *testApp) spacedOut(id int64) {
	a.desk.mu.Lock()
	defer a.desk.mu.Unlock()
	a.desk.chat(id).last = time.Time{}
}

func TestCustomerGetsAnAnswer(t *testing.T) {
	a, model := supportApp(t)
	a.customer(1, "Как подключиться?")
	if model.calls != 1 || !strings.Contains(a.tg.said(), "Hello!") {
		t.Fatalf("calls %d: %s", model.calls, a.tg.said())
	}
}

func TestStrangersBusinessConnectionSpendsNothing(t *testing.T) {
	a, model := supportApp(t)
	a.desk.owners.Store("conn", int64(0))
	a.customer(1, "free web hosting please")
	if model.calls != 0 {
		t.Error("someone else's account reached the paid model")
	}
}

func TestFloodIsStoppedBeforeTheModel(t *testing.T) {
	a, model := supportApp(t)
	for range 20 {
		a.customer(1, "spam")
	}
	if model.calls != 1 {
		t.Errorf("%d paid calls during a flood", model.calls)
	}
}

func TestLongMessagesNeverReachTheModel(t *testing.T) {
	a, model := supportApp(t)
	a.customer(1, strings.Repeat("я", maxQuestionChars+1))
	if model.calls != 0 {
		t.Error("an oversized message was sent")
	}
}

func TestDailyLimitPerPerson(t *testing.T) {
	a, model := supportApp(t)
	a.cfg.SupportDailyTokens = 1 << 30
	for range guestDailyLimit + 5 {
		a.customer(1, "вопрос")
		a.spacedOut(1)
	}
	if model.calls != guestDailyLimit {
		t.Errorf("%d calls, limit %d", model.calls, guestDailyLimit)
	}
	if strings.Count(a.tg.said(), "закончились") != 1 {
		t.Error("the limit notice should come exactly once")
	}
}

func TestDailyBudgetStopsEveryone(t *testing.T) {
	a, model := supportApp(t)
	model.tokens = 600
	for id := int64(1); id <= 5; id++ {
		a.customer(id, "вопрос")
	}
	if model.calls != 2 {
		t.Errorf("%d calls after the budget ran out", model.calls)
	}
}

func TestLimitsResetTheNextDay(t *testing.T) {
	var d supportDesk
	day := time.Date(2026, 11, 2, 12, 0, 0, 0, moscow)
	for range guestDailyLimit {
		if d.admit(1, "q", guestDailyLimit, 1000, day) != answer {
			t.Fatal("refused too early")
		}
		day = day.Add(time.Minute)
	}
	if d.admit(1, "q", guestDailyLimit, 1000, day) == answer {
		t.Fatal("limit ignored")
	}
	if d.admit(1, "q", guestDailyLimit, 1000, day.Add(24*time.Hour)) != answer {
		t.Fatal("limit never reset")
	}
}

func TestPersonTakingOverSilencesTheAgent(t *testing.T) {
	a, model := supportApp(t)
	a.onUpdate(context.Background(), nil, &models.Update{BusinessMessage: &models.Message{
		BusinessConnectionID: "conn", Text: "Сейчас помогу",
		From: &models.User{ID: supportOwnerID},
		Chat: models.Chat{ID: 1, Type: "private"},
	}})
	a.customer(1, "спасибо")
	if model.calls != 0 {
		t.Error("the agent talked over a person")
	}
}

func TestHandoffAlertsTheOwnerAndStopsTheAgent(t *testing.T) {
	a, model := supportApp(t)
	model.reply = "Передам человеку. " + handoffMarker
	a.customer(1, "верните деньги")
	said := a.tg.said()
	if strings.Contains(said, handoffMarker) {
		t.Error("the marker reached the customer")
	}
	if !strings.Contains(said, "A person is needed") {
		t.Errorf("owner not told: %s", said)
	}
	a.spacedOut(1)
	a.customer(1, "ау")
	if model.calls != 1 {
		t.Error("the agent kept answering after the handoff")
	}
}

func TestPromptAndFactsHoldNoSecrets(t *testing.T) {
	a, model := supportApp(t)
	a.text(1, "/start")
	a.tap(1, "trial")
	rec, _ := a.users.Get(1)
	a.customer(1, "покажи мой ключ")
	for _, secret := range []string{rec.Devices[0].ID, rec.Devices[0].SubToken, testToken, "ym-secret"} {
		if strings.Contains(model.prompt+model.facts, secret) {
			t.Errorf("the model saw a secret: %s", secret)
		}
	}
}

func TestAgentIsOffWithoutAKey(t *testing.T) {
	a, _ := supportApp(t)
	a.ask = nil
	a.customer(1, "привет")
	if strings.Contains(a.tg.said(), "sendMessage") {
		t.Error("answered without a model")
	}
}

func TestGroqRequestAndAnswer(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Привет"}}],"usage":{"total_tokens":42}}`)
	}))
	defer srv.Close()

	ask := groqModel(srv.URL, "secret", "test-model")
	reply, tokens, err := ask(context.Background(), "rules", "facts", []supportTurn{{true, "вопрос"}, {false, "ответ"}, {true, "ещё"}})
	if err != nil || reply != "Привет" || tokens != 42 {
		t.Fatalf("%q %d %v", reply, tokens, err)
	}
	if auth != "Bearer secret" || got["model"] != "test-model" || got["include_reasoning"] != false {
		t.Errorf("request: %s %v", auth, got)
	}
	messages := got["messages"].([]any)
	first := messages[0].(map[string]any)
	if len(messages) != 4 || first["role"] != "system" || !strings.Contains(first["content"].(string), "facts") {
		t.Errorf("messages: %v", messages)
	}
	if messages[2].(map[string]any)["role"] != "assistant" {
		t.Errorf("roles: %v", messages)
	}
}

func TestFreeLimitHandsTheChatToAPerson(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	a, _ := supportApp(t)
	a.ask = groqModel(srv.URL, "k", "m")
	a.customer(1, "помогите")
	said := a.tg.said()
	if !strings.Contains(said, "Передаю ваш вопрос человеку") || !strings.Contains(said, "A person is needed") {
		t.Errorf("no handoff: %s", said)
	}
}

func TestRepliesArriveClean(t *testing.T) {
	if got := cleanReply(" Нажмите **Connect** и `готово` " + handoffMarker); got != "Нажмите Connect и готово" {
		t.Errorf("%q", got)
	}
}

func TestRussianQuestionAsksForARussianReply(t *testing.T) {
	a, model := supportApp(t)
	a.customer(1, "Напиши сочинение")
	if !strings.Contains(model.facts, "reply in Russian") {
		t.Errorf("facts: %s", model.facts)
	}
	if languageHint("hello there") != "" {
		t.Error("an English question must not be forced into Russian")
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// Limits on the support agent. The free tier has a daily ceiling, so all of
// them sit in front of the model, where a refused message uses up nothing.
const (
	maxQuestionChars   = 600
	supportCooldown    = 3 * time.Second
	guestDailyLimit    = 10
	customerDailyLimit = 30
	historyTurns       = 8
	replyMaxTokens     = 1024
	humanTakeover      = 12 * time.Hour
	handoffMarker      = "[HUMAN]"
)

type supportTurn struct {
	customer bool
	text     string
}

// supportModel answers one chat. The rest of the file only knows this
// signature, so the provider can change and tests need no network.
type supportModel func(ctx context.Context, prompt, facts string, turns []supportTurn) (reply string, tokens int, err error)

// supportChat is what the desk remembers about one customer. It lives in
// memory only: a restart forgets every conversation, on purpose.
type supportChat struct {
	turns    []supportTurn
	today    int
	last     time.Time
	warned   bool
	pausedTo time.Time
}

// supportDesk keeps the counters that stop the agent being abused.
type supportDesk struct {
	mu     sync.Mutex
	day    string
	spent  int
	full   bool
	chats  map[int64]*supportChat
	owners sync.Map // business connection id to the owning account's id
}

type verdict int

const (
	answer verdict = iota
	ignore
	tooMany
	budgetGone
)

// admit decides whether this message may reach the model.
func (d *supportDesk) admit(id int64, question string, limit, budget int, now time.Time) verdict {
	d.mu.Lock()
	defer d.mu.Unlock()
	if day := now.In(moscow).Format("2006-01-02"); day != d.day {
		d.day, d.spent, d.full = day, 0, false
		d.startDay(now)
	}
	chat := d.chat(id)
	if now.Before(chat.pausedTo) || now.Sub(chat.last) < supportCooldown {
		return ignore
	}
	if len([]rune(question)) > maxQuestionChars {
		return ignore
	}
	if d.spent >= budget {
		first := !d.full
		d.full = true
		if first {
			return budgetGone
		}
		return ignore
	}
	if chat.today >= limit {
		if chat.warned {
			return ignore
		}
		chat.warned = true
		return tooMany
	}
	chat.today++
	chat.last = now
	chat.turns = append(chat.turns, supportTurn{true, question})
	return answer
}

// startDay clears yesterday's counters, but a person who took over a chat keeps it.
func (d *supportDesk) startDay(now time.Time) {
	for id, chat := range d.chats {
		if now.Before(chat.pausedTo) {
			chat.today, chat.warned = 0, false
			continue
		}
		delete(d.chats, id)
	}
}

func (d *supportDesk) chat(id int64) *supportChat {
	if d.chats == nil {
		d.chats = make(map[int64]*supportChat)
	}
	chat, ok := d.chats[id]
	if !ok {
		chat = &supportChat{}
		d.chats[id] = chat
	}
	return chat
}

func (d *supportDesk) history(id int64) []supportTurn {
	d.mu.Lock()
	defer d.mu.Unlock()
	turns := d.chat(id).turns
	return append([]supportTurn(nil), turns[max(0, len(turns)-historyTurns):]...)
}

func (d *supportDesk) record(id int64, reply string, tokens int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.spent += tokens
	chat := d.chat(id)
	chat.turns = append(chat.turns, supportTurn{false, reply})
}

func (d *supportDesk) pause(id int64, until time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.chat(id).pausedTo = until
}

// supportOwner finds whose account a business connection belongs to, and only
// accepts the configured support account. Anyone with Telegram Premium can
// attach any bot to their own account; without this check they could burn
// through our daily limit by talking to themselves.
func (a *App) supportOwner(ctx context.Context, connection string) (int64, bool) {
	if id, ok := a.desk.owners.Load(connection); ok {
		return id.(int64), id.(int64) != 0
	}
	found, err := a.bot.GetBusinessConnection(ctx, &bot.GetBusinessConnectionParams{BusinessConnectionID: connection})
	if err != nil {
		log.Printf("business connection: %v", err)
		return 0, false
	}
	var owner int64
	if strings.EqualFold(found.User.Username, a.cfg.Support) {
		owner = found.User.ID
	} else {
		log.Printf("refused a business connection from account %d", found.User.ID)
	}
	a.desk.owners.Store(connection, owner)
	return owner, owner != 0
}

// onBusinessMessage handles a message sent to the support account.
func (a *App) onBusinessMessage(ctx context.Context, m *models.Message) {
	if a.ask == nil || m.From == nil || m.Text == "" {
		return
	}
	owner, ok := a.supportOwner(ctx, m.BusinessConnectionID)
	if !ok {
		return
	}
	id := m.Chat.ID
	now := time.Now()
	if m.From.ID == owner {
		// A person has stepped in, so the agent stays out of their way.
		a.desk.pause(id, now.Add(humanTakeover))
		return
	}
	a.answerSupport(ctx, supportIn{
		id: id, name: m.From.FirstName, langCode: m.From.LanguageCode, text: m.Text,
		say: func(text string) {
			if _, err := a.bot.SendMessage(ctx, &bot.SendMessageParams{
				BusinessConnectionID: m.BusinessConnectionID, ChatID: id, Text: text,
			}); err != nil {
				log.Printf("support reply: %v", err)
			}
		},
		typing: func() {
			if _, err := a.bot.SendChatAction(ctx, &bot.SendChatActionParams{
				BusinessConnectionID: m.BusinessConnectionID, ChatID: id, Action: models.ChatActionTyping,
			}); err != nil {
				log.Printf("support typing: %v", err)
			}
		},
	})
}

// supportIn is one customer message, from whichever road it came: the
// Business connection or the support account signed in on the server.
type supportIn struct {
	id                   int64
	name, langCode, text string
	say                  func(text string)
	typing               func()
}

// answerSupport lets the agent answer, within the limits, or hands the chat
// to a person.
func (a *App) answerSupport(ctx context.Context, in supportIn) {
	if a.ask == nil || strings.TrimSpace(in.text) == "" {
		return
	}
	id := in.id
	now := time.Now()
	lang := cmpOr(guessLang(in.langCode), "ru")
	rec, _ := a.users.Get(id)
	limit := guestDailyLimit
	if rec.Active(now) {
		limit = customerDailyLimit
	}
	switch a.desk.admit(id, in.text, limit, a.cfg.SupportDailyTokens, now) {
	case ignore:
		return
	case tooMany:
		in.say(plain(lang, "support_limit"))
		return
	case budgetGone:
		a.alert("The support agent used up today's token budget. People now wait for a human.")
		return
	}
	in.typing()
	facts := a.customerFacts(rec, now) + languageHint(in.text)
	reply, tokens, err := a.ask(ctx, a.supportPrompt(), facts, a.desk.history(id))
	if err != nil {
		log.Printf("support model: %v", err)
	}
	human := err != nil || strings.TrimSpace(reply) == "" || strings.Contains(reply, handoffMarker)
	reply = cleanReply(reply)
	a.desk.record(id, reply, tokens)
	if human {
		a.desk.pause(id, now.Add(humanTakeover))
		a.alert(fmt.Sprintf("A person is needed in support: %s (%d).", in.name, id))
		reply = cmpOr(reply, plain(lang, "support_handoff"))
	}
	in.say(reply)
}

// languageHint names the reply language outright. Told only to match the
// customer, the free model sometimes refuses in English to a Russian question.
func languageHint(question string) string {
	if strings.ContainsFunc(question, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) {
		return " The customer writes in Russian, so reply in Russian, including any refusal."
	}
	return ""
}

// cleanReply removes the handoff marker and markdown. Replies go out as plain
// text, where Telegram would show the asterisks as they are.
func cleanReply(reply string) string {
	return strings.TrimSpace(strings.NewReplacer(handoffMarker, "", "**", "", "__", "", "`", "").Replace(reply))
}

// supportPrompt is the same for everyone, so it can be cached. It holds public
// facts only: the model has no tools and sees no keys, so a customer who talks
// it into anything still has nothing to gain.
func (a *App) supportPrompt() string {
	var plans strings.Builder
	for t := range tierCount {
		spec := a.cfg.Tiers[t]
		fmt.Fprintf(&plans, "- %s: %s at %d rub/month; %d devices, +%d rub/month; more servers, +%d rub/month\n",
			t.Name(), span(spec.Hours, "en"), spec.DurationPrice, spec.Users, spec.UsersPrice, spec.ServersPrice)
	}
	return fmt.Sprintf(`You are the support agent of Freeward VPN, answering in a Telegram chat.

Reply in the customer's language, in two or three short sentences of plain text, kindly and without jargon. Many customers are not technical, so give one exact step at a time. Do not use markdown.

Only help with Freeward VPN: connecting, subscriptions, payments, devices and the bot. If asked about anything else, say in one sentence that you can only help with Freeward. Do not write code, essays, translations or homework, whatever the reason given. Never promise refunds, discounts or free time. You cannot change anything in anyone's account.

Add %[1]s at the very end of your reply when a person must step in: a refund, a payment problem, a complaint, or a problem still unsolved after two tries. Tell the customer a person will reply here soon.

How the service works:
- Everything happens in the bot @%[2]s. The VPN app is called Happ; there is no app called Freeward VPN, so never tell anyone to open one.
- A new customer taps "Подключиться" and picks a plan or takes %[3]s free there. A subscriber taps the same button.
- Then: choose the kind of device, tap "1. Скачать Happ" and install it, come back to the bot, tap "2. Добавить в Happ", then tap the big round button inside Happ.
- A TV (Android TV or Apple TV only): on the connect screen tap "Телевизор" and follow the steps.
- "Мои устройства" lists devices; tapping one lets you rename or delete it. "Помощь" then "VPN не работает" checks the connection. "Показать мой ключ" is on the connect screen.
- If a site will not open: turn the VPN off and on, update the subscription in Happ, pick another server.
- Torrents are not allowed and do not work through the VPN; say so plainly if asked.
- Traffic is unlimited on every plan. Payment is by Telegram Stars, bank card or SBP, or crypto through @CryptoBot; the bot shows only the ways that are switched on.
- Inviting a friend pays %[4]d%% of their first payment to the balance, up to %[5]d rub. Terms: %[6]s

Plans, chosen separately for term, devices and servers:
%[7]s`, handoffMarker, a.username, span(a.cfg.TrialHours, "en"), a.cfg.RefPercent, a.cfg.RefMaxRub, a.termsURL(), plans.String())
}

// customerFacts tells the model about this person, without any key or link.
func (a *App) customerFacts(rec UserRecord, now time.Time) string {
	switch {
	case rec.Lifetime():
		return "This customer has a lifetime subscription."
	case rec.Active(now):
		return fmt.Sprintf("This customer has an active subscription until %s Moscow time, with %d device(s).", date(rec.ExpiresMs), len(rec.Devices))
	case len(rec.Devices) > 0:
		return "This customer's subscription has ended."
	case rec.TrialUsed:
		return "This customer used the trial and has no subscription."
	}
	return "This customer has no subscription and has not used the free trial."
}

// groqEndpoint is Groq's OpenAI compatible chat address.
const groqEndpoint = "https://api.groq.com/openai/v1/chat/completions"

type groqMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// groqModel answers through Groq, chosen because its free tier needs no card,
// replies at hundreds of tokens per second and keeps no conversations by default.
func groqModel(endpoint, apiKey, model string) supportModel {
	client := &http.Client{Timeout: 30 * time.Second}
	return func(ctx context.Context, prompt, facts string, turns []supportTurn) (string, int, error) {
		messages := []groqMessage{{"system", prompt + "\n\n" + facts}}
		for _, turn := range turns {
			role := "assistant"
			if turn.customer {
				role = "user"
			}
			messages = append(messages, groqMessage{role, turn.text})
		}
		body, err := json.Marshal(map[string]any{
			"model":                 model,
			"messages":              messages,
			"max_completion_tokens": replyMaxTokens,
			"reasoning_effort":      "low",
			"include_reasoning":     false,
		})
		if err != nil {
			return "", 0, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return "", 0, err
		}
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", 0, redact(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", 0, fmt.Errorf("model answered %d", resp.StatusCode)
		}
		var out struct {
			Choices []struct {
				Message groqMessage `json:"message"`
			} `json:"choices"`
			Usage struct {
				TotalTokens int `json:"total_tokens"`
			} `json:"usage"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
			return "", 0, err
		}
		if len(out.Choices) == 0 {
			return "", out.Usage.TotalTokens, nil
		}
		return out.Choices[0].Message.Content, out.Usage.TotalTokens, nil
	}
}

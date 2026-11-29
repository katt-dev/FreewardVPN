package main

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Where people come from. The owner makes one link per place with /link
// poster, /link channel and so on: t.me/<bot>?start=src_poster. The first
// contact keeps its source, and /sources counts who came from where. Invites,
// gifts, the Mini App and the phone app are told apart without any link.

const (
	sourceFriend   = "friend"
	sourceGift     = "gift"
	sourceMiniApp  = "miniapp"
	sourcePhoneApp = "app"
)

var sourcePattern = regexp.MustCompile(`^[a-z0-9_-]{1,24}$`)

// sourceIn reads where a first /start came from.
func sourceIn(parts []string) string {
	if len(parts) < 2 || parts[0] != "/start" {
		return ""
	}
	arg := parts[1]
	switch {
	case strings.HasPrefix(arg, "src_"):
		if name := strings.ToLower(strings.TrimPrefix(arg, "src_")); sourcePattern.MatchString(name) {
			return name
		}
	case strings.HasPrefix(arg, "ref_"):
		return sourceFriend
	case strings.HasPrefix(arg, "gift_"):
		return sourceGift
	case strings.HasPrefix(arg, "app_"):
		return sourcePhoneApp
	}
	return ""
}

// sourceName says a source in the owner's words.
func sourceName(lang, source string) string {
	switch source {
	case "":
		return plain(lang, "src_direct")
	case "portfolio":
		return plain(lang, "src_portfolio")
	case sourceFriend, sourceGift, sourceMiniApp, sourcePhoneApp:
		return plain(lang, "src_"+source)
	}
	return plain(lang, "src_link", source)
}

// langNames are the languages a Telegram account is likely to have here.
var langNames = map[string][2]string{
	"ru": {"русский", "Russian"}, "en": {"английский", "English"}, "uk": {"украинский", "Ukrainian"},
	"be": {"белорусский", "Belarusian"}, "kk": {"казахский", "Kazakh"}, "uz": {"узбекский", "Uzbek"},
	"hy": {"армянский", "Armenian"}, "ka": {"грузинский", "Georgian"}, "az": {"азербайджанский", "Azerbaijani"},
	"ky": {"киргизский", "Kyrgyz"}, "tg": {"таджикский", "Tajik"}, "tr": {"турецкий", "Turkish"},
	"de": {"немецкий", "German"}, "fa": {"персидский", "Persian"}, "es": {"испанский", "Spanish"},
	"pl": {"польский", "Polish"}, "ro": {"румынский", "Romanian"}, "ar": {"арабский", "Arabic"},
}

// langName names a Telegram language code; an unknown one is shown as is.
func langName(lang, code string) string {
	base, _, _ := strings.Cut(code, "-")
	if names, ok := langNames[base]; ok {
		if lang == "ru" {
			return names[0]
		}
		return names[1]
	}
	if code == "" {
		return plain(lang, "lang_unknown")
	}
	return code
}

// arrival describes a new person for the owner: language and where from.
func (a *App) arrival(id, referrer int64, invited bool) string {
	lang := a.langOf(a.cfg.AdminID)
	rec, _ := a.users.Get(id)
	from := sourceName(lang, rec.Source)
	if invited {
		from = plain(lang, "feed_from", string(a.who(referrer)))
	}
	return plain(lang, "feed_arrival", langName(lang, rec.TgLang), from)
}

// whereFrom is the tail of a /users line, for people whose arrival is known.
func (c *chat) whereFrom(rec UserRecord) string {
	if rec.JoinedMs == 0 {
		return ""
	}
	return plain(c.lang, "users_from", langName(c.lang, rec.TgLang), sourceName(c.lang, rec.Source))
}

// sourceLink answers /link poster with the link for that place.
func (c *chat) sourceLink(args []string) {
	if len(args) != 1 || !sourcePattern.MatchString(strings.ToLower(args[0])) {
		c.a.alertHTML(t(c.lang, "src_link_help"))
		return
	}
	name := strings.ToLower(args[0])
	c.a.alertHTML(t(c.lang, "src_link_made", name, fmt.Sprintf("https://t.me/%s?start=src_%s", c.a.username, name)))
}

// sourcesReport answers /sources: how many came from each place, and how
// many of them took the trial and paid.
func (c *chat) sourcesReport() {
	type count struct{ people, trial, paid int }
	counts := map[string]*count{}
	unknown := 0
	since := time.Now()
	for id, rec := range c.a.users.Snapshot() {
		if id == c.a.cfg.AdminID {
			continue // the owner did not come from anywhere
		}
		if rec.JoinedMs == 0 {
			unknown++
			continue
		}
		if joined := time.UnixMilli(rec.JoinedMs); joined.Before(since) {
			since = joined
		}
		k := counts[rec.Source]
		if k == nil {
			k = &count{}
			counts[rec.Source] = k
		}
		k.people++
		if rec.TrialUsed {
			k.trial++
		}
		if rec.Paid {
			k.paid++
		}
	}
	l := c.lang
	lines := []string{t(l, "src_head", since.In(moscow).Format("02.01"))}
	keys := slices.SortedFunc(maps.Keys(counts), func(x, y string) int { return cmp.Compare(counts[y].people, counts[x].people) })
	for _, k := range keys {
		n := counts[k]
		lines = append(lines, t(l, "src_line", sourceName(l, k), n.people, n.trial, n.paid))
	}
	if len(keys) == 0 {
		lines = append(lines, t(l, "src_none"))
	}
	if unknown > 0 {
		lines = append(lines, t(l, "src_unknown", unknown))
	}
	c.a.alertHTML(strings.Join(lines, "\n"))
}

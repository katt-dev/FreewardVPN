package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"regexp"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "route-existing-exits" {
		if err := migrateMoscowExits(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	app, err := NewApp(cfg)
	if err != nil {
		return err
	}
	b, err := bot.New(cfg.Token,
		bot.WithDefaultHandler(app.onUpdate),
		bot.WithMiddlewares(recoverPanics),
		bot.WithCheckInitTimeout(30*time.Second),
		bot.WithErrorsHandler(func(err error) { log.Printf("telegram: %v", err) }),
	)
	if err != nil {
		return err
	}
	app.bot = b
	me, err := b.GetMe(ctx)
	if err != nil {
		return err
	}
	app.username = me.Username
	log.Printf("bot @%s is running", me.Username)

	app.reconcile()
	app.liftIPLimits()
	app.spreadAllKeys()
	app.addGameLanes()
	app.setupCommands(ctx)
	go app.serveHTTP(ctx)
	go app.runBackground(ctx)
	b.Start(ctx)
	return nil
}

// recoverPanics keeps one bad update from taking the bot down for everyone.
func recoverPanics(next bot.HandlerFunc) bot.HandlerFunc {
	return func(ctx context.Context, b *bot.Bot, u *models.Update) {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("panic: %v\n%s", r, debug.Stack())
			}
		}()
		next(ctx, b, u)
	}
}

func (a *App) setupCommands(ctx context.Context) {
	for lang, code := range map[string]string{"ru": "ru", "en": ""} {
		if _, err := a.bot.SetMyCommands(ctx, &bot.SetMyCommandsParams{
			LanguageCode: code,
			Commands: []models.BotCommand{
				{Command: "start", Description: plain(lang, "cmd_start")},
				{Command: "support", Description: plain(lang, "cmd_support")},
				{Command: "paysupport", Description: plain(lang, "cmd_paysupport")},
				{Command: "info", Description: plain(lang, "cmd_info")},
			},
		}); err != nil {
			log.Printf("commands: %v", err)
		}
		if _, err := a.bot.SetMyDescription(ctx, &bot.SetMyDescriptionParams{
			Description:  plain(lang, "bot_description"),
			LanguageCode: code,
		}); err != nil {
			log.Printf("description: %v", err)
		}
		if _, err := a.bot.SetMyShortDescription(ctx, &bot.SetMyShortDescriptionParams{
			ShortDescription: plain(lang, "bot_about"),
			LanguageCode:     code,
		}); err != nil {
			log.Printf("short description: %v", err)
		}
	}
	if a.cfg.PublicURL == "" {
		return
	}
	if _, err := a.bot.SetChatMenuButton(ctx, &bot.SetChatMenuButtonParams{
		MenuButton: models.MenuButtonWebApp{
			Type:   models.MenuButtonTypeWebApp,
			Text:   "Freeward",
			WebApp: models.WebAppInfo{URL: a.cfg.PublicURL + "/app/"},
		},
	}); err != nil {
		log.Printf("menu button: %v", err)
	}
}

var tagPattern = regexp.MustCompile(`<tg-emoji[^>]*>[^<]*</tg-emoji>\s*|<[^>]+>`)

// emojiFree strips markup from a phrase for pages that are not Telegram.
func emojiFree(s string) string {
	return tagPattern.ReplaceAllString(s, "")
}

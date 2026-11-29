package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// Two owner helpers for running things from a phone.
//
// /sshkey <address> <password> puts the deploy key (the PC's public key) on
// a server, so the server can be managed by key from then on. The message
// with the password is deleted at once; the password is used for this one
// connection and never stored, logged or shown.
//
// The app builds sit in the data folder under downloads/ and are served at
// /dl/<name>; /apk sends the newest Android build in Telegram.

// deployKey is the public half of the PC's deploy key. A public key is not a
// secret: it only lets the matching private key in.
const deployKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFwmXfvlV2m9SJG/t5nBJkZFWuiMZgNcExGaNSFiEXH3 kattp@katts-PC"

func (c *chat) addSSHKey(m *models.Message, parts []string) {
	// The password must not stay in the chat, whatever happens next.
	if _, err := c.a.bot.DeleteMessage(c.ctx, &bot.DeleteMessageParams{ChatID: c.id, MessageID: m.ID}); err != nil {
		log.Printf("delete the password message: %v", err)
	}
	if len(parts) != 3 || net.ParseIP(parts[1]) == nil {
		c.say("Send: /sshkey <server address> <root password>\nThe message is deleted at once and the password is not kept.", nil)
		return
	}
	address, password := parts[1], parts[2]
	c.say("Adding the key to "+address+"…", nil)
	go func() {
		command := "mkdir -p ~/.ssh && chmod 700 ~/.ssh && touch ~/.ssh/authorized_keys && " +
			"(grep -qxF " + shellQuote(deployKey) + " ~/.ssh/authorized_keys || echo " + shellQuote(deployKey) +
			" >> ~/.ssh/authorized_keys) && chmod 600 ~/.ssh/authorized_keys && echo ok"
		output, err := c.a.install(address, password, command)
		if err != nil || !strings.Contains(output, "ok") {
			log.Printf("sshkey on %s failed", address) // never the password
			c.a.chatFor(context.Background(), c.id).say("Could not add the key to "+address+". Check the address and the password.", nil)
			return
		}
		c.a.chatFor(context.Background(), c.id).say("The key is on "+address+". It can be managed by key now; the password was not kept.", nil)
	}()
}

var downloadName = regexp.MustCompile(`^[A-Za-z0-9._-]+\.(apk|ipa|zip)$`)

func (a *App) downloads() string { return filepath.Join(a.cfg.DataDir, "downloads") }

// handleDownload serves an app build. Only plain file names of builds are
// served, nothing is listed, and nothing outside downloads/ is reachable.
func (a *App) handleDownload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !downloadName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(a.downloads(), name)
	if _, err := os.Stat(path); err != nil {
		http.NotFound(w, r)
		return
	}
	switch filepath.Ext(name) {
	case ".apk":
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	case ".ipa":
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, path)
}

// sendApp sends the Android build in Telegram (the small one fits the
// bot's 50 MB limit).
func (c *chat) sendApp() {
	path := filepath.Join(c.a.downloads(), "Freeward-arm64.apk")
	file, err := os.Open(path)
	if err != nil {
		c.say("No Android build on the server yet.", nil)
		return
	}
	defer file.Close()
	if _, err := c.a.bot.SendDocument(c.ctx, &bot.SendDocumentParams{
		ChatID:   c.id,
		Document: &models.InputFileUpload{Filename: "Freeward.apk", Data: file},
		Caption:  "Freeward VPN for Android (modern phones). Open it to install.",
	}); err != nil {
		log.Printf("send the app: %v", err)
		c.say("Could not send the file: "+err.Error(), nil)
	}
}

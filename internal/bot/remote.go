package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// installLimit is how long a fresh server may take to set itself up.
const installLimit = 12 * time.Minute

// sshInstall runs the setup command on a new server, so the owner can add one
// from a phone with no terminal. The password is used for this one connection
// and never stored or logged. A fresh server has no known host key to check.
func sshInstall(address, password, command string) (string, error) {
	client, err := ssh.Dial("tcp", net.JoinHostPort(address, "22"), &ssh.ClientConfig{
		User:            "root",
		Auth:            []ssh.AuthMethod{ssh.Password(password)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         20 * time.Second,
	})
	if err != nil {
		return "", err
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	limit := time.AfterFunc(installLimit, func() { client.Close() })
	defer limit.Stop()
	output, err := session.CombinedOutput("bash -c " + shellQuote(command))
	return string(output), err
}

func shellQuote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

func (c *chat) askServerLogin(token string) {
	if _, ok := c.a.setupFor(token); !ok {
		c.show(c.serversView())
		return
	}
	c.a.loginWait.Store(c.id, token)
	c.show(view{"status", t(c.lang, "srv_ask_login"), keyboard(row(c.back("srv")))})
}

// onServerLogin starts the install. The message holding the password is deleted
// by onMessage straight after this returns.
func (c *chat) onServerLogin(token, text string) {
	parts := strings.Fields(text)
	back := keyboard(row(c.back("srv")))
	if len(parts) != 2 || net.ParseIP(parts[0]) == nil {
		c.a.loginWait.Store(c.id, token)
		c.show(view{"status", t(c.lang, "srv_login_bad"), back})
		return
	}
	c.show(view{"status", t(c.lang, "srv_installing", parts[0]), back})
	go c.a.installServer(parts[0], parts[1], token)
}

func (a *App) installServer(address, password, token string) {
	output, err := a.install(address, password, "bash <(curl -fsSL "+a.setupURL(token)+")")
	if err == nil {
		return // the server reports in by itself, and that is what tells the owner
	}
	log.Printf("install on %s: %v", address, err)
	reason := err.Error()
	var failed *ssh.ExitError
	if errors.As(err, &failed) {
		lines := strings.Split(strings.TrimSpace(output), "\n")
		reason = strings.Join(lines[max(len(lines)-3, 0):], " ")
	}
	reason = strings.ReplaceAll(reason, password, "***")
	a.alert(fmt.Sprintf("%s: %s", plain(a.langOf(a.cfg.AdminID), "srv_auto_failed", address), reason))
}

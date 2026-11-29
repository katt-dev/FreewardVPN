package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// A Ward Server is a VPN server without a panel (docs/ward-server.md). The
// bot reaches it over SSH with its own key, which the server locks to the
// Ward agent (deploy/ward/ward-agent.py): this key can give, renew and take
// keys and read traffic, nothing else.
//
// ward-nodes.json in the data folder says which servers are Ward Servers:
//
//	[{"name": "🇫🇮 Finland - Helsinki", "host": "195.26.230.180", "host_key": "SHA256:..."}]
//
// host_key is the fingerprint of the server's ed25519 SSH host key
// (ssh-keyscan -t ed25519 HOST | ssh-keygen -lf -), so a look-alike server
// cannot take the bot's commands. The bot's private key is ward_key.

// errWardSettings: a Ward Server has no panel to rewrite its Xray settings
// through; they are changed in /etc/ward/base.json on the server.
var errWardSettings = errors.New("this is a Ward Server: change /etc/ward/base.json on the server, then ward-agent render")

type wardNodeConfig struct {
	Name    string `json:"name"`
	Host    string `json:"host"`
	HostKey string `json:"host_key"`
}

// wardAgent calls the agent on one Ward Server.
type wardAgent struct {
	host, hostKey string
	signer        ssh.Signer
	run           func(command string) (string, error) // replaced in tests
}

// useWardNodes switches the servers named in ward-nodes.json to their agents.
func (f *Fleet) useWardNodes(dataDir string) error {
	var nodes []wardNodeConfig
	if err := readJSON(filepath.Join(dataDir, "ward-nodes.json"), &nodes); err != nil || len(nodes) == 0 {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "ward_key"))
	if err != nil {
		return fmt.Errorf("ward-nodes.json is set but ward_key is missing: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return err
	}
	for _, node := range nodes {
		found := false
		for _, p := range f.panels {
			if p.cfg.Name == node.Name {
				agent := &wardAgent{host: node.Host, hostKey: node.HostKey, signer: signer}
				agent.run = agent.dial
				p.ward = agent
				found = true
				log.Printf("%s runs Ward Server at %s", node.Name, node.Host)
			}
		}
		if !found {
			// A typo must not stop the bot: that server simply stays on its panel.
			log.Printf("ward-nodes.json names %q, which is not in servers.json", node.Name)
		}
	}
	return nil
}

// dial runs one agent command over a fresh SSH connection.
func (w *wardAgent) dial(command string) (string, error) {
	config := &ssh.ClientConfig{
		User: "root",
		Auth: []ssh.AuthMethod{ssh.PublicKeys(w.signer)},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if ssh.FingerprintSHA256(key) != w.hostKey {
				return errors.New("the server's host key does not match ward-nodes.json")
			}
			return nil
		},
		// One key type, so the fingerprint in ward-nodes.json always applies.
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		Timeout:           15 * time.Second,
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(w.host, "22"), config.Timeout)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	// Bound the handshake and command too, not only TCP connection setup.
	if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		return "", err
	}
	cc, channels, requests, err := ssh.NewClientConn(conn, net.JoinHostPort(w.host, "22"), config)
	if err != nil {
		return "", err
	}
	client := ssh.NewClient(cc, channels, requests)
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	var out, errOut bytes.Buffer
	session.Stdout, session.Stderr = &out, &errOut
	if err := session.Run(command); err != nil {
		return "", fmt.Errorf("%s: %w: %s", strings.Fields(command)[0], err, strings.TrimSpace(errOut.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func (w *wardAgent) call(args ...string) (string, error) {
	for _, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\n'\"`$;|&<>") {
			return "", fmt.Errorf("unsafe agent argument %q", a)
		}
	}
	return w.run(strings.Join(args, " "))
}

func (w *wardAgent) add(email, id, flow string, expiryMs int64) error {
	if flow == "" {
		flow = "none"
	}
	_, err := w.call("add", email, id, flow, strconv.FormatInt(max(expiryMs, 0), 10))
	return err
}

func (w *wardAgent) update(email, id string, expiryMs int64) error {
	_, err := w.call("update", email, id, strconv.FormatInt(max(expiryMs, 0), 10))
	return err
}

func (w *wardAgent) has(email string) (bool, error) {
	out, err := w.call("has", email)
	return out == "yes", err
}

func (w *wardAgent) del(email string) error {
	_, err := w.call("del", email)
	return err
}

func (w *wardAgent) clients() ([]Client, error) {
	out, err := w.call("list")
	if err != nil {
		return nil, err
	}
	var clients []Client
	return clients, json.Unmarshal([]byte(out), &clients)
}

func (w *wardAgent) onlines() ([]string, error) {
	out, err := w.call("online")
	if err != nil {
		return nil, err
	}
	var names []string
	return names, json.Unmarshal([]byte(out), &names)
}

func (w *wardAgent) lastOnline() (map[string]int64, error) {
	out, err := w.call("lastonline")
	if err != nil {
		return nil, err
	}
	var last map[string]int64
	return last, json.Unmarshal([]byte(out), &last)
}

func (w *wardAgent) healthy() bool {
	out, err := w.call("status")
	return err == nil && out == "running"
}

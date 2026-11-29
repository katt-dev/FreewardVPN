package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// prepareMoscowExit installs a route on both entries before the bot publishes it.
// The same parameters can be sent again if only one entry finished installing.
func (f *Fleet) prepareMoscowExit(exit *PanelClient) error {
	var entries []*PanelClient
	used := make(map[int]bool)
	for _, panel := range f.Panels() {
		if panel.cfg.MoscowPort != 0 {
			used[panel.cfg.MoscowPort] = true
		}
		if panel.cfg.EntryGroup == "moscow" {
			entries = append(entries, panel)
			for port := range panel.cfg.Ports {
				n, _ := strconv.Atoi(port)
				used[n] = true
			}
		}
	}
	if len(entries) == 0 || exit.cfg.Exit || exit.cfg.EntryGroup != "" {
		return nil
	}
	if len(entries) < 2 {
		return errors.New("both Moscow entries are required")
	}
	for _, entry := range entries {
		if entry.ward == nil {
			return errors.New("a Moscow entry is missing its Ward agent")
		}
	}
	link, err := parseExitLink(exit.cfg.LinkTemplate)
	if err != nil {
		return err
	}
	remotePort, err := strconv.Atoi(link.port)
	if err != nil {
		return err
	}
	port := 8445
	for port <= 8499 && used[port] {
		port++
	}
	if port > 8499 {
		return errors.New("no Moscow exit ports left")
	}
	// The panel password is random. Deriving the relay ID from it lets a retry
	// reuse the same credential without publishing it in the customer profile.
	relayID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(exit.cfg.URL+"\x00"+exit.cfg.Pass)).String()
	name := "relay-moscow-" + relayID
	has, err := exit.HasClient(name)
	if err != nil {
		return fmt.Errorf("find exit relay key: %w", err)
	}
	if !has {
		if err := exit.AddClient(name, relayID, 0); err != nil {
			return fmt.Errorf("add exit relay key: %w", err)
		}
	}
	payload, err := json.Marshal(map[string]any{
		"listen_port": port, "host": link.host, "port": remotePort, "id": relayID, "flow": exit.cfg.Flow,
		"server_name": link.serverName, "public_key": link.publicKey, "short_id": link.shortID,
	})
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if _, err := entry.ward.call("addexit", base64.URLEncoding.EncodeToString(payload)); err != nil {
			return fmt.Errorf("%s: %w", entry.AdminTitle("en"), err)
		}
	}
	exit.cfg.Exit = true
	exit.cfg.MoscowPort = port
	return nil
}

// moscowExitLines uses the entry's existing public key and the device UUID.
// The connection from that entry to the foreign server has its own relay key.
func (f *Fleet) moscowExitLines(lines []string, lang string, tier TierType) []string {
	var main *url.URL
	for _, line := range lines {
		link, err := url.Parse(line)
		if err == nil && link.Scheme == "vless" && link.Port() == "443" {
			main = link
			break
		}
	}
	if main == nil {
		return nil
	}
	var exits []string
	for _, exit := range f.Panels() {
		if exit.cfg.MoscowPort == 0 || exit.minTier > tier {
			continue
		}
		link := *main
		link.Host = net.JoinHostPort(main.Hostname(), strconv.Itoa(exit.cfg.MoscowPort))
		link.Fragment = exit.Title(lang)
		exits = append(exits, link.String())
	}
	return exits
}

// migrateMoscowExits runs once on the bot host before the new bot starts.
func migrateMoscowExits(dataDir string) error {
	f, err := LoadFleet(dataDir)
	if err != nil {
		return err
	}
	for _, panel := range f.panels {
		if panel.cfg.Exit || strings.TrimSpace(panel.cfg.EntryGroup) != "" {
			continue
		}
		if err := f.prepareMoscowExit(panel); err != nil {
			return fmt.Errorf("%s: %w", panel.AdminTitle("en"), err)
		}
		fmt.Printf("%s routed on port %d\n", panel.AdminTitle("en"), panel.cfg.MoscowPort)
	}
	return f.save()
}

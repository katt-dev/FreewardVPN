package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// A foreign server's address is often blocked from Russia, so customers never
// connect to it directly. They connect to an entry server in Russia, on a port
// of its own for each country, and the entry forwards that port abroad.

// exitLink is what an entry needs to reach a foreign server.
type exitLink struct {
	host, port, publicKey, serverName, shortID string
}

func parseExitLink(template string) (exitLink, error) {
	parsed, err := url.Parse(strings.ReplaceAll(template, "{UUID}", "id"))
	if err != nil {
		return exitLink{}, err
	}
	q := parsed.Query()
	link := exitLink{parsed.Hostname(), parsed.Port(), q.Get("pbk"), q.Get("sni"), q.Get("sid")}
	if parsed.Scheme != "vless" || link.host == "" || link.port == "" || link.publicKey == "" {
		return exitLink{}, errors.New("this server has no direct link to forward to")
	}
	return link, nil
}

// xraySettings reads the entry's whole Xray configuration.
func (p *PanelClient) xraySettings() (map[string]any, string, error) {
	if p.ward != nil {
		return nil, "", errWardSettings
	}
	raw, err := p.call("POST", "/panel/api/xray/", nil)
	if err != nil {
		return nil, "", err
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return nil, "", err
	}
	var saved struct {
		Setting json.RawMessage `json:"xraySetting"`
		TestURL string          `json:"outboundTestUrl"`
	}
	if err := json.Unmarshal([]byte(text), &saved); err != nil {
		return nil, "", err
	}
	var inner string
	if json.Unmarshal(saved.Setting, &inner) == nil {
		saved.Setting = json.RawMessage(inner)
	}
	setting := make(map[string]any)
	if err := json.Unmarshal(saved.Setting, &setting); err != nil {
		return nil, "", err
	}
	return setting, saved.TestURL, nil
}

func (p *PanelClient) saveXray(setting map[string]any, testURL string) error {
	text, err := json.Marshal(setting)
	if err != nil {
		return err
	}
	_, err = p.callForm("/panel/api/xray/update", url.Values{"xraySetting": {string(text)}, "outboundTestUrl": {testURL}})
	return err
}

// outboundWorks asks the entry to try a way out without saving or restarting
// anything, so customers feel nothing.
func (p *PanelClient) outboundWorks(out map[string]any, all []any) bool {
	one, err := json.Marshal(out)
	if err != nil {
		return false
	}
	every, err := json.Marshal(all)
	if err != nil {
		return false
	}
	raw, err := p.callForm("/panel/api/xray/testOutbound", url.Values{"outbound": {string(one)}, "allOutbounds": {string(every)}})
	if err != nil {
		log.Printf("%s: test way out: %v", p.Name(), err)
		return false
	}
	var result struct {
		Success bool `json:"success"`
	}
	return json.Unmarshal(raw, &result) == nil && result.Success
}

// pickRoute decides how the entry reaches an exit and reports whether it goes
// straight there. The same block that stops customers often stops a server
// inside Russia too, so when the straight road fails the exit goes through the
// entry's first way abroad.
func (p *PanelClient) pickRoute(setting, exit map[string]any) bool {
	outbounds, _ := setting["outbounds"].([]any)
	stream, _ := exit["streamSettings"].(map[string]any)
	delete(stream, "sockopt")
	if p.outboundWorks(exit, outbounds) {
		return true
	}
	for _, item := range outbounds {
		out, _ := item.(map[string]any)
		tag, _ := out["tag"].(string)
		if stream != nil && out["protocol"] == "vless" && !strings.HasPrefix(tag, "exit-") {
			stream["sockopt"] = map[string]any{"dialerProxy": tag}
			break
		}
	}
	return false
}

// exitOutbound finds the way out that leads to an address, and the part of it
// that holds the address.
func exitOutbound(setting map[string]any, address string) (out, server map[string]any) {
	outbounds, _ := setting["outbounds"].([]any)
	for _, item := range outbounds {
		candidate, _ := item.(map[string]any)
		tag, _ := candidate["tag"].(string)
		settings, _ := candidate["settings"].(map[string]any)
		vnext, _ := settings["vnext"].([]any)
		if !strings.HasPrefix(tag, "exit-") || len(vnext) == 0 {
			continue
		}
		if first, _ := vnext[0].(map[string]any); first["address"] == address {
			return candidate, first
		}
	}
	return nil, nil
}

// exitHost is the address the entry uses for a forwarded server, or nothing if
// customers connect to that server directly.
func (a *App) exitHost(index int) string {
	panels := a.fleet.Panels()
	if index < 0 || index >= len(panels) || !panels[index].cfg.Exit {
		return ""
	}
	link, err := parseExitLink(panels[index].cfg.LinkTemplate)
	if err != nil {
		return ""
	}
	return link.host
}

// moveExit points the entry at a forwarded server's new address and reports
// whether the entry reaches it straight. Customers never see this address, so
// only the entry changes.
func (a *App) moveExit(old, address string) (bool, error) {
	entry := a.fleet.Entry()
	if entry == nil {
		return false, errors.New("no entry server")
	}
	setting, testURL, err := entry.xraySettings()
	if err != nil {
		return false, fmt.Errorf("read entry: %w", err)
	}
	out, server := exitOutbound(setting, old)
	if out == nil {
		return false, fmt.Errorf("the entry has no way out to %s", old)
	}
	server["address"] = address
	straight := entry.pickRoute(setting, out)
	if err := entry.saveXray(setting, testURL); err != nil {
		return false, fmt.Errorf("save entry: %w", err)
	}
	if _, err := entry.call("POST", "/panel/api/server/restartXrayService", nil); err != nil {
		return false, fmt.Errorf("restart entry: %w", err)
	}
	return straight, nil
}

// gameTag is the way abroad kept for games.
const gameTag = "games"

// gameLane gives games their own connections abroad. Customers share the
// entry's way out, and inside it a game's small packets wait behind everyone's
// downloads: lag that grows until the app reconnects. Games send UDP and
// downloads do not, so UDP gets a copy of the way out that never shares a
// connection. It returns the new way out, if it made one.
func gameLane(setting map[string]any) (map[string]any, bool) {
	outbounds, _ := setting["outbounds"].([]any)
	var hop map[string]any
	for _, item := range outbounds {
		out, _ := item.(map[string]any)
		tag, _ := out["tag"].(string)
		if tag == gameTag {
			return nil, false
		}
		if hop == nil && out["protocol"] == "vless" && !strings.HasPrefix(tag, "exit-") {
			hop = out
		}
	}
	routing, _ := setting["routing"].(map[string]any)
	stream, _ := hop["streamSettings"].(map[string]any)
	if hop == nil || routing == nil || stream["network"] != "xhttp" {
		return nil, false
	}
	raw, err := json.Marshal(hop)
	if err != nil {
		return nil, false
	}
	lane := make(map[string]any)
	if json.Unmarshal(raw, &lane) != nil {
		return nil, false
	}
	lane["tag"] = gameTag
	laneStream, _ := lane["streamSettings"].(map[string]any)
	xhttp, _ := laneStream["xhttpSettings"].(map[string]any)
	if xhttp == nil {
		xhttp = make(map[string]any)
		laneStream["xhttpSettings"] = xhttp
	}
	xhttp["xmux"] = map[string]any{"maxConcurrency": 1}

	// Russian addresses keep going straight: the copy goes right before each
	// rule that sends a whole port abroad, after everything more specific.
	rules, _ := routing["rules"].([]any)
	var routed []any
	for _, item := range rules {
		rule, _ := item.(map[string]any)
		wholePort := rule["outboundTag"] == hop["tag"] && rule["inboundTag"] != nil
		for key := range rule {
			wholePort = wholePort && (key == "type" || key == "inboundTag" || key == "outboundTag")
		}
		if wholePort {
			routed = append(routed, map[string]any{"type": "field", "network": "udp", "inboundTag": rule["inboundTag"], "outboundTag": gameTag})
		}
		routed = append(routed, item)
	}
	if len(routed) == len(rules) {
		return nil, false
	}
	routing["rules"] = routed
	setting["outbounds"] = append(outbounds, lane)
	return lane, true
}

// addGameLanes runs at startup. The lane is tried before anything is saved, so
// a mistake in it can never stop the VPN for everyone.
func (a *App) addGameLanes() {
	entry := a.fleet.Entry()
	if entry == nil || entry.ward != nil {
		return // a Ward Server's lanes live in its base.json
	}
	setting, testURL, err := entry.xraySettings()
	if err != nil {
		log.Printf("%s: read for games: %v", entry.Name(), err)
		return
	}
	lane, changed := gameLane(setting)
	if !changed {
		return
	}
	outbounds, _ := setting["outbounds"].([]any)
	if !entry.outboundWorks(lane, outbounds) {
		log.Printf("%s: the game lane does not work, left as it was", entry.Name())
		return
	}
	if err := entry.saveXray(setting, testURL); err != nil {
		log.Printf("%s: save game lane: %v", entry.Name(), err)
		return
	}
	if _, err := entry.call("POST", "/panel/api/server/restartXrayService", nil); err != nil {
		log.Printf("%s: restart: %v", entry.Name(), err)
	}
}

// addForwarding adds the way out, and the rules that send one port through it.
// Russian sites keep going straight out, like on the main port.
func addForwarding(setting map[string]any, tag, inboundTag, relayID string, link exitLink, flow string) error {
	outbounds, _ := setting["outbounds"].([]any)
	port, err := strconv.Atoi(link.port)
	if err != nil {
		return err
	}
	setting["outbounds"] = append(outbounds, map[string]any{
		"tag": tag, "protocol": "vless",
		"settings": map[string]any{"vnext": []any{map[string]any{
			"address": link.host, "port": port,
			"users": []any{map[string]any{"id": relayID, "encryption": "none", "flow": flow}},
		}}},
		"streamSettings": map[string]any{
			"network": "tcp", "security": "reality",
			"realitySettings": map[string]any{
				"serverName": link.serverName, "publicKey": link.publicKey, "shortId": link.shortID,
				"fingerprint": "firefox", "spiderX": "/",
			},
		},
	})
	routing, _ := setting["routing"].(map[string]any)
	if routing == nil {
		return errors.New("the entry has no routing to extend")
	}
	rules, _ := routing["rules"].([]any)
	foreignSites := map[string]any{"type": "field", "inboundTag": []any{inboundTag},
		"domain": []any{"geosite:youtube", "geosite:google"}, "outboundTag": tag}
	everything := map[string]any{"type": "field", "inboundTag": []any{inboundTag}, "outboundTag": tag}
	// YouTube and Google have a rule of their own further down, for the main
	// exit. This port's copy has to come first or it would never apply.
	at := slices.IndexFunc(rules, func(rule any) bool {
		fields, _ := rule.(map[string]any)
		list, _ := fields["domain"].([]any)
		return slices.Contains(list, any("geosite:youtube"))
	})
	if at < 0 {
		at = len(rules)
	}
	rules = slices.Insert(rules, at, any(foreignSites))
	routing["rules"] = append(rules, everything)
	return nil
}

// addEntryPort opens a port with the same disguise as the main one.
func (p *PanelClient) addEntryPort(port int, tag, remark string) (int, error) {
	raw, err := p.call("GET", fmt.Sprintf("/panel/api/inbounds/get/%d", p.cfg.Inbounds[0]), nil)
	if err != nil {
		return 0, err
	}
	var main struct {
		StreamSettings json.RawMessage `json:"streamSettings"`
		Sniffing       json.RawMessage `json:"sniffing"`
	}
	if err := json.Unmarshal(raw, &main); err != nil {
		return 0, err
	}
	text := func(raw json.RawMessage) string {
		var inner string
		if json.Unmarshal(raw, &inner) == nil {
			return inner
		}
		return string(raw)
	}
	raw, err = p.callForm("/panel/api/inbounds/add", url.Values{
		"remark": {remark}, "enable": {"true"}, "port": {strconv.Itoa(port)}, "protocol": {"vless"},
		"tag": {tag}, "expiryTime": {"0"}, "total": {"0"}, "listen": {""},
		"settings":       {`{"clients":[],"decryption":"none","fallbacks":[]}`},
		"streamSettings": {text(main.StreamSettings)},
		"sniffing":       {text(main.Sniffing)},
	})
	if err != nil {
		return 0, err
	}
	var added struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(raw, &added); err != nil {
		return 0, err
	}
	return added.ID, nil
}

// firstExitPort is where forwarded countries start on an entry server.
const firstExitPort = 8443

// attachExit sends a foreign server through the entry. Nothing is saved until
// the panel has accepted every step, and the owner's own key goes first: a
// surprise there stops the job before it can touch a single customer.
func (a *App) attachExit(index int) error {
	panels := a.fleet.Panels()
	if index < 0 || index >= len(panels) {
		return errors.New("no such server")
	}
	exit := panels[index]
	entry := a.fleet.Entry()
	if entry == nil || entry == exit || exit.cfg.Exit {
		return errors.New("nothing to attach this server to")
	}
	link, err := parseExitLink(exit.cfg.LinkTemplate)
	if err != nil {
		return err
	}
	port := firstExitPort + len(entry.cfg.Inbounds) - 1
	inboundTag := fmt.Sprintf("in-%d-tcp", port)
	outboundTag := fmt.Sprintf("exit-%d", port)

	relayID := uuid.NewString()
	relay := fmt.Sprintf("relay-%d-%d", port, time.Now().Unix())
	if err := exit.AddClient(relay, relayID, 0); err != nil {
		return fmt.Errorf("relay key: %w", err)
	}
	setting, testURL, err := entry.xraySettings()
	if err != nil {
		return fmt.Errorf("read entry: %w", err)
	}
	if err := addForwarding(setting, outboundTag, inboundTag, relayID, link, exit.cfg.Flow); err != nil {
		return err
	}
	out, _ := exitOutbound(setting, link.host)
	entry.pickRoute(setting, out)
	inbound, err := entry.addEntryPort(port, inboundTag, exit.Name())
	if err != nil {
		return fmt.Errorf("entry port: %w", err)
	}
	if err := entry.saveXray(setting, testURL); err != nil {
		return fmt.Errorf("save entry: %w", err)
	}
	undo, err := a.fleet.Forward(entry, exit, inbound, strconv.Itoa(port))
	if err != nil {
		return err
	}

	if err := a.spreadKeys(entry); err != nil {
		undo()
		return err
	}
	if _, err := entry.call("POST", "/panel/api/server/restartXrayService", nil); err != nil {
		return fmt.Errorf("restart entry: %w", err)
	}
	return nil
}

// spreadKeys puts every customer key on every port of an entry, the owner's
// first: if that one fails, no customer has been touched. It is safe to repeat,
// and runs at startup so that a key that missed a port catches up by itself.
func (a *App) spreadKeys(entry *PanelClient) error {
	clients, err := entry.Clients()
	if err != nil {
		return err
	}
	owner := fmt.Sprintf("tg_%d", a.cfg.AdminID)
	slices.SortStableFunc(clients, func(x, y Client) int {
		switch {
		case strings.HasPrefix(x.Email, owner) == strings.HasPrefix(y.Email, owner):
			return 0
		case strings.HasPrefix(x.Email, owner):
			return -1
		}
		return 1
	})
	failed := 0
	for _, client := range clients {
		if !clientEmail.MatchString(client.Email) {
			continue
		}
		var missing []int
		for _, inbound := range entry.cfg.Inbounds {
			if !slices.Contains(client.InboundIDs, inbound) {
				missing = append(missing, inbound)
			}
		}
		if len(missing) == 0 {
			continue
		}
		if err := entry.AttachClient(client.Email, missing); err != nil {
			if strings.HasPrefix(client.Email, owner) {
				return fmt.Errorf("owner's key: %w", err)
			}
			log.Printf("attach key %s: %v", client.Email, err)
			failed++
		}
	}
	if failed > 0 {
		log.Printf("%d keys did not reach every port", failed)
	}
	return nil
}

// spreadAllKeys is the startup check for every entry with several ports.
func (a *App) spreadAllKeys() {
	for _, p := range a.fleet.Panels() {
		if len(p.cfg.Inbounds) < 2 {
			continue
		}
		if err := a.spreadKeys(p); err != nil {
			log.Printf("%s: spread keys: %v", p.Name(), err)
		}
	}
}

func (c *chat) askAttach(arg string) {
	index, err := strconv.Atoi(arg)
	panels := c.a.fleet.Panels()
	if err != nil || index < 0 || index >= len(panels) {
		c.show(c.serversView())
		return
	}
	c.show(view{"status", t(c.lang, "srv_attach_ask", panels[index].Title(c.lang)), keyboard(
		row(styled(action(plain(c.lang, "btn_srv_attach_yes"), "srv_attach_yes:"+arg, "check"), "danger")),
		row(c.back("srv_card:"+arg)),
	)})
}

func (c *chat) doAttach(arg string) {
	index, err := strconv.Atoi(arg)
	if err != nil {
		return
	}
	if err := c.a.attachExit(index); err != nil {
		log.Printf("attach exit: %v", err)
		c.show(view{"status", t(c.lang, "srv_attach_failed", err.Error()), keyboard(row(c.back("srv")))})
		return
	}
	c.show(view{"status", t(c.lang, "srv_attach_done"), keyboard(row(c.back("srv")))})
}

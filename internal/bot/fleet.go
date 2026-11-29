package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Fleet is the list of VPN servers. Adding a server means adding one entry
// here; the rest of the bot only ever talks to the fleet.
type Fleet struct {
	mu          sync.RWMutex
	exitSetupMu sync.Mutex
	path        string
	panels      []*PanelClient

	healthAt   time.Time
	health     []ServerHealth
	healthBusy bool // a refresh is running in the background

	presence presenceCache
}

// presenceCache keeps who is online, so the devices screen opens at once.
type presenceCache struct {
	mu     sync.Mutex
	at     time.Time
	online map[string]bool
	last   map[string]int64
}

// ServerHealth is one line of the status screen.
type ServerHealth struct {
	Panel *PanelClient
	Up    bool
}

// Name is the server's name in the reader's language.
func (s ServerHealth) Name(lang string) string { return s.Panel.Title(lang) }

// LoadFleet reads servers.json. Before that file exists it builds a single
// server from the environment variables of the early setup.
func LoadFleet(dataDir string) (*Fleet, error) {
	f := &Fleet{path: filepath.Join(dataDir, "servers.json")}
	var configs []ServerConfig
	if err := readJSON(f.path, &configs); err != nil {
		return nil, err
	}
	if len(configs) == 0 {
		cfg, err := envServer(dataDir)
		if err != nil {
			return nil, err
		}
		configs = []ServerConfig{cfg}
	}
	for _, cfg := range configs {
		panel, err := NewPanelClient(cfg)
		if err != nil {
			return nil, err
		}
		f.panels = append(f.panels, panel)
	}
	if err := f.useWardNodes(dataDir); err != nil {
		return nil, err
	}
	f.loadScores()
	f.loadUptime()
	return f, nil
}

func envServer(dataDir string) (ServerConfig, error) {
	inbound, err := strconv.Atoi(os.Getenv("FREEWARD_INBOUND_ID"))
	if err != nil {
		return ServerConfig{}, fmt.Errorf("no servers.json and FREEWARD_INBOUND_ID is not a number")
	}
	template, err := readLinkTemplate(dataDir)
	if err != nil {
		return ServerConfig{}, err
	}
	return ServerConfig{
		Name:         envOr("FREEWARD_SERVER_NAME", "🇳🇱 Netherlands - Amsterdam"),
		NameRu:       envOr("FREEWARD_SERVER_NAME_RU", "🇳🇱 Нидерланды - Амстердам"),
		URL:          os.Getenv("FREEWARD_PANEL_URL"),
		User:         os.Getenv("FREEWARD_PANEL_USER"),
		Pass:         os.Getenv("FREEWARD_PANEL_PASS"),
		Inbounds:     []int{inbound},
		LinkTemplate: template,
		Flow:         envOr("FREEWARD_FLOW", "xtls-rprx-vision"),
	}, nil
}

func readLinkTemplate(dataDir string) (string, error) {
	var lastErr error
	for _, name := range []string{"link-template.txt", "link-tempelate.txt"} {
		data, err := os.ReadFile(filepath.Join(dataDir, name))
		if err == nil {
			return strings.TrimSpace(string(data)), nil
		}
		lastErr = err
	}
	return "", lastErr
}

// Hosts lists the addresses of our servers: their panels and Ward agents.
func (f *Fleet) Hosts() []string {
	var hosts []string
	for _, p := range f.Panels() {
		if u, err := url.Parse(p.cfg.URL); err == nil && u.Hostname() != "" {
			hosts = append(hosts, u.Hostname())
		}
		if p.ward != nil {
			hosts = append(hosts, p.ward.host)
		}
	}
	return hosts
}

// Panels is a snapshot that stays valid while servers are being added.
func (f *Fleet) Panels() []*PanelClient {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return slices.Clone(f.panels)
}

// Count tells how many servers a plan of this tier reaches.
func (f *Fleet) Count(t TierType) int {
	n := 0
	seen := make(map[string]bool)
	for _, p := range f.Panels() {
		if p.cfg.MoscowPort != 0 && p.minTier <= t {
			n++
		}
		if p.minTier <= t && !p.cfg.Exit {
			if group := p.cfg.EntryGroup; group != "" {
				if seen[group] {
					continue
				}
				seen[group] = true
			}
			n++
			for port := range p.cfg.Ports {
				if port != "443" {
					n++
				} // 443 labels the main country, not another country
			}
		}
	}
	return n
}

// ServerTiers lists the tiers worth buying: each must reach more servers than
// the one below it. With a single server that leaves only Lite, because a
// higher tier would charge extra for nothing.
func (f *Fleet) ServerTiers() []TierType {
	tiers := []TierType{LITE}
	for t := CORE; t < tierCount; t++ {
		if f.Count(t) > f.Count(t-1) {
			tiers = append(tiers, t)
		}
	}
	return tiers
}

// FitServers lowers a tier to the best one on sale. Old buttons and forged data
// can name a tier that gives nothing, and it must never be charged for.
func (f *Fleet) FitServers(t TierType) TierType {
	best := LITE
	for _, tier := range f.ServerTiers() {
		if tier <= t {
			best = tier
		}
	}
	return best
}

// probeLimits set how sure we must be before moving a server. Three failed
// minutes hide it and five good minutes bring it back, so a short hiccup does
// not make servers jump in and out of everyone's list.
const (
	failuresToHide = 3
	successToShow  = 5
)

// Probe checks every server and returns the ones whose state just changed.
func (f *Fleet) Probe() []ServerHealth {
	panels := f.Panels()
	results := make([]bool, len(panels))
	var wg sync.WaitGroup
	for i, p := range panels {
		wg.Go(func() { results[i] = p.Healthy() && p.Reachable() })
	}
	wg.Wait()

	f.mu.Lock()
	defer f.mu.Unlock()
	var changed []ServerHealth
	for i, p := range panels {
		p.noteCheck(results[i])
		p.countCheck(time.Now(), results[i])
		if results[i] {
			p.fails, p.oks = 0, p.oks+1
			if p.down && p.oks >= successToShow {
				p.down = false
				changed = append(changed, ServerHealth{p, true})
			}
			continue
		}
		p.fails, p.oks = p.fails+1, 0
		if !p.down && p.fails >= failuresToHide {
			p.down = true
			changed = append(changed, ServerHealth{p, false})
		}
	}
	return changed
}

// AnyUp reports whether at least one server is serving people.
func (f *Fleet) AnyUp() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return slices.ContainsFunc(f.panels, func(p *PanelClient) bool { return !p.down })
}

// ForTier picks the servers a plan sees right now. Bad servers drop out, and
// healthy servers from the tiers above fill the gaps, cheapest tier first, so
// a Lite customer keeps as many working servers as the plan promised. The list
// is never empty: a guess is better than leaving someone with nothing.
func (f *Fleet) ForTier(t TierType) []*PanelClient {
	return f.forDevice(t, "")
}

// ForDevice keeps a device on one of the equivalent entries while it is healthy.
// All countries in its subscription use that entry; keys exist on every entry.
func (f *Fleet) ForDevice(t TierType, device string) []*PanelClient {
	return f.forDevice(t, device)
}

func (f *Fleet) forDevice(t TierType, device string) []*PanelClient {
	f.mu.RLock()
	defer f.mu.RUnlock()
	byTier := subscriptionEntries(f.panels, device)
	slices.SortStableFunc(byTier, func(a, b *PanelClient) int { return int(a.minTier - b.minTier) })

	var chosen, spare []*PanelClient
	promised := 0
	byTier = slices.DeleteFunc(byTier, func(p *PanelClient) bool { return p.cfg.Exit })
	for _, p := range byTier {
		if p.minTier <= t {
			promised++
		}
		switch {
		case p.down:
		case p.minTier <= t:
			chosen = append(chosen, p)
		default:
			spare = append(spare, p)
		}
	}
	chosen = append(chosen, spare[:min(len(spare), max(promised-len(chosen), 0))]...)
	if len(chosen) == 0 {
		chosen = byTier
	}
	steadiestFirst(chosen)
	return chosen
}

// Apply puts a device on every server, whatever its plan. Keys wait there
// unused, which is what lets a healthy server step in for a bad one at once:
// the plan only decides which servers appear in the subscription list. One
// broken server must not cost a person their key, so this fails only when no
// server accepted the change.
func (f *Fleet) Apply(d Device, expiryMs int64) error {
	var errs []error
	applied := false
	for _, p := range f.Panels() {
		if err := upsert(p, d, expiryMs); err != nil {
			log.Printf("%s: apply %s: %v", p.Name(), d.Email, err)
			errs = append(errs, fmt.Errorf("%s: %w", p.Name(), err))
			continue
		}
		applied = true
	}
	if !applied {
		return errors.Join(append(errs, errors.New("no server accepted the client"))...)
	}
	return nil
}

func upsert(p *PanelClient, d Device, expiryMs int64) error {
	found, err := p.HasClient(d.Email)
	if err != nil {
		return err
	}
	if found {
		return p.UpdateClient(d.Email, d.ID, expiryMs)
	}
	return p.AddClient(d.Email, d.ID, expiryMs)
}

// Remove deletes a client everywhere and fails if any server still has it,
// because a device the owner disconnected must really stop working.
func (f *Fleet) Remove(email string) error {
	var errs []error
	for _, p := range f.Panels() {
		found, err := p.HasClient(email)
		if err == nil && found {
			err = p.DelClient(email)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Name(), err))
		}
	}
	return errors.Join(errs...)
}

// presenceFresh is how old "who is online" may be before a screen asks again.
// presenceWait is the most a screen waits for the servers to answer; past it
// the last known answer is shown, so a slow server never holds up a button.
const (
	presenceFresh = 10 * time.Second
	presenceWait  = 1500 * time.Millisecond
)

// Presence merges who is online across all servers. Every server is asked at
// once, and an answer under ten seconds old is reused without asking.
func (f *Fleet) Presence() (online map[string]bool, last map[string]int64) {
	f.presence.mu.Lock()
	if f.presence.online != nil && time.Since(f.presence.at) < presenceFresh {
		defer f.presence.mu.Unlock()
		return f.presence.online, f.presence.last
	}
	f.presence.mu.Unlock()
	return f.PresenceNow()
}

// PresenceNow asks every server right away and remembers the answer.
func (f *Fleet) PresenceNow() (online map[string]bool, last map[string]int64) {
	type answer struct {
		names []string
		seen  map[string]int64
		ok    bool
	}
	panels := f.Panels()
	answers := make(chan answer, len(panels))
	for _, p := range panels {
		go func() {
			var names []string
			var seen map[string]int64
			var namesErr, seenErr error
			var wg sync.WaitGroup
			wg.Go(func() { names, namesErr = p.Onlines() })
			wg.Go(func() { seen, seenErr = p.LastOnline() })
			wg.Wait()
			if namesErr != nil {
				log.Printf("%s: onlines: %v", p.Name(), namesErr)
			}
			if seenErr != nil {
				log.Printf("%s: last online: %v", p.Name(), seenErr)
			}
			answers <- answer{names, seen, namesErr == nil && seenErr == nil}
		}()
	}
	online, last = make(map[string]bool), make(map[string]int64)
	complete := true
	deadline := time.After(presenceWait)
wait:
	for range panels {
		select {
		case got := <-answers:
			complete = complete && got.ok
			for _, name := range got.names {
				online[name] = true
			}
			for name, ms := range got.seen {
				last[name] = max(last[name], ms)
			}
		case <-deadline:
			complete = false
			break wait
		}
	}

	f.presence.mu.Lock()
	defer f.presence.mu.Unlock()
	if !complete && f.presence.online != nil {
		// Fill what a slow server did not say from the last full answer.
		for name, ms := range f.presence.last {
			last[name] = max(last[name], ms)
		}
		return online, last
	}
	f.presence.online, f.presence.last, f.presence.at = online, last, time.Now()
	return online, last
}

// healthWait is how long a status screen waits for the slowest server, and
// only the very first time: after that screens show the last answer at once.
const healthWait = 4 * time.Second

// Health reports every server. The answer is kept, so the screens never wait:
// when it is over half a minute old they show it anyway and a fresh one is
// fetched in the background. Only the first screen after a start has to wait.
// PublicHealth reports a country once when several entries serve that country.
// Any healthy equivalent entry keeps that country's status available.
func (f *Fleet) PublicHealth() []ServerHealth {
	var result []ServerHealth
	groups := make(map[string]int)
	for _, item := range f.Health() {
		group := item.Panel.cfg.EntryGroup
		if group != "" {
			if index, ok := groups[group]; ok {
				result[index].Up = result[index].Up || item.Up
				continue
			}
			groups[group] = len(result)
		}
		result = append(result, item)
	}
	return result
}

func (f *Fleet) Health() []ServerHealth {
	f.mu.Lock()
	known := len(f.health) == len(f.panels) && !f.healthAt.IsZero()
	if known {
		report := slices.Clone(f.health)
		if time.Since(f.healthAt) >= 30*time.Second && !f.healthBusy {
			f.healthBusy = true
			go f.refreshHealth()
		}
		f.mu.Unlock()
		return report
	}
	f.mu.Unlock()
	return f.refreshHealth()
}

// refreshHealth asks every server at once. A dead server costs at most a few
// seconds, and nobody is waiting on it unless the bot has just started.
func (f *Fleet) refreshHealth() []ServerHealth {
	panels := f.Panels()
	type answer struct {
		index int
		up    bool
	}
	answers := make(chan answer, len(panels))
	report := make([]ServerHealth, len(panels))
	for i, p := range panels {
		report[i] = ServerHealth{Panel: p}
		go func() { answers <- answer{i, p.Healthy()} }()
	}
	deadline := time.After(healthWait)
wait:
	for range panels {
		select {
		case got := <-answers:
			report[got.index].Up = got.up
		case <-deadline:
			break wait
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.health, f.healthAt, f.healthBusy = report, time.Now(), false
	return slices.Clone(report)
}

// Add connects a new server and saves the list. It logs in first, so a
// mistyped server never lands in servers.json.
func (f *Fleet) Add(cfg ServerConfig) (*PanelClient, error) {
	f.exitSetupMu.Lock()
	defer f.exitSetupMu.Unlock()
	panel, err := NewPanelClient(cfg)
	if err != nil {
		return nil, err
	}
	if err := panel.Login(); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(f.Panels(), func(p *PanelClient) bool { return p.cfg.URL == panel.cfg.URL }) {
		return nil, errors.New("this server is already in the list")
	}
	if err := f.prepareMoscowExit(panel); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.panels = append(f.panels, panel)
	if err := f.save(); err != nil {
		f.panels = f.panels[:len(f.panels)-1]
		return nil, err
	}
	return panel, nil
}

// Entry is the server customers connect to.
func (f *Fleet) Entry() *PanelClient {
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, p := range f.panels {
		if !p.cfg.Exit {
			return p
		}
	}
	return nil
}

func (f *Fleet) save() error {
	configs := make([]ServerConfig, len(f.panels))
	for i, p := range f.panels {
		configs[i] = p.cfg
	}
	return writeJSON(f.path, configs)
}

// Forward records that one entry port now leads to a foreign server, and gives
// back a way to take that record back if the next step fails.
func (f *Fleet) Forward(entry, exit *PanelClient, inbound int, port string) (func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	inbounds, ports := entry.cfg.Inbounds, entry.cfg.Ports
	entry.cfg.Inbounds = append(slices.Clone(inbounds), inbound)
	entry.cfg.Ports = make(map[string]PortLabel, len(ports)+1)
	maps.Copy(entry.cfg.Ports, ports)
	entry.cfg.Ports[port] = PortLabel{exit.cfg.Name, exit.cfg.NameRu}
	exit.cfg.Exit = true
	undo := func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		entry.cfg.Inbounds, entry.cfg.Ports = inbounds, ports
		exit.cfg.Exit = false
		if err := f.save(); err != nil {
			log.Printf("undo forward: %v", err)
		}
	}
	return undo, f.save()
}

// ChangeAddress moves a server to a new IP after the host has issued one. It
// logs in first, so a typo leaves the working entry alone. Customers pick the
// address up from their subscription, which is served from our own domain.
func (f *Fleet) ChangeAddress(index int, address string) (*PanelClient, error) {
	panels := f.Panels()
	if index < 0 || index >= len(panels) {
		return nil, errors.New("no such server")
	}
	cfg := panels[index].cfg
	parsed, err := url.Parse(cfg.URL)
	if err != nil {
		return nil, err
	}
	old := parsed.Hostname()
	cfg.URL = strings.ReplaceAll(cfg.URL, old, address)
	cfg.LinkTemplate = strings.ReplaceAll(cfg.LinkTemplate, old, address)
	panel, err := NewPanelClient(cfg)
	if err != nil {
		return nil, err
	}
	if err := panel.Login(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.panels[index] = panel
	f.healthAt = time.Time{}
	return panel, f.save()
}

var subSchemes = []string{"vless://", "vmess://", "trojan://", "ss://", "hysteria2://", "hy2://", "tuic://"}

// parseSubscription reads a panel subscription: base64 or plain lines.
func parseSubscription(body []byte) []string {
	text := strings.TrimSpace(string(body))
	if decoded, err := base64.StdEncoding.DecodeString(text); err == nil {
		text = string(decoded)
	} else if decoded, err := base64.RawStdEncoding.DecodeString(text); err == nil {
		text = string(decoded)
	}
	var lines []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if slices.ContainsFunc(subSchemes, func(s string) bool { return strings.HasPrefix(line, s) }) {
			lines = append(lines, line)
		}
	}
	return lines
}

// liftIPLimits takes the address limit off keys made by earlier builds.
func (a *App) liftIPLimits() {
	for _, p := range a.fleet.Panels() {
		clients, err := p.Clients()
		if err != nil {
			log.Printf("%s: skip lifting limits: %v", p.Name(), err)
			continue
		}
		lifted := 0
		for _, c := range clients {
			if c.LimitIP == deviceIPLimit || !c.Enable || !clientEmail.MatchString(c.Email) {
				continue
			}
			if err := p.UpdateClient(c.Email, c.UUID, c.ExpiryTime); err != nil {
				log.Printf("%s: lift limit of %s: %v", p.Name(), c.Email, err)
				continue
			}
			lifted++
		}
		if lifted > 0 {
			log.Printf("%s: address limit lifted from %d keys", p.Name(), lifted)
		}
	}
}

var clientEmail = regexp.MustCompile(`^tg_(\d+)(?:_(d\d+))?$`)

// reconcile brings the records in line with the panels at startup. The panels
// decide what really works, so clients made by earlier builds are adopted and
// expiry dates broken by the old nanosecond bug are repaired from them.
func (a *App) reconcile() {
	found := make(map[string]Client)
	for _, p := range a.fleet.Panels() {
		clients, err := p.Clients()
		if err != nil {
			log.Printf("%s: skip reconcile: %v", p.Name(), err)
			return
		}
		for _, c := range clients {
			found[c.Email] = c
		}
	}
	for email, c := range found {
		match := clientEmail.FindStringSubmatch(email)
		if match == nil {
			continue
		}
		id, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil {
			continue
		}
		slot := cmpOr(match[2], "d1")
		if _, err := a.users.Update(id, func(r *UserRecord) error {
			if _, ok := r.Device(slot); !ok {
				r.Devices = append(r.Devices, Device{
					Slot: slot, ID: c.UUID, Email: email, SubToken: newToken(),
					AddedMs: time.Now().UnixMilli(), FirstSeenMs: 1,
				})
				r.ExpiresMs = c.ExpiryTime
			}
			if r.ExpiresMs > maxSaneExpiry {
				r.ExpiresMs = c.ExpiryTime
			}
			return nil
		}); err != nil {
			log.Printf("reconcile %d: %v", id, err)
		}
	}
	for id, rec := range a.users.Snapshot() {
		if rec.ExpiresMs <= maxSaneExpiry {
			continue
		}
		// Nothing on the panels backs this record, so its key never worked.
		if _, err := a.users.Update(id, func(r *UserRecord) error {
			r.ExpiresMs, r.Devices = 0, nil
			return nil
		}); err != nil {
			log.Printf("reconcile %d: %v", id, err)
		}
	}
}

// subscriptionEntries counts an entry group once and spreads devices across its
// healthy members. Health probes determine eligibility; refreshing a subscription
// moves devices away from a failed entry without changing their keys.
func subscriptionEntries(panels []*PanelClient, device string) []*PanelClient {
	groups := make(map[string][]*PanelClient)
	for _, p := range panels {
		if !p.cfg.Exit && p.cfg.EntryGroup != "" {
			groups[p.cfg.EntryGroup] = append(groups[p.cfg.EntryGroup], p)
		}
	}
	seen := make(map[string]bool)
	var result []*PanelClient
	for _, p := range panels {
		if p.cfg.Exit {
			continue
		}
		group := p.cfg.EntryGroup
		if group == "" {
			result = append(result, p)
			continue
		}
		if seen[group] {
			continue
		}
		seen[group] = true
		candidates := groups[group]
		var healthy []*PanelClient
		for _, candidate := range candidates {
			if !candidate.down {
				healthy = append(healthy, candidate)
			}
		}
		if len(healthy) > 0 {
			candidates = healthy
		}
		// Sorting makes assignments independent of servers.json order.
		candidates = slices.Clone(candidates)
		slices.SortFunc(candidates, func(a, b *PanelClient) int { return strings.Compare(a.cfg.Name, b.cfg.Name) })
		index := 0
		if device != "" {
			hash := sha256.Sum256([]byte(group + "\x00" + device))
			index = int(binary.BigEndian.Uint64(hash[:8]) % uint64(len(candidates)))
		}
		result = append(result, candidates[index])
	}
	return result
}

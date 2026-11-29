package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// serverScript turns a freshly rented machine into a Freeward server.
//
//go:embed setup/new-server.sh
var serverScript string

// setupLife is how long a setup command works. The owner gets it and pastes it
// into a new server within minutes; an old copy in a chat should be worthless.
const setupLife = 2 * time.Hour

// serverSetup is one promised server: the owner has named it, and the machine
// proves it belongs to this promise by knowing the secret address.
type serverSetup struct {
	Name   string    `json:"name"`
	NameRu string    `json:"name_ru"`
	Tier   string    `json:"tier"`
	Until  time.Time `json:"until"`
}

// loadSetups brings back promises made before a restart, so that updating the
// bot never breaks a command the owner has just copied.
func (a *App) loadSetups() error {
	saved := make(map[string]serverSetup)
	if err := readJSON(a.setupsPath(), &saved); err != nil {
		return err
	}
	for token, setup := range saved {
		a.setups.Store(token, setup)
	}
	return nil
}

func (a *App) setupsPath() string { return filepath.Join(a.cfg.DataDir, "setups.json") }

func (a *App) saveSetups() {
	saved := make(map[string]serverSetup)
	a.setups.Range(func(token, setup any) bool {
		saved[token.(string)] = setup.(serverSetup)
		return true
	})
	if err := writeJSON(a.setupsPath(), saved); err != nil {
		log.Printf("save setups: %v", err)
	}
}

// splitNames reads "🇩🇪 Германия - Франкфурт / Germany - Frankfurt". The flag
// belongs to both names, and a name in one language stands for both.
func splitNames(text string) (name, nameRu string) {
	ru, en, both := strings.Cut(text, "/")
	ru, en = strings.TrimSpace(ru), strings.TrimSpace(en)
	if !both || ru == "" || en == "" {
		text = strings.TrimSpace(text)
		return text, text
	}
	flag := strings.TrimRightFunc(ru, func(r rune) bool { return !unicode.Is(unicode.Regional_Indicator, r) })
	if flag != "" && !strings.HasPrefix(en, flag) {
		en = flag + " " + en
	}
	return en, ru
}

// newSetup makes the one time address. No password ever passes through Telegram:
// the new server reaches out to us, and only with this secret.
func (a *App) newSetup(name string, tier TierType) string {
	token := newToken()
	en, ru := splitNames(name)
	a.setups.Store(token, serverSetup{en, ru, tier.Letter(), time.Now().Add(setupLife)})
	a.saveSetups()
	return token
}

func (a *App) setupURL(token string) string {
	return a.cfg.PublicURL + "/setup/" + token
}

func (a *App) setupFor(token string) (serverSetup, bool) {
	found, ok := a.setups.Load(token)
	if !ok {
		return serverSetup{}, false
	}
	setup := found.(serverSetup)
	if time.Now().After(setup.Until) {
		a.setups.Delete(token)
		a.saveSetups()
		return serverSetup{}, false
	}
	return setup, true
}

// handleSetupScript hands out the script with this server's answers on top. The
// name travels as base64, so no character in it can break out into the shell.
func (a *App) handleSetupScript(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	setup, ok := a.setupFor(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	name := base64.StdEncoding.EncodeToString([]byte(setup.Name))
	if _, err := fmt.Fprintf(w, "FREEWARD_NAME=$(echo %s | base64 -d)\nFREEWARD_TIER=%s\nFREEWARD_REPORT='%s/setup/%s'\n%s",
		name, setup.Tier, a.cfg.PublicURL, token, serverScript); err != nil {
		log.Printf("setup script: %v", err)
	}
}

// handleSetupReport takes the new server's details. The name and tier come from
// the promise, not the report, and the secret dies once the server has joined.
func (a *App) handleSetupReport(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	setup, ok := a.setupFor(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	var cfg ServerConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	cfg.Name, cfg.NameRu, cfg.MinTier = setup.Name, setup.NameRu, setup.Tier
	panel, err := a.fleet.Add(cfg)
	if err != nil {
		log.Printf("add server %s: %v", setup.Name, err)
		a.alert(plain(a.langOf(a.cfg.AdminID), "srv_failed", setup.NameRu))
		http.Error(w, "could not reach the panel", http.StatusBadGateway)
		return
	}
	a.setups.Delete(token)
	a.saveSetups()
	a.alert(plain(a.langOf(a.cfg.AdminID), "srv_joined", panel.Title("ru")))
	go a.syncServer(panel)
	if _, err := fmt.Fprintln(w, "ok"); err != nil {
		log.Printf("setup report: %v", err)
	}
}

// owner reports whether this chat is the owner's. Every server screen asks,
// because button data can be forged but this id cannot.
func (c *chat) owner() bool {
	return c.a.cfg.AdminID != 0 && c.id == c.a.cfg.AdminID
}

func (c *chat) serversView() view {
	l := c.lang
	lines := []string{t(l, "srv_title"), t(l, "srv_countries")}
	for _, s := range c.a.fleet.PublicHealth() {
		key := "server_up"
		if !s.Up {
			key = "server_down"
		}
		lines = append(lines, t(l, key, s.Panel.Title(l)))
	}
	lines = append(lines, "\n"+t(l, "srv_infrastructure"))
	for _, s := range c.a.fleet.Health() {
		key := "server_up"
		if !s.Up {
			key = "server_down"
		}
		lines = append(lines, t(l, key, s.Panel.AdminTitle(l)))
	}
	if votes := c.a.voteLeaders(); votes != "" {
		lines = append(lines, "\n"+t(l, "srv_votes"), votes)
	}
	var rows [][]button
	for i, p := range c.a.fleet.Panels() {
		rows = append(rows, row(action(adminServerLabel(p, l), "srv_card:"+strconv.Itoa(i), "server")))
	}
	rows = append(rows, row(styled(action(plain(l, "btn_srv_add"), "srv_add", "plus"), "success")),
		row(action(plain(l, "btn_srv_pay"), "srv_pay", "card")),
		row(action(plain(l, "btn_supacc"), "supacc", "support")), row(c.back("menu")))
	return view{"status", strings.Join(lines, "\n"), keyboard(rows...)}
}

// Keep the subscription country visible while identifying its physical entry.
func adminServerLabel(p *PanelClient, lang string) string {
	if p.cfg.EntryGroup != "" {
		return p.Title(lang) + " · " + p.AdminTitle(lang)
	}
	return p.AdminTitle(lang)
}

func serverAddress(p *PanelClient) string {
	parsed, err := url.Parse(p.cfg.URL)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

// serverCard is the one place to fix a server whose address got blocked.
func (c *chat) serverCard(arg string) {
	index, err := strconv.Atoi(arg)
	panels := c.a.fleet.Panels()
	if err != nil || index < 0 || index >= len(panels) {
		c.show(c.serversView())
		return
	}
	p := panels[index]
	var attach []button
	if p != c.a.fleet.Entry() && !p.cfg.Exit {
		attach = row(action(plain(c.lang, "btn_srv_attach"), "srv_attach:"+arg, "swap"))
	}
	c.show(view{"status", t(c.lang, "srv_card", adminServerLabel(p, c.lang), serverAddress(p)) + "\n\n" + c.listedText(serverAddress(p)), keyboard(
		row(styled(action(plain(c.lang, "btn_srv_ip"), "srv_ip:"+arg, "refresh"), "success")),
		attach,
		row(c.back("srv")),
	)})
}

func (c *chat) askServerIP(arg string) {
	index, err := strconv.Atoi(arg)
	if err != nil || index < 0 || index >= len(c.a.fleet.Panels()) {
		c.show(c.serversView())
		return
	}
	c.a.ipWait.Store(c.id, index)
	c.show(view{"status", t(c.lang, "srv_ask_ip"), keyboard(row(c.back("srv_card:" + arg)))})
}

func (c *chat) onServerIP(index int, text string) {
	back := keyboard(row(c.back("srv")))
	address := strings.TrimSpace(text)
	if ip := net.ParseIP(address); ip == nil || ip.To4() == nil {
		c.a.ipWait.Store(c.id, index)
		c.show(view{"status", t(c.lang, "srv_ip_bad"), back})
		return
	}
	old := c.a.exitHost(index)
	if _, err := c.a.fleet.ChangeAddress(index, address); err != nil {
		log.Printf("change server address: %v", err)
		c.show(view{"status", t(c.lang, "srv_ip_failed"), back})
		return
	}
	if old == "" {
		c.show(view{"status", t(c.lang, "srv_ip_done", address), back})
		return
	}
	straight, err := c.a.moveExit(old, address)
	switch {
	case err != nil:
		log.Printf("move exit: %v", err)
		c.show(view{"status", t(c.lang, "srv_attach_failed", err.Error()), back})
	case straight:
		c.show(view{"status", t(c.lang, "srv_exit_direct", address), back})
	default:
		c.show(view{"status", t(c.lang, "srv_exit_hop", address), back})
	}
}

func (c *chat) askServerName() {
	c.a.drafts.Store(c.id, "")
	c.show(view{"status", t(c.lang, "srv_ask_name"), keyboard(row(c.back("srv")))})
}

// onServerName takes the typed name and asks who should see the server.
func (c *chat) onServerName(text string) {
	name := []rune(strings.TrimSpace(text))
	short := string(name[:min(len(name), 64)])
	c.a.drafts.Store(c.id, short)
	l := c.lang
	rows := [][]button{row(styled(action(plain(l, "srv_tier_all"), "srv_tier:L", "users"), "success"))}
	for t := CORE; t < tierCount; t++ {
		rows = append(rows, row(action(plain(l, "srv_tier_paid", c.a.cfg.Tiers[t].ServersPrice), "srv_tier:"+t.Letter(), "star")))
	}
	rows = append(rows, row(c.back("srv")))
	c.show(view{"status", t(l, "srv_ask_tier", short), keyboard(rows...)})
}

func (c *chat) showServerCommand(letter string) {
	draft, ok := c.a.drafts.LoadAndDelete(c.id)
	tier, err := StoT(letter)
	if !ok || draft == "" || err != nil {
		c.show(c.serversView())
		return
	}
	token := c.a.newSetup(draft.(string), tier)
	address := c.a.setupURL(token)
	c.show(view{"status", t(c.lang, "srv_command", address), keyboard(
		row(styled(action(plain(c.lang, "btn_srv_auto"), "srv_auto:"+token, "power"), "success")),
		row(copyText(plain(c.lang, "btn_srv_copy"), "bash <(curl -fsSL "+address+")", "copy")),
		row(c.back("srv")),
	)})
}

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ServerConfig describes one VPN server. It is stored in servers.json, which
// holds passwords and stays out of the repository.
type ServerConfig struct {
	EntryGroup   string `json:"entry_group,omitempty"` // equivalent entries serving the same countries
	Name         string `json:"name"`
	NameRu       string `json:"name_ru,omitempty"` // what Russian speakers see; Name otherwise
	URL          string `json:"url"`
	User         string `json:"user"`
	Pass         string `json:"pass"`
	Inbounds     []int  `json:"inbounds"`
	MinTier      string `json:"min_tier,omitempty"` // lowest plan letter that gets this server
	LinkTemplate string `json:"link_template"`      // https panel sub, or vless:// lines (one per port) with {UUID}
	Flow         string `json:"flow,omitempty"`
	CertSHA256   string `json:"cert_sha256,omitempty"` // pins a self signed panel certificate

	Exit       bool                 `json:"exit,omitempty"`        // reached only through an entry, never directly
	Ports      map[string]PortLabel `json:"ports,omitempty"`       // on an entry: the country behind each extra port
	MoscowPort int                  `json:"moscow_port,omitempty"` // port provisioned on every Moscow entry for this exit
}

// PortLabel names the country one entry port leads to.
type PortLabel struct {
	Name   string `json:"name"`
	NameRu string `json:"name_ru,omitempty"`
}

func (l PortLabel) title(lang string) string {
	if lang == "ru" && l.NameRu != "" {
		return l.NameRu
	}
	return l.Name
}

// PanelClient talks to one 3x-ui panel the same way its web page does.
type PanelClient struct {
	cfg     ServerConfig
	minTier TierType
	client  *http.Client

	mu   sync.Mutex
	csrf string

	// Health counters, guarded by the fleet's lock.
	fails, oks int
	score      float64             // how steady the server has been, 0..1; see reliability.go
	days       map[string]dayCount // minute checks per day, for the uptime people see
	down       bool

	// ward is set for a Ward Server (no panel): every call goes to its agent.
	ward *wardAgent
}

// Client is a VPN client as the panel stores it.
type Client struct {
	Email      string `json:"email"`
	UUID       string `json:"uuid"`
	ExpiryTime int64  `json:"expiryTime"`
	Enable     bool   `json:"enable"`
	LimitIP    int    `json:"limitIp"`
	InboundIDs []int  `json:"inboundIds"`
	Traffic    struct {
		Up   int64 `json:"up"`
		Down int64 `json:"down"`
	} `json:"traffic"`
}

type panelResponse struct {
	Success bool            `json:"success"`
	Msg     string          `json:"msg"`
	Obj     json.RawMessage `json:"obj"`
}

// NewPanelClient prepares a client for one server without touching the network.
func NewPanelClient(cfg ServerConfig) (*PanelClient, error) {
	if cfg.URL == "" || cfg.User == "" || cfg.Pass == "" || len(cfg.Inbounds) == 0 {
		return nil, fmt.Errorf("server %q: url, user, pass and inbounds are required", cfg.Name)
	}
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	minTier := LITE
	if cfg.MinTier != "" {
		var err error
		if minTier, err = StoT(cfg.MinTier); err != nil {
			return nil, fmt.Errorf("server %q: %w", cfg.Name, err)
		}
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("unexpected default transport")
	}
	transport = transport.Clone()
	if cfg.CertSHA256 != "" {
		transport.TLSClientConfig = pinnedTLS(cfg.CertSHA256)
	}
	return &PanelClient{
		cfg:     cfg,
		minTier: minTier,
		client:  &http.Client{Jar: jar, Timeout: 15 * time.Second, Transport: transport},
	}, nil
}

// pinnedTLS trusts exactly one certificate. A new server has no domain, so its
// panel uses a self signed certificate whose fingerprint we recorded at setup.
// That is stricter than the usual check: a look-alike server cannot pass it.
func pinnedTLS(pin string) *tls.Config {
	want := strings.ToLower(strings.ReplaceAll(pin, ":", ""))
	return &tls.Config{
		InsecureSkipVerify: true, // replaced by the exact match below
		MinVersion:         tls.VersionTLS12,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("panel sent no certificate")
			}
			sum := sha256.Sum256(state.PeerCertificates[0].Raw)
			if hex.EncodeToString(sum[:]) != want {
				return errors.New("panel certificate does not match the pinned fingerprint")
			}
			return nil
		},
	}
}

// Name is the label people see.
func (p *PanelClient) Name() string { return p.cfg.Name }

// Title is the server's name in the reader's language.
// AdminTitle identifies physical entry infrastructure separately from countries.
func (p *PanelClient) AdminTitle(lang string) string {
	if p.cfg.EntryGroup != "" {
		host := ""
		if p.ward != nil {
			host = p.ward.host
		}
		if host == "" {
			host = p.cfg.URL
		}
		label := "Moscow · entry "
		if lang == "ru" {
			label = "Москва · вход "
		}
		if strings.Contains(host, "185.154.53.152") {
			return label + "2"
		}
		if strings.Contains(host, "185.149.147.174") {
			return label + "1"
		}
		return label + host
	}
	return p.Title(lang)
}

func (p *PanelClient) Title(lang string) string {
	if p.cfg.EntryGroup != "" {
		if main, ok := p.cfg.Ports["443"]; ok {
			return main.title(lang)
		}
	}
	if lang == "ru" && p.cfg.NameRu != "" {
		return p.cfg.NameRu
	}
	return p.cfg.Name
}

// Login opens a session. The panel requires its CSRF token on every change,
// and the token rotates after login, so it is read on both sides.
func (p *PanelClient) Login() error {
	if p.ward != nil {
		return nil // the agent needs no session
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.login()
}

func (p *PanelClient) login() error {
	if err := p.fetchCSRF("/"); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"username": p.cfg.User, "password": p.cfg.Pass})
	if err != nil {
		return err
	}
	if _, err := p.send(http.MethodPost, "/login", body, "application/json"); err != nil {
		return err
	}
	return p.fetchCSRF("/panel/")
}

func (p *PanelClient) fetchCSRF(path string) error {
	resp, err := p.client.Get(p.cfg.URL + path)
	if err != nil {
		return redact(err)
	}
	defer resp.Body.Close()
	page, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return redact(err)
	}
	_, rest, found := strings.Cut(string(page), `name="csrf-token" content="`)
	if !found {
		return errors.New("csrf token not found on the panel page")
	}
	p.csrf, _, _ = strings.Cut(rest, `"`)
	return nil
}

// call runs one request and logs in again if the session has expired. The
// panel answers 404 instead of 401 to strangers, so any failure gets one retry.
func (p *PanelClient) call(method, path string, body []byte) (json.RawMessage, error) {
	return p.request(method, path, body, "application/json")
}

// callForm is for the older panel pages, which read form fields.
func (p *PanelClient) callForm(path string, form url.Values) (json.RawMessage, error) {
	return p.request(http.MethodPost, path, []byte(form.Encode()), "application/x-www-form-urlencoded; charset=UTF-8")
}

func (p *PanelClient) request(method, path string, body []byte, kind string) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.csrf == "" {
		if err := p.login(); err != nil {
			return nil, err
		}
	}
	obj, err := p.send(method, path, body, kind)
	if err == nil {
		return obj, nil
	}
	var refused *panelRefusal
	if errors.As(err, &refused) {
		return nil, err
	}
	if err := p.login(); err != nil {
		return nil, err
	}
	return p.send(method, path, body, kind)
}

// panelRefusal is a clear "no" from a logged in panel, not worth retrying.
type panelRefusal struct{ msg string }

func (e *panelRefusal) Error() string { return "panel refused: " + e.msg }

func (p *PanelClient) send(method, path string, body []byte, kind string) (json.RawMessage, error) {
	req, err := http.NewRequest(method, p.cfg.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, redact(err)
	}
	req.Header.Set("Content-Type", kind)
	req.Header.Set("X-CSRF-Token", p.csrf)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, redact(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("panel answered %d", resp.StatusCode)
	}
	var out panelResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("unreadable panel answer: %w", err)
	}
	if !out.Success {
		return nil, &panelRefusal{out.Msg}
	}
	return out.Obj, nil
}

// redact strips the URL from network errors. The panel address contains a
// secret path, and error text can end up in logs and messages.
func redact(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

// clientBody is the form the panel expects. The password and auth fields
// belong to other protocols; the panel still wants them filled.
func (p *PanelClient) clientBody(email, id string, expiryMs int64) map[string]any {
	return map[string]any{
		"email":           email,
		"subId":           id,
		"id":              id,
		"uuid":            id,
		"password":        uuid.NewString(),
		"auth":            uuid.NewString(),
		"flow":            p.cfg.Flow,
		"security":        "auto",
		"totalGB":         0,
		"expiryTime":      expiryMs,
		"reset":           0,
		"resetDay":        0,
		"resetWeekday":    0,
		"resetMax":        0,
		"trafficReset":    "never",
		"trafficResetDay": 1,
		"limitIp":         deviceIPLimit,
		"limitHwid":       0,
		"tgId":            0,
		"group":           "",
		"comment":         "",
		"enable":          true,
	}
}

// deviceIPLimit stays at zero, meaning no limit. Over a limit the panel asks
// fail2ban to block the old address, which cuts off everyone behind it, a whole
// home included, for half an hour. A phone that moves between Wi-Fi and mobile
// data looks exactly like that, so sharing is caught with /top instead.
const deviceIPLimit = 0

// AddClient creates a client on this server's inbounds.
func (p *PanelClient) AddClient(email, id string, expiryMs int64) error {
	if p.ward != nil {
		return p.ward.add(email, id, p.cfg.Flow, expiryMs)
	}
	data, err := json.Marshal(map[string]any{
		"client":     p.clientBody(email, id, expiryMs),
		"inboundIds": p.cfg.Inbounds,
	})
	if err != nil {
		return err
	}
	_, err = p.call(http.MethodPost, "/panel/api/clients/add", data)
	return err
}

// UpdateClient changes an existing client. The panel reads flat fields here,
// and the nested copy keeps the request valid across panel versions.
func (p *PanelClient) UpdateClient(email, id string, expiryMs int64) error {
	if p.ward != nil {
		if has, err := p.ward.has(email); err == nil && !has {
			return p.ward.add(email, id, p.cfg.Flow, expiryMs)
		}
		return p.ward.update(email, id, expiryMs)
	}
	body := p.clientBody(email, id, expiryMs)
	body["client"] = p.clientBody(email, id, expiryMs)
	body["inboundIds"] = p.cfg.Inbounds
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	_, err = p.call(http.MethodPost, "/panel/api/clients/update/"+url.PathEscape(email), data)
	return err
}

// AttachClient adds an existing client to more inbounds. Updating a client does
// not do this: the panel ignores inbound ids there without saying so.
func (p *PanelClient) AttachClient(email string, inbounds []int) error {
	if p.ward != nil {
		return nil // a Ward Server gives every key all its ways
	}
	data, err := json.Marshal(map[string]any{"inboundIds": inbounds})
	if err != nil {
		return err
	}
	_, err = p.call(http.MethodPost, "/panel/api/clients/"+url.PathEscape(email)+"/attach", data)
	return err
}

// HasClient reports whether a client with this name exists on this server.
func (p *PanelClient) HasClient(email string) (bool, error) {
	if p.ward != nil {
		return p.ward.has(email)
	}
	_, err := p.call(http.MethodGet, "/panel/api/clients/get/"+url.PathEscape(email), nil)
	var refused *panelRefusal
	if errors.As(err, &refused) {
		return false, nil
	}
	return err == nil, err
}

// DelClient removes a client from this server.
func (p *PanelClient) DelClient(email string) error {
	if p.ward != nil {
		return p.ward.del(email)
	}
	_, err := p.call(http.MethodPost, "/panel/api/clients/del/"+url.PathEscape(email), nil)
	return err
}

// Clients lists everyone on this server.
func (p *PanelClient) Clients() ([]Client, error) {
	if p.ward != nil {
		return p.ward.clients()
	}
	obj, err := p.call(http.MethodGet, "/panel/api/clients/list", nil)
	if err != nil {
		return nil, err
	}
	var clients []Client
	return clients, json.Unmarshal(obj, &clients)
}

// Onlines lists client names connected right now.
func (p *PanelClient) Onlines() ([]string, error) {
	if p.ward != nil {
		return p.ward.onlines()
	}
	obj, err := p.call(http.MethodPost, "/panel/api/clients/onlines", nil)
	if err != nil {
		return nil, err
	}
	var names []string
	return names, json.Unmarshal(obj, &names)
}

// LastOnline maps client names to their last connection in milliseconds.
func (p *PanelClient) LastOnline() (map[string]int64, error) {
	if p.ward != nil {
		return p.ward.lastOnline()
	}
	obj, err := p.call(http.MethodPost, "/panel/api/clients/lastOnline", nil)
	if err != nil {
		return nil, err
	}
	var last map[string]int64
	return last, json.Unmarshal(obj, &last)
}

// Healthy reports whether the panel answers and Xray runs there.
func (p *PanelClient) Healthy() bool {
	if p.ward != nil {
		return p.ward.healthy()
	}
	obj, err := p.call(http.MethodGet, "/panel/api/server/status", nil)
	if err != nil {
		return false
	}
	var status struct {
		Xray struct {
			State string `json:"state"`
		} `json:"xray"`
	}
	return json.Unmarshal(obj, &status) == nil && status.Xray.State == "running"
}

// Reachable opens a plain TCP connection to the server's public address. A
// panel can look fine while its VPN port is dead or filtered.
func (p *PanelClient) Reachable() bool {
	first, _, _ := strings.Cut(p.cfg.LinkTemplate, "\n")
	u, err := url.Parse(strings.ReplaceAll(strings.TrimSpace(first), "{UUID}", "probe"))
	if err != nil || u.Host == "" {
		return true // nothing to dial, so the panel check decides alone
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "443")
	}
	conn, err := net.DialTimeout("tcp", host, 5*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// SubLines returns the connection lines of one client on this server.
func (p *PanelClient) SubLines(ctx context.Context, id, lang string) ([]string, error) {
	link := strings.ReplaceAll(p.cfg.LinkTemplate, "{UUID}", id)
	if !strings.HasPrefix(link, "http") {
		// A server without a panel lists its own lines, one per port.
		var lines []string
		for _, line := range strings.Split(link, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				lines = append(lines, line)
			}
		}
		return p.labelled(lines, lang), nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, redact(err)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, redact(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("subscription answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, redact(err)
	}
	return p.labelled(parseSubscription(body), lang), nil
}

// labelled shows our names in the VPN app. An entry's extra ports are named after
// the country behind them; a plain panel with several lines keeps its own names.
func (p *PanelClient) labelled(lines []string, lang string) []string {
	// XHTTP ways proved unreliable, so they are dropped from every
	// subscription and clients never try them.
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		base, _, _ := strings.Cut(line, "#")
		if !strings.HasPrefix(line, "vmess://") {
			if parsed, err := url.Parse(base); err == nil && parsed.Query().Get("type") == "xhttp" {
				continue
			}
		}
		kept = append(kept, line)
	}
	lines = kept
	if len(lines) != 1 && len(p.cfg.Ports) == 0 {
		return lines
	}
	named := make([]string, len(lines))
	for i, line := range lines {
		named[i] = line
		if strings.HasPrefix(line, "vmess://") {
			continue
		}
		base, _, _ := strings.Cut(line, "#")
		title := p.Title(lang)
		if parsed, err := url.Parse(base); err == nil {
			if label, ok := p.cfg.Ports[parsed.Port()]; ok {
				title = label.title(lang)
			}
		}
		named[i] = base + "#" + url.PathEscape(title)
	}
	return named
}

package main

import (
	"fmt"
	"maps"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// withEntryAlternatives retains the preferred entry first, then includes its
// peers even when probes consider one down: the client can observe recovery.
func (f *Fleet) withEntryAlternatives(chosen []*PanelClient) []*PanelClient {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var result []*PanelClient
	for _, p := range chosen {
		result = append(result, p)
		if p.cfg.EntryGroup == "" {
			continue
		}
		for _, peer := range f.panels {
			if peer != p && !peer.cfg.Exit && peer.cfg.EntryGroup == p.cfg.EntryGroup {
				result = append(result, peer)
			}
		}
	}
	return result
}

func hasEntryAlternatives(panels []*PanelClient) bool {
	seen := make(map[string]bool)
	for _, p := range panels {
		group := p.cfg.EntryGroup
		if group != "" && seen[group] {
			return true
		}
		seen[group] = true
	}
	return false
}

// balancedProfiles is an Xray JSON subscription for Happ: Auto first, then one
// item per country. Each country can use either Moscow entry. Observatory probes
// travel through the complete path, including the country's exit.
func balancedProfiles(lines []string, lang string) ([]map[string]any, error) {
	var titles []string
	groups := make(map[string][]map[string]any)
	for _, line := range lines {
		u, err := url.Parse(line)
		if err != nil || u.Scheme != "vless" || u.User == nil {
			return nil, fmt.Errorf("entry groups require VLESS lines")
		}
		q := u.Query()
		if q.Get("security") != "reality" || (q.Get("type") != "tcp" && q.Get("type") != "raw") {
			return nil, fmt.Errorf("entry groups require TCP Reality")
		}
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("invalid entry port")
		}
		title := u.Fragment
		if title == "" {
			return nil, fmt.Errorf("entry country has no title")
		}
		if _, exists := groups[title]; !exists {
			titles = append(titles, title)
		}
		tag := fmt.Sprintf("entry-%d", len(groups[title]))
		outbound := realityOutbound(u, port, tag)
		groups[title] = append(groups[title], outbound)
	}
	var profiles []map[string]any
	var autoWays []map[string]any
	for _, title := range titles {
		for _, outbound := range groups[title] {
			way := maps.Clone(outbound)
			way["tag"] = fmt.Sprintf("entry-%d", len(autoWays))
			autoWays = append(autoWays, way)
		}
		profiles = append(profiles, map[string]any{
			"remarks": title,
			"meta":    map[string]any{"serverDescription": countryDescription(lang, len(groups[title]))},
			"log":     map[string]any{"loglevel": "warning", "access": "none"},
			"inbounds": []any{
				map[string]any{"tag": "socks", "listen": "127.0.0.1", "port": 10808, "protocol": "socks", "settings": map[string]any{"auth": "noauth", "udp": true}, "sniffing": map[string]any{"enabled": true, "destOverride": []string{"http", "tls", "quic"}, "routeOnly": true}},
				map[string]any{"tag": "http", "listen": "127.0.0.1", "port": 10809, "protocol": "http", "settings": map[string]any{}},
			},
			"outbounds":   append(groups[title], map[string]any{"tag": "rescue", "protocol": "loopback", "settings": map[string]any{"inboundTag": "rescue"}}),
			"dns":         map[string]any{"servers": []string{"1.1.1.1", "8.8.8.8"}, "queryStrategy": "UseIPv4"},
			"observatory": map[string]any{"subjectSelector": []string{"entry-"}, "probeUrl": "https://www.gstatic.com/generate_204", "probeInterval": "5s", "enableConcurrency": true},
			"routing":     map[string]any{"domainStrategy": "AsIs", "balancers": []any{map[string]any{"tag": "moscow", "selector": []string{"entry-"}, "fallbackTag": "rescue", "strategy": map[string]any{"type": "leastLoad", "settings": map[string]any{"expected": 1, "maxRTT": "800ms", "costs": []any{map[string]any{"match": "entry-0", "value": 1}, map[string]any{"match": "entry-1", "value": 2.25}}}}}, map[string]any{"tag": "recovery", "selector": []string{"entry-"}, "fallbackTag": "entry-0", "strategy": map[string]any{"type": "leastPing"}}}, "rules": []any{map[string]any{"type": "field", "inboundTag": []string{"rescue"}, "balancerTag": "recovery"}, map[string]any{"type": "field", "network": "tcp,udp", "balancerTag": "moscow"}}},
		})
	}
	if len(profiles) == 0 {
		return profiles, nil
	}
	// Auto contains every country and entry. Clone only the outer map: shared
	// DNS, inbound and observation settings are immutable after generation.
	auto := maps.Clone(profiles[0])
	auto["remarks"] = "⚡ Auto"
	if lang == "ru" {
		auto["remarks"] = "⚡ Автовыбор"
	}
	auto["meta"] = map[string]any{"serverDescription": profileDescription(lang, true)}
	auto["outbounds"] = append(autoWays, map[string]any{"tag": "ad-block", "protocol": "blackhole"})
	auto["routing"] = autoRouting(false)
	return append([]map[string]any{auto}, profiles...), nil
}

func autoLoopback(tag string) map[string]any {
	return map[string]any{"tag": tag, "protocol": "loopback", "settings": map[string]any{"inboundTag": tag}}
}

func autoRouting(withTransportReserve bool) map[string]any {
	// Keep a VPN route available while the first probes are still running.
	primary := map[string]any{
		"tag": "auto", "selector": []string{"entry-"}, "fallbackTag": "entry-0",
		"strategy": map[string]any{"type": "leastPing"},
	}
	balancers := []any{primary}
	// Explicit ad hosts keep the profile independent of the app's geosite data.
	rules := []any{map[string]any{"type": "field", "outboundTag": "ad-block", "domain": []string{
		"domain:doubleclick.net", "domain:googlesyndication.com", "full:adservice.google.com",
		"full:ads.pubmatic.com", "full:fastlane.rubiconproject.com", "full:htlb.casalemedia.com",
		"full:track.adform.net", "full:adeventtracker.spotify.com", "full:adstudio-assets.scdn.co",
		"full:ad.audio-ak.cdn.spotify.com", "full:audio-ads.spotify.com",
	}}}
	if withTransportReserve {
		primary["fallbackTag"] = "transport-reserve"
		balancers = append(balancers, map[string]any{
			"tag": "auto-reserve", "selector": []string{"xhttp-"}, "fallbackTag": "entry-0",
			"strategy": map[string]any{"type": "leastPing"},
		})
		rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{"transport-reserve"}, "balancerTag": "auto-reserve"})
	}
	rules = append(rules, map[string]any{"type": "field", "network": "tcp,udp", "balancerTag": "auto"})
	return map[string]any{"domainStrategy": "AsIs", "balancers": balancers, "rules": rules}
}

func realityOutbound(u *url.URL, port int, tag string) map[string]any {
	q := u.Query()
	fingerprint := cmpOr(q.Get("fp"), "firefox")
	stream := map[string]any{
		"network": "tcp", "security": "reality",
		"realitySettings": map[string]any{"serverName": q.Get("sni"), "fingerprint": fingerprint, "publicKey": q.Get("pbk"), "shortId": q.Get("sid"), "spiderX": q.Get("spx")},
		"sockopt":         map[string]any{"tcpKeepAliveIdle": 30, "tcpKeepAliveInterval": 15, "tcpNoDelay": true},
	}
	if q.Get("type") == "xhttp" {
		stream["network"] = "xhttp"
		stream["xhttpSettings"] = map[string]any{"path": q.Get("path"), "mode": cmpOr(q.Get("mode"), "auto")}
	}
	return map[string]any{
		"tag": tag, "protocol": "vless",
		"settings":       map[string]any{"vnext": []any{map[string]any{"address": u.Hostname(), "port": port, "users": []any{map[string]any{"id": u.User.Username(), "encryption": "none", "flow": q.Get("flow")}}}}},
		"streamSettings": stream,
		"mux":            map[string]any{"enabled": false},
	}
}

// The trial reuses only configured Ward routes. The normal subscription still
// excludes XHTTP, and the trial does not create or configure an inbound.
func addAutoTransportReserve(auto map[string]any, panels []*PanelClient, deviceID, lang string) []map[string]any {
	outbounds := auto["outbounds"].([]map[string]any)
	destinations := make(map[string]bool)
	for _, outbound := range outbounds {
		if outbound["protocol"] != "vless" {
			continue
		}
		target := outbound["settings"].(map[string]any)["vnext"].([]any)[0].(map[string]any)
		destinations[net.JoinHostPort(target["address"].(string), strconv.Itoa(target["port"].(int)))] = true
	}
	var reserve []map[string]any
	var direct []map[string]any
	seen := make(map[string]bool)
	for _, panel := range panels {
		if panel.cfg.EntryGroup == "" {
			continue
		}
		var probeRoute map[string]any
		for _, line := range strings.Fields(panel.cfg.LinkTemplate) {
			u, err := url.Parse(strings.ReplaceAll(line, "{UUID}", deviceID))
			if err != nil || u.Scheme != "vless" || u.User == nil || !destinations[u.Host] {
				continue
			}
			q := u.Query()
			if q.Get("type") != "xhttp" || q.Get("security") != "reality" || q.Get("flow") != "" || q.Get("path") == "" || seen[u.Host] {
				continue
			}
			port, err := strconv.Atoi(u.Port())
			if err != nil {
				continue
			}
			seen[u.Host] = true
			outbound := realityOutbound(u, port, fmt.Sprintf("xhttp-%02d", len(reserve)))
			reserve = append(reserve, outbound)
			if probeRoute == nil || port == 443 {
				probeRoute = outbound
			}
		}
		if probeRoute != nil {
			profile := maps.Clone(auto)
			profile["remarks"] = "XHTTP · " + panel.AdminTitle(lang)
			profile["outbounds"] = []map[string]any{probeRoute}
			delete(profile, "meta")
			delete(profile, "observatory")
			delete(profile, "routing")
			direct = append(direct, profile)
		}
	}
	if len(reserve) == 0 {
		return nil
	}
	auto["outbounds"] = append(append(outbounds, reserve...), autoLoopback("transport-reserve"))
	observation := maps.Clone(auto["observatory"].(map[string]any))
	observation["subjectSelector"] = []string{"entry-", "xhttp-"}
	auto["observatory"] = observation
	auto["routing"] = autoRouting(true)
	title := "⚡ Auto · transport test"
	if lang == "ru" {
		title = "⚡ Автовыбор · тест транспорта"
	}
	auto["remarks"] = title
	return direct
}

func useSequentialAutoProbes(auto map[string]any) {
	// Xray applies the interval between individual routes in sequential mode.
	// Copy the shared settings to keep the manual country profiles unchanged.
	observation := maps.Clone(auto["observatory"].(map[string]any))
	observation["enableConcurrency"] = false
	observation["probeInterval"] = "2s"
	auto["observatory"] = observation
}

func profileDescription(lang string, auto bool) string {
	if lang == "ru" {
		if auto {
			return "Стабильное подключение"
		}
		return "Регион"
	}
	if auto {
		return "Stable connection"
	}
	return "Region"
}

func countryDescription(lang string, routes int) string {
	if lang == "ru" {
		switch routes {
		case 1:
			return "Один маршрут"
		case 2:
			return "Два маршрута"
		default:
			return "Несколько маршрутов"
		}
	}
	switch routes {
	case 1:
		return "One route"
	case 2:
		return "Two routes"
	default:
		return "Multiple routes"
	}
}

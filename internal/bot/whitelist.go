package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// During mobile shutdowns only listed addresses are reachable, and the lists
// differ by operator and region. This community list is a hint for choosing an
// address, not a promise: only a test on a real SIM card proves it.
const whitelistBase = "https://raw.githubusercontent.com/hxehex/russia-mobile-internet-whitelist/main/"

type whitelist struct {
	mu   sync.Mutex
	at   time.Time
	ips  map[netip.Addr]bool
	nets []netip.Prefix
}

// load refreshes the list once a day. It is big, so it is only fetched on demand.
func (w *whitelist) load(base string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if time.Since(w.at) < 24*time.Hour {
		return nil
	}
	ips := make(map[netip.Addr]bool)
	var nets []netip.Prefix
	err := eachLine(base+"ipwhitelist.txt", func(line string) {
		if ip, err := netip.ParseAddr(line); err == nil {
			ips[ip] = true
		}
	})
	if err != nil {
		return err
	}
	err = eachLine(base+"cidrwhitelist.txt", func(line string) {
		if prefix, err := netip.ParsePrefix(line); err == nil {
			nets = append(nets, prefix)
		}
	})
	if err != nil {
		return err
	}
	w.ips, w.nets, w.at = ips, nets, time.Now()
	return nil
}

func eachLine(address string, use func(string)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return redact(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("list answered %d", resp.StatusCode)
	}
	lines := bufio.NewScanner(io.LimitReader(resp.Body, 64<<20))
	for lines.Scan() {
		use(strings.TrimSpace(lines.Text()))
	}
	return lines.Err()
}

func (w *whitelist) has(ip netip.Addr) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ips[ip] {
		return true
	}
	for _, prefix := range w.nets {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

// listedText answers in one line whether an address is on the list.
func (c *chat) listedText(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return t(c.lang, "srv_ip_bad")
	}
	if err := c.a.allowed.load(c.a.whitelistBase); err != nil {
		return t(c.lang, "wl_unknown")
	}
	if c.a.allowed.has(ip) {
		return t(c.lang, "wl_yes")
	}
	return t(c.lang, "wl_no")
}

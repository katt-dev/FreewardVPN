package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// fakeAgent answers like deploy/ward/ward-agent.py, keeping keys in memory.
type fakeAgent struct {
	keys  map[string][3]string // email -> id, flow, expiry
	calls []string
}

func (f *fakeAgent) run(command string) (string, error) {
	f.calls = append(f.calls, command)
	parts := strings.Fields(command)
	switch parts[0] {
	case "add":
		f.keys[parts[1]] = [3]string{parts[2], parts[3], parts[4]}
		return "ok", nil
	case "update":
		if _, ok := f.keys[parts[1]]; !ok {
			return "", fmt.Errorf("refused")
		}
		k := f.keys[parts[1]]
		f.keys[parts[1]] = [3]string{parts[2], k[1], parts[3]}
		return "ok", nil
	case "del":
		delete(f.keys, parts[1])
		return "ok", nil
	case "has":
		if _, ok := f.keys[parts[1]]; ok {
			return "yes", nil
		}
		return "no", nil
	case "list":
		var list []map[string]any
		for email, k := range f.keys {
			list = append(list, map[string]any{"email": email, "uuid": k[0], "enable": true})
		}
		out, _ := json.Marshal(list)
		return string(out), nil
	case "status":
		return "running", nil
	case "online":
		return `["tg_1_d1"]`, nil
	case "lastonline":
		return `{"tg_1_d1": 5}`, nil
	}
	return "", fmt.Errorf("refused")
}

func wardPanel() (*PanelClient, *fakeAgent) {
	fake := &fakeAgent{keys: map[string][3]string{}}
	p := &PanelClient{cfg: ServerConfig{Name: "Ward test", Flow: "xtls-rprx-vision"}}
	p.ward = &wardAgent{run: fake.run}
	return p, fake
}

// A Ward Server does everything the panel did, through its agent only.
func TestWardServerKeepsKeysThroughItsAgent(t *testing.T) {
	p, fake := wardPanel()
	id := "11111111-1111-1111-1111-111111111111"
	if err := p.AddClient("tg_1_d1", id, 1800000000000); err != nil {
		t.Fatal(err)
	}
	if got := fake.keys["tg_1_d1"]; got != [3]string{id, "xtls-rprx-vision", "1800000000000"} {
		t.Fatalf("key not given: %v", got)
	}
	// Renewing a key the server has never seen gives it instead.
	if err := p.UpdateClient("tg_2_d1", id, 5); err != nil || fake.keys["tg_2_d1"][2] != "5" {
		t.Fatalf("renewing a new key: %v %v", err, fake.keys["tg_2_d1"])
	}
	if err := p.UpdateClient("tg_1_d1", id, 7); err != nil || fake.keys["tg_1_d1"][2] != "7" {
		t.Fatalf("renewing: %v %v", err, fake.keys["tg_1_d1"])
	}
	if has, _ := p.HasClient("tg_1_d1"); !has {
		t.Fatal("has says no")
	}
	clients, err := p.Clients()
	if err != nil || len(clients) != 2 {
		t.Fatalf("list: %v %v", clients, err)
	}
	if online, _ := p.Onlines(); len(online) != 1 || !p.Healthy() || p.Login() != nil || p.AttachClient("x", []int{1}) != nil {
		t.Fatal("status calls")
	}
	if err := p.DelClient("tg_1_d1"); err != nil || len(fake.keys) != 1 {
		t.Fatalf("delete: %v", err)
	}
	// Nothing that could change the command ever reaches the server.
	if err := p.AddClient("tg_3 rm -rf /", id, 0); err == nil {
		t.Fatal("an unsafe name was sent")
	}
	for _, call := range fake.calls {
		if strings.ContainsAny(call, ";|&$`") {
			t.Fatalf("unsafe call: %s", call)
		}
	}
}

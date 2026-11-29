//go:build live

package main

import (
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestLivePanel checks the bot against a real panel: it creates one throwaway
// client, changes it, reads it back and removes it. Run it by hand after
// updating 3x-ui, because a fake panel cannot notice a changed API:
//
//	go test -tags live -run TestLivePanel .
func TestLivePanel(t *testing.T) {
	inbound, err := strconv.Atoi(os.Getenv("FREEWARD_INBOUND_ID"))
	if err != nil {
		t.Skip("no panel configured")
	}
	p, err := NewPanelClient(ServerConfig{
		URL: os.Getenv("FREEWARD_PANEL_URL"), User: os.Getenv("FREEWARD_PANEL_USER"),
		Pass: os.Getenv("FREEWARD_PANEL_PASS"), Inbounds: []int{inbound}, Flow: "xtls-rprx-vision",
	})
	if err != nil {
		t.Fatal(err)
	}
	email := "selftest_" + uuid.NewString()[:8]
	id := uuid.NewString()
	first := time.Now().Add(time.Hour).UnixMilli()
	second := first + time.Hour.Milliseconds()

	if err := p.AddClient(email, id, first); err != nil {
		t.Fatal("add: ", err)
	}
	t.Cleanup(func() {
		if err := p.DelClient(email); err != nil {
			t.Error("delete: ", err)
		}
		if found, err := p.HasClient(email); err != nil || found {
			t.Errorf("still there: %v %v", found, err)
		}
	})
	if found, err := p.HasClient(email); err != nil || !found {
		t.Fatalf("not found after add: %v %v", found, err)
	}
	if err := p.UpdateClient(email, id, second); err != nil {
		t.Fatal("update: ", err)
	}
	clients, err := p.Clients()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range clients {
		if c.Email == email {
			if c.ExpiryTime != second || c.UUID != id {
				t.Errorf("update did not stick: %+v", c)
			}
			if _, err := p.Onlines(); err != nil {
				t.Error("onlines: ", err)
			}
			if _, err := p.LastOnline(); err != nil {
				t.Error("last online: ", err)
			}
			if !p.Healthy() {
				t.Error("panel reports unhealthy")
			}
			return
		}
	}
	t.Fatal("client missing from the list")
}

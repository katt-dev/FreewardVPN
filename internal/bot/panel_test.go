package main

import (
	"context"
	"testing"
)

// A Ward entry has no panel subscription: its template holds one line per port,
// and each line is named after the country behind its port. XHTTP ways proved
// unreliable and are dropped from the subscription entirely.
func TestTemplateWithSeveralLines(t *testing.T) {
	p := &PanelClient{cfg: ServerConfig{
		Name: "NL", NameRu: "НЛ",
		LinkTemplate: "vless://{UUID}@1.2.3.4:443?type=tcp#x\nvless://{UUID}@1.2.3.4:8443?type=tcp#y\n" +
			"vless://{UUID}@1.2.3.4:443?type=xhttp&path=%2Fp#z\n",
		Ports: map[string]PortLabel{"8443": {"FI", "ФИ"}},
	}}
	lines, err := p.SubLines(context.Background(), "abc", "en")
	if err != nil || len(lines) != 2 {
		t.Fatalf("%v %v", lines, err)
	}
	want := []string{
		"vless://abc@1.2.3.4:443?type=tcp#NL",
		"vless://abc@1.2.3.4:8443?type=tcp#FI",
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("line %d: %q", i, lines[i])
		}
	}
}

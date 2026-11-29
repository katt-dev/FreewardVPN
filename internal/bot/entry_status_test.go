package main

import (
 "testing"
 "time"
)

func TestPublicEntryStatusRetainsCountryWhenPeerIsDown(t *testing.T) {
 a := newTestApp(t, "L", "L", "L")
 panels := a.fleet.Panels()
 panels[0].cfg.EntryGroup = "moscow"
 panels[1].cfg.EntryGroup = "moscow"
 a.fleet.health = []ServerHealth{{panels[0], false}, {panels[1], true}, {panels[2], true}}
 a.fleet.healthAt = time.Now()
 report := a.fleet.PublicHealth()
 if len(report) != 2 || !report[0].Up { t.Fatalf("redundant country was duplicated or hidden: %+v", report) }
 if len(a.fleet.Health()) != 3 { t.Fatal("public aggregation mutated infrastructure report") }
 a.fleet.health[1].Up = false
 if a.fleet.PublicHealth()[0].Up { t.Fatal("both entries failed but country remains healthy") }
}

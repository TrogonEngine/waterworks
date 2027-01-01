package main

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/session"
)

// Draw between simulation ticks at different cadences. Include the whole
// route so an omitted, late or duplicated event changes the comparison.
func TestGoldenAnimationEvents(t *testing.T) {
	type event struct {
		tick                  uint64
		foot                  uint16
		power, pickup, insert bool
	}
	trace := func(backend gfx.Backend, stride uint64) []event {
		var prev session.Hall
		var events []event
		var pull, powered, ticks uint64
		var steps, pickups, insertions int
		probe := func(tick uint64, h session.Hall) bool {
			ticks = tick
			if h.Lever == 1 {
				pull = tick
			}
			e := event{tick, h.Motion.Footstep, h.Powered && !prev.Powered, h.Carrying && !prev.Carrying, h.Pumps && !prev.Pumps}
			prev = h
			if e.power {
				powered = tick
			}
			if e.foot != 0 {
				steps++
			}
			if e.pickup {
				pickups++
			}
			if e.insert {
				insertions++
			}
			if e.foot != 0 || e.power || e.pickup || e.insert {
				events = append(events, e)
			}
			return tick%stride == 0
		}
		r := renderGolden(t, backend, goldenCase{route: "../../testdata/scenarios/refgame/slice.json", probe: probe, width: 160, height: 90, shadowSize: 128})
		if r == nil {
			return nil
		}
		if ticks != 729 || steps != 44 || pull == 0 || powered != pull+21 || pickups != 1 || insertions != 1 || r.Stats.Frames < ticks/stride || r.Stats.Draws == 0 {
			t.Fatalf("%s ticks=%d footfalls=%d pull=%d powered=%d pickups=%d insertions=%d draws=%d", backend, ticks, steps, pull, powered, pickups, insertions, r.Stats.Draws)
		}
		t.Logf("%s %d footfalls, power %d, %d events, %d draws", backend, steps, powered, len(events), r.Stats.Draws)
		return events
	}
	want := trace(gfx.BackendNull, 3)
	for _, backend := range goldenBackends(t) {
		if backend != gfx.BackendVulkan {
			continue
		}
		if got := trace(backend, 7); got != nil && !slices.Equal(want, got) {
			t.Fatalf("event mismatch: null %v, %s %v", want, backend, got)
		}
	}
}

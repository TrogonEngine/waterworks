//go:build dev

package main

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/session"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// TestPadDisconnectPauseReplays: a recording of a game paused by a
// disconnect verifies tick by tick with no pad there, resumed play
// included.
func TestPadDisconnectPauseReplays(t *testing.T) {
	pad := newTestPad()
	g := newNullGameWith(t, "en", pad.plugin, nil)
	var out bytes.Buffer
	r, err := g.sim.Record(&out)
	if err != nil {
		t.Fatal(err)
	}
	g.dev.recorder = r
	pad.connect()
	g.key(platform.KeyEnter)
	pad.event(evAbs, absY, -100)
	for range 30 {
		g.step()
	}
	pad.disconnect()
	for range 10 {
		g.step()
	}
	if g.menu.Screen() != menu.Notice || !g.sim.Paused() {
		t.Fatal("not paused", g.menu.Screen())
	}
	g.key(platform.KeyEnter) // OK, which resumes
	for range 10 {
		g.step()
	}
	if g.sim.Paused() {
		t.Fatal("not resumed")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := session.Replay(&out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Ticks != g.sim.Tick() || got.Hash != g.sim.Hash() {
		t.Fatalf("replay %+v, played %d %x", got, g.sim.Tick(), g.sim.Hash())
	}
}

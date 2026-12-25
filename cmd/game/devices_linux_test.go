package main

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/cmd/internal/dbus/dbustest"
	desktop "github.com/trogonengine/waterworks/cmd/internal/session"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// TestSessionSuspends: while the system sleeps or the session is locked the
// game runs no tick, and the first tick after it pauses the game, so the
// player comes back to the pause menu with the world where it was. logind
// is a fake: the machine neither sleeps nor locks.
func TestSessionSuspends(t *testing.T) {
	for _, tc := range []struct {
		name       string
		begin, end func(*dbustest.Logind)
	}{
		{"sleep", func(l *dbustest.Logind) { l.PrepareForSleep(true) }, func(l *dbustest.Logind) { l.PrepareForSleep(false) }},
		{"lock", func(l *dbustest.Logind) { l.Lock(dbustest.SessionPath) }, func(l *dbustest.Logind) { l.Unlock(dbustest.SessionPath) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := dbustest.Start(t)
			desk := desktop.New(desktop.Config{PowerSupply: t.TempDir()})
			g := newNullGameWith(t, "en", nil, desk)
			bus.WaitMatches(4)
			g.key(platform.KeyEnter)
			for range 20 {
				g.step()
			}
			// The window's driver reports its state before each frame and
			// then lets the clock decide the ticks.
			frame := func() core.AppState {
				t.Helper()
				if err := g.app.SetAppState(core.AppActive); err != nil {
					t.Fatal(err)
				}
				if err := g.app.Frame(time.Second/60 + time.Microsecond); err != nil {
					t.Fatal(err)
				}
				return g.app.AppState()
			}
			until := func(want core.AppState) {
				t.Helper()
				for end := time.Now().Add(5 * time.Second); frame() != want; time.Sleep(time.Millisecond) {
					if time.Now().After(end) {
						t.Fatalf("never %s", want)
					}
				}
			}
			tc.begin(bus)
			until(core.AppSuspended)
			tick, world := g.sim.Tick(), g.sim.SimulationTick()
			for range 60 {
				if frame() != core.AppSuspended || g.sim.Tick() != tick {
					t.Fatalf("tick %d to %d in state %s", tick, g.sim.Tick(), g.app.AppState())
				}
			}
			tc.end(bus)
			until(core.AppActive)
			for g.sim.Tick() == tick {
				frame()
			}
			if g.menu.Screen() != menu.Paused || !g.sim.Paused() || g.sim.SimulationTick() != world {
				t.Fatalf("screen %d, paused %v, world %d to %d", g.menu.Screen(), g.sim.Paused(), world, g.sim.SimulationTick())
			}
			if n := desk.Stats().Suspends; n != 1 {
				t.Errorf("%d suspensions", n)
			}
		})
	}
}

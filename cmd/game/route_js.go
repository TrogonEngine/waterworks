//go:build dev

package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/cmd/internal/gamepad"
	"github.com/trogonengine/waterworks/game/autopilot"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// open reads the route a test of the page wants to play: a scenario's JSON
// in globalThis.waterworksRoute. The session needs its seed.
func (d *development) open() error {
	v := js.Global().Get("waterworksRoute")
	if v.Type() != js.TypeString {
		return nil
	}
	sc, err := autopilot.Parse(strings.NewReader(v.String()))
	d.route = &sc
	return err
}

// page gives the page's tests the game's state, play, which starts the route
// with device events as the live benchmark does, and steady, which keeps the
// notice about a slow machine from pausing a game played by hand.
func (d *development) page(app *core.App, c *client) error {
	var planned, playing atomic.Pointer[traversal]
	var failed atomic.Pointer[string]
	hostPage.Set("play", js.FuncOf(func(js.Value, []js.Value) any {
		go func() {
			tr := &traversal{client: c}
			var err error
			if tr.frames, err = planTraversal(*d.route); err != nil {
				failed.Store(new(err.Error()))
				return
			}
			planned.Store(tr)
		}()
		return nil
	}))
	hostPage.Set("steady", js.FuncOf(func(js.Value, []js.Value) any {
		c.slow.done = true
		return nil
	}))
	hostPage.Set("state", js.FuncOf(func(js.Value, []js.Value) any {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		at := c.sim.Position()
		s := map[string]any{
			"screen": int(c.menu.Screen()), "tick": c.sim.Tick(), "clock": app.Clock().Tick(), "pumps": c.sim.Hall().Pumps,
			"x": at[0], "z": at[2], "hash": fmt.Sprintf("%016x", c.sim.Hash()),
			"heap": m.HeapAlloc, "sys": m.Sys, "gcs": m.NumGC, "frames": c.window.Stats().Images,
			"saves": c.saves.count(), "saved": int(c.menu.Saved),
			"focus": c.menu.Panel(c.locale, c.prefs).Focus, "axis": c.app.Input().Snapshot().Axis(0),
		}
		if label := c.prompts.PadLabel; label != nil {
			s["south"] = label(gamepad.ButtonSouth)
		}
		if c.output != nil {
			a := c.output.Stats()
			s["starts"], s["audio"], s["silent"] = a.Starts, a.DeviceFrames, a.SilentFrames
			s["underruns"], _ = audioUnderruns(c.output)
		}
		if tr := playing.Load(); tr != nil {
			s["next"], s["done"] = tr.next, tr.done
			if tr.err != nil {
				s["error"] = tr.err.Error()
			}
		}
		if e := failed.Load(); e != nil {
			s["error"] = *e
		}
		for k, v := range s {
			switch v := v.(type) {
			case float32:
				s[k] = float64(v)
			case uint64:
				s[k] = float64(v)
			case uint32:
				s[k] = float64(v)
			}
		}
		return s
	}))
	talked := false
	return app.AddSystem(core.FixedUpdate, core.System{Name: "page.route", After: []string{"client.controls"}, Run: func(ctx *core.SystemCtx) {
		if tr := planned.Swap(nil); tr != nil {
			tr.sim, tr.origin = c.sim, c.sim.Position()
			// A software adapter cannot keep up, and the notice about it
			// would pause the route.
			c.slow.done = true
			playing.Store(tr)
		}
		tr := playing.Load()
		talking := c.menu.Screen() == menu.Dialogue
		if tr != nil && talking {
			// The plan knows no dialogue. Answer each line, then play the
			// frame it replaced.
			if !talked && !tr.done {
				tr.next--
			}
			for code := range uint16(2) { // the game waits for a held stick to let go
				app.Input().Push(core.InputEvent{Source: core.SourceAgent, Device: core.DeviceGamepad, Kind: core.InputAxis, Code: code})
			}
			if !talked || ctx.Time().Tick%30 == 0 {
				for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
					app.Input().Push(core.InputEvent{Source: core.SourceAgent, Kind: kind, Code: platform.KeyEnter})
				}
			}
		} else if _, waiting := c.sim.PendingRoom(); tr != nil && !tr.done && !waiting {
			// The plan had each room at once, and stands still where it is asked
			// for. A slow machine must not lose the steps after that.
			tr.advance(app.Input(), ctx.Time().Tick, time.Now())
		}
		talked = talking
	}})
}

func (s *saver) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.written
}

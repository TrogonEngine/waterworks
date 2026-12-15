//go:build dev

package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/waterworks/game/autopilot"
)

// page gives the page's tests a route through the rooms, played with
// device events as the live benchmark plays it, and the game's state.
func (d *development) page(app *core.App, c *client) error {
	var planned, playing atomic.Pointer[traversal]
	var failed atomic.Pointer[string]
	page.Set("play", js.FuncOf(func(_ js.Value, args []js.Value) any {
		scenario := args[0].String()
		go func() {
			sc, err := autopilot.Parse(strings.NewReader(scenario))
			if err == nil {
				sc.Seed = d.seed()
				tr := &traversal{client: c}
				if tr.frames, err = planTraversal(sc); err == nil {
					planned.Store(tr)
					return
				}
			}
			failed.Store(new(err.Error()))
		}()
		return nil
	}))
	page.Set("state", js.FuncOf(func(js.Value, []js.Value) any {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		at := c.sim.Position()
		s := map[string]any{
			"screen": int(c.menu.Screen()), "tick": c.sim.Tick(), "clock": app.Clock().Tick(), "pumps": c.sim.Hall().Pumps,
			"x": at[0], "z": at[2], "hash": fmt.Sprintf("%016x", c.sim.Hash()),
			"heap": m.HeapAlloc, "sys": m.Sys, "gcs": m.NumGC, "frames": c.window.Stats().Images,
			"saves": c.saves.count(), "saved": int(c.menu.Saved),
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
			case uint64:
				s[k] = float64(v)
			case uint32:
				s[k] = float64(v)
			}
		}
		return s
	}))
	return app.AddSystem(core.FixedUpdate, core.System{Name: "page.route", After: []string{"client.controls"}, Run: func(ctx *core.SystemCtx) {
		if tr := planned.Swap(nil); tr != nil {
			tr.sim, tr.origin = c.sim, c.sim.Position()
			// A software adapter cannot keep up, and the notice about it
			// would pause the route.
			c.slow.done = true
			playing.Store(tr)
		}
		if tr := playing.Load(); tr != nil && !tr.done {
			tr.advance(app.Input(), ctx.Time().Tick, time.Now())
		}
	}})
}

func (s *saver) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.written
}

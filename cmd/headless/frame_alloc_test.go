//go:build !nullbackend

package main

import (
	"errors"
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/game/session"
)

// allocWatch counts each system's allocations, so a failure names one.
type allocWatch struct {
	before, after runtime.MemStats
	by            map[string]uint64
}

func (w *allocWatch) SystemStart(*core.SystemCtx) { runtime.ReadMemStats(&w.before) }
func (w *allocWatch) SystemEnd(c *core.SystemCtx) {
	runtime.ReadMemStats(&w.after)
	if n := w.after.Mallocs - w.before.Mallocs; n != 0 {
		w.by[c.System()] += n
	}
}

// TestFrameAllocations draws every fourth tick of the playthrough on the
// null device, so everything counted is the engine's render code and the
// game's view. A frame allocates nothing (§1) unless a room is loading, or
// a buffer grows to a size it never had, which is rare.
func TestFrameAllocations(t *testing.T) {
	if testing.Short() {
		t.Skip("draws the whole playthrough")
	}
	skipUnderRace(t)
	const (
		w, h    = 1280, 720
		warmUp  = 120 // ticks until the first rooms are drawn
		growing = 50  // one steady frame in this many may grow a buffer
	)
	o := headless.Options{Backend: gfx.BackendNull, Width: w, Height: h}
	plugins, err := waterworksPlugins(o)
	if err != nil {
		t.Fatal(err)
	}
	host := &routeHost{file: "../../testdata/scenarios/refgame/playthrough.json"}
	renderer := render.NewPlugin(render.Config{})
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
	watch := &allocWatch{by: map[string]uint64{}}
	if err := app.SetSystemObserver(watch); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	var steady, loading int
	var grew []string
	var a, b runtime.MemStats
	fail := func(err error) { t.Error(err) }
	host.probe = func(tick uint64, _ session.Hall) bool {
		if tick%4 != 0 {
			return false
		}
		wd, _ := app.World("route")
		busy := host.view.Streaming(host.sim)
		host.view.Stream(wd, host.sim, fail)
		clear(watch.by)
		runtime.ReadMemStats(&a)
		err := app.Frame(time.Second / 60)
		runtime.ReadMemStats(&b)
		if err := errors.Join(err, host.presentationErr, renderer.Err()); err != nil {
			t.Fatal(err)
		}
		switch {
		case busy || tick <= warmUp:
			loading++
		case b.Mallocs != a.Mallocs:
			grew = append(grew, fmt.Sprintf("tick %d: %d bytes by %v", tick, b.TotalAlloc-a.TotalAlloc, watch.by))
			fallthrough
		default:
			steady++
		}
		return false
	}
	if _, err := host.capture(app, r, w, h); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d steady frames, %d allocated; %d frames loaded a room", steady, len(grew), loading)
	if steady < 2000 || len(grew) > steady/growing {
		t.Errorf("too many frames allocate:\n%q", grew)
	}
}

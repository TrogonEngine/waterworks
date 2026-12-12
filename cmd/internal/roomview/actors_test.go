package roomview

import (
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/contracts/perf"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/diag"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/trogon/plugins/render/null"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestVisiblePoseSamples(t *testing.T) {
	app := core.NewApp(null.NewPlugin(null.Config{}), render.NewPlugin(render.Config{ShadowSize: 64, ProbeSize: 16}), diag.New(diag.Config{Dir: t.TempDir()}))
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	var v View
	if err := v.actors.load(app.MustResource[gfx.Renderer]()); err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	packets := app.MustResource[*gfx.Packets]()
	stats := app.MustResource[perf.Source]()
	f, err := os.Open("../../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	var hashes []uint64
	var seen [3]int
	last := -1
	for _, cull := range []bool{false, true} {
		sim, err := session.New(sc.Seed, settings.Defaults("en"))
		if err != nil {
			t.Fatal(err)
		}
		defer sim.Close()
		pilot := autopilot.Pilot{Session: sim, Step: func(frame session.Frame) error {
			if err := sim.Step(frame); err != nil {
				return err
			}
			a := &v.actors
			a.feet, a.npc = sim.Position(), sim.TenderPosition()
			yaw, _ := sim.Angles()
			a.face = mgl32.QuatRotate(-yaw, point{0, 1, 0})
			p := packets.Back()
			// Aim a narrow camera at each actor from above, or away
			// from both. A fourth case puts both inside a wide frustum.
			camera := gfx.View{Width: 64, Height: 64, Proj: gfx.PerspectiveReverseZ(.3, 1, .05)}
			at := a.feet
			want := 1
			switch frame.Tick % 4 {
			case 0:
				at = a.npc
			case 1:
				at = point{80, 0, 0}
				want = 0
			case 2:
				at = point{0, 60, -20}
				camera.Proj = gfx.PerspectiveReverseZ(1.5, 1, .05)
				want = 2
			}
			camera.View = mgl32.LookAtV(at.Add(point{0, 3, 0}), at, point{0, 0, -1})
			p.Views = append(p.Views, camera)
			a.append(p, sim, .5, cull)
			if !cull {
				want = 2
				hashes = append(hashes, sim.Hash())
			} else {
				seen[want]++
				if frame.Tick > uint64(len(hashes)) || sim.Hash() != hashes[frame.Tick-1] {
					t.Fatal("simulation diverged", frame.Tick)
				}
			}
			if len(p.Palettes) != want {
				t.Fatalf("tick %d got %d samples want %d, actor positions %v %v", frame.Tick, len(p.Palettes), want, a.feet, a.npc)
			}
			if err := app.Frame(time.Second / 60); err != nil {
				return err
			}
			if got := stats.Stats().Render.PoseSamples; last >= 0 && got != last {
				t.Fatalf("perf.stats got %d samples want %d", got, last)
			}
			last = want
			return nil
		}}
		if err = pilot.Run(sc, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.Frame(time.Second / 60); err != nil {
		t.Fatal(err)
	}
	if stats.Stats().Render.PoseSamples != last || seen[0]*seen[1]*seen[2] == 0 {
		t.Fatal(last, seen)
	}
	t.Logf("%d matching ticks, frames with 0/1/2 visible actors %v", len(hashes), seen)
}

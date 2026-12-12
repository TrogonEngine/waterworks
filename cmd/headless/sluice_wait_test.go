//go:build !nullbackend

package main

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
)

// Keep the real sluice request pending while inspecting the door sign.
func TestGoldenSluiceWait(t *testing.T) {
	if !slices.Contains(goldenBackends(), gfx.BackendVulkan) {
		t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	check(err)
	sc, err := autopilot.Parse(f)
	check(f.Close())
	check(err)
	waypoint := func(name string) int {
		t.Helper()
		i := slices.IndexFunc(sc.Steps, func(step autopilot.Step) bool { return step.Assert == name })
		if i < 0 {
			t.Fatalf("missing waypoint %s", name)
		}
		return i + 1
	}
	// routeHost uses the offline pilot, which would immediately stage
	// the sluice. Walk the final leg to the plate with the manual pilot.
	start, end := waypoint("powered"), waypoint("plate")
	sc.Capture, sc.Mutation = true, nil
	walk := sc
	walk.Steps = sc.Steps[start:end]
	sc.Steps = sc.Steps[:start]
	data, err := json.Marshal(sc)
	check(err)
	const w, h = 640, 360
	routeFile := filepath.Join(t.TempDir(), "powered.json")
	o := headless.Options{Backend: gfx.BackendVulkan, Width: w, Height: h, Debug: os.Getenv("GOD3_GOLDEN_DEBUG") == "1"}
	check(os.WriteFile(routeFile, data, 0600))
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: routeFile, streaming: true}
	renderer := render.NewPlugin(render.Config{})
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	t.Logf("Vulkan %s", r.Caps().Adapter)
	check(r.PrewarmBuiltins())
	_, err = host.capture(app, r, w, h)
	check(err)
	s := host.sim
	pilot := autopilot.Pilot{Session: s, Step: s.Step}
	check(pilot.Run(walk, false))
	req, ok := s.PendingRoom()
	if !ok || !s.Hall().OnPlate || s.Tick()-req.Tick() > 29 {
		t.Fatal("expected pending request at plate")
	}
	world, _ := app.World("route")
	v := headless.Camera(w, h, mgl32.Vec3{0, 2.62, -2.65}, mgl32.Vec3{0, 2.62, -3.77}, 32)
	var ready *image.NRGBA
	capture := func(name string) {
		t.Helper()
		host.view.Stream(world, s, check)
		check(app.Frame(time.Second / 60))
		check(host.presentationErr)
		check(renderer.Err())
		p, ok := app.MustResource[*gfx.Packets]().Front()
		if !ok || len(p.Views) != 1 {
			t.Fatal("missing game view")
		}
		closeup := *p
		closeup.Views = []gfx.View{v}
		closeup.Revision++
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		check(headless.RenderSettled(r, &closeup, img.Pix))
		if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
			writePNG(t, filepath.Join(dir, "sluice-wait-"+name+".png"), img)
		}
		t.Logf("%s tick %d sim %d door %d", name, s.Tick(), s.SimulationTick(), s.Hall().Door)
		if ready == nil {
			ready = img
		}
		checkSluiceSign(t, img, ready, s.LoadingIndicator(), s.SimulationTick())
	}
	for _, age := range []uint64{29, 30, 45, 60} {
		for s.Tick() < req.Tick()+age {
			check(s.Step(session.Frame{Tick: s.Tick() + 1}))
		}
		if s.LoadingIndicator() != (age >= 30) || s.Hall().Door != 0 || s.SluiceActive() {
			t.Fatal("unexpected waiting state", age)
		}
		capture(fmt.Sprint(age))
	}
	room, err := req.Prepare()
	check(err)
	check(s.StageRoom(room))
	check(s.Step(session.Frame{Tick: s.Tick() + 1, Command: session.ActivateSluice}))
	if s.LoadingIndicator() || s.Hall().Door != 1 || !s.SluiceActive() {
		t.Fatal("door did not start opening")
	}
	capture("opening")
	check(pilot.Wait(59))
	if s.Hall().Door != 60 {
		t.Fatal("door did not open")
	}
	capture("open")
}

// The fixed 32-degree view centres the sign at (320,180). The front
// faces are 1.095 m away, so each 6.4 x 30 cm bar spans about 37 x 172
// pixels. Classify the actual visible silhouettes after tone mapping.
func checkSluiceSign(t *testing.T, img, ready *image.NRGBA, waiting bool, tick uint64) {
	t.Helper()
	green := func(x, y int, im *image.NRGBA) bool {
		c := im.NRGBAAt(x, y)
		return int(c.G) > int(c.R)+35 && int(c.G) > int(c.B)+25
	}
	var bars [2]image.Rectangle
	var amber [2]int
	lit, changed := 0, 0
	for y := 44; y < 316; y++ {
		for x := 216; x < 424; x++ {
			on := green(x, y, img)
			if on {
				lit++
			}
			if on != green(x, y, ready) {
				changed++
			}
			c := img.NRGBAAt(x, y)
			if int(c.R) > int(c.B)+65 && int(c.G) > int(c.B)+60 {
				i := x / 320
				amber[i]++
				bars[i] = bars[i].Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	t.Logf("green=%d changed=%d amber=%v bounds=%v", lit, changed, amber, bars)
	if !waiting {
		if lit < 10000 || changed > 150 || amber[0]+amber[1] > 100 || !green(260, 78, img) || !green(368, 180, img) || !green(260, 282, img) || green(320, 180, img) {
			t.Error("expected the original green chevron")
		}
		return
	}
	if lit > 100 || changed < 10000 {
		t.Error("green chevron still present during wait")
	}
	for i, b := range bars {
		// The two bars move in opposite phases on the simulation clock.
		sign := float64(2*i - 1)
		wantY := 180 - sign*37*math.Cos(2*math.Pi*float64(tick%60)/60)
		cx, cy := float64(b.Min.X+b.Max.X)/2, float64(b.Min.Y+b.Max.Y)/2
		if amber[i] < 5500 || b.Dx() < 32 || b.Dx() > 43 || b.Dy() < 166 || b.Dy() > 178 ||
			math.Abs(cx-(320+sign*60)) > 3 || math.Abs(cy-wantY) > 2 {
			t.Errorf("bar %d bounds %v, expected centre y %.1f", i, b, wantY)
		}
	}
}

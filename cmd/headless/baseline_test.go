package main

import (
	"encoding/json"
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/wgpu"
	"github.com/trogonengine/waterworks/game/autopilot"
)

// Use the same entry and sluice waypoints as the window bench. Later
// rooms have their own scenarios and capture routes.
func TestRunsAtBaselineLimits(t *testing.T) {
	if !slices.Contains(goldenBackends(t), gfx.BackendVulkan) {
		t.Skip("run with GOD3_GOLDEN_BACKENDS=vulkan")
	}
	f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	sc.Mutation = nil
	sc.Capture = true
	capture := func(name string, steps []autopilot.Step) string {
		sc.Steps = steps
		data, err := json.Marshal(sc)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), name+".json")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	end := slices.IndexFunc(sc.Steps, func(s autopilot.Step) bool { return s.Assert == "open" })
	if end < 0 {
		t.Fatal("missing sluice waypoint")
	}
	sluice := append(slices.Clone(sc.Steps[:end+1]), autopilot.Step{Walk: &[2]float32{0, -5.5}}, autopilot.Step{Walk: &[2]float32{-1.2, -6.3}}, autopilot.Step{Walk: &[2]float32{-1.2, -13}})
	routes := []string{capture("entry", []autopilot.Step{{Wait: 1}}), capture("sluice", sluice), "../../testdata/captures/steam.json", "../../testdata/scenarios/refgame/gallery.json", "../../testdata/captures/aisle6.json", "../../testdata/captures/lectern.json"}
	for i, name := range []string{"entry", "sluice", "pumps", "gallery", "store", "maps"} {
		t.Run(name, func(t *testing.T) {
			drawAtBaseline(t, routes[i])
		})
	}
}

// drawAtBaseline plays file and draws where it ends on a device that grants
// the baseline limits only, and refuses whatever goes over them.
func drawAtBaseline(t *testing.T, file string) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const w, h = 320, 180
	o := headless.Options{Backend: gfx.BackendVulkan, Width: w, Height: h}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: file}
	device := wgpu.NewPlugin(wgpu.Config{Backend: o.Backend, BaselineLimits: true})
	renderer := render.NewPlugin(render.Config{})
	app := core.NewApp(append(plugins, device, renderer, host)...)
	if err := app.Start(); errors.Is(err, gfx.ErrNoAdapter) && os.Getenv("GOD3_GOLDEN_REQUIRE") != "1" {
		t.Skip(err)
	} else if err != nil {
		t.Fatal(err)
	}
	defer func() { check(app.Shutdown()) }()
	if c := app.MustResource[gfx.Device]().Caps(); c.Limits != gfx.BaselineLimits() {
		t.Fatalf("device not at baseline: %+v", c)
	}
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.PrewarmBuiltins())
	packet, err := host.capture(app, r, w, h)
	check(err)
	check(renderer.Err())
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	before := r.Stats()
	check(headless.RenderSettled(r, packet, img.Pix))
	after := r.Stats()
	if after.Draws == before.Draws || after.Instances == before.Instances || hasMagenta(img) {
		t.Fatal("missing draws or error material")
	}
}

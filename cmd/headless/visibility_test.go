//go:build !nullbackend

package main

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/waterworks/game/autopilot"
)

// Look south from the pump hall through the loaded sluice. Room 1 has
// an open south side, so background is legal through the doorway alone.
// Use the depth-tested entity pass to distinguish sky from dark masonry.
func TestGoldenSouthDoor(t *testing.T) {
	if !slices.Contains(goldenBackends(), gfx.BackendVulkan) {
		t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan")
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
	end := slices.IndexFunc(sc.Steps, func(s autopilot.Step) bool { return s.Assert == "open" })
	if end < 0 {
		t.Fatal("no open door waypoint")
	}
	sc.Capture, sc.Mutation = true, nil
	sc.Steps = sc.Steps[:end+1]
	data, err := json.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "open.json")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	const w, h = 640, 360
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	o := headless.Options{Backend: gfx.BackendVulkan, Width: w, Height: h, Debug: os.Getenv("GOD3_GOLDEN_DEBUG") == "1"}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: file, streaming: true}
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), render.NewPlugin(render.Config{}), host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.PrewarmBuiltins())
	p, err := host.capture(app, r, w, h)
	check(err)
	if !host.sim.SluiceActive() || host.sim.Hall().Door != 60 {
		t.Fatal("route must reach an open door with the sluice resident")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i, x := range []float32{0, -.55, .55} {
		eye := mgl32.Vec3{x, -2.9, -25}
		v := headless.Camera(w, h, eye, mgl32.Vec3{0, 1.2, -4}, 48)
		p.Views[0] = v
		p.Revision++
		check(headless.RenderSettled(r, p, img.Pix))
		ids, err := r.ReadIDs(p)
		check(err)
		if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
			writePNG(t, filepath.Join(dir, fmt.Sprintf("south-door-%d.png", i)), img)
		}
		// Project the shared wall at 5 cm intervals. The actual opening is
		// 2 x 2.2 m. Leave the aperture clear of probes, including edge pixels.
		// Project the four corners of the 2 x 2.2 m opening. Allow one
		// pixel of rounding at the edge of the single-sample ID pass.
		var aperture image.Rectangle
		vp := v.Proj.Mul4(v.View)
		for _, dx := range []float32{-1, 1} {
			for _, dy := range []float32{0, 2.2} {
				clip := vp.Mul4x1(mgl32.Vec4{dx, dy, -4.2, 1})
				px, py := int(w/2*(1+clip[0]/clip[3])), int(h/2*(1-clip[1]/clip[3]))
				aperture = aperture.Union(image.Rect(px, py, px+1, py+1))
			}
		}
		aperture = aperture.Inset(-1)
		if aperture.Empty() || !aperture.In(img.Bounds()) || aperture.Dx() > w/8 || aperture.Dy() > h/4 {
			t.Fatalf("invalid aperture %v", aperture)
		}
		missing := 0
		var gap image.Rectangle
		for y := range h {
			for x := range w {
				if !image.Pt(x, y).In(aperture) && ids.At(x, y) == (uuid.UUID{}) {
					missing++
					gap = gap.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		t.Logf("x=%.2f aperture=%v checked=%d background=%d", x, aperture, w*h-aperture.Dx()*aperture.Dy(), missing)
		if missing > 0 {
			t.Errorf("camera x=%.2f exposed %d background pixels in %v", x, missing, gap)
		}
	}
}

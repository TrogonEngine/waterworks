//go:build !nullbackend

package main

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
)

// Keep simulation and exposure fixed. Advance one 60 Hz step at 1.2 m/s
// along the pump walkway, looking past the central gauge.
func TestGoldenWalkwayShimmer(t *testing.T) {
	for _, backend := range goldenBackends() {
		if backend != gfx.BackendVulkan {
			continue
		}
		const w, h = 320, 180
		var first []byte
		draw := func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
			if err := r.SetPreset("Default"); err != nil {
				return err
			}
			if err := r.PrewarmBuiltins(); err != nil {
				return err
			}
			for i := range 2 {
				eye := mgl32.Vec3{0, -2.1, -28.5 - float32(i)*.02}
				p.Views[0] = headless.Camera(w, h, eye, eye.Add(mgl32.Vec3{.35, -.1, -1}), 60)
				p.Revision++
				if err := headless.RenderSettled(r, p, img.Pix); err != nil {
					return err
				}
				if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
					writePNG(t, filepath.Join(dir, fmt.Sprintf("walkway-%d.png", i)), img)
				}
				if i == 0 {
					first = bytes.Clone(img.Pix)
				}
			}
			return nil
		}
		res := renderGolden(t, backend, goldenCase{route: "../../testdata/captures/steam.json", width: w, height: h, render: draw})
		// For two samples, population variance is (a-b)²/4. An RMS
		// change of eight RGB8 levels gives a variance of sixteen.
		var sum float64
		var changed int
		for i, a := range first {
			if i%4 == 3 {
				continue
			}
			delta := int(a) - int(res.Image.Pix[i])
			if delta != 0 {
				changed++
			}
			sum += float64(delta*delta) / 4
		}
		variance := sum / (w * h * 3)
		t.Logf("walkway variance %.3f, %d changed channels", variance, changed)
		if changed < w*h/10 || variance > 16 {
			t.Fatal("missing motion or unstable camera pair")
		}
		return
	}
	t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for walkway motion")
}

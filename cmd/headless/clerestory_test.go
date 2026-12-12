//go:build !nullbackend

package main

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
)

// Compare the two moving-camera views with explicit back-to-front draws
// of the same packet. Reversing the order must change the plume, not
// just some distant dust speck elsewhere in the room.
func TestGoldenClerestory(t *testing.T) {
	if !slices.Contains(goldenBackends(), gfx.BackendVulkan) {
		t.Skip("enable Vulkan for glass")
	}
	const w, h = 640, 360
	renderGolden(t, gfx.BackendVulkan, goldenCase{route: "../../testdata/captures/steam.json", width: w, height: h, render: func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
		original := slices.Clone(p.Billboards)
		panes, steam := 0, 0
		for _, q := range original {
			if q.Right != (mgl32.Vec3{}) {
				panes++
			}
			if q.Emitter == 8 {
				steam++
			}
		}
		if panes != 6 || steam != 300 {
			return fmt.Errorf("got %d panes and %d steam particles", panes, steam)
		}
		for i, eye := range []mgl32.Vec3{{7.12, 3.6, -21.5}, {7.88, 3.6, -21.5}, {6.95, .32, -36.5}} {
			// Seen from outside, draw steam before glass. The third
			// camera is inside the hall, looking back through the pane.
			order := int32(-1)
			if i == 2 {
				order = 1
			}
			p.Views[0] = headless.Camera(w, h, eye, mgl32.Vec3{6.94, 1.05, -32.3}, 38)
			draw := func(order int32, noSteam bool) ([]byte, error) {
				copy(p.Billboards, original)
				for j := range p.Billboards {
					q := &p.Billboards[j]
					if order != 0 {
						if q.Right != (mgl32.Vec3{}) {
							q.Layer = 0
						} else {
							q.Layer = order
						}
					}
					if noSteam && q.Emitter == 8 {
						q.Color[3] = 0
					}
				}
				p.Revision++
				if err := headless.RenderSettled(r, p, img.Pix); err != nil {
					return nil, err
				}
				return bytes.Clone(img.Pix), nil
			}
			actual, err := draw(0, false)
			if err != nil {
				return err
			}
			if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
				writePNG(t, filepath.Join(dir, fmt.Sprintf("clerestory-%d.png", i)), img)
			}
			if i == 2 {
				// The upper right corner crosses the step from the
				// sluice ceiling to the roof. It must hit masonry.
				ids, err := r.ReadIDs(p)
				if err != nil {
					return err
				}
				for y := 10; y < 110; y++ {
					for x := 520; x < 630; x++ {
						if ids.At(x, y) == (uuid.UUID{}) {
							return fmt.Errorf("roof gap at %d,%d", x, y)
						}
					}
				}
			}
			want, err := draw(order, false)
			if err != nil {
				return err
			}
			if !bytes.Equal(actual, want) {
				return fmt.Errorf("camera %d: incorrect glass layer", i)
			}
			reversed, err := draw(-order, false)
			if err != nil {
				return err
			}
			clear, err := draw(order, true)
			if err != nil {
				return err
			}
			affected := 0
			for y := h / 4; y < 3*h/4; y++ {
				for x := w / 3; x < 2*w/3; x++ {
					k := 4 * (y*w + x)
					if int(order)*(int(actual[k])-int(reversed[k])) >= 4 && (int(actual[k])-int(clear[k]) >= 4 || int(clear[k])-int(actual[k]) >= 4) {
						affected++
					}
				}
			}
			t.Logf("camera %d: %d order-sensitive steam pixels", i, affected)
			if affected < 100 {
				return fmt.Errorf("camera %d: glass/steam overlap too small", i)
			}
		}
		return nil
	}})
}

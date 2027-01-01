package main

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
)

func TestGoldenSkinned(t *testing.T) {
	skipUnderRace(t)
	for _, backend := range goldenBackends(t) {
		t.Run(string(backend), func(t *testing.T) {
			r := renderGolden(t, backend, goldenCase{scene: "m3-skinned", width: 320, height: 180})
			if r == nil {
				return
			}
			if r.Stats.JointOverflows != 0 {
				t.Fatal("joint buffer overflow")
			}
			// A reference supplied with -update or approved in testdata
			// also gets the standard cross-backend comparison.
			if _, err := os.Stat(filepath.Join(goldenDir, "m3-skinned.png")); *update || !os.IsNotExist(err) {
				checkGolden(t, backend, "m3-skinned", r.Image)
			}
			// The standard scene must have a brass helmet and a cast shadow.
			helmet, shadow, ground := r.Image.NRGBAAt(154, 24), r.Image.NRGBAAt(204, 126), r.Image.NRGBAAt(239, 126)
			if helmet.R < 150 || helmet.B >= helmet.R || int(shadow.G)+40 >= int(ground.G) {
				t.Fatal(helmet, shadow, ground)
			}
			if backend != gfx.BackendVulkan {
				return
			}
			// Reset all joints to their rest pose. Both the silhouette and
			// the detached part of the floor shadow must move.
			rest := renderGolden(t, backend, goldenCase{scene: "m3-skinned", width: 320, height: 180, render: func(renderer *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
				pal := p.Palettes[0]
				for i := range pal.Count {
					p.Joints[pal.First+i] = mgl32.Ident4()
				}
				return headless.RenderSettled(renderer, p, img.Pix)
			}})
			if rest == nil {
				return
			}
			for _, area := range []image.Rectangle{image.Rect(130, 50, 182, 155), image.Rect(190, 112, 230, 152)} {
				changed := 0
				for y := area.Min.Y; y < area.Max.Y; y++ {
					for x := area.Min.X; x < area.Max.X; x++ {
						diff := int(rest.Image.NRGBAAt(x, y).G) - int(r.Image.NRGBAAt(x, y).G)
						if diff > 20 || diff < -20 {
							changed++
						}
					}
				}
				t.Logf("%v changed %d pixels", area, changed)
				if changed < 10 {
					t.Fatal("expected movement", area)
				}
			}
		})
	}
}

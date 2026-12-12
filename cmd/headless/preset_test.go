package main

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/waterworks/game/autopilot"
)

// Compare the normal Low view against an exact-sized reference. Padding
// varies by pass, so this catches bilinear sampling outside the viewport.
func TestGoldenLowRooms(t *testing.T) {
	for _, backend := range goldenBackends() {
		if backend != gfx.BackendVulkan {
			continue
		}
		f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		route, err := autopilot.Parse(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, endpoint := range []int{1, 19, len(route.Steps)} {
			t.Run(fmt.Sprintf("room%d", i+1), func(t *testing.T) {
				sc := route
				sc.Steps = sc.Steps[:endpoint]
				sc.Capture, sc.Mutation = true, nil
				sc.Name = fmt.Sprintf("refgame.r%d.low", i+1)
				data, err := json.Marshal(sc)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(t.TempDir(), "capture.json")
				if err = os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				draw := func(bucket uint32) *image.NRGBA {
					res := renderGolden(t, backend, goldenCase{route: path, width: 320, height: 180, bucket: bucket, render: func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
						if err := r.SetPreset("Low"); err != nil {
							return err
						}
						return headless.RenderSettled(r, p, img.Pix)
					}})
					if res.Stats.InternalWidth != 240 || res.Stats.InternalHeight != 135 || res.Stats.Preset != "Low" || res.Stats.Draws == 0 {
						t.Fatal("missing Low view")
					}
					return res.Image
				}
				ref, img := draw(1), draw(0)
				if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
					writePNG(t, filepath.Join(dir, sc.Name+".png"), img)
				}
				diff := compareImages(ref, img)
				t.Log(diff)
				if diff.differing > int(float64(len(img.Pix)/4)*maxDiffering) || diff.ssim < minSSIM {
					t.Fatal("Low view differs from exact-sized reference")
				}
			})
		}
		return
	}
	t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for Low rooms")
}

// Steam is a transparent billboard batch after the opaque pass. Resolving
// the HDR image too early loses the plume even when the scene looks lit.
func TestGoldenMultisampleSteam(t *testing.T) {
	for _, backend := range goldenBackends() {
		if backend != gfx.BackendVulkan {
			continue
		}
		for _, name := range []string{"Default", "High"} {
			t.Run(name, func(t *testing.T) {
				res := renderGolden(t, backend, goldenCase{route: "../../testdata/captures/steam.json", width: 320, height: 180, render: func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
					if len(p.Billboards) == 0 {
						return fmt.Errorf("missing steam")
					}
					if err := r.SetPreset(name); err != nil {
						return err
					}
					if err := r.PrewarmBuiltins(); err != nil {
						return err
					}
					return headless.RenderSettled(r, p, img.Pix)
				}})
				if res.Stats.SceneSamples != 4 || res.Stats.Preset != name {
					t.Fatalf("expected %s 4x", name)
				}
				if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
					writePNG(t, filepath.Join(dir, "steam-"+name+".png"), res.Image)
				}
				checkSteam(t, res.Image)
			})
		}
		return
	}
	t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for multisample steam")
}

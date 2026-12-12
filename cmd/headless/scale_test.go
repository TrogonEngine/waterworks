//go:build !nullbackend

package main

import (
	"bytes"
	"image"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
)

// Only the swapchain is substituted. The scene, tone mapper, HUD upload
// and readback use the selected backend's real pipelines and textures.
type scaleSurface struct {
	gfx.Device
	image gfx.SurfaceTexture
}

func (s scaleSurface) SurfaceFormat() gfx.TextureFormat                  { return s.image.Format }
func (s scaleSurface) AcquireSurface() (gfx.SurfaceTexture, bool, error) { return s.image, true, nil }

func TestGoldenResolutionScale(t *testing.T) {
	skipUnderRace(t)
	for _, backend := range goldenBackends() {
		t.Run(string(backend), func(t *testing.T) {
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			app := core.NewApp(headless.DevicePlugin(headless.Options{Backend: backend}))
			check(app.Start())
			defer func() { check(app.Shutdown()) }()
			const w, h = 160, 96
			d := app.MustResource[gfx.Device]()
			const format = gfx.FormatRGBA8Unorm
			tex, err := d.CreateTexture(&gfx.TextureDesc{Width: w, Height: h, Format: format, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc, Tag: gfx.MemRenderTarget})
			check(err)
			defer func() { check(d.Release(tex.Resource())) }()
			surface := scaleSurface{d, gfx.SurfaceTexture{Texture: tex, Width: w, Height: h, Format: format}}
			hud := image.NewRGBA(image.Rect(0, 0, 42, 12))
			for i := 0; i < len(hud.Pix); i += 4 {
				hud.Pix[i], hud.Pix[i+1], hud.Pix[i+2], hud.Pix[i+3] = byte(i*17), byte(i/4), byte(i*3), 255
			}
			draw := func(scale float32, preset string) []byte {
				t.Helper()
				r, err := render.New(surface, render.Config{ResolutionScale: scale, NoBackgroundPrewarm: true})
				check(err)
				defer func() { check(r.Close()) }()
				if preset != "" {
					check(r.SetPreset(preset))
				}
				check(r.PrewarmBuiltins(format))
				id, err := r.CreateMesh(testscene.CubeMesh())
				check(err)
				p := &gfx.FramePacket{
					Views:       []gfx.View{{Target: gfx.TargetSurface, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, float32(w)/h, .1)}},
					Instances:   []gfx.Instance{{Mesh: id, Transform: mgl32.Translate3D(0, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}}},
					Sun:         gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, -1}, Color: mgl32.Vec3{1, 1, 1}, Ambient: 1},
					Environment: gfx.Environment{NoBloom: true, NoAO: true},
				}
				if preset != "" {
					p.Instances[0].Transform = p.Instances[0].Transform.Mul4(mgl32.HomogRotate3DZ(.21))
					// Constant emission isolates the coverage from specular highlights.
					p.Sun = gfx.DirectionalLight{}
					mat, err := r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{Emissive: mgl32.Vec3{.5, .5, .5}, Roughness: .6}})
					check(err)
					p.Instances[0].Material = mat
				}
				check(r.SetSurfaceHUD(hud, 1))
				check(r.Render(p))
				stats := r.Stats()
				if stats.InternalWidth != uint32(w*scale) || stats.InternalHeight != uint32(h*scale) || stats.OutputWidth != w || stats.OutputHeight != h {
					t.Fatalf("size %dx%d -> %dx%d", stats.InternalWidth, stats.InternalHeight, stats.OutputWidth, stats.OutputHeight)
				}
				pixels := make([]byte, w*h*4)
				check(gfx.ReadPixels(d, tex, format, pixels))
				return pixels
			}
			native := draw(1, "")
			// With the same native-size rotated cube, Low and Default
			// differ only in sample coverage (AO and bloom disabled).
			for _, preset := range []string{"Low", "Default"} {
				img := draw(1, preset)
				partial := 0
				levels := map[int]bool{}
				for y := 24; y < 48; y++ {
					line := img[y*w*4 : (y+1)*w*4]
					hi := int(line[4*(w/2)])
					if hi < 40 {
						t.Fatalf("%s missing cube at %d", preset, y)
					}
					for x := 0; x < w; x++ {
						v := int(line[x*4])
						if v > 5 && v < hi-5 {
							partial++
							levels[v] = true
						}
					}
				}
				for y := range 12 {
					start := ((h-34-12+y)*w + (w-42)/2) * 4
					if !bytes.Equal(img[start:start+42*4], native[start:start+42*4]) {
						t.Fatal("changed HUD", preset)
					}
				}
				t.Logf("%s: %d partial coverage pixels %v", preset, partial, levels)
				if preset == "Default" && backend != gfx.BackendSoftware {
					if len(levels) != 3 || partial < 24 {
						t.Fatal("expected 1, 2 and 3 covered samples", partial, levels)
					}
				} else if partial != 0 {
					t.Fatal("unexpected sample coverage", preset, partial)
				}
			}
			for _, scale := range []float32{1, .75, .5} {
				pixels := native
				if scale != 1 {
					pixels = draw(scale, "")
				}
				for y := range 12 {
					start := ((h-34-12+y)*w + (w-42)/2) * 4
					row := pixels[start : start+42*4]
					if !bytes.Equal(row, native[start:start+42*4]) || bytes.Equal(row[:4], row[4:8]) {
						t.Fatalf("scale %v HUD row %d differs or empty: %v", scale, y, row[:8])
					}
				}
				// A horizontal cut through the cube above the HUD has two hard
				// edges at native size. Linear upsampling adds intermediate values.
				row := pixels[30*w*4 : 31*w*4]
				hi := int(row[w/2*4])
				if hi < 40 || row[0] > 5 || row[len(row)-4] > 5 {
					t.Fatalf("scene missing or stretched: %d %d %d", row[0], hi, row[len(row)-4])
				}
				blend := 0
				for i := 0; i < len(row); i += 4 {
					if int(row[i]) > 5 && int(row[i]) < hi-5 {
						blend++
					}
				}
				if scale != 1 && blend == 0 {
					t.Fatal("no bilinear edge", scale)
				}
				t.Logf("%.2f: 504 HUD pixels identical, %d blended edge pixels", scale, blend)
			}
		})
	}
}

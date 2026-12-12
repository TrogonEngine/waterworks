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
)

// Transparent areas must preserve the scene. A half fade is blended
// after tone mapping in linear space, then encoded for the surface.
func TestGoldenHUDFade(t *testing.T) {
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
			const w, h = 80, 64
			const format = gfx.FormatRGBA8Unorm
			d := app.MustResource[gfx.Device]()
			tex, err := d.CreateTexture(&gfx.TextureDesc{Width: w, Height: h, Format: format, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc, Tag: gfx.MemRenderTarget})
			check(err)
			defer func() { check(d.Release(tex.Resource())) }()
			r, err := render.New(scaleSurface{d, gfx.SurfaceTexture{Texture: tex, Width: w, Height: h, Format: format}}, render.Config{NoBackgroundPrewarm: true, ShadowSize: 64})
			check(err)
			defer func() { check(r.Close()) }()
			check(r.PrewarmBuiltins(format))
			p := &gfx.FramePacket{
				Views:       []gfx.View{{Target: gfx.TargetSurface, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, float32(w)/h, .1), Clear: gfx.Color{A: 1}}},
				Environment: gfx.Environment{NoBloom: true, NoAO: true},
			}
			draw := func(hud *image.RGBA, fade uint8) []byte {
				check(r.SetSurfaceHUDFade(hud, 1, fade))
				check(r.Render(p))
				pixels := make([]byte, w*h*4)
				check(gfx.ReadPixels(d, tex, format, pixels))
				return pixels
			}
			hud := image.NewRGBA(image.Rect(0, 0, 20, 12))
			for i := 4 * hud.Stride; i < len(hud.Pix); i++ {
				hud.Pix[i] = 255
			}
			base, full, half, hidden := draw(nil, 0), draw(hud, 0), draw(hud, 128), draw(hud, 255)
			if !bytes.Equal(base, hidden) {
				t.Fatal("hidden HUD changed scene")
			}
			for y := range h {
				for x := range w {
					i := (y*w + x) * 4
					if x < 30 || x >= 50 || y < 22 || y >= 30 {
						if !bytes.Equal(base[i:i+4], full[i:i+4]) || !bytes.Equal(base[i:i+4], half[i:i+4]) {
							t.Fatalf("changed scene in transparent area at %d,%d", x, y)
						}
						continue
					}
					for j := range 3 {
						if base[i+j] > 1 || full[i+j] != 255 || half[i+j] < 186 || half[i+j] > 189 {
							t.Fatalf("unexpected linear fade at %d,%d: %d -> %d -> %d", x, y, base[i+j], half[i+j], full[i+j])
						}
					}
				}
			}
			t.Logf("white at 127/255 opacity on black encoded as %d", half[(w*25+40)*4])
		})
	}
}

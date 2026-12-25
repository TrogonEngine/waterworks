//go:build !nullbackend

package main

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/ui"
	editorui "github.com/trogonengine/trogon/editor/ui"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/waterworks/assets/loc"
)

// Exercise the catalog and a HUD of the toolkit on the GPU.
func textHUD(t *testing.T, locale string) *image.RGBA {
	t.Helper()
	c, err := text.Load(loc.Files, locale, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	const objective, caption = "hud.north", "hud.sealOpens"
	rows := func(format func(string, int, map[string]string) string) *image.RGBA {
		t.Helper()
		var p editorui.Prompt
		p.Load([]string{objective, caption}, format, nil)
		packet := ui.Packet{Objective: p.ID(objective), Caption: p.ID(caption)}
		if packet.Objective == 0 || packet.Caption == 0 {
			t.Fatalf("%s: missing HUD text", locale)
		}
		return p.Composite(&packet)
	}
	hud := rows(c.Format)
	if locale != "pt-BR" {
		return hud
	}

	// Check the source ink before testing the GPU path. Removing each
	// diacritic must remove visible ink from the localized image.
	for _, pair := range [][2]string{{"ã", "a"}, {"ç", "c"}} {
		control := rows(func(key string, n int, args map[string]string) string {
			return strings.ReplaceAll(c.Format(key, n, args), pair[0], pair[1])
		})
		if hud.Bounds() != control.Bounds() {
			t.Fatal("diacritic control changed HUD dimensions")
		}
		added := 0
		for i := 0; i < len(hud.Pix); i += 4 {
			if int(hud.Pix[i])-int(control.Pix[i]) > 16 {
				added++
			}
		}
		t.Logf("%s vs %s: %d brighter pixels", pair[0], pair[1], added)
		if added < 3 {
			t.Fatalf("missing %s", pair[0])
		}
	}
	return hud
}

// Reference an opaque sRGB texel faded over black in linear light. The HUD
// texture contains opaque rows and transparent black gaps. Both give zero
// over black for zero RGB, so the same lookup works across the whole frame.
func textFade(fade byte) [256]byte {
	var table [256]byte
	for i := range table {
		s := float64(i) / 255
		lin := s / 12.92
		if s > .04045 {
			lin = math.Pow((s+.055)/1.055, 2.4)
		}
		lin *= float64(255-fade) / 255
		out := lin * 12.92
		if lin > .0031308 {
			out = 1.055*math.Pow(lin, 1/2.4) - .055
		}
		table[i] = byte(math.Round(out * 255))
	}
	return table
}

// At 1× DPI the HUD sits 34 pixels above the bottom edge, even when the
// scene uses a lower resolution. Check every pixel, including transparent gaps.
func checkTextHUD(t *testing.T, name string, img *image.NRGBA, hud *image.RGBA, fade byte) {
	t.Helper()
	x0 := (img.Rect.Dx() - hud.Rect.Dx()) / 2
	y0 := img.Rect.Dy() - 34 - hud.Rect.Dy()
	table := textFade(fade)
	ink, worst := 0, 0
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			c := hud.RGBAAt(x-x0, y-y0)
			if c.R > 64 {
				ink++
			}
			got := img.NRGBAAt(x, y)
			delta := max(absInt(int(got.R)-int(table[c.R])), absInt(int(got.G)-int(table[c.G])), absInt(int(got.B)-int(table[c.B])))
			if delta > 2 || got.A != 255 {
				t.Fatalf("%s at %d,%d: source %v, fade %d, got %v, max error %d", name, x, y, c, fade, got, delta)
			}
			worst = max(worst, delta)
		}
	}
	if ink < 500 {
		t.Fatalf("%s: too few glyph pixels: %d", name, ink)
	}
	t.Logf("%s: %d ink pixels, max channel error %d", name, ink, worst)
}

func TestGoldenTextHUD(t *testing.T) {
	skipUnderRace(t)
	en, pt := textHUD(t, "en"), textHUD(t, "pt-BR")
	for _, backend := range goldenBackends(t) {
		t.Run(string(backend), func(t *testing.T) {
			app := core.NewApp(headless.DevicePlugin(headless.Options{Backend: backend}))
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := app.Shutdown(); err != nil {
					t.Error(err)
				}
			}()
			d := app.MustResource[gfx.Device]()
			caps := d.Caps()
			t.Log(caps.String())
			// Exercise both the shader's sRGB encoding and the hardware path.
			for _, format := range []gfx.TextureFormat{gfx.FormatRGBA8Unorm, gfx.FormatRGBA8UnormSRGB} {
				t.Run(format.String(), func(t *testing.T) {
					renderTextHUD(t, d, backend, format, en, pt)
				})
			}
		})
	}
}

func renderTextHUD(t *testing.T, d gfx.Device, backend gfx.Backend, format gfx.TextureFormat, en, pt *image.RGBA) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const w, h = 480, 270
	tex, err := d.CreateTexture(&gfx.TextureDesc{Width: w, Height: h, Format: format, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc, Tag: gfx.MemRenderTarget})
	check(err)
	defer func() { check(d.Release(tex.Resource())) }()
	surface := scaleSurface{d, gfx.SurfaceTexture{Texture: tex, Width: w, Height: h, Format: format}}
	r, err := render.New(surface, render.Config{NoBackgroundPrewarm: true, ShadowSize: 64, ResolutionScale: .75})
	check(err)
	defer func() { check(r.Close()) }()
	p := &gfx.FramePacket{
		Views:       []gfx.View{{Target: gfx.TargetSurface, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, float32(w)/h, .1), Clear: gfx.Color{A: 1}}},
		Environment: gfx.Environment{NoBloom: true, NoAO: true},
	}
	draw := func(name string, hud *image.RGBA, aa render.AntiAliasing, fade byte) {
		t.Helper()
		check(r.SetAntiAliasing(aa))
		check(r.PrewarmBuiltins(format))
		check(r.SetSurfaceHUDFade(hud, 1, fade))
		check(r.Render(p))
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		check(gfx.ReadPixels(d, tex, format, img.Pix))
		if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
			writePNG(t, filepath.Join(dir, name+"."+string(backend)+"."+format.String()+".png"), img)
		}
		checkTextHUD(t, name, img, hud, fade)
	}
	draw("m3-text-hud-en", en, render.AAOff, 0)
	draw("m3-text-hud-pt-BR", pt, render.AAFXAA, 0)
	draw("m3-text-gamma", pt, render.AAFXAA, 128)
}

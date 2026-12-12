//go:build !nullbackend

package main

import (
	"bytes"
	"image"
	"testing"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
)

// Compare every surface pixel with an independent, same-size offscreen
// render. Fractional scaling, odd offsets, a move without a resize and a
// shrink must neither filter the scene nor expose its allocation bucket.
func TestGoldenViewportPanel(t *testing.T) {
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
			const w, h = 524, 300
			const format = gfx.FormatRGBA8Unorm
			d := app.MustResource[gfx.Device]()
			tex, err := d.CreateTexture(&gfx.TextureDesc{Width: w, Height: h, Format: format, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc, Tag: gfx.MemRenderTarget})
			check(err)
			defer func() { check(d.Release(tex.Resource())) }()
			surface := scaleSurface{d, gfx.SurfaceTexture{Texture: tex, Width: w, Height: h, Format: format}}
			r, err := render.New(surface, render.Config{NoBackgroundPrewarm: true})
			check(err)
			defer func() { check(r.Close()) }()
			check(r.PrewarmBuiltins(format))
			p, err := headless.CubesScene(app, r, goldenWidth, goldenHeight)
			check(err)
			v := &p.Views[0]
			rects := []image.Rectangle{
				image.Rect(14, 10, 334, 190), // 320 by 180 logical at 1.0
				image.Rect(21, 15, 501, 285), // same at 1.5
				image.Rect(31, 21, 511, 291), // move at native 480 by 270
				image.Rect(73, 21, w, h),     // splitter, odd dimensions, flush bottom/right
			}
			var want [][]byte
			for _, rect := range rects {
				*v = testscene.View(uint32(rect.Dx()), uint32(rect.Dy()))
				check(r.Render(p))
				img := image.NewNRGBA(rect)
				check(r.ReadView(0, img.Pix))
				if rect.Dx() == goldenWidth && rect.Dy() == goldenHeight {
					// The existing cubes golden belongs to its original
					// test. Read only, including in -update runs.
					ref := readGolden(t, backend, goldenName)
					d := compareImages(ref, &image.NRGBA{Pix: img.Pix, Stride: img.Stride, Rect: ref.Rect})
					t.Logf("%v vs %s: %s", rect, goldenName, d)
					if d.differing > int(maxDiffering*float64(len(img.Pix)/4)) || d.ssim < minSSIM {
						t.Fatal(d)
					}
				}
				dst := image.NewRGBA(image.Rect(0, 0, w, h))
				for y := rect.Min.Y; y < rect.Max.Y; y++ {
					start := dst.PixOffset(rect.Min.X, y)
					copy(dst.Pix[start:start+img.Stride], img.Pix[img.PixOffset(rect.Min.X, y):])
				}
				want = append(want, dst.Pix)
			}
			got := make([]byte, w*h*4)
			for i, rect := range rects {
				*v = testscene.View(uint32(rect.Dx()), uint32(rect.Dy()))
				v.Target = gfx.TargetPanel
				v.X, v.Y = uint32(rect.Min.X), uint32(rect.Min.Y)
				check(r.Render(p))
				stats := r.Stats()
				if stats.OutputWidth != v.Width || stats.OutputHeight != v.Height || stats.InternalWidth != v.Width || stats.InternalHeight != v.Height {
					t.Fatalf("%v got %dx%d internally, %dx%d output", rect, stats.InternalWidth, stats.InternalHeight, stats.OutputWidth, stats.OutputHeight)
				}
				check(gfx.ReadPixels(d, tex, format, got))
				if !bytes.Equal(got, want[i]) {
					for j := range got {
						if got[j] != want[i][j] {
							t.Fatalf("%v mismatch at (%d,%d) channel %d got %d want %d", rect, j/4%w, j/4/w, j%4, got[j], want[i][j])
						}
					}
				}
				t.Logf("%v matches %d pixels", rect, w*h)
			}
		})
	}
}

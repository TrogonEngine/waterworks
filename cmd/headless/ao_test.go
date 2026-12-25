package main

import (
	"cmp"
	"errors"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
)

// TestAmbientOcclusionDarkensCorners renders the room golden scene (no
// probe, at half the golden size) with ambient occlusion on and with
// Environment.NoAO, and checks that where surfaces meet (the room's
// corners and edges, and the block's foot on the floor) the image is
// darker with AO on, while open stretches of wall do not change. The
// golden image covers how AO looks; this covers that it is there at all.
// GOD3_GOLDEN_OUT keeps the two images of a failure.
func TestAmbientOcclusionDarkensCorners(t *testing.T) {
	requirePixels(t)
	skipUnderRace(t)
	const aoWidth, aoHeight = 128, 72
	draw := func(noAO bool) (*image.NRGBA, mgl32.Mat4) {
		var vp mgl32.Mat4
		res, err := headless.RenderScene(headless.Options{Backend: gfx.BackendSoftware, Width: aoWidth, Height: aoHeight, Scene: "room-noprobe",
			Logger: slog.New(slog.DiscardHandler),
			Render: func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
				p.Environment.NoAO = noAO
				vp = p.Views[0].Proj.Mul4(p.Views[0].View)
				return headless.RenderSettled(r, p, img.Pix)
			}})
		if errors.Is(err, gfx.ErrNoAdapter) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		if res.Shutdown != nil {
			t.Fatal(res.Shutdown)
		}
		return res.Image, vp
	}
	on, vp := draw(false)
	off, _ := draw(true)

	// mean returns the mean luma of the 3x3 pixels around where p lands.
	mean := func(img *image.NRGBA, p mgl32.Vec3) float64 {
		c := vp.Mul4x1(p.Vec4(1))
		cx := int((c[0]/c[3] + 1) / 2 * aoWidth)
		cy := int((1 - c[1]/c[3]) / 2 * aoHeight)
		var sum float64
		for y := cy - 1; y <= cy+1; y++ {
			for x := cx - 1; x <= cx+1; x++ {
				px := img.Pix[y*img.Stride+x*4:]
				sum += 0.299*float64(px[0]) + 0.587*float64(px[1]) + 0.114*float64(px[2])
			}
		}
		return sum / 9
	}
	// The room's inside runs from -3 to 3 in x and z and 0 to 3 in y.
	corners := []struct {
		name string
		p    mgl32.Vec3
	}{
		{"back wall meets left wall", mgl32.Vec3{-3, 1.5, -3}},
		{"back wall meets right wall", mgl32.Vec3{3, 1.5, -3}},
		{"back wall meets floor", mgl32.Vec3{2.4, 0, -3}},
		{"right wall meets floor", mgl32.Vec3{3, 0, -1.5}},
		{"back wall meets roof", mgl32.Vec3{-2, 3, -3}},
		{"back-right floor corner", mgl32.Vec3{3, 0, -3}},
		{"back-left roof corner", mgl32.Vec3{-3, 3, -3}},
		{"block's foot", mgl32.Vec3{0.5, 0, -0.5}},
	}
	// Open surfaces, away from every edge: the sunlit stripe on the back
	// wall and the middle of the red wall.
	var dOpen float64
	for _, p := range []mgl32.Vec3{{0.5, 1.8, -3}, {-3, 1.6, 0.5}} {
		lOn, lOff := mean(on, p), mean(off, p)
		t.Logf("open surface at %v: %.1f with AO off, %.1f on", p, lOff, lOn)
		dOpen = max(dOpen, lOff-lOn)
	}
	for _, c := range corners {
		lOn, lOff := mean(on, c.p), mean(off, c.p)
		t.Logf("%s: %.1f with AO off, %.1f on", c.name, lOff, lOn)
		if d := lOff - lOn; d < 0.1*lOff || d < 4*dOpen+3 {
			out := cmp.Or(os.Getenv("GOD3_GOLDEN_OUT"), t.TempDir())
			writePNG(t, filepath.Join(out, "ao-on.png"), on)
			writePNG(t, filepath.Join(out, "ao-off.png"), off)
			t.Errorf("%s: luma %.1f with AO, %.1f without (open surfaces darkened by up to %.1f): not darker; images in %s",
				c.name, lOn, lOff, dOpen, out)
		}
	}
}

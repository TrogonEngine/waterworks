package main

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render"
	"github.com/trogonengine/trogon/headless"
)

// Compare two frames on the same device. The extra actor would be visible
// in front of the others if the renderer reused an occupied palette.
func renderSkinningLimit(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
	if err := headless.RenderSettled(r, p, img.Pix); err != nil {
		return err
	}
	if s := r.Stats(); s.PoseSamples != 64 || s.JointOverflows != 0 {
		return fmt.Errorf("before overflow: poses %d, overflows %d", s.PoseSamples, s.JointOverflows)
	}
	p.Frame++
	// Fill the remaining joint buffer, then give the next actor its
	// own palette just beyond the frame limit.
	p.Joints = append(p.Joints, make([]mgl32.Mat4, gfx.MaxFrameJoints-len(p.Joints))...)
	first := p.Palettes[0]
	overflow, joints := p.AddPalette(int(first.Count))
	copy(joints, p.Joints[first.First:first.First+first.Count])
	for _, inst := range p.Instances {
		if inst.Palette != 1 {
			continue
		}
		inst.Palette = overflow
		inst.Transform = mgl32.Translate3D(0, -.86, 4)
		p.Instances = append(p.Instances, inst)
	}
	if err := r.Render(p); err != nil {
		return err
	}
	after := make([]byte, len(img.Pix))
	if err := r.ReadView(0, after); err != nil {
		return err
	}
	if s := r.Stats(); s.PoseSamples != 65 || s.JointOverflows != 1 {
		return fmt.Errorf("above capacity: poses %d, overflows %d", s.PoseSamples, s.JointOverflows)
	}
	if !bytes.Equal(img.Pix, after) {
		return fmt.Errorf("overflow changed a visible character")
	}
	return nil
}

func TestSkinningLimit(t *testing.T) {
	skipUnderRace(t)
	if testing.Short() {
		t.Skip("64 animated characters on the software backend")
	}
	const tile = 48
	var reference *image.NRGBA
	for _, backend := range goldenBackends() {
		t.Run(string(backend), func(t *testing.T) {
			res := renderGolden(t, backend, goldenCase{scene: "m3-skinning-limit", width: tile * 8, height: tile * 8, render: renderSkinningLimit})
			if res == nil {
				return
			}
			img := res.Image
			if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
				writePNG(t, filepath.Join(dir, "skinning-limit."+string(backend)+".png"), img)
			}
			background := img.NRGBAAt(0, 0)
			for i := range 64 {
				x, y := tile*(i%8), tile*(i/8)
				visible := 0
				for row := y + 4; row < y+tile-4; row++ {
					for col := x + 8; col < x+tile-8; col++ {
						if img.NRGBAAt(col, row) != background {
							visible++
						}
					}
				}
				if visible < 80 {
					t.Fatalf("actor %d: only %d foreground pixels", i+1, visible)
				}
			}
			t.Log("64 visible actors, zero overflows. 65th actor omitted, one overflow, identical pixels")
			if backend == gfx.BackendSoftware {
				reference = img
				return
			}
			if reference != nil {
				diff := compareImages(reference, img)
				t.Log(diff)
				if diff.differing > int(float64(len(img.Pix)/4)*maxDiffering) || diff.ssim < minSSIM {
					t.Fatal("backends disagree", diff)
				}
			}
		})
	}
}

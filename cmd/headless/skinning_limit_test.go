package main

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
)

// The original 64-actor grid is a visual regression scene. The budget is
// now expressed in joint matrices. Put a visible extra actor at the end
// of the buffer so dropping, wrapping or truncating it changes the image.
func renderSkinningLimit(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA, capture func(string, *image.NRGBA)) error {
	if len(p.Palettes) != 64 {
		return fmt.Errorf("expected a 64-pose grid")
	}
	draw := func(label string, frame *gfx.FramePacket, target *image.NRGBA, overflows uint64) error {
		p.Frame++
		frame.Frame = p.Frame
		if err := headless.RenderSettled(r, frame, target.Pix); err != nil {
			return err
		}
		s := r.Stats()
		if s.PoseSamples != len(frame.Palettes) || s.JointOverflows != overflows {
			return fmt.Errorf("%s: poses %d, overflows %d, want %d and %d", label, s.PoseSamples, s.JointOverflows, len(frame.Palettes), overflows)
		}
		capture(label, target)
		return nil
	}
	if err := draw("actors-64", p, img, 0); err != nil {
		return err
	}
	smaller := *p
	smaller.Joints = p.Joints[:p.Palettes[63].First]
	smaller.Palettes = p.Palettes[:63]
	smaller.Instances = nil
	for _, inst := range p.Instances {
		if inst.Palette != 64 {
			smaller.Instances = append(smaller.Instances, inst)
		}
	}
	less := image.NewNRGBA(img.Rect)
	if err := draw("actors-63", &smaller, less, 0); err != nil {
		return err
	}
	if bytes.Equal(less.Pix, img.Pix) {
		return fmt.Errorf("missing 64th actor")
	}
	pal := p.Palettes[0]
	pose := p.Joints[pal.First : pal.First+pal.Count]
	var extra []byte
	for _, total := range []int{len(p.Joints) + len(pose), gfx.MaxFrameJoints - 1, gfx.MaxFrameJoints, gfx.MaxFrameJoints + 1} {
		frame := *p
		frame.Joints = p.Joints[:len(p.Joints):len(p.Joints)]
		frame.Palettes = p.Palettes[:len(p.Palettes):len(p.Palettes)]
		frame.Instances = p.Instances[:len(p.Instances):len(p.Instances)]
		for remaining := total - len(frame.Joints) - len(pose); remaining > 0; {
			_, fill := frame.AddPalette(min(remaining, gfx.MaxPaletteJoints))
			for j := range fill {
				fill[j] = mgl32.Ident4()
			}
			remaining -= len(fill)
		}
		number, joints := frame.AddPalette(len(pose))
		copy(joints, pose)
		for _, inst := range p.Instances {
			if inst.Palette != 1 {
				continue
			}
			inst.Palette = number
			inst.Transform = mgl32.Translate3D(0, -.86, 4)
			frame.Instances = append(frame.Instances, inst)
		}
		label := fmt.Sprintf("joints-%d", total)
		if number == 65 {
			label = "actors-65"
		}
		var overflow uint64
		if total > gfx.MaxFrameJoints {
			overflow = 1
		}
		got := image.NewNRGBA(img.Rect)
		if err := draw(label, &frame, got, overflow); err != nil {
			return err
		}
		switch {
		case overflow == 1:
			if !bytes.Equal(got.Pix, img.Pix) {
				return fmt.Errorf("%s: overflow changed a visible character", label)
			}
		case extra == nil:
			if bytes.Equal(got.Pix, img.Pix) {
				return fmt.Errorf("65th actor not drawn")
			}
			extra = got.Pix
		case !bytes.Equal(got.Pix, extra):
			return fmt.Errorf("%s: in-budget actor or neighbouring pose changed", label)
		}
	}
	return nil
}

func TestSkinningLimit(t *testing.T) {
	skipUnderRace(t)
	if testing.Short() {
		t.Skip("64 animated characters on the software backend")
	}
	const tile = 48
	references := map[string]*image.NRGBA{}
	for _, backend := range goldenBackends(t) {
		t.Run(string(backend), func(t *testing.T) {
			capture := func(label string, img *image.NRGBA) {
				if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
					writePNG(t, filepath.Join(dir, "skinning-"+label+"."+string(backend)+".png"), img)
				}
				if backend == gfx.BackendSoftware {
					references[label] = img
				} else if ref := references[label]; ref != nil {
					diff := compareImages(ref, img)
					t.Log(label, diff)
					if diff.differing > int(float64(len(img.Pix)/4)*maxDiffering) || diff.ssim < minSSIM {
						t.Errorf("%s: backends disagree: %s", label, diff)
					}
				}
			}
			draw := func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
				return renderSkinningLimit(r, p, img, capture)
			}
			res := renderGolden(t, backend, goldenCase{scene: "m3-skinning-limit", width: tile * 8, height: tile * 8, render: draw})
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
			t.Logf("63, 64 and 65 actors fit. %d joints fit. %d joints omitted only the final actor with one overflow", gfx.MaxFrameJoints, gfx.MaxFrameJoints+1)
		})
	}
}

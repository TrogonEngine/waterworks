package characters

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

func TestActorsShareOnlyTheirOwnPalette(t *testing.T) {
	left, right := mgl32.Translate3D(-1, 0, 0), mgl32.Translate3D(1, 0, 0)
	a := Actor{
		Binding:   assets.Binding{Joints: []uint32{1, 0}},
		skin:      []mgl32.Mat4{left, right},
		materials: make([]gfx.MaterialID, 2),
	}
	b := Actor{
		Binding:   assets.Binding{Joints: []uint32{0}},
		skin:      []mgl32.Mat4{mgl32.Ident4()},
		materials: make([]gfx.MaterialID, 1),
	}
	var p gfx.FramePacket
	draw := func() {
		p.Reset()
		a.appendSkin(&p, left)
		b.appendSkin(&p, right)
	}
	draw()
	want := []gfx.Palette{{First: 0, Count: 2}, {First: 2, Count: 1}}
	if !slices.Equal(p.Palettes, want) || !slices.Equal(p.Joints, []mgl32.Mat4{right, left, mgl32.Ident4()}) {
		t.Fatalf("palettes %v, joints %v", p.Palettes, p.Joints)
	}
	if len(p.Instances) != 3 || p.Instances[0].Palette != 1 || p.Instances[1].Palette != 1 || p.Instances[2].Palette != 2 {
		t.Fatalf("wrong palette per material: %+v", p.Instances)
	}
	if n := testing.AllocsPerRun(100, draw); n != 0 {
		t.Fatalf("reusing the packet allocated %v times per frame", n)
	}
}

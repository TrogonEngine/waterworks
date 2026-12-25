package roomview

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// The store carries 132 labels, 12 aisle numbers and 120 shelf numbers,
// drawn as the rack they belong to and without entities. Every label
// reads by luminance against its plate.
func TestStoreSigns(t *testing.T) {
	sim, err := session.New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	layout := sim.Inventory()
	var v stockView
	v.layout, v.count = layout, 12
	plates, bars := 0, 0
	want := 0
	for i := range 12 {
		v.signs[i] = rackSigns(layout, i)
		for _, n := range append([]int{i + 1}, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10) {
			for n > 0 {
				for b := segments[n%10]; b != 0; b &= b - 1 {
					want++
				}
				n /= 10
			}
		}
		for _, in := range v.signs[i] {
			switch in.Color {
			case signPlate:
				plates++
			case signInk:
				bars++
			default:
				t.Fatalf("rack %d: unexpected colour %v", i+1, in.Color)
			}
			// On the south end, in front of the rack's end face.
			if z := in.Transform[14]; z <= layout.Racks[i].Position[2]+7 || z > layout.Racks[i].Position[2]+7.05 {
				t.Fatalf("rack %d: label at z %v", i+1, z)
			}
		}
	}
	if plates != 132 || bars != want {
		t.Fatalf("%d plates and %d segments, want 132 and %d", plates, bars, want)
	}
	if lum := func(c mgl32.Vec4) float32 { return .2126*c[0] + .7152*c[1] + .0722*c[2] }; lum(signInk) < 20*lum(signPlate) {
		t.Fatal("labels lack luminance contrast")
	}
	for n, a := range session.Carriable() {
		v.focused[n] = append(rackSigns(layout, a[0]), focusBrackets(layout, a)...)
	}

	// Labels follow their rack's instance and take its mesh.
	p := &gfx.FramePacket{}
	for i := range 12 {
		p.Instances = append(p.Instances, gfx.Instance{Entity: layout.Racks[i].ID, Mesh: gfx.MeshID(7), Material: gfx.MaterialID(i + 1)})
	}
	v.insertSigns(p)
	if len(p.Instances) != 12+plates+bars {
		t.Fatalf("%d instances after inserting", len(p.Instances))
	}
	at := 12
	for rack := range 12 {
		for _, in := range p.Instances[at : at+len(v.signs[rack])] {
			if in.Entity != layout.Racks[rack].ID || in.Mesh != 7 || in.Material != gfx.MaterialID(rack+1) {
				t.Fatalf("label of rack %d drawn as %v", rack+1, in)
			}
		}
		at += len(v.signs[rack])
	}
	// Brackets appear only around the bottle within reach, whether it is
	// the sample or a decoy, and only on that bottle's rack.
	for n, a := range session.Carriable() {
		p.Instances = p.Instances[:0]
		for i := range 12 {
			p.Instances = append(p.Instances, gfx.Instance{Entity: layout.Racks[i].ID})
		}
		v.reach = n + 1
		v.insertSigns(p)
		brackets := 0
		target := layout.Bottles[a[0]][a[1]][a[2]].Position
		for _, in := range p.Instances {
			if in.Color != focusInk {
				continue
			}
			brackets++
			if in.Entity != layout.Racks[a[0]].ID {
				t.Fatalf("bottle %v: bracket drawn with rack %v", a, in.Entity)
			}
			d := (mgl32.Vec3{in.Transform[12], in.Transform[13], in.Transform[14]}).Sub(target)
			// Beside the bottle, clear of it and of its neighbours 0.184 m away.
			if dz := max(d[2], -d[2]); d.Len() > .2 || dz < .063 || dz+in.Transform[10] > .124 {
				t.Fatalf("bottle %v: bracket part %v from it", a, d)
			}
		}
		if brackets != 8 {
			t.Fatalf("bottle %v: %d bracket parts", a, brackets)
		}
	}
}

// Each board and its slate group share an outline no other board has,
// and a set board's slate bar changes height as well as colour.
func TestGalleryCuesWithoutColour(t *testing.T) {
	type outline struct {
		shape        uint8
		aspect, turn float32
	}
	seen := map[outline]int{}
	for i := range 4 {
		shape, scale, turn := emblem(i, 1)
		o := outline{uint8(shape), scale[0] / scale[1], turn.W}
		if j, dup := seen[o]; dup {
			t.Fatalf("boards %d and %d share an emblem", j+1, i+1)
		}
		seen[o] = i
	}
	off, y0 := barScale(false)
	on, y1 := barScale(true)
	if base := (y1 - on[1]) - (y0 - off[1]); on[1] < 1.5*off[1] || base > 1e-4 || base < -1e-4 {
		t.Fatalf("set bar %v at %v, unset %v at %v: the base should stay and the bar grow", on, y1, off, y0)
	}
}

package roomview

import (
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
)

// The hall's mouldings and tile joints have no behaviour, colliders or
// authored entities. Keep their rigid instances ready for the packet,
// with the same picking IDs as the original individual cube proxies.
type entryTrim struct {
	after uuid.UUID
	parts []gfx.Instance
}

func (t *entryTrim) build(last int, green, brass, steel, ink point) int {
	t.after = testscene.EntityID(last)
	t.parts = make([]gfx.Instance, 0, 67)
	box := func(pos, half, color point) {
		m := mgl32.Scale3D(half[0], half[1], half[2])
		m[12], m[13], m[14] = pos[0], pos[1], pos[2]
		t.parts = append(t.parts, gfx.Instance{Entity: testscene.EntityID(last + 1 + len(t.parts)), Transform: m, Color: color.Vec4(1)})
	}
	for _, sign := range []float32{-1, 1} {
		box(point{sign * 2.5, .52, -3.97}, point{1.5, .52, .04}, green)
		box(point{sign * 2.5, 1.06, -3.92}, point{1.5, .023, .025}, brass)
		box(point{sign * 1.05, 1.15, -3.93}, point{.075, 1.15, .13}, ink)
		box(point{sign * 3.96, .52, 0}, point{.045, .52, 4}, green)
		box(point{sign * 3.91, 1.06, 0}, point{.025, .023, 4}, brass)
		for i := range 5 {
			z := float32(i)*1.85 - 3.7
			box(point{sign * 3.87, 1.55, z}, point{.09, 1.55, .085}, steel)
		}
		for i := range 2 {
			x := sign * (2.8 + .39*float32(i))
			box(point{x, 1.55, -3.73}, point{.118, 1.55, .118}, green)
			for _, y := range []float32{.32, 1.38, 2.68} {
				box(point{x, y, -3.73}, point{.14, .055, .14}, brass)
			}
		}
	}
	box(point{0, 2.34, -3.9}, point{1.13, .1, .15}, ink)
	for i := range 15 {
		coord := float32(i)*.5 - 3.5
		box(point{coord, .001, 0}, point{.007, .001, 4}, ink)
		box(point{0, .001, coord}, point{4, .001, .007}, ink)
	}
	return len(t.parts)
}

// The adjoining pressure plate strip is the preceding instance, made of
// the same untextured cube. Resolve its current handles on each extraction
// to tolerate asynchronous uploads and device replacement. Include trim
// even from adjoining rooms for shadow, reflection and picking passes.
func (t *entryTrim) insert(p *gfx.FramePacket) {
	if len(t.parts) == 0 {
		return
	}
	for i := range p.Instances {
		src := &p.Instances[i]
		if src.Entity != t.after {
			continue
		}
		if first := &t.parts[0]; first.Mesh != src.Mesh || first.Material != src.Material || first.Submesh != src.Submesh {
			for j := range t.parts {
				t.parts[j].Mesh, t.parts[j].Material, t.parts[j].Submesh = src.Mesh, src.Material, src.Submesh
			}
		}
		p.Instances = slices.Insert(p.Instances, i+1, t.parts...)
		return
	}
}

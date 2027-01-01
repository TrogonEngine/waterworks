package roomview

import (
	"slices"
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
)

// The store's 132 labels (§16.4 room 5): an aisle number above the south
// end of each rack and a number at the south end of each of its ten
// shelves. Like the hall's trim they are rigid instances of the rack's
// cube with no entities of their own, drawn and picked as the rack. They
// read by shape and luminance, never by hue alone.
var (
	signInk   = mgl32.Vec4{.86, .84, .76, 1}
	signPlate = mgl32.Vec4{.02, .025, .025, 1}
	focusInk  = mgl32.Vec4{1.6, 1.6, 1.45, 1}
)

// Segments a to g of each digit, bit 0 for a (the top bar) clockwise to
// f, then g in the middle.
var segments = [10]uint8{0x3f, 0x06, 0x5b, 0x4f, 0x66, 0x6d, 0x7d, 0x07, 0x7f, 0x6f}

func box(centre, half point, color mgl32.Vec4) gfx.Instance {
	m := mgl32.Scale3D(half[0], half[1], half[2])
	m[12], m[13], m[14] = centre[0], centre[1], centre[2]
	return gfx.Instance{Transform: m, Color: color}
}

// numeral lays out n in seven-segment digits h high, centred on c and
// facing +z, so read from the store's south cross aisle.
func numeral(out []gfx.Instance, n int, c point, h float32, color mgl32.Vec4) []gfx.Instance {
	text := strconv.Itoa(n)
	w, t := .55*h, .16*h
	step := w * 1.9
	x0 := c[0] - step*float32(len(text)-1)/2
	for k, r := range text {
		bits := segments[r-'0']
		x := x0 + step*float32(k)
		bars := [7][2]point{
			{{0, h / 2, 0}, {w / 2, t / 2, .004}}, {{w / 2, h / 4, 0}, {t / 2, h / 4, .004}},
			{{w / 2, -h / 4, 0}, {t / 2, h / 4, .004}}, {{0, -h / 2, 0}, {w / 2, t / 2, .004}},
			{{-w / 2, -h / 4, 0}, {t / 2, h / 4, .004}}, {{-w / 2, h / 4, 0}, {t / 2, h / 4, .004}},
			{{0, 0, 0}, {w / 2, t / 2, .004}},
		}
		for s, bar := range bars {
			if bits&(1<<s) != 0 {
				out = append(out, box(point{x, c[1], c[2]}.Add(bar[0]), bar[1], color))
			}
		}
	}
	return out
}

// rackSigns are rack i's aisle number and shelf numbers, on the rack's
// south end at the store's z of −27.4.
func rackSigns(layout *rooms.Stock, i int) []gfx.Instance {
	r := layout.Racks[i].Position
	end := r[2] + 7
	var out []gfx.Instance
	top := r[1] + 2.4
	out = append(out, box(point{r[0], top + .26, end + .01}, point{.34, .24, .008}, signPlate))
	out = numeral(out, i+1, point{r[0], top + .26, end + .022}, .3, signInk)
	for j, s := range layout.Shelves[i] {
		p := s.Position
		out = append(out, box(point{p[0], p[1] + .14, end + .01}, point{.105, .075, .006}, signPlate))
		out = numeral(out, j+1, point{p[0], p[1] + .14, end + .02}, .1, signInk)
	}
	return out
}

// focusBrackets frame a carriable bottle while it can be picked up: four corner
// brackets in the gaps beside it, from the shelf to above its cap, so its
// outline differs from its neighbours' besides its glow.
func focusBrackets(layout *rooms.Stock, a [3]int) []gfx.Instance {
	b := layout.Bottles[a[0]][a[1]][a[2]].Position
	const gap, low, high, arm, half = .094, -.108, .14, .015, .0045
	var out []gfx.Instance
	for _, dz := range []float32{-1, 1} {
		for _, y := range []float32{low, high} {
			dy := float32(1)
			if y > 0 {
				dy = -1
			}
			corner := point{b[0], b[1] + y, b[2] + dz*gap}
			out = append(out,
				box(corner.Add(point{0, dy * .035, 0}), point{half, .035, half}, focusInk),
				box(corner.Sub(point{0, 0, dz * arm}), point{half, half, arm}, focusInk))
		}
	}
	return out
}

// insertSigns appends the labels of every loaded rack, taking the mesh
// and picking ID of the rack's own instance. The packet keeps its order
// from frame to frame, so each rack's place is remembered.
func (v *stockView) insertSigns(p *gfx.FramePacket) {
	if v.count == 0 || v.layout == nil {
		return
	}
	n := len(p.Instances)
	for i := range v.count {
		id := v.layout.Racks[i].ID
		k := v.signAt[i]
		if k >= n || p.Instances[k].Entity != id {
			k = slices.IndexFunc(p.Instances[:n], func(in gfx.Instance) bool { return in.Entity == id })
			if k < 0 {
				continue
			}
			v.signAt[i] = k
		}
		src := p.Instances[k]
		parts := v.signs[i]
		if n := v.reach - 1; n >= 0 && session.Carriable()[n][0] == i {
			parts = v.focused[n]
		}
		first := len(p.Instances)
		p.Instances = append(p.Instances, parts...)
		for j := first; j < len(p.Instances); j++ {
			in := &p.Instances[j]
			in.Entity, in.Mesh, in.Material, in.Submesh = id, src.Mesh, src.Material, src.Submesh
		}
	}
}

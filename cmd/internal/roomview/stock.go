package roomview

import (
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
)

// The carried item belongs to the level, not to a dispensable rack.
// Activate at most one rack at the safe point following each frame.
type stockView struct {
	enabled, queued bool
	doors           [2]world.Entity
	carried         world.Entity
	count           int
	racks           [12][]world.Entity
	// Labels for each rack, built once from the layout (signs.go), and
	// with brackets around each carriable bottle for while it can be taken.
	layout  *rooms.Stock
	signs   [12][]gfx.Instance
	signAt  [12]int // each rack's instance in the last packet
	focused [6][]gfx.Instance
	sample  uuid.UUID // the mesh of the bottle the Keeper carries
	reach   int       // 1 + the index in session.Carriable() within reach, or 0
}

func (c *View) Streaming(sim *session.Session) bool {
	if c.maps.near(sim.Position()) && !c.maps.art.ready {
		return true
	}
	if c.sluiceQueued || c.hub.needed(sim) != c.hub.active || c.yardChanged(sim) || c.depotChanged(sim) || len(sim.Blocks()) != c.baseBlocks+len(c.sluice) {
		return true
	}
	v := &c.stock
	if !v.enabled || sim.Inventory() == nil {
		return false
	}
	x := sim.Position()[0]
	return v.queued || x > 11 && v.count < len(v.racks) || x < 10 && v.count > 0
}

func (c *View) Stream(w *core.World, sim *session.Session, fail func(error)) {
	if c.sluiceQueued {
		return
	}
	if c.hub.needed(sim) != c.hub.active || c.yardChanged(sim) || c.depotChanged(sim) || len(sim.Blocks()) != c.baseBlocks+len(c.sluice) {
		c.sluiceQueued = true
		if err := w.Post(func() {
			c.sluiceQueued = false
			st, ok := world.StoreOf(w)
			if !ok {
				return
			}
			if err := c.syncPumps(st, c.hub.needed(sim)); err != nil {
				fail(err)
				return
			}
			if err := c.syncDepot(st, sim); err != nil {
				fail(err)
				return
			}
			if err := c.syncYard(st, sim); err != nil {
				fail(err)
				return
			}
			if err := c.syncSluice(st, sim.Blocks()); err != nil {
				fail(err)
			}
		}); err != nil {
			c.sluiceQueued = false
			fail(err)
		}
		return
	}
	v := &c.stock
	if v.queued || !c.Streaming(sim) {
		return
	}
	x := sim.Position()[0]
	v.queued = true
	if err := w.Post(func() {
		v.queued = false
		st, ok := world.StoreOf(w)
		if !ok {
			return
		}
		if err := v.step(st, sim.Inventory(), x); err != nil {
			fail(err)
		}
	}); err != nil {
		v.queued = false
		fail(err)
	}
}
func (v *stockView) step(st world.Store, layout *rooms.Stock, x float32) error {
	if x < 10 && v.count > 0 {
		i := v.count - 1
		for _, e := range v.racks[i] {
			if err := st.Destroy(e); err != nil {
				return err
			}
		}
		v.racks[i] = v.racks[i][:0]
		v.count--
		return nil
	}
	if x <= 11 || v.count == 12 {
		return nil
	}
	i := v.count
	if v.layout != layout {
		v.layout, v.signs = layout, [12][]gfx.Instance{}
		for n, a := range session.Carriable() {
			v.focused[n] = append(rackSigns(layout, a[0]), focusBrackets(layout, a)...)
		}
	}
	if v.signs[i] == nil {
		v.signs[i] = rackSigns(layout, i)
	}
	var err error
	add := func(item rooms.Item, offset, scale point, shape testscene.Shape, color mgl32.Vec4) {
		if err != nil {
			return
		}
		var e world.Entity
		e, err = st.Spawn(item.ID)
		if err != nil {
			return
		}
		v.racks[i] = append(v.racks[i], e)
		var raw any
		raw, err = st.Add(e, world.TransformComponentID)
		if err != nil {
			return
		}
		tr := world.IdentityTransform()
		tr.Position, tr.Scale = item.Position.Add(offset), scale
		*raw.(*world.Transform) = tr
		raw, err = st.Add(e, gfx.MeshInstanceComponentID)
		if err != nil {
			return
		}
		*raw.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: testscene.MeshGUID(shape).UUID(), Color: color}
	}
	add(layout.Racks[i], point{0, 1.2, 0}, point{.13, 1.2, 7}, testscene.ShapeCube, mgl32.Vec4{.032, .14, .16, 1})
	for j := range layout.Bottles[i] {
		add(layout.Shelves[i][j], point{}, point{.13, .027, 7}, testscene.ShapeCube, mgl32.Vec4{.32, .42, .41, 1})
	}
	// Spawn along the rack first and up it second. Instances keep spawn
	// order within a mesh, and a shadow map sees a stretch of the aisle,
	// so its casters of each shape are one run per rack instead of one
	// per shelf.
	for k := range layout.Bottles[i][0] {
		for j := range layout.Bottles[i] {
			a := [3]int{i, j, k}
			add(layout.Bottles[i][j][k], point{}, bottleScale(), bottleShape(a), bottleTint(layout, a))
		}
	}
	if err != nil {
		for _, e := range v.racks[i] {
			_ = st.Destroy(e)
		}
		v.racks[i] = v.racks[i][:0]
		return err
	}
	v.count++
	return nil
}
func bottleScale() point { return point{.068, .115, .068} }

// bottleLook picks a shape and one of six glass colours for the bottle at
// [aisle][shelf][bottle], scattered so neighbours rarely match. The sample
// and its five decoys share the sample's look, so only the address tells
// them apart.
func bottleLook(a [3]int) (shape, colour int) {
	for _, c := range session.Carriable() {
		if a == c {
			a = session.Carriable()[0]
			break
		}
	}
	h := uint32(a[0]*1009+a[1]*101+a[2]) * 2654435761
	h ^= h >> 15
	h *= 2246822519
	h ^= h >> 13
	return int(h % 3), int(h / 3 % 6)
}

// bottleShape is the mesh of the bottle at a ([testscene.BottleShapes]).
func bottleShape(a [3]int) testscene.Shape {
	shape, _ := bottleLook(a)
	return testscene.BottleShapes()[shape]
}

// bottleTint is the glass colour of the bottle at [aisle][shelf][bottle]:
// opaque brown or green glass in three shades each, so bottles draw in
// the opaque pass. A tint authored in the scene wins.
func bottleTint(layout *rooms.Stock, a [3]int) mgl32.Vec4 {
	if c := layout.Tint[a[0]][a[1]][a[2]]; c != (mgl32.Vec4{1, 1, 1, 1}) {
		return c
	}
	_, colour := bottleLook(a)
	return [6]mgl32.Vec4{
		{.36, .17, .06, 1}, {.48, .26, .09, 1}, {.26, .12, .05, 1}, // amber, honey, umber
		{.11, .30, .13, 1}, {.18, .40, .17, 1}, {.08, .22, .11, 1}, // bottle, leaf, forest
	}[colour]
}

// glow is the faint highlight of a bottle that can be taken.
func glow(c mgl32.Vec4) mgl32.Vec4 {
	return mgl32.Vec4{c[0]*1.6 + .05, c[1]*1.6 + .35, c[2]*1.6 + .2, c[3]}
}
func (v *stockView) pose(ctx *core.SystemCtx, st world.Store, sim *session.Session, hand point) {
	tr := world.Write[world.Transform](ctx, st)
	meshes := world.Write[gfx.MeshInstance](ctx, st)
	for i, e := range v.doors {
		if st.Alive(e) {
			tr.Get(e).Position = sim.SealPosition(i)
		}
	}
	h := sim.Hall().Store
	carried := tr.Get(v.carried)
	carried.Scale = point{}
	layout := sim.Inventory()
	v.reach = 0
	if layout == nil {
		return
	}
	v.reach = sim.Reachable() + 1
	all := session.Carriable()
	if v.sample == (uuid.UUID{}) {
		v.sample = testscene.MeshGUID(bottleShape(all[0])).UUID() // hashes a name
	}
	meshes.Get(v.carried).Mesh = v.sample
	if n := sim.Carried(); n >= 0 {
		carried.Position = hand
		carried.Scale = bottleScale()
		meshes.Get(v.carried).Color = bottleTint(layout, all[n])
	} else if h.Analysed {
		carried.Position = session.AnalyserPosition()
		carried.Scale = bottleScale()
		meshes.Get(v.carried).Color = bottleTint(layout, all[0])
	}
	// Taken, rejected and analysed bottles leave their place on the shelf.
	for n, a := range all {
		e, ok := st.Lookup(sim.CarriableID(n))
		if !ok {
			continue
		}
		size := point{}
		if sim.Shelved(n) {
			size = bottleScale()
		}
		tr.Get(e).Scale = size
		tint := bottleTint(layout, a)
		if n+1 == v.reach {
			tint = glow(tint)
		}
		meshes.Get(e).Color = tint
	}
}

// BottleBounds is a store bottle's box in its own space: the envelope the
// three shapes share ([testscene.BottleShapes]) at the size the store
// draws them.
func BottleBounds() (lo, hi [3]float32) {
	s := bottleScale()
	return [3]float32{-.92 * s[0], -s[1], -.92 * s[2]}, [3]float32{.92 * s[0], s[1], .92 * s[2]}
}

// LocalBounds boxes a store bottle for viewport.describe
// (headless.Options.LocalBounds). A bottle names no mesh: the store view
// gives it one of the bottle shapes, so it gets [BottleBounds]. It
// answers ok false for every other entity.
func LocalBounds(s world.Store, e world.Entity) (lo, hi [3]float32, ok bool) {
	if mi, found := s.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance); found && mi.Mesh == (uuid.UUID{}) {
		if n, found := s.Get(e, world.NameComponentID).(*world.Name); found && strings.HasPrefix(n.Text.String(), "bottle ") {
			lo, hi = BottleBounds()
			return lo, hi, true
		}
	}
	return lo, hi, false
}

package roomview

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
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
}

func (c *View) Streaming(sim *session.Session) bool {
	if c.maps.near(sim.Position()) && !c.maps.art.ready {
		return true
	}
	if c.sluiceQueued || c.hub.needed(sim) != c.hub.active || len(sim.Blocks()) != c.baseBlocks+len(c.sluice) {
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
	if c.hub.needed(sim) != c.hub.active || len(sim.Blocks()) != c.baseBlocks+len(c.sluice) {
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
	var err error
	add := func(item rooms.Item, offset, scale point, color mgl32.Vec4) {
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
		shape := testscene.ShapeCube
		if scale == bottleScale() {
			shape = testscene.ShapeBottle
		}
		*raw.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: testscene.MeshGUID(shape).UUID(), Color: color}
	}
	add(layout.Racks[i], point{0, 1.2, 0}, point{.13, 1.2, 7}, mgl32.Vec4{.032, .14, .16, 1})
	for j, row := range layout.Bottles[i] {
		add(layout.Shelves[i][j], point{}, point{.13, .027, 7}, mgl32.Vec4{.32, .42, .41, 1})
		for k, item := range row {
			tint := mgl32.Vec4{.14, .51, .57, 1}
			if k%5 == 0 {
				tint = mgl32.Vec4{.14, .39, .44, 1}
			}
			if i == 6 && j == 2 && k == 46 {
				tint = mgl32.Vec4{.1, 2, .65, 1}
			}
			if c := layout.Tint[i][j][k]; c != (mgl32.Vec4{1, 1, 1, 1}) {
				tint = c
			}
			add(item, point{}, bottleScale(), tint)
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
func (v *stockView) pose(ctx *core.SystemCtx, st world.Store, sim *session.Session, hand point) {
	tr := world.Write[world.Transform](ctx, st)
	for i, e := range v.doors {
		if st.Alive(e) {
			tr.Get(e).Position = sim.SealPosition(i)
		}
	}
	h := sim.Hall().Store
	carried := tr.Get(v.carried)
	carried.Scale = point{}
	if sim.Inventory() == nil {
		return
	}
	picked := h.Carry == sim.SampleID()
	if picked {
		carried.Position = hand
		carried.Scale = bottleScale()
	} else if h.Analysed {
		carried.Position = session.AnalyserPosition()
		carried.Scale = bottleScale()
	}
	if e, ok := st.Lookup(sim.SampleID()); ok {
		size := bottleScale()
		if picked || h.Analysed {
			size = point{}
		}
		tr.Get(e).Scale = size
	}
}

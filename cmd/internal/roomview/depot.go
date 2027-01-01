package roomview

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/animation"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	particles "github.com/trogonengine/trogon/effects"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/game/session"
)

// depotView draws room 7: a status lamp and a flag over each bay, the
// main switch, the crank and the desk lights. The tenders themselves are
// skinned actors appended each frame.
type depotView struct {
	enabled     bool
	lamps, flag [session.DepotTenders]world.Entity
	lever       world.Entity
	crank       world.Entity
	clips       map[string]uint16
	tenders     int // skinned tenders drawn in the latest packet
}

func (d *depotView) build(spawn func(point, point, core.ComponentID) (world.Entity, any), mesh func(testscene.Shape, point, point, point) world.Entity, st world.Store) {
	one := point{1, 1, 1}
	light := func(pos point, l gfx.SceneLight) world.Entity {
		e, v := spawn(pos, one, gfx.SceneLightComponentID)
		if v != nil {
			*v.(*gfx.SceneLight) = l
		}
		return e
	}
	ink, brass := point{.022, .055, .061}, point{.86, .43, .09}
	for i := range session.DepotTenders {
		bay := session.BayPosition(i)
		top := bay.Add(point{0, 2.35, -.5})
		mesh(testscene.ShapeCube, top.Add(point{0, 0, -.02}), point{.16, .16, .05}, ink)
		// The flag lies flat over a dormant bay and stands up when its
		// tender wakes, so the state reads without the lamp's colour.
		d.flag[i] = mesh(testscene.ShapeCube, top.Add(point{0, 0, .07}), point{.11, .03, .02}, brass)
		d.lamps[i] = light(top.Add(point{0, -.25, .25}), gfx.SceneLight{Color: point{1, .08, .04}, Range: 1.6, Intensity: 2})
		// A charging cable from the ceiling to the bay's socket.
		mesh(testscene.ShapeCube, bay.Add(point{.42, 3.6, -.5}), point{.015, 2.35, .015}, ink)
	}
	for i := range 8 {
		light(point{-1 + float32(i%4)*7.5, .9, -52 - float32(i/4)*8}, gfx.SceneLight{Color: point{.86, .92, 1}, Range: 9, Intensity: 5})
	}
	for _, x := range []float32{8.6, 11.4} {
		spot := light(point{x, .9, -63.6}, gfx.SceneLight{Type: 1, Range: 7, Color: point{1, .9, .7}, Intensity: 16, Inner: .45, Outer: .9, Shadows: true})
		if tr, ok := st.Get(spot, world.TransformComponentID).(*world.Transform); ok {
			tr.Rotation = mgl32.QuatRotate(-1.25, point{1, 0, 0})
		}
	}
	sw := session.SwitchPosition()
	mesh(testscene.ShapeCube, sw.Add(point{0, -.05, -.12}), point{.22, .2, .06}, ink)
	d.lever = mesh(testscene.ShapeCube, sw, point{.05, .2, .05}, brass)
	d.crank = mesh(testscene.ShapeCube, session.ForemanStand(), point{.04, .04, .22}, brass)
	d.enabled = true
}

func (d *depotView) pose(ctx *core.SystemCtx, st world.Store, sim *session.Session, hand point, face mgl32.Quat) {
	dep := sim.Depot()
	tr := world.Write[world.Transform](ctx, st)
	lights := world.Write[gfx.SceneLight](ctx, st)
	meshes := world.Write[gfx.MeshInstance](ctx, st)
	for i, t := range dep.Tenders {
		l := lights.Get(d.lamps[i])
		flag := tr.Get(d.flag[i])
		if t.State == session.TenderDormant {
			l.Color = point{1, .08, .04}
			flag.Rotation = mgl32.QuatIdent()
			meshes.Get(d.flag[i]).Color = mgl32.Vec4{.5, .25, .06, 1}
		} else {
			l.Color = point{.15, 1, .3}
			flag.Rotation = mgl32.QuatRotate(math.Pi/2, point{0, 0, 1})
			meshes.Get(d.flag[i]).Color = mgl32.Vec4{.86, .43, .09, 1}
		}
	}
	// The lever swings down as the switch is held and stays down.
	turn := float32(dep.Hold) / session.SwitchHold
	if dep.Thrown() {
		turn = 1
	}
	lever := tr.Get(d.lever)
	lever.Rotation = mgl32.QuatRotate(-turn*1.3, point{1, 0, 0})
	lever.Position = session.SwitchPosition().Add(lever.Rotation.Rotate(point{0, .15, 0}))
	crank := tr.Get(d.crank)
	if dep.Crank {
		crank.Position, crank.Rotation = hand, face
	} else {
		f := dep.Foreman
		q := mgl32.QuatRotate(f.Yaw, point{0, 1, 0})
		crank.Position, crank.Rotation = f.Pos.Add(q.Rotate(point{.32, .8, -.25})), q
	}
}

// append draws every tender in view with the clip its state plays.
func (d *depotView) append(p *gfx.FramePacket, a *actors, sim *session.Session, cull bool) {
	d.tenders = 0
	if !d.enabled || a.tender == nil {
		return
	}
	if d.clips == nil {
		d.clips = map[string]uint16{}
		for i, c := range a.tender.Rig.Clips {
			d.clips[c.Name] = uint16(i)
		}
	}
	dep := sim.Depot()
	tick := sim.SimulationTick()
	moving := sim.ForemanMoving()
	for i, t := range dep.Tenders {
		pos := sim.DepotTenderPosition(i)
		if cull && !visible(p.Views, pos.Add(point{0, .6, 0}), 1) {
			continue
		}
		yaw := float32(math.Pi)
		if i == 0 {
			yaw = dep.Foreman.Yaw
		}
		name, at := "dormant", (tick+uint64(i)*7)%60
		switch {
		case t.State == session.TenderWaking:
			name, at = "wake", uint64(t.Ticks)
		case i == 0 && dep.Foreman.Give > 0 && dep.Foreman.Give < session.GiveTicks:
			name, at = "give", uint64(dep.Foreman.Give)
		case i == 0 && moving && t.State == session.TenderAwake:
			name, at = "walk", tick%44
		case t.State == session.TenderAwake:
			name, at = "awake_idle", uint64(t.Ticks)
		}
		clip, ok := d.clips[name]
		if !ok {
			continue
		}
		model := mgl32.HomogRotate3DY(yaw)
		model.SetCol(3, pos.Vec4(1))
		a.tender.Append(p, anim.Clock{Started: true, Current: clip, Time: at * anim.One}, model)
		d.tenders++
	}
}

// Tenders reports the depot's skinned tenders in the latest packet.
func (v *View) Tenders() int { return v.depot.tenders }

func appendVents(p *gfx.FramePacket, t uint64) {
	for i, o := range [...]point{{2, -4.5, -53.1}, {18, -4.5, -53.1}, {2, -4.5, -58.1}, {18, -4.5, -58.1}} {
		e := particles.Emitter{ID: uint32(20 + i), Count: 300, Lifetime: 121, Origin: o, Velocity: point{0, 1.4, 0}, Jitter: point{.18, .25, .18}, Acceleration: point{.05, .2, 0}, Start: [2]float32{.05, .06}, End: [2]float32{.4, .35}, Color: [4]float32{.8, .86, .92, .07}}
		e.Append(p, t, 0)
	}
}

func (c *View) depotHandles() []*world.Entity {
	d := &c.depot
	h := make([]*world.Entity, 0, 2*len(d.lamps)+2)
	for i := range d.lamps {
		h = append(h, &d.lamps[i], &d.flag[i])
	}
	return append(h, &d.lever, &d.crank)
}

// The depot is presented only where it can be seen (session.DepotVisible):
// from the depot and the pump hall. Elsewhere its lights and casters would
// fill the shadow maps of neighbouring rooms through their walls.
func (c *View) depotNeeded(sim *session.Session) bool {
	return len(c.depotParts.parts) == 0 || session.DepotVisible(sim.Position())
}

func (c *View) depotChanged(sim *session.Session) bool {
	return c.depot.enabled && c.depotNeeded(sim) != c.depotParts.active
}

func (c *View) syncDepot(st world.Store, sim *session.Session) error {
	if !c.depot.enabled {
		return nil
	}
	return sync(st, &c.depotParts, c.depotHandles(), c.depotNeeded(sim))
}

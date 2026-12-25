package roomview

import (
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	particles "github.com/trogonengine/trogon/effects"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
)

// yardView draws room 8: the sculpted ground, the basin's water, the
// sluice wheel's spokes and the lamp posts' lights. The rocks are drawn
// with their chain of levels of detail where their blocks stand.
type yardView struct {
	enabled bool
	ground  world.Entity
	water   world.Entity
	spokes  [4]world.Entity
	marker  world.Entity
	// casters are the ground's and the rocks' entities. Beyond room 1
	// they draw with noCast, the default material out of shadow maps:
	// under room 2's roof the yard shades nothing, and its wide ground
	// would otherwise fill the sun's cascades there.
	casters  map[uuid.UUID]bool
	noCast   gfx.MaterialID
	renderer gfx.Renderer
}

func (y *yardView) addCaster(id uuid.UUID) {
	if y.casters == nil {
		y.casters = map[uuid.UUID]bool{}
	}
	y.casters[id] = true
}

// yardCasts reports whether the yard's ground and rocks can shade what is
// seen from feet: from the yard and the entry hall, open to it on the
// south.
func yardCasts(feet point) bool {
	return session.InYard(feet) || feet[2] > -4.2
}

// withholdCasters keeps the ground and rocks out of the packet's shadow
// maps. The material is made the first time the yard is drawn, so its
// pipelines are built before the Keeper leaves the entry hall.
func (y *yardView) withholdCasters(p *gfx.FramePacket, r gfx.Renderer, feet point) error {
	if y.noCast == 0 {
		id, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "yard.nocast", NoCastShadows: true,
			Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: .6}})
		if err != nil {
			return err
		}
		y.noCast, y.renderer = id, r
	}
	if yardCasts(feet) {
		return nil
	}
	for i := range p.Instances {
		if in := &p.Instances[i]; in.Material == 0 && y.casters[in.Entity] {
			in.Material = y.noCast
		}
	}
	return nil
}

func (y *yardView) close() {
	if y.noCast != 0 && y.renderer != nil {
		_ = y.renderer.DestroyMaterial(y.noCast)
	}
	y.noCast, y.renderer = 0, nil
}

// yardShadowDistance is the sun's cascade reach in the yard.
const yardShadowDistance = 60

var (
	yardGroundMesh = uuid.MustParse(rooms.YardGroundGUID)
	yardRockMesh   = uuid.MustParse(rooms.YardRockGUID)
)

func (y *yardView) build(spawn func(point, point, core.ComponentID) (world.Entity, any), mesh func(testscene.Shape, point, point, point) world.Entity) {
	ground, raw := spawn(point{}, point{1, 1, 1}, gfx.MeshInstanceComponentID)
	if raw != nil {
		*raw.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: yardGroundMesh, Color: mgl32.Vec4{.16, .24, .1, 1}}
	}
	y.ground = ground
	// The water is a slab over the basin; pose sets its height.
	cx, cz := float32(rooms.BasinMinX+rooms.BasinMaxX)/2, float32(rooms.BasinMinZ+rooms.BasinMaxZ)/2
	y.water = mesh(testscene.ShapeCube, point{cx, session.RiseFrom, cz}, point{(rooms.BasinMaxX - rooms.BasinMinX) / 2, .02, (rooms.BasinMaxZ - rooms.BasinMinZ) / 2}, point{.08, .3, .42})
	hub := rooms.WheelPosition()
	for i := range y.spokes {
		y.spokes[i] = mesh(testscene.ShapeCube, hub.Add(point{-.18, 0, 0}), point{.03, .62, .04}, point{.86, .43, .09})
	}
	// A white bar on one spoke shows the wheel turning without colour.
	y.marker = mesh(testscene.ShapeCube, hub.Add(point{-.2, .5, 0}), point{.035, .09, .05}, point{.9, .9, .86})
	one := point{1, 1, 1}
	for _, l := range rooms.YardLamps() {
		e, v := spawn(point{l[0], rooms.YardHeight(l[0], l[1]) + 3.1, l[1]}, one, gfx.SceneLightComponentID)
		if v != nil {
			*v.(*gfx.SceneLight) = gfx.SceneLight{Color: point{1, .78, .5}, Range: 9, Intensity: 6}
		}
		_ = e
		mesh(testscene.ShapeSphere, point{l[0], rooms.YardHeight(l[0], l[1]) + 3.25, l[1]}, point{.16, .16, .16}, point{1, .85, .6})
	}
	y.enabled = true
}

// wheelTurn is the wheel's angle: a turn and a half over the hold, then a
// slow turn while the water rises.
func wheelTurn(h session.Yard) float32 {
	if !h.Turned() {
		return float32(h.Hold) / session.WheelHold * 3 * math.Pi
	}
	return 3*math.Pi + float32(min(h.Finale, session.RiseTicks))/session.RiseTicks*2*math.Pi
}

func (y *yardView) pose(ctx *core.SystemCtx, st world.Store, sim *session.Session) {
	h := sim.Hall().Yard
	tr := world.Write[world.Transform](ctx, st)
	tr.Get(y.water).Position[1] = h.Water()
	hub := rooms.WheelPosition()
	turn := wheelTurn(h)
	for i, e := range y.spokes {
		q := mgl32.QuatRotate(turn+float32(i)*math.Pi/4, point{1, 0, 0})
		t := tr.Get(e)
		t.Rotation, t.Position = q, hub.Add(point{-.18, 0, 0})
	}
	q := mgl32.QuatRotate(turn, point{1, 0, 0})
	m := tr.Get(y.marker)
	m.Rotation, m.Position = q, hub.Add(point{-.2, 0, 0}).Add(q.Rotate(point{0, .5, 0}))
}

// appendSpray draws the sluice's outflow into the basin while the water
// rises.
func appendSpray(p *gfx.FramePacket, s *session.Session) {
	h := s.Hall().Yard
	if !h.Turned() || h.Full() {
		return
	}
	t := s.SimulationTick()
	for i, z := range [...]float32{21.2, 22.8} {
		e := particles.Emitter{ID: uint32(30 + i), Count: 220, Lifetime: 61, Origin: point{8.2, .2, z}, Spread: point{.04, .05, .35}, Velocity: point{1.6, .4, 0}, Jitter: point{.25, .2, .12}, Acceleration: point{0, -9.8, 0}, Start: [2]float32{.03, .05}, End: [2]float32{.06, .14}, Color: [4]float32{.7, .88, 1, .55}}
		e.Append(p, t, 0)
	}
}

func (c *View) yardHandles() []*world.Entity {
	y := &c.yard
	return []*world.Entity{&y.ground, &y.water, &y.spokes[0], &y.spokes[1], &y.spokes[2], &y.spokes[3], &y.marker}
}

// The yard is presented only from its visibility set: the yard, the entry
// hall and room 2 (session.YardVisible).
func (c *View) yardNeeded(sim *session.Session) bool {
	return len(c.yardParts.parts) == 0 || session.YardVisible(sim.Position())
}

func (c *View) yardChanged(sim *session.Session) bool {
	return c.yard.enabled && c.yardNeeded(sim) != c.yardParts.active
}

func (c *View) syncYard(st world.Store, sim *session.Session) error {
	if !c.yard.enabled {
		return nil
	}
	return sync(st, &c.yardParts, c.yardHandles(), c.yardNeeded(sim))
}

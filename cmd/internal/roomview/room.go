// Package roomview renders the same Waterworks actors and sets in the game and Play-in-Editor.
package roomview

import (
	"errors"
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi/layout"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
)

type View struct {
	entry             entryProbe
	trim              entryTrim
	hub               pumpView
	glass             []gfx.Billboard
	baseBlocks        int
	lampBase          int
	sluiceLights      []world.Entity
	sluice            []world.Entity
	sluiceQueued      bool
	maps              mapView
	actors            actors
	stock             stockView
	gallery           gallery
	depot             depotView
	yard              yardView
	yardParts         pumpView
	cam               world.Entity
	door, lever, fuse world.Entity
	mapGate           world.Entity
	pumps, rotors     [3]world.Entity
	lamps, indicator  [2]world.Entity

	lamp world.Entity
}

type point = mgl32.Vec3

// The entry-hall greybox uses the same block transforms as collision.
// The trim and character meshes are presentation-only.
func (c *View) Build(st world.Store, blocks []session.Block) error {
	return c.build(st, blocks, false)
}

func (c *View) BuildSession(st world.Store, sim *session.Session) error {
	if err := c.build(st, sim.ResidentBlocks(), sim.StreamsSluice()); err != nil {
		return err
	}
	// The bake includes bounce from the permanent entry lamp. Restore its
	// direct light too, without opening any deferred room. Play instead
	// calls Build and ApplyLights on its potentially edited snapshots.
	if err := c.applyLights(st, [][]byte{rooms.Level()}); err != nil {
		return err
	}
	if err := c.depot.sync(st, sim); err != nil {
		return err
	}
	if err := c.syncYard(st, sim); err != nil {
		return err
	}
	return c.syncPumps(st, c.hub.needed(sim))
}

func (c *View) build(st world.Store, blocks []session.Block, deferred bool) error {
	c.baseBlocks = len(blocks)
	n := 0
	inHub, inYard, inDepot := false, false, false
	var err error
	spawn := func(pos, scale point, id core.ComponentID) (world.Entity, any) {
		var e world.Entity
		if err != nil {
			return e, nil
		}
		n++
		e, err = st.Spawn(testscene.EntityID(n))
		if err != nil {
			return e, nil
		}
		var comp any
		comp, err = st.Add(e, world.TransformComponentID)
		if err != nil {
			return e, nil
		}
		tr := world.IdentityTransform()
		tr.Position, tr.Scale = pos, scale
		*comp.(*world.Transform) = tr
		if deferred && inHub {
			c.hub.live = append(c.hub.live, e)
		}
		if inDepot {
			c.depot.parts.live = append(c.depot.parts.live, e)
		}
		if inYard {
			// Every view can drop the yard where it cannot be seen.
			c.yardParts.live = append(c.yardParts.live, e)
		}
		comp, err = st.Add(e, id)
		return e, comp
	}
	one := point{1, 1, 1}
	camera, raw := spawn(point{}, one, gfx.CameraComponentID)
	if err != nil {
		return err
	}
	c.cam = camera
	*raw.(*gfx.Camera) = gfx.Camera{FovY: 1.04, Near: .05, Clear: mgl32.Vec4{.025, .09, .115, 1}}
	sun, raw := spawn(point{}, one, gfx.SunComponentID)
	if err != nil {
		return err
	}
	st.Get(sun, world.TransformComponentID).(*world.Transform).Rotation, *raw.(*gfx.Sun) = layout.Sun()
	mesh := func(shape testscene.Shape, pos, half, color point) world.Entity {
		e, raw := spawn(pos, half, gfx.MeshInstanceComponentID)
		if err == nil {
			*raw.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: testscene.MeshGUID(shape).UUID(), Color: mgl32.Vec4{color[0], color[1], color[2], 1}}
		}
		return e
	}
	box := func(p, h, color point) { mesh(testscene.ShapeCube, p, h, color) }
	green, cream, brass := layout.Green(), layout.Stone(), point{.86, .43, .09}
	steel, ink := layout.Trim(), point{.022, .055, .061}
	var windows []session.Block
	foundDoor, hasDepot, hasYard := false, false, false
	for _, b := range blocks {
		c.maps.sheet(b)
		color := cream
		switch b.Name {
		case "great map":
			c.maps.plan = b.Center
			color = ink
		case "pump plan", "valley plan", "map floor":
			color = steel
		case "lectern":
			c.maps.book = b.Center
			color = green
		case "north gate", "mezzanine gate":
			color = green
		case "slate lamp":
			c.gallery.lamp = b.Center
			color = brass
		case "floor":
			color = steel
		case "crate", "door north", "pump 0", "pump 1", "pump 2":
			color = green
		}
		if i := b.BoardIndex(); i >= 0 {
			c.gallery.board[i] = b
			color = ink
		}
		if b.Name == "slate" || b.Name == "gallery floor" || b.Name == "depot floor" {
			color = steel
		}
		if strings.HasPrefix(b.Name, "bay row ") || b.Name == "desk platform" || strings.HasPrefix(b.Name, "desk step") {
			color = green
		}
		if b.Name == "control desk" || strings.HasPrefix(b.Name, "steam vent") {
			color = ink
		}
		hasDepot = hasDepot || b.Name == "depot floor"
		hasYard = hasYard || b.Name == "sluice wheel"
		switch {
		case strings.HasPrefix(b.Name, "basin wall"), strings.HasPrefix(b.Name, "lamp post"):
			color = steel
		case strings.HasPrefix(b.Name, "fence"), strings.HasPrefix(b.Name, "south gate"), b.Name == "sluice wheel", b.Name == "wheel pillar":
			color = green
		case strings.HasPrefix(b.Name, "rock "):
			// A boulder: the rock mesh with its levels of detail, scaled
			// to its block.
			inYard = true
			e, raw := spawn(b.Center, b.Size, gfx.MeshInstanceComponentID)
			inYard = false
			if err != nil {
				return err
			}
			*raw.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: yardRockMesh, Color: mgl32.Vec4{.3, .28, .25, 1}}
			st.Get(e, world.TransformComponentID).(*world.Transform).Rotation = b.Rotation
			continue
		}
		if b.Name == "rack" {
			continue
		}
		if b.Seal() >= 0 {
			color = steel
		}
		if b.IsGalleryGate() {
			color = green
		}
		if layout.ClerestoryWall(b) {
			windows = append(windows, b)
			b = layout.LowerWall(b)
		}
		inHub, inYard = deferred && b.InPumpHall(), b.InYard()
		e := mesh(testscene.ShapeCube, b.Center, b.Size.Mul(.5), color)
		if err != nil {
			return err
		}
		inHub, inYard = false, false
		if b.IsMapGate() {
			c.mapGate = e
		}
		if b.IsNorthGate() {
			c.maps.enabled = true
			c.maps.door = e
		}
		if i := b.Seal(); i >= 0 {
			c.stock.doors[i] = e
			c.stock.enabled = true
		}
		if b.IsGalleryGate() {
			c.gallery.door = e
			c.gallery.enabled = true
		}
		if b.IsDoor() {
			c.door = e
			foundDoor = true
		}
		st.Get(e, world.TransformComponentID).(*world.Transform).Rotation = b.Rotation
	}
	if c.gallery.enabled {
		if err := c.gallery.build(st, spawn, mesh); err != nil {
			return err
		}
		if err != nil {
			return err
		}
	}
	if c.maps.enabled {
		inHub = true
		c.maps.buildValves(st, mesh)
		inHub = false
		c.maps.build(st, spawn, mesh)
		if err != nil {
			return err
		}
	}
	if !foundDoor {
		return errors.New("missing entry door")
	}
	if err := c.entry.build(st.ID(c.door)); err != nil {
		return err
	}
	if c.stock.enabled {
		for i := range 32 {
			pos := point{18.2 + float32(i%6)*4, .08, -28.4 - float32(i/6)*3}
			if i >= 30 {
				pos = point{28.2, .08, -27 - float32(i-30)*14.8}
			}
			e, raw := spawn(pos, one, gfx.SceneLightComponentID)
			if err != nil {
				return err
			}
			l := gfx.SceneLight{Color: point{.62, .81, 1}, Range: 5.5, Intensity: 6}
			if i >= 30 {
				l.Type = 1
				l.Shadows = true
				l.Inner = .42
				l.Outer = .85
				l.Intensity = 18
				st.Get(e, world.TransformComponentID).(*world.Transform).Rotation = mgl32.QuatRotate(-1.57, point{1, 0, 0})
			}
			*raw.(*gfx.SceneLight) = l
		}
		c.stock.carried = mesh(testscene.ShapeBottle, point{}, point{}, point{.1, 1, .6})
		inHub = true
		box(session.AnalyserPosition().Add(point{0, 0, -.13}), point{.32, .23, .11}, brass)
	}
	inHub = false
	c.fuse = mesh(testscene.ShapeCube, session.FusePosition(), point{.095, .16, .095}, point{1, .56, .03})
	inHub = true
	box(session.SocketPosition().Add(point{0, 0, -.14}), point{.24, .26, .12}, ink)
	for i := range 3 {
		x := float32(i-1) * 6
		box(point{x, -1.25, -32.78}, point{.88, .86, .16}, ink)
		c.rotors[i] = mesh(testscene.ShapeCube, point{x, -1.25, -32.56}, point{.71, .075, .07}, brass)
		box(point{x, -1.25, -32.46}, point{.17, .17, .07}, cream)
		lamp, raw := spawn(point{x, -.65, -31}, one, gfx.SceneLightComponentID)
		if err != nil {
			return err
		}
		*raw.(*gfx.SceneLight) = gfx.SceneLight{Color: point{.45, .98, .86}, Range: 8}
		c.pumps[i] = lamp
	}
	inHub = false
	c.lampBase = n
	n += 2 * sluiceLampCount
	if !deferred {
		if err := c.addSluiceLights(st); err != nil {
			return err
		}
	}
	box(point{3.9, 1.2, -1}, point{.09, .38, .28}, ink)
	c.lever = mesh(testscene.ShapeCube, point{3.68, 1.2, -1}, point{.29, .058, .075}, brass)
	box(point{0, 2.62, -3.86}, point{.34, .26, .06}, ink)
	for i, sign := range []float32{-1, 1} {
		c.indicator[i] = mesh(testscene.ShapeCube, point{0, 2.62, -3.77}, point{.15, .032, .025}, brass)
		box(point{sign * 3.88, 2.4, -2.5}, point{.11, .16, .21}, brass)
		lamp, raw := spawn(point{sign * 3.8, 2.4, -2.5}, one, gfx.SceneLightComponentID)
		if err != nil {
			return err
		}
		*raw.(*gfx.SceneLight) = gfx.SceneLight{Color: point{1, .58, .24}, Range: 4}
		c.lamps[i] = lamp
		box(point{sign * .96, .004, -2.9}, point{.026, .003, .8}, brass)
		box(point{0, .004, -2.9 + sign*.78}, point{1, .003, .022}, brass)
	}
	// Keep the same IDs for every piece of trim and the following props.
	n += c.trim.build(n, green, brass, steel, ink)
	light, raw := spawn(point{}, one, gfx.SceneLightComponentID)
	if err != nil {
		return err
	}
	*raw.(*gfx.SceneLight) = gfx.SceneLight{Color: point{1, .68, .3}, Intensity: 2.5, Range: 4}
	c.lamp = light
	inHub = true
	c.glass = c.glass[:0]
	for _, b := range windows {
		layout.Clerestory(b, func(pos, half point, trim bool) {
			color := cream
			if trim {
				color = steel
			}
			e := mesh(testscene.ShapeCube, pos, half, color)
			if err == nil {
				st.Get(e, world.TransformComponentID).(*world.Transform).Rotation = b.Rotation
			}
		}, c.pane)
		if err != nil {
			return err
		}
	}
	if len(windows) == 2 {
		// Close the former roof slot and the step above the lower sluice
		// ceiling. Daylight now enters through the six glazed bays.
		layout.Roof(func(pos, half point) { box(pos, half, cream) })
		if err != nil {
			return err
		}
	}
	if hasDepot {
		// Last, so every earlier presentation entity keeps its ID.
		inHub = false
		inDepot = true
		c.depot.build(spawn, mesh, st)
		inDepot = false
		if err != nil {
			return err
		}
		if err := remember(st, &c.depot.parts, c.depot.handles()); err != nil {
			return err
		}
		// The crank can leave the depot with the Keeper.
		c.depot.crank = mesh(testscene.ShapeCube, session.ForemanStand(), point{.04, .04, .22}, brass)
		if err != nil {
			return err
		}
	}
	if hasYard {
		inYard = true
		c.yard.build(spawn, mesh)
		inYard = false
		if err != nil {
			return err
		}
		if err := remember(st, &c.yardParts, c.yardHandles()); err != nil {
			return err
		}
	}
	return c.rememberPumps(st)
}

// Pose updates presentation only, after the last simulation tick.
func (c *View) Pose(ctx *core.SystemCtx, st world.Store, sim *session.Session, feet, npc, eye point, rot mgl32.Quat) {
	transforms := world.Write[world.Transform](ctx, st)
	transforms.Get(c.door).Position = sim.DoorPosition()
	if c.mapGate != (world.Entity{}) {
		transforms.Get(c.mapGate).Position = sim.MapDoor()
	}
	if c.gallery.enabled {
		c.gallery.pose(ctx, st, sim)
	}
	if c.maps.enabled && c.hub.active {
		c.maps.pose(ctx, st, sim)
	}
	hall := sim.Hall()
	transforms.Get(c.lever).Rotation = mgl32.QuatRotate(.65-float32(hall.Lever)*.0325, point{0, 0, 1})
	lights := world.Write[gfx.SceneLight](ctx, st)
	meshes := world.Write[gfx.MeshInstance](ctx, st)
	intensity := float32(0)
	if hall.Powered {
		intensity = 6
	}
	for i, lamp := range c.lamps {
		bar := transforms.Get(c.indicator[i])
		meshes.Get(c.indicator[i]).Color = doorSignal(bar, i, hall.Powered, sim.LoadingIndicator(), sim.SimulationTick())
		lights.Get(lamp).Intensity = intensity
	}
	if c.hub.active {
		for i, lamp := range c.pumps {
			power := float32(.75)
			if hall.Pumps {
				power = 12
				transforms.Get(c.rotors[i]).Rotation = mgl32.QuatRotate(float32(sim.SimulationTick()%120)*.05235988, point{0, 0, 1})
			}
			lights.Get(lamp).Intensity = power
		}
	}
	cam := transforms.Get(c.cam)
	cam.Position, cam.Rotation = eye, rot
	yaw, _ := sim.Angles()
	face := mgl32.QuatRotate(-yaw, mgl32.Vec3{0, 1, 0})
	hand := handPosition(feet, face, sim.KeeperHand(ctx.Time().Alpha))
	if c.stock.enabled {
		c.stock.pose(ctx, st, sim, hand)
	}
	if c.depot.enabled {
		c.depot.pose(ctx, st, sim, hand, face)
	}
	if c.yard.enabled && c.yardParts.active {
		c.yard.pose(ctx, st, sim)
	}
	fuse := transforms.Get(c.fuse)
	poseFuse(fuse, hall, hand, face)
	fuse.Scale = point{.095, .16, .095}
	if !sim.FuseResident() {
		fuse.Scale = point{}
	}

	transforms.Get(c.lamp).Position = npc.Add(point{.46, .8, -.33})
	c.actors.feet, c.actors.npc, c.actors.face = feet, npc, face
	c.actors.closeUp = eye.Sub(feet.Add(point{0, 1.6, 0})).Len() < 1.05
}

func handPosition(feet point, face mgl32.Quat, joint mgl32.Mat4) point {
	return feet.Add(face.Rotate(joint.Col(3).Vec3()))
}

func poseFuse(fuse *world.Transform, hall session.Hall, hand point, face mgl32.Quat) {
	switch {
	case hall.Carrying:
		fuse.Position = hand
		fuse.Rotation = face
	case hall.Pumps:
		fuse.Position = session.SocketPosition()
		fuse.Rotation = mgl32.QuatIdent()
	default:
		fuse.Position = session.FusePosition()
		if hall.Dropped != (point{}) {
			fuse.Position = hall.Dropped
		}
		fuse.Rotation = mgl32.QuatIdent()
	}

}

// Reuse the two bars over the opening. Their silhouettes distinguish
// locked, powered and waiting even without colour or a visible HUD.
func doorSignal(bar *world.Transform, index int, powered, waiting bool, tick uint64) mgl32.Vec4 {
	sign := float32(index*2 - 1)
	bar.Position = point{0, 2.62, -3.77}
	if waiting {
		phase := float64(tick%60) * 2 * math.Pi / 60
		bar.Position[0] = sign * .105
		bar.Position[1] += sign * .065 * float32(math.Cos(phase))
		bar.Rotation = mgl32.QuatRotate(math.Pi/2, point{0, 0, 1})
		return mgl32.Vec4{1, .65, .05, 1}
	}
	bar.Rotation = mgl32.QuatRotate(.78*sign, point{0, 0, 1})
	if powered {
		bar.Position[1] -= .09 * sign
		return mgl32.Vec4{.15, 1, .31, 1}
	}
	return mgl32.Vec4{1, .06, .01, 1}
}

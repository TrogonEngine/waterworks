package roomview

import (
	"github.com/go-gl/mathgl/mgl32"
	"math"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/testscene"
	"github.com/trogonengine/waterworks/game/session"
)

type gallery struct {
	enabled   bool
	lamp      point
	lampLight world.Entity
	door      world.Entity
	board     [4]session.Block
	bulb      [4][48]world.Entity
	dial, bar [4]world.Entity
}

func facing(i int) mgl32.Quat { return mgl32.QuatRotate(float32(i)*math.Pi/2, point{0, 1, 0}) }

func (g *gallery) build(st world.Store, spawn func(point, point, core.ComponentID) (world.Entity, any), mesh func(testscene.Shape, point, point, point) world.Entity) error {
	one := point{1, 1, 1}
	light := func(pos point, l gfx.SceneLight) world.Entity {
		e, v := spawn(pos, one, gfx.SceneLightComponentID)
		if v != nil {
			*v.(*gfx.SceneLight) = l
		}
		return e
	}
	for i, b := range g.board {
		q := facing(i)
		place := func(v point) point { return b.Center.Add(q.Rotate(v)) }
		for j := range g.bulb[i] {
			pos := place(point{(float32(j%8) - 3.5) * .69, (float32(j/8)-2.5)*.29 + .22, .32})
			e := mesh(testscene.ShapeSphere, pos, point{.102, .102, .102}, point{.08, .09, .09})
			raw, err := st.Add(e, gfx.SceneLightComponentID)
			if err != nil {
				return err
			}
			*raw.(*gfx.SceneLight) = gfx.SceneLight{Color: point{1, .53, .13}, Range: .6}
			g.bulb[i][j] = e
		}
		mesh(testscene.ShapeSphere, place(point{0, -.9, .28}), point{.25, .25, .10}, point{.06, .28, .27})
		g.dial[i] = mesh(testscene.ShapeCube, place(point{0, -.9, .42}), point{.145, .042, .048}, point{1, .68, .19})
		spot := light(place(point{0, 1.9, 1.85}), gfx.SceneLight{Type: 1, Range: 5, Color: point{1, .85, .63}, Intensity: 14, Inner: .5, Outer: 1.05, Shadows: true})
		if tr, ok := st.Get(spot, world.TransformComponentID).(*world.Transform); ok {
			tr.Rotation = q.Mul(mgl32.QuatRotate(-.86, point{1, 0, 0}))
		}
		x := -21.1 + float32(i)*.6
		for k := range session.Pattern(i) {
			mesh(testscene.ShapeCube, point{x, -3.77 + float32(k)*.22, -34.15}, point{.16, .055, .04}, point{1, .69, .22})
		}
		g.bar[i] = mesh(testscene.ShapeCube, point{x, -4.08, -34.15}, point{.2, .066, .04}, point{.12, .18, .18})
	}
	for i := range 16 {
		light(point{-26.2 + float32(i%4)*4, -.85, -38.9 + float32(i/4)*3}, gfx.SceneLight{Color: point{.53, .85, .96}, Range: 5, Intensity: 4})
	}
	g.lampLight = light(g.lamp.Add(point{0, -.1, 0}), gfx.SceneLight{Color: point{1, .65, .23}, Range: 7, Intensity: 10, Shadows: true})
	return nil
}
func (g *gallery) pose(ctx *core.SystemCtx, st world.Store, sim *session.Session) {
	tr := world.Write[world.Transform](ctx, st)
	if st.Alive(g.door) {
		tr.Get(g.door).Position = sim.GalleryDoor()
	}
	lights := world.Write[gfx.SceneLight](ctx, st)
	meshes := world.Write[gfx.MeshInstance](ctx, st)
	h := sim.Hall().Gallery
	for i, row := range g.bulb {
		for j, e := range row {
			power := float32(0)
			tint := mgl32.Vec4{.08, .09, .09, 1}
			if j%8 < h.Columns[i] {
				power = .12
				tint = mgl32.Vec4{4, 1.55, .15, 1}
			}
			lights.Get(e).Intensity = power
			meshes.Get(e).Color = tint
		}
		dial := tr.Get(g.dial[i])
		dial.Rotation = facing(i).Mul(mgl32.QuatRotate(float32(1-h.Dial[i])*math.Pi/2, point{0, 0, 1}))
		dial.Position = g.board[i].Center.Add(facing(i).Rotate(point{0, -.9, .42})).Add(dial.Rotation.Rotate(point{.13, 0, 0}))
		tint := mgl32.Vec4{.12, .18, .18, 1}
		if h.Dial[i] == session.Pattern(i) {
			tint = mgl32.Vec4{.12, 2, .85, 1}
		}
		meshes.Get(g.bar[i]).Color = tint
	}
}

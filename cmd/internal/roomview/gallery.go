package roomview

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/game/session"
)

var errNoTransform = errors.New("roomview: gallery mark has no transform")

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

// Each board and its group of slate marks share an emblem that differs in
// outline (round, square, diamond, bar), so they pair up without colour.
func emblem(i int, size float32) (testscene.Shape, point, mgl32.Quat) {
	switch i {
	case 0:
		return testscene.ShapeSphere, point{size, size, size * .4}, mgl32.QuatIdent()
	case 1:
		return testscene.ShapeCube, point{size * .8, size * .8, size * .3}, mgl32.QuatIdent()
	case 2:
		return testscene.ShapeCube, point{size * .7, size * .7, size * .3}, mgl32.QuatRotate(math.Pi/4, point{0, 0, 1})
	}
	return testscene.ShapeCube, point{size * 1.3, size * .35, size * .3}, mgl32.QuatIdent()
}

// The slate's bar under a group of marks rises to twice its height when
// its board is set, besides turning green.
func barScale(set bool) (point, float32) {
	if set {
		return point{.2, .13, .04}, -4.016
	}
	return point{.2, .066, .04}, -4.08
}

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
		size, y := barScale(false)
		g.bar[i] = mesh(testscene.ShapeCube, point{x, y, -34.15}, size, point{.12, .18, .18})
		ink := point{.86, .84, .76}
		shape, scale, turn := emblem(i, .12)
		if err := g.mark(st, mesh(shape, place(point{0, 1.3, .3}), scale, ink), q.Mul(turn)); err != nil {
			return err
		}
		shape, scale, turn = emblem(i, .075)
		if err := g.mark(st, mesh(shape, point{x, -3.02, -34.15}, scale, ink), turn); err != nil {
			return err
		}
	}
	for i := range 16 {
		light(point{-26.2 + float32(i%4)*4, -.85, -38.9 + float32(i/4)*3}, gfx.SceneLight{Color: point{.53, .85, .96}, Range: 5, Intensity: 4})
	}
	g.lampLight = light(g.lamp.Add(point{0, -.1, 0}), gfx.SceneLight{Color: point{1, .65, .23}, Range: 7, Intensity: 10, Shadows: true})
	return nil
}
func (g *gallery) mark(st world.Store, e world.Entity, turn mgl32.Quat) error {
	tr, ok := st.Get(e, world.TransformComponentID).(*world.Transform)
	if !ok {
		return errNoTransform
	}
	tr.Rotation = turn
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
		set := h.Dial[i] == session.Pattern(i)
		tint := mgl32.Vec4{.12, .18, .18, 1}
		if set {
			tint = mgl32.Vec4{.12, 2, .85, 1}
		}
		meshes.Get(g.bar[i]).Color = tint
		bar := tr.Get(g.bar[i])
		bar.Scale, bar.Position[1] = barScale(set)
	}
}

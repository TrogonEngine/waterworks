package roomview

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/render/testscene"
	"github.com/trogonengine/waterworks/game/session"
)

type mapView struct {
	art        mapTextures
	sheets     [4]mgl32.Mat4
	enabled    bool
	door       world.Entity
	needle     [3]world.Entity
	plan, book point
}

func turnPart(st world.Store, e world.Entity, q mgl32.Quat) {
	if tr, ok := st.Get(e, world.TransformComponentID).(*world.Transform); ok {
		tr.Rotation = q
	}
}

func (m *mapView) buildValves(st world.Store, mesh func(testscene.Shape, point, point, point) world.Entity) {
	cube := testscene.ShapeCube
	gold, ink := point{1, .54, .05}, point{.015, .042, .058}
	z := point{0, 0, 1}
	glyph := func(i int, p point, r float32, q mgl32.Quat) {
		shape := cube
		if i == 0 {
			shape = testscene.ShapeSphere
		}
		if i == 2 {
			q = q.Mul(mgl32.QuatRotate(math.Pi/4, z))
			r *= .8
		}
		color := [3]point{{.04, .55, 1}, {.08, .88, .35}, gold}[i]
		turnPart(st, mesh(shape, p, point{r, r, .035}, color), q)
	}
	for i := range 3 {
		pos := session.ValvePosition(i)
		mesh(testscene.ShapeSphere, pos, point{.43, .43, .08}, ink)
		glyph(i, pos.Add(point{0, 0, -.09}), .29, mgl32.QuatIdent())
		m.needle[i] = mesh(cube, pos.Add(point{0, .64, -.01}), point{.24, .034, .04}, gold)
	}
}

func (m *mapView) build(st world.Store, spawn func(point, point, core.ComponentID) (world.Entity, any), mesh func(testscene.Shape, point, point, point) world.Entity) {
	cube := testscene.ShapeCube
	gold, paper := point{1, .54, .05}, point{.97, .89, .64}
	z := point{0, 0, 1}
	for _, sign := range []float32{-1, 1} {
		mesh(cube, m.plan.Add(point{0, sign * 2.2, .085}), point{4.7, .055, .025}, gold)
		page := mesh(cube, m.book.Add(point{.234 * sign, .64, 0}), point{.235, .035, .31}, paper)
		turnPart(st, page, mgl32.QuatRotate(.16*sign, z))
	}
	for i, target := range []point{m.plan.Add(point{-2, 0, 0}), m.plan.Add(point{2, 0, 0}), {-16.54, 1.5, -56.4}, {-4.66, 1.5, -56.4}} {
		pos := point{-10.6, 4, -56.4}
		if i < 2 {
			pos[0] = target[0]
			pos[2] -= 2
		}
		e, raw := spawn(pos, point{1, 1, 1}, gfx.SceneLightComponentID)
		if raw != nil {
			*raw.(*gfx.SceneLight) = gfx.SceneLight{Type: 1, Range: 9, Intensity: 25, Color: point{1, .93, .81}, Inner: .55, Outer: 1.1, Shadows: true}
			turnPart(st, e, mgl32.QuatBetweenVectors(point{0, 0, -1}, target.Sub(pos).Normalize()))
		}
	}
}

func (m *mapView) pose(ctx *core.SystemCtx, st world.Store, s *session.Session) {
	tr := world.Write[world.Transform](ctx, st)
	tr.Get(m.door).Position = s.NorthDoor()
	v := s.Hall().Valves
	for j, i := range session.ValveOrder() {
		angle := float32(-.85)
		if j < v.Progress {
			angle = .85
		}
		if v.Reset > 0 {
			angle += float32(math.Sin(float64(v.Reset)*.3)) * float32(v.Reset) / 90
		}
		tr.Get(m.needle[i]).Rotation = mgl32.QuatRotate(angle, point{0, 0, 1})
	}
}

// Package layout shares Waterworks' static presentation geometry and light
// placements between roomview and the offline irradiance bake. The simulation
// still uses the intact solid blocks, including the glazed walls.
package layout

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/session"
)

type point = mgl32.Vec3

func Stone() point { return point{.77, .72, .56} }
func Trim() point  { return point{.21, .32, .33} }
func Green() point { return point{.028, .21, .175} }

func Sun() (mgl32.Quat, gfx.Sun) {
	return mgl32.QuatBetweenVectors(point{0, 0, -1}, point{-.5, -1, -.6}.Normalize()),
		gfx.Sun{Color: point{1, .93, .82}, Ambient: .46, Shadows: true, ShadowDistance: 28}
}

const SluiceLampCount = 6

func SluiceLamp(i int) (point, gfx.SceneLight) {
	return point{float32(i%2*2-1) * 2.6, 2.3 - float32(i)*.69, -6 - float32(i)*3.2},
		gfx.SceneLight{Color: point{1, .64, .32}, Range: 5, Intensity: 8}
}

func ClerestoryWall(b session.Block) bool {
	return b.InPumpHall() && (b.ID == uuid.MustParse("010f92c3-5b1a-568b-8a55-78c7551cd91b") || b.ID == uuid.MustParse("711181f1-c22e-5c94-be0b-dc96bf1f41c9"))
}

// LowerWall keeps the opaque wall below the three windows.
func LowerWall(b session.Block) session.Block {
	b.Center = b.Center.Sub(b.Rotation.Rotate(point{0, b.Size[1] * 5 / 36, 0}))
	b.Size[1] *= 13.0 / 18
	return b
}

// Clerestory emits opaque boxes at world positions with local half extents
// (use b.Rotation) and optional transparent panes with world-space axes.
func Clerestory(b session.Block, box func(pos, half point, trim bool), glass func(pos, right, up point, half mgl32.Vec2)) {
	right := b.Rotation.Rotate(point{1, 0, 0})
	up := b.Rotation.Rotate(point{0, 1, 0})
	w, h, d := b.Size[0], b.Size[1], b.Size[2]
	pitch := w / 3
	half := h / 9
	center := b.Center.Add(up.Mul(h / 3))
	box(center.Add(up.Mul(1.25*half)), point{w / 2, half / 4, d / 2}, false)
	for i := range 4 {
		x := (float32(i) - 1.5) * pitch
		width := pitch / 24
		if i == 0 || i == 3 {
			width /= 2
			if i == 0 {
				x += width
			} else {
				x -= width
			}
		}
		box(center.Add(right.Mul(x)), point{width, half, d * .6}, true)
	}
	if glass != nil {
		for i := range 3 {
			glass(center.Add(right.Mul(float32(i-1)*pitch)), right, up, mgl32.Vec2{pitch / 2, half})
		}
	}
}

// Roof closes the original roof slot and the step above the sluice.
func Roof(box func(pos, half point)) {
	box(point{0, 4.6, -34.4}, point{2, .1, 10})
	box(point{0, 4, -24.3}, point{3, .5, .1})
}

package roomview

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// Draw only the translucent panes here. Bake and presentation share the
// opaque geometry and window openings in roomgi/layout.
func (c *View) pane(pos, right, up point, half mgl32.Vec2) {
	c.glass = append(c.glass, gfx.Billboard{
		Position: pos, Center: pos, Right: right, Up: up, HalfSize: half,
		Color: mgl32.Vec4{.06, .36, .39, .36}, Emitter: 9 + uint32(len(c.glass)), Layer: 1,
	})
}

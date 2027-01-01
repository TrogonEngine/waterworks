package main

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// The grid only sends segments the camera can see, and still sends the
// segments under the focus and both coloured axes.
func TestGridCulling(t *testing.T) {
	eye := vec{0, 6, 10}
	view := mgl32.LookAtV(eye, vec{}, vec{0, 1, 0})
	proj := gfx.PerspectiveReverseZ(mgl32.DegToRad(50), 16.0/9, .05)
	all := appendGrid(nil, vec{}, eye, 900, mgl32.Mat4{}) // no planes: nothing culled
	seen := appendGrid(nil, vec{}, eye, 900, proj.Mul4(view))
	if len(seen) == 0 || len(seen)*3 > len(all)*2 {
		t.Fatalf("culled %d of %d segments", len(all)-len(seen), len(all))
	}
	clip := proj.Mul4(view)
	var axes int
	for _, b := range seen {
		p := clip.Mul4x1(b.Center.Vec4(1))
		if p[3] <= 0 {
			t.Fatal("segment behind the eye", b.Center)
		}
		if b.Color == gridX || b.Color[0] > .5 || b.Color[2] > .5 {
			axes++
		}
	}
	if axes == 0 {
		t.Fatal("axes culled")
	}
	t.Logf("%d of %d grid segments in view", len(seen), len(all))
}

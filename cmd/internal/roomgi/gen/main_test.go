package main

import (
	"testing"

	"github.com/trogonengine/trogon/plugins/assets/bake/gi"
	"github.com/trogonengine/trogon/testscene"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi/layout"
	"github.com/trogonengine/waterworks/game/session"
)

// TestRoomLighting exercises each principal light source in isolation.
// The complete byte comparison is go run ./gen -check in the parent directory.
func TestRoomLighting(t *testing.T) {
	s, err := waterworks()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Lights) != 7 || s.Lights[0].Position != [3]float32{-3, 1.2, 2.5} {
		t.Fatalf("missing entry or sluice light: %v", s.Lights)
	}
	t.Logf("%d triangles, %d stationary point lights", len(s.Triangles), len(s.Lights))
	for i, g := range grids {
		baked := roomgi.Volume(i + 1)
		if baked.Min != g.min || baked.Max != g.max || baked.Res != g.res {
			t.Fatalf("stale grid for room %d", i+1)
		}
		scene := *s
		scene.Sky = gi.Sky{}
		switch i {
		case 0:
			scene.Sun = gi.Sun{}
			scene.Lights = s.Lights[:1]
		case 1:
			scene.Sun = gi.Sun{}
			scene.Lights = s.Lights[1:]
		case 2:
			// The roof is closed. Only the six high windows admit
			// sunlight to the hall floor.
			scene.Lights = nil
		}
		v, err := gi.Bake(&scene, g.min, g.max, [3]int{4, 3, 5}, gi.Options{Samples: 128, Bounces: 1})
		if err != nil {
			t.Fatal(err)
		}
		var peak float32
		for _, sh := range v.SH {
			peak = max(peak, sh[0][0])
		}
		t.Logf("room %d one-bounce peak c0.red %.6f", i+1, peak)
		if peak <= .001 {
			t.Fatalf("room %d has no bounced light", i+1)
		}
	}
}

// Verify the clerestory admits real direct sunlight to the pump floor.
// Close the two original solid blocks for the control bake.
func TestClerestoryBounce(t *testing.T) {
	s, err := waterworks()
	if err != nil {
		t.Fatal(err)
	}
	s.Lights = nil
	s.Sky = gi.Sky{}
	probe := func() float32 {
		v, err := gi.Bake(s, point{-10, -3.6, -42}, point{10, -3.6, -26}, [3]int{9, 1, 7}, gi.Options{Samples: 256, Bounces: 1})
		if err != nil {
			t.Fatal(err)
		}
		var red float32
		for _, sh := range v.SH {
			red += sh[0][0]
		}
		return red / float32(len(v.SH))
	}
	open := probe()
	blocks, err := session.LevelBlocks()
	if err != nil {
		t.Fatal(err)
	}
	cube := testscene.CubeMesh()
	for _, b := range blocks {
		if layout.ClerestoryWall(b) {
			box(s, cube, b.Center, b.Size.Mul(.5), b.Rotation, layout.Stone())
		}
	}
	closed := probe()
	t.Logf("single-bounce floor mean c0.red: glazed %.6f, opaque %.6f", open, closed)
	if open <= closed+.001 {
		t.Fatal("no daylight through the six windows")
	}
}

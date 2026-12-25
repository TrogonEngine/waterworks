package roomview

import (
	"testing"

	"github.com/trogonengine/trogon/core/contracts/world"
)

func TestDoorSignalSilhouettes(t *testing.T) {
	var bars [2]world.Transform
	pose := func(powered, waiting bool, tick uint64) {
		for i := range bars {
			doorSignal(&bars[i], i, powered, waiting, tick)
		}
	}
	pose(false, false, 0)
	locked := bars
	if bars[0].Position != bars[1].Position || bars[0].Rotation == bars[1].Rotation {
		t.Fatal("missing cross")
	}
	pose(true, false, 1)
	powered := bars
	if bars[0].Position[1] <= bars[1].Position[1] || bars[0].Rotation == bars[1].Rotation {
		t.Fatal("missing chevron")
	}
	pose(true, true, 30)
	waiting := bars
	for tick := uint64(30); tick < 90; tick++ {
		pose(true, true, tick)
		if bars[0].Position[0] >= bars[1].Position[0] || bars[0].Rotation != bars[1].Rotation {
			t.Fatal("missing parallel bars", tick)
		}
		for _, b := range bars {
			axis := b.Rotation.Rotate(point{1, 0, 0})
			y := b.Position[1]
			if axis[1] < .999 || y-.15 < 2.62-.26 || y+.15 > 2.62+.26 {
				t.Fatal(tick, b)
			}
		}
	}
	pose(true, true, 60)
	if bars[0].Position[1] >= bars[1].Position[1] || waiting[0].Position[1] <= waiting[1].Position[1] {
		t.Fatal("no alternating movement")
	}
	pose(true, true, 90)
	if bars != waiting {
		t.Fatal("drift")
	}
	pose(true, false, 91)
	if bars != powered {
		t.Fatal("load completion left a stale bar")
	}
	pose(true, true, 92)
	pose(false, false, 0)
	if bars != locked {
		t.Fatal("reset left a stale bar")
	}
}

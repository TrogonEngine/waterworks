package session

import (
	"math"
	"testing"

	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/settings"
)

func yardSession(t *testing.T, start string) (*Session, depotPilot) {
	t.Helper()
	s, err := New(7, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.PlaceKeeper(start); err != nil {
		t.Fatal(err)
	}
	return s, depotPilot{t, s}
}

// The Keeper stands on the sculpted ground mesh, not on a box: across the
// yard the feet follow the height field, humps included.
func TestYardGroundMesh(t *testing.T) {
	s, p := yardSession(t, "gate")
	if !s.YardLoaded() {
		t.Fatal("no yard")
	}
	for range 30 {
		p.step(Frame{})
	}
	worst := float32(0)
	for _, w := range rooms.PerimeterWalk() {
		for range 2000 {
			pos := s.Position()
			dx, dz := float64(w[0]-pos[0]), float64(w[1]-pos[2])
			dist := math.Hypot(dx, dz)
			if dist <= .1 {
				break
			}
			sn, cs := math.Sincos(float64(s.yaw))
			p.step(Frame{Right: float32((cs*dx + sn*dz) / dist), Forward: float32((sn*dx - cs*dz) / dist)})
			pos = s.Position()
			if s.OnFloor() {
				worst = max(worst, float32(math.Abs(float64(pos[1]-rooms.YardGround(pos[0], pos[2])))))
			}
		}
	}
	t.Logf("perimeter done at %v, tick %d, worst ground error %.3f m", s.Position(), s.Tick(), worst)
	if worst > .08 {
		t.Fatalf("feet strayed %.3f m from the ground", worst)
	}
}

// The yard's visibility set: the yard, the entry hall and room 2, whose
// landing and stairs look up through the hall's north door; not the hub.
func TestYardVisibilitySet(t *testing.T) {
	for _, c := range []struct {
		feet [3]float32
		want bool
	}{
		{[3]float32{0, 0, 42.4}, true}, {[3]float32{6.45, 0, 22}, true}, {[3]float32{-17, 0, 7}, true},
		{[3]float32{0, 0, 3.2}, true}, {[3]float32{0, 0, -3.9}, true}, {[3]float32{0, 0, -5.6}, true},
		{[3]float32{-1.2, -4.5, -20.5}, true}, {[3]float32{0, -4.5, -31.6}, false},
		{[3]float32{28.2, -3.3, -32.7}, false}, {[3]float32{10, -4.5, -60}, false},
	} {
		if got := YardVisible(c.feet); got != c.want {
			t.Errorf("YardVisible(%v) = %v", c.feet, got)
		}
	}
}

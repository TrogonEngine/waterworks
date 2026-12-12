package session

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/waterworks/game/settings"
)

// Where the Keeper stands decides which bottle an interaction takes, so
// no spot in the store may reach two of the six carriable bottles. Each
// area must also be large enough to stand in.
func TestDecoyReachAreasDisjoint(t *testing.T) {
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var area [6]int
	for x := float32(16.2); x < 40.2; x += .025 {
		for z := float32(-42.4); z < -26.4; z += .025 {
			p := mgl32.Vec3{x, -4.5, z}
			hit := -1
			for i := range len(Carriable()) {
				if !s.nearBottle(p, i) {
					continue
				}
				if hit >= 0 {
					t.Fatalf("%v reaches bottles %d and %d", p, hit, i)
				}
				hit = i
				area[i]++
			}
		}
	}
	for i, n := range area {
		if m2 := float32(n) * .025 * .025; m2 < .5 {
			t.Fatalf("bottle %d reachable from only %.2f m²", i, m2)
		}
	}
}

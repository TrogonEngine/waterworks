package session

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/contracts/physics"
	"github.com/trogonengine/trogon/contracts/world"
)

// MutateSluiceForTest changes the real fixed-step collision inputs between ticks.
func (s *Session) MutateSluiceForTest(t *testing.T, mutation string) {
	t.Helper()
	st := s.objects()
	body := st.Get(s.keeper, physics.CharacterBodyComponentID).(*physics.CharacterBody)
	switch mutation {
	case "snap-half":
		body.SnapLength *= .5
	case "max-slope-30":
		body.MaxSlope = math.Pi / 6
	case "step-height-50":
		body.StepHeight = .5
	case "risers-40":
		count := 0
		for i := range s.blocks {
			b := &s.blocks[i]
			// Redistribute the drop over neighbouring treads in both flights.
			// The middle riser becomes 18 + 11 + 11 = 40 cm.
			var offset float32
			switch b.Name {
			case "stair 06", "stair 18":
				offset = .11
			case "stair 07", "stair 19":
				offset = -.11
			default:
				continue
			}
			e, ok := st.Lookup(b.ID)
			if !ok {
				t.Fatal("missing stair", b.Name)
			}
			c := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
			tr := st.Get(e, world.TransformComponentID).(*world.Transform)
			tr.Position[1] += offset / 2
			c.HalfExtents[1] += offset / 2
			b.Center = tr.Position
			b.Size = c.HalfExtents.Mul(2)
			count++
		}
		if count != 4 {
			t.Fatal("missing flight")
		}
		st.Propagate()
	default:
		t.Fatalf("unknown mutation %q", mutation)
	}
}

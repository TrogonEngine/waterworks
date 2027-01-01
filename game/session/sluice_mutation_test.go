package session

import (
	"math"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/rooms"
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

// MutateYardForTest applies one of room 8's scenario faults.
func (s *Session) MutateYardForTest(t *testing.T, mutation string) {
	t.Helper()
	switch mutation {
	case "ledge-on-walk":
		// A 0.5 m kerb across the west side of the walk: higher than the
		// Keeper can step.
		e, err := s.spawn(uuid.MustParse("5d0f7c2e-9a1b-4c3d-8e6f-1a2b3c4d5e6f"), mgl32.Vec3{-17, rooms.YardHeight(-17, 24) + .25, 24})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := s.objects().Add(e, physics.ColliderComponentID)
		if err != nil {
			t.Fatal(err)
		}
		raw.(*physics.Collider).HalfExtents = mgl32.Vec3{2.5, .25, .2}
		s.objects().Propagate()
	case "seized-wheel":
		s.yard.seized = true
	default:
		t.Fatalf("unknown mutation %q", mutation)
	}
}

// MutateDepotForTest applies one of room 7's scenario faults.
func (s *Session) MutateDepotForTest(t *testing.T, mutation string) {
	t.Helper()
	switch mutation {
	case "no-wake-transition":
		// One tender's state machine loses its wake transition.
		s.depot.machines[37].has[TenderDormant][eventWake] = false
	case "freeze-foreman":
		s.depot.frozen = true
	case "bay-in-aisle":
		st := s.objects()
		for i := range s.blocks {
			b := &s.blocks[i]
			if b.Name != "bay row 0 east back" {
				continue
			}
			e, _ := st.Lookup(b.ID)
			tr := st.Get(e, world.TransformComponentID).(*world.Transform)
			tr.Position[0] -= 4
			b.Center = tr.Position
			st.Propagate()
			return
		}
		t.Fatal("missing bay row")
	default:
		t.Fatalf("unknown mutation %q", mutation)
	}
}

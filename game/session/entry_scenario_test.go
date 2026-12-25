package session

import (
	"math"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/waterworks/game/settings"
)

// Exercise both visits to the plate without resetting or repositioning the
// Keeper. Mutations change real colliders before the first physics step.
func TestEntryScenarioMutations(t *testing.T) {
	for _, tt := range []struct {
		name         string
		mask, static bool
		want         string
	}{
		{"refgame.r1.door", false, false, ""},
		{"refgame.r1.door/no-keeper-mask", true, false, "plate"},
		{"refgame.r1.door-crush/static", false, true, "static door moved"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, err := New(42, settings.Defaults("en"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
			}()
			collider := func(id string) *physics.Collider {
				st := s.objects()
				e, ok := st.Lookup(uuid.MustParse(id))
				if !ok {
					t.Fatal(id)
				}
				return st.Get(e, physics.ColliderComponentID).(*physics.Collider)
			}
			if tt.mask {
				collider(plateID).Mask &^= 2
			}
			if tt.static {
				collider(doorID).Motion = physics.MotionStatic
			}
			if reason := walkEntry(t, s, collider); reason != tt.want {
				t.Fatalf("tick %d at %v: got %q want %q", s.Tick(), s.Position(), reason, tt.want)
			}
		})
	}
}

func walkEntry(t *testing.T, s *Session, collider func(string) *physics.Collider) string {
	t.Helper()
	drive := func(n int, f Frame) {
		t.Helper()
		for range n {
			f.Tick = s.Tick() + 1
			if err := s.Step(f); err != nil {
				t.Fatal(err)
			}
		}
	}
	origin := s.DoorPosition()
	north := Frame{Forward: 1, Run: true}
	drive(78, north)
	for range 60 {
		drive(1, Frame{})
		if s.Hall().Powered || s.Hall().Door != 0 {
			return "unpowered door opened"
		}
	}
	if !s.Hall().OnPlate {
		return "plate"
	}

	drive(22, Frame{Forward: -1, Run: true})
	drive(40, Frame{Right: 1, Run: true})
	drive(1, Frame{Yaw: math.Pi / 2})
	if s.Hall().OnPlate || !s.CanPull() {
		return "breaker approach"
	}
	drive(1, Frame{Interact: true})
	drive(21, Frame{})
	if !s.Hall().Powered {
		return "no power"
	}
	drive(1, Frame{Yaw: -math.Pi / 2})
	drive(40, Frame{Right: -1, Run: true})
	for range 30 {
		drive(1, north)
		if s.Hall().OnPlate {
			break
		}
	}
	if !s.Hall().OnPlate || s.Hall().Door != 1 {
		return "powered plate"
	}
	start := s.Tick()
	drive(59, Frame{})
	if s.Hall().Door != 60 {
		return "door timeout"
	}
	// Static colliders are allowed to move by rebuilding the broadphase.
	// Track the stronger moving-door invariant independently of overlap.
	if s.DoorPosition() == origin {
		return "door never moved"
	}
	movingStatic := collider(doorID).Motion != physics.MotionKinematic
	for range 40 {
		drive(1, north)
		if s.Position()[2] <= -4.05 {
			break
		}
	}
	if math.Abs(float64(s.Position()[2]+4.10)) > .1 || s.Hall().OnPlate {
		return "threshold"
	}
	for range 300 {
		drive(1, Frame{})
		if s.Hall().OnPlate {
			return "plate held"
		}
		if s.DoorPosition()[0]-1-s.Position()[0] < .3 || s.Position()[1] < -.01 {
			return "door overlap"
		}
	}
	if s.Hall().Door != 60 {
		return "closed on Keeper"
	}
	drive(22, north)
	if s.Position()[2] > -5 || s.Position()[1] < -.05 {
		return "missed landing"
	}
	t.Logf("trigger tick %d, open tick %d, 300 safe threshold ticks, landing %v", start, start+59, s.Position())
	if movingStatic {
		return "static door moved"
	}
	return ""
}

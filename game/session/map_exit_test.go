package session

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/settings"
)

// Play from the map room can start with an unpowered gallery. Allow
// egress from that side, then re-lock once the Keeper clears the sill.
func TestMapGateExit(t *testing.T) {
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.objects().Get(s.keeper, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{-10.6, -1.5, -50}
	for i := range 140 {
		f := Frame{Tick: s.Tick() + 1}
		if i < 96 {
			f.Forward = -1
			f.Run = true
		}
		if err := s.Step(f); err != nil {
			t.Fatal(err)
		}
		if s.Position()[2] < -44.5 && s.MapGateLocked() {
			t.Fatal("locked from inside")
		}
	}
	if s.Position()[2] < -43.2 || s.Hall().Gallery.Solved() {
		t.Fatal("trapped", s.Position())
	}
	for range 60 {
		if err := s.Step(Frame{Tick: s.Tick() + 1}); err != nil {
			t.Fatal(err)
		}
	}
	if !s.MapGateLocked() || s.Hall().MapGate != 0 {
		t.Fatal("did not relock")
	}
}

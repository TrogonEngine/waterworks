package session

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/navigation"
	"github.com/trogonengine/waterworks/game/settings"
)

// The first job sees an open, resident gallery. The player leaves before
// that result joins, with or without closing the gate. Restoring the
// pending job must make the same decision about the now missing floor.
func TestPatrolResidentRoute(t *testing.T) {
	for _, closeDoor := range []bool{false, true} {
		name := "open"
		if closeDoor {
			name = "close"
		}
		t.Run(name, func(t *testing.T) {
			s, err := NewStreaming(42, settings.Defaults("en"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
			}()
			s.patrol.stops[0] = nav.Cell{X: -7, Z: s.patrol.west.Origin.Z}
			s.hall.Pumps = true
			s.hall.Gallery.Gate = 59
			step := func() {
				t.Helper()
				if err := s.Step(Frame{Tick: s.Tick() + 1}); err != nil {
					t.Fatal(err)
				}
			}
			step()
			if s.GalleryResident() || !s.patrol.plannedOpen || s.jobs.Len() != 1 {
				t.Fatalf("setup resident=%v open=%v pending=%d", s.GalleryResident(), s.patrol.plannedOpen, s.jobs.Len())
			}
			cp, err := s.Checkpoint()
			if err != nil {
				t.Fatal(err)
			}
			// Restore the same room before the first job joins. Comparing
			// just the two booleans would accept the old grid here.
			s.objects().Get(s.keeper, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{-9, -4.5, -32}
			for range 3 {
				step()
			}
			if c := s.PatrolRouteChange(); !s.GalleryResident() || !c.Open || c.Revision != 3 || c.Invalidated != 4 || s.jobs.Len() != 1 {
				t.Fatal("old result survived an unload/reload cycle", c)
			}
			if err := s.Restore(cp); err != nil {
				t.Fatal(err)
			}
			var hashes []uint64
			for replay := range 2 {
				if replay == 1 {
					if err := s.Restore(cp); err != nil {
						t.Fatal(err)
					}
				}
				if closeDoor {
					s.hall.Pumps = false
				}
				for tick := 2; tick <= 1100; tick++ {
					if tick == 601 {
						s.objects().Get(s.keeper, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{-9, -4.5, -32}
						s.hall.Pumps = true
					}
					step()
					if tick == 4 && (s.Replans() != 1 || s.jobs.Len() != 1) {
						t.Fatalf("accepted stale crossing at %d, resident=%v path=%+v", tick, s.GalleryResident(), s.patrol.path)
					}
					if tick <= 600 && (s.TenderPosition()[0] < -11.65 || s.Visits() != 0 || s.GalleryResident()) {
						t.Fatalf("entered missing room at %d, position=%v", tick, s.TenderPosition())
					}
					if tick == 600 {
						c := s.PatrolRouteChange()
						t.Logf("away at %d, stopped at %v, change %+v", tick, s.TenderPosition(), c)
						if c.Region != galleryGUID || c.Revision != 2 || c.Resident || c.Open == closeDoor || c.Changed != 2 || !c.Partial || c.Invalidated != 4 || c.Ready != 7 || len(c.Replacement) == 0 || c.Replacement[len(c.Replacement)-1].X != 0 {
							t.Fatal("unsafe frontier", c)
						}
					}
					if replay == 0 {
						hashes = append(hashes, s.Hash())
					} else if tick-2 >= len(hashes) || hashes[tick-2] != s.Hash() {
						t.Fatalf("replay diverged at %d", tick)
					}
					if s.Visits() == 1 {
						break
					}
				}
				c := s.PatrolRouteChange()
				want := uint64(3)
				if closeDoor {
					want = 4
				}
				if c.Region != galleryGUID || c.Revision != want || !c.Resident || !c.Open || c.Partial || c.Ready != c.Invalidated+3 {
					t.Fatal("bad replacement", c)
				}
				if s.Visits() != 1 || !s.GalleryResident() || s.TenderPosition()[0] > -14.9 || len(hashes) != int(s.Tick())-1 {
					t.Fatalf("failed to return tick=%d pos=%v visits=%d", s.Tick(), s.TenderPosition(), s.Visits())
				}
				t.Logf("arrived at %d, change %+v", s.Tick(), c)
				s.objects().Get(s.keeper, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{}
				step()
				if !s.GalleryResident() {
					t.Fatal("released occupied gallery")
				}
			}
		})
	}
}

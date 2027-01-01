package session

import (
	"fmt"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/navigation"
	"github.com/trogonengine/waterworks/game/settings"
)

// SwapPatrolStopsForTest changes the pathfinder's destinations before
// the first job starts. The expected positions in patrolLaps stay fixed.
func (s *Session) SwapPatrolStopsForTest() {
	stops := &s.patrol.stops
	stops[1], stops[2] = stops[2], stops[1]
}

func TestPatrolDoor(t *testing.T) {
	t.Run("refgame.r3.patrol-door", func(t *testing.T) {
		if err := patrolDoor(t, false); err != nil {
			t.Fatal(err)
		}
		t.Run("skip-close-update", func(t *testing.T) {
			if err := patrolDoor(t, true); err != nil {
				t.Logf("rejected: %v", err)
			} else {
				t.Fatal("accepted stale open grid")
			}
		})
	})
}

func patrolDoor(t *testing.T, skipClose bool) error {
	s, err := New(42, settings.Defaults("en"))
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
	step := func() {
		t.Helper()
		if err := s.Step(Frame{Tick: s.Tick() + 1}); err != nil {
			t.Fatal(err)
		}
	}
	for range 100 {
		step()
	}
	lane := nav.Cell{X: 8}
	if s.patrol.path.Partial || len(s.patrol.path.Cells) < 3 || !s.patrol.gateOpen || !s.patrol.west.Grid.Open(lane) {
		t.Fatalf("no route through open door: %+v", s.patrol.path)
	}
	s.hall.Pumps = false
	if skipClose {
		// Suppress the closing edge that triggers WithDoor. The moving
		// leaf, collision and path jobs still run on the same inputs.
		s.patrol.gateOpen = false
	}
	replans := s.Replans()
	for range 600 {
		step()
		if s.TenderPosition()[0] < -11.65 {
			if skipClose && (s.hall.Gallery.Gate != 0 || !s.patrol.west.Grid.Open(lane) || s.patrol.path.Partial || s.Replans() <= replans) {
				t.Fatal("expected a new route over a stale grid with the leaf fully closed")
			}
			return fmt.Errorf("crossed closed threshold at tick %d, tender %v, nav open=%t", s.Tick(), s.TenderPosition(), s.patrol.west.Grid.Open(lane))
		}
	}
	if s.hall.Gallery.Gate != 0 || s.patrol.west.Grid.Open(lane) || s.patrol.gateOpen || s.Replans() <= replans || !s.patrol.path.Partial || s.Visits() != 0 || s.TenderPosition()[0] > -11.4 {
		t.Fatalf("failed to stop at gate %v path %+v", s.TenderPosition(), s.patrol.path)
	}
	cp, err := s.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	var hash uint64
	for i := range 2 {
		if i > 0 {
			if err := s.Restore(cp); err != nil {
				t.Fatal(err)
			}
		}
		s.hall.Pumps = true
		for n := 0; n < 300 && s.Visits() == 0; n++ {
			step()
		}
		if s.Visits() != 1 || s.TenderPosition()[0] > -14.9 || !s.patrol.west.Grid.Open(lane) {
			t.Fatalf("did not reach gallery %v path %+v", s.TenderPosition(), s.patrol.path)
		}
		if i > 0 && hash != s.Hash() {
			t.Fatal("diverged after restore")
		}
		hash = s.Hash()
		t.Logf("reached %v tick %d, %d replans", s.TenderPosition(), s.Tick(), s.Replans())
	}
	return nil
}

func TestPatrolDoorDuringJob(t *testing.T) {
	s, err := New(42, settings.Defaults("en"))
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
	for tick := uint64(1); tick <= 7; tick++ {
		if err := s.Step(Frame{Tick: tick}); err != nil {
			t.Fatal(err)
		}
		if tick == 1 {
			if !s.patrol.plannedOpen || s.jobs.Len() != 1 {
				t.Fatal("expected open path pending")
			}
			s.hall.Pumps = false
		}
		if tick == 4 && (s.patrol.Replans != 1 || s.jobs.Len() != 1 || s.patrol.plannedOpen) {
			t.Fatal("stale open path accepted")
		}
	}
	c := s.PatrolRouteChange()
	if c.Open || c.Changed != 2 || c.Invalidated != 4 || c.Ready != 7 || !c.Partial || len(c.Replacement) == 0 {
		t.Fatalf("incorrect in-flight route change: %+v", c)
	}
	last := len(c.Replacement) - 1
	c.Replacement[last].X = -99
	if s.PatrolRouteChange().Replacement[last].X != 0 {
		t.Fatal("diagnostic aliases patrol state")
	}
	if !s.patrol.path.Partial || s.patrol.path.Cells[len(s.patrol.path.Cells)-1].X != 0 {
		t.Fatal(s.patrol.path)
	}
}

// Hold both feet fixed across the actual gallery gate. Populate the
// collision space first so this checks the gate and not the distance.
func TestTenderDialogueSight(t *testing.T) {
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Step(Frame{Tick: 1}); err != nil {
		t.Fatal(err)
	}
	st := s.objects()
	ent, ok := st.Lookup(uuid.MustParse(tenderID))
	if !ok || !s.gate.IsGalleryGate() {
		t.Fatal("missing patroller or gate")
	}
	npc := st.Get(ent, world.TransformComponentID).(*world.Transform)
	keeper := st.Get(s.keeper, world.TransformComponentID).(*world.Transform)
	keeper.Position = s.gate.Center.Add(mgl32.Vec3{.8, -1.5, 0})
	npc.Position = s.gate.Center.Add(mgl32.Vec3{-.8, -1.5, 0})
	if s.TenderDialogue() != 0 {
		t.Fatal("greeting through a closed door")
	}
	npc.Position = keeper.Position.Add(mgl32.Vec3{2.01, 0, 0})
	if s.TenderDialogue() != 0 {
		t.Fatal("out of range")
	}
	npc.Position = keeper.Position.Add(mgl32.Vec3{2, 0, 0})
	if s.TenderDialogue() != TenderGreeting {
		t.Fatal("missing unobstructed greeting")
	}
	if allocs := testing.AllocsPerRun(100, func() { s.TenderDialogue() }); allocs != 0 {
		t.Fatal("checking proximity allocated", allocs)
	}
}

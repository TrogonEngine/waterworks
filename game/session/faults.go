package session

import (
	"fmt"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/rooms"
)

// ledgeID names the kerb that the ledge-on-walk fault spawns.
const ledgeID = "5d0f7c2e-9a1b-4c3d-8e6f-1a2b3c4d5e6f"

// ApplyFault applies one of the scenario corpus's simulation faults
// (autopilot.Mutation hooks other than skip-interaction) between ticks,
// so a playtest can prove that its route detects the fault. It is for
// tests and the playtest runner only: the shipped game never calls it.
// An unknown hook, or a hook whose target is not loaded, is an error.
func (s *Session) ApplyFault(hook string) error {
	switch hook {
	case "snap-half", "max-slope-30", "step-height-50":
		body := s.objects().Get(s.keeper, physics.CharacterBodyComponentID).(*physics.CharacterBody)
		switch hook {
		case "snap-half":
			body.SnapLength *= .5
		case "max-slope-30":
			body.MaxSlope = math.Pi / 6
		default:
			body.StepHeight = .5
		}
	case "risers-40":
		return s.raiseRisers()
	case "ledge-on-walk":
		// A 0.5 m kerb across the west side of the walk: higher than the
		// Keeper can step.
		e, err := s.spawn(uuid.MustParse(ledgeID), mgl32.Vec3{-17, rooms.YardHeight(-17, 24) + .25, 24})
		if err != nil {
			return fmt.Errorf("fault %q: %w", hook, err)
		}
		raw, err := s.objects().Add(e, physics.ColliderComponentID)
		if err != nil {
			return fmt.Errorf("fault %q: %w", hook, err)
		}
		raw.(*physics.Collider).HalfExtents = mgl32.Vec3{2.5, .25, .2}
		s.objects().Propagate()
	case "seized-wheel":
		s.yard.seized = true
	case "no-wake-transition":
		// One tender's state machine loses its wake transition.
		s.depot.machines[37].has[TenderDormant][eventWake] = false
	case "freeze-foreman":
		s.depot.frozen = true
	case "bay-in-aisle":
		return s.moveBayIntoAisle()
	case "swap-waypoints":
		// The pathfinder's destinations change; the positions the
		// patrol-laps measurement expects stay fixed.
		stops := &s.patrol.stops
		stops[1], stops[2] = stops[2], stops[1]
	default:
		return fmt.Errorf("unknown fault %q", hook)
	}
	return nil
}

// raiseRisers redistributes the drop over neighbouring treads in both
// sluice flights, so the middle riser becomes 18 + 11 + 11 = 40 cm. It
// changes nothing unless all four treads are found.
func (s *Session) raiseRisers() error {
	st := s.objects()
	type tread struct {
		block  *Block
		c      *physics.Collider
		tr     *world.Transform
		offset float32
	}
	var treads []tread
	for i := range s.blocks {
		b := &s.blocks[i]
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
			return fmt.Errorf("fault \"risers-40\": missing %s", b.Name)
		}
		c := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
		tr := st.Get(e, world.TransformComponentID).(*world.Transform)
		treads = append(treads, tread{b, c, tr, offset})
	}
	if len(treads) != 4 {
		return fmt.Errorf("fault \"risers-40\": found %d of 4 treads", len(treads))
	}
	for _, t := range treads {
		t.tr.Position[1] += t.offset / 2
		t.c.HalfExtents[1] += t.offset / 2
		t.block.Center = t.tr.Position
		t.block.Size = t.c.HalfExtents.Mul(2)
	}
	st.Propagate()
	return nil
}

// moveBayIntoAisle shifts one depot bay row 4 m west, into the aisle the
// walk120 route crosses.
func (s *Session) moveBayIntoAisle() error {
	st := s.objects()
	for i := range s.blocks {
		b := &s.blocks[i]
		if b.Name != "bay row 0 east back" {
			continue
		}
		e, ok := st.Lookup(b.ID)
		if !ok {
			break
		}
		tr := st.Get(e, world.TransformComponentID).(*world.Transform)
		tr.Position[0] -= 4
		b.Center = tr.Position
		st.Propagate()
		return nil
	}
	return fmt.Errorf("fault \"bay-in-aisle\": missing bay row")
}

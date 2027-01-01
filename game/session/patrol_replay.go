package session

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/navigation"
	"github.com/trogonengine/waterworks/game/settings"
)

// PatrolReplay describes a scripted crossing of the hub/gallery seam.
type PatrolReplay struct {
	Name       string       `json:"name"`
	Seed       uint64       `json:"seed"`
	Checkpoint uint64       `json:"checkpoint_tick"`
	Goal       nav.Cell     `json:"goal"`
	Closed     PatrolChange `json:"close"`
	Reopened   PatrolChange `json:"reopen"`
	MinX       float32      `json:"min_closed_x"`
	Tick       uint64       `json:"tick"`
	Hash       string       `json:"hash"`
	Replayed   bool         `json:"replayed"`
	Failure    string       `json:"failure,omitempty"`
}

// ReplayPatrolDoor routes the tender to a gallery stop, then interrupts an
// open route. Check every tick of the blocked approach and resumed trip
// against a second pass from the same pre-closure checkpoint.
func ReplayPatrolDoor(ctx context.Context) (r PatrolReplay, err error) {
	r.Name, r.Seed = "refgame.r3.patrol-door", 42
	if err := ctx.Err(); err != nil {
		return r, err
	}
	s, err := New(r.Seed, settings.Defaults("en"))
	if err != nil {
		return r, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	r.Goal = nav.Cell{X: -7, Z: s.patrol.west.Origin.Z}
	s.patrol.stops[0] = r.Goal
	s.hall.Pumps = true
	step := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.Step(Frame{Tick: s.Tick() + 1}); err != nil {
			return err
		}
		r.Tick = s.Tick()
		return nil
	}
	for range 100 {
		if err := step(); err != nil {
			return r, err
		}
	}
	if !s.patrol.crossing || !s.patrol.gateOpen || s.patrol.path.Partial || !slices.Contains(s.patrol.path.Cells, s.patrol.change.Cell) {
		return r, errors.New("no open approach through gallery gate")
	}
	cp, err := s.Checkpoint()
	if err != nil {
		return r, err
	}
	r.Checkpoint = s.Tick()
	const holdTicks, resumeBudget = 600, 300
	hashes := make([]uint64, 0, holdTicks+resumeBudget)
	var closed, reopened PatrolChange
	for pass := range 2 {
		if pass == 1 {
			if err := s.Restore(cp); err != nil {
				return r, err
			}
		}
		r.Closed, r.Reopened = PatrolChange{}, PatrolChange{}
		r.MinX = s.TenderPosition()[0]
		s.hall.Pumps = false
		for i := 0; i < holdTicks+resumeBudget; i++ {
			if i == holdTicks {
				c := r.Closed
				if s.hall.Gallery.Gate != 0 || !c.Partial || c.Ready == 0 ||
					len(c.Replacement) == 0 || c.Replacement[len(c.Replacement)-1] != (nav.Cell{Z: r.Goal.Z}) ||
					slices.Contains(c.Replacement, c.Cell) || s.TenderPosition()[0] > -11.4 || s.Visits() != 0 {
					return r, errors.New("patrol failed to wait at the closed gate")
				}
				s.hall.Pumps = true
			}
			if err := step(); err != nil {
				return r, err
			}
			change := s.patrol.change
			if change.Open {
				r.Reopened = change
			} else {
				r.Closed = change
			}
			x := s.TenderPosition()[0]
			if s.hall.Gallery.Gate != 60 {
				r.MinX = min(r.MinX, x)
				if x < -11.65 {
					return r, fmt.Errorf("crossed closed threshold at tick %d", r.Tick)
				}
			}
			h := s.Hash()
			if pass == 0 {
				hashes = append(hashes, h)
			} else if i >= len(hashes) || hashes[i] != h {
				return r, fmt.Errorf("replay diverged at tick %d", r.Tick)
			}
			if s.Visits() != 0 {
				break
			}
		}
		if s.Visits() != 1 || s.TenderPosition()[0] > -14.9 ||
			r.Reopened.Ready == 0 || r.Reopened.Partial || !slices.Contains(r.Reopened.Replacement, r.Reopened.Cell) {
			return r, errors.New("patrol failed to reach the gallery after reopening")
		}
		if pass == 0 {
			closed, reopened = r.Closed, r.Reopened
		} else if int(r.Tick-r.Checkpoint) != len(hashes) || !sameChange(closed, r.Closed) || !sameChange(reopened, r.Reopened) {
			return r, errors.New("route evidence diverged after restore")
		}
	}
	r.Hash, r.Replayed = fmt.Sprintf("%016x", s.Hash()), true
	return r, nil
}

func sameChange(a, b PatrolChange) bool {
	return a.Region == b.Region && a.Revision == b.Revision && a.Resident == b.Resident &&
		a.Cell == b.Cell && a.Open == b.Open && a.Changed == b.Changed &&
		a.Invalidated == b.Invalidated && a.Ready == b.Ready && a.Partial == b.Partial && slices.Equal(a.Replacement, b.Replacement)
}

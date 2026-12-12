package autopilot

import (
	"fmt"
	"math"
	"strings"

	"github.com/trogonengine/waterworks/game/session"
)

// Measurements drive ordinary action frames. A failed input or a malformed
// approach is not evidence that a mutation broke the expected predicate.
func (p Pilot) measure(name string) error {
	switch name {
	case "patrol-laps":
		return p.patrolLaps()
	case "stairs-walk", "stairs-run", "ramp-20":
		return p.roundTrip(name)
	default:
		return p.push(name)
	}
}

func (p Pilot) roundTrip(name string) error {
	s := p.Session
	stairs, run := name != "ramp-20", name != "stairs-walk"
	start := s.Position()
	z := float32(-16.7)
	x := float32(-1.2)
	if !stairs {
		x, z = 1.3, -20.1
	}
	if math.Abs(float64(start[0]-x)) > .06 || math.Abs(float64(start[2]+6.3)) > .06 || math.Abs(float64(start[1])) > .05 {
		return fmt.Errorf("%s needs the upper landing, got %v", name, start)
	}
	speed := 1.6
	if run {
		speed = 4.5
	}
	for _, dir := range []float32{1, -1} {
		target, y := z, float32(-4.5)
		if dir < 0 {
			target, y = start[2], 0
		}
		limit := int(1.2 * 60 * math.Abs(float64(target-s.Position()[2])) / speed)
		var ticks, grounded, lastStep, gap, falls int
		seen := make(map[string]bool)
		for ticks < limit && (s.Position()[2]-target)*dir > 0 {
			if err := p.send(session.Frame{Forward: dir, Run: run}); err != nil {
				return err
			}
			ticks++
			if s.OnFloor() {
				grounded++
			}
			if !stairs {
				continue
			}
			if s.Falling() {
				falls++
			}
			gap = max(gap, ticks-lastStep)
			if s.Hall().Motion.Footstep != 0 {
				lastStep = ticks
			}
			pos := s.Position()
			for _, b := range s.Blocks() {
				if !strings.HasPrefix(b.Name, "stair ") || math.Abs(float64(pos[2]-b.Center[2])) >= float64(b.Size[2]/2)-.0001 || math.Abs(float64(pos[0]-b.Center[0])) >= float64(b.Size[0]/2) {
					continue
				}
				seen[b.Name] = true
				if pos[1]+.001 < b.Center[1]+b.Size[1]/2 {
					return &PredicateFailure{name, fmt.Sprintf("feet below %s at %v", b.Name, pos)}
				}
			}
		}
		end := s.Position()
		arrived := (end[2]-target)*dir <= 0 && math.Abs(float64(end[1]-y)) <= .05
		contact := grounded*100 >= ticks*98
		if stairs {
			contact = len(seen) == 25 && (!run || dir < 0 || (falls == 0 && grounded*100 >= ticks*99 && lastStep != 0 && gap <= 30))
		}
		if !arrived || !contact {
			return &PredicateFailure{name, fmt.Sprintf("target z %.2f, reached %v in %d/%d ticks, grounded %d, falling %d, footstep gap %d, treads %d", target, end, ticks, limit, grounded, falls, gap, len(seen))}
		}
	}
	return nil
}

func (p Pilot) push(name string) error {
	s := p.Session
	x := map[string]float32{"drain-40": 2.25, "chute-50": -2.4, "steps-30": -1.2, "block-45": -.2}[name]
	start := s.Position()
	if math.Abs(float64(start[0]-x)) > .05 || math.Abs(float64(start[2]+20.45)) > .05 || math.Abs(float64(start[1]+4.5)) > .05 {
		return fmt.Errorf("%s needs the lower landing, got %v", name, start)
	}
	highest := start[1]
	var ticks, grounded int
	for range 300 {
		if err := p.send(session.Frame{Forward: 1, Run: true}); err != nil {
			return err
		}
		ticks++
		if s.OnFloor() {
			grounded++
		}
		pos := s.Position()
		highest = max(highest, pos[1])
		if name == "drain-40" && pos[2] <= -22.4 || name == "steps-30" && pos[2] <= -23.3 {
			break
		}
	}
	end := s.Position()
	gain := highest - start[1]
	var ok bool
	switch name {
	case "drain-40":
		ok = end[2] <= -22.4 && end[1] >= -3.75 && grounded*100 >= 98*ticks
	case "chute-50":
		ok = ticks == 300 && gain < .3 && end[2] >= -22.5 && end[2] <= -21.8
	case "steps-30":
		ok = end[2] <= -23.3 && end[1] >= -3.35
	case "block-45":
		ok = math.Abs(float64(end[2]+22.1)) <= .02 && gain <= .1 && math.Abs(float64(end[1]-start[1])) <= .01
	default:
		return fmt.Errorf("unknown measurement %q", name)
	}
	if !ok {
		return &PredicateFailure{name, fmt.Sprintf("reached %v, gain %.3f m, grounded %d/%d", end, gain, grounded, ticks)}
	}
	return nil
}

// Compare actual arrivals with the authored route, never the NPC's plan.
func (p Pilot) patrolLaps() error {
	s := p.Session
	stops := [...][2]float32{{-6, -31.4}, {0, -31.4}, {6, -31.4}, {6, -37.4}, {0, -37.4}, {-6, -37.4}}
	if s.Tick() != 0 || s.Visits() != 0 {
		return fmt.Errorf("patrol-laps must start at spawn")
	}
	visits, wait := 0, 0
	var first, last uint64
	for range 8000 {
		if err := p.send(session.Frame{}); err != nil {
			return err
		}
		if s.Visits() != visits {
			want, got := stops[visits%len(stops)], s.TenderPosition()
			dx, dz := got[0]-want[0], got[2]-want[1]
			if s.Visits() != visits+1 || dx*dx+dz*dz > .05*.05 {
				return &PredicateFailure{"patrol-laps", fmt.Sprintf("visit %d reached %v, want %v", visits+1, got, want)}
			}
			if visits%len(stops) < 3 {
				wait = 120
			}
			visits++
			if visits%len(stops) == 0 {
				lap := s.Tick() - last
				if first == 0 {
					first = lap
				}
				if lap*10 < first*9 || lap*10 > first*11 {
					return &PredicateFailure{"patrol-laps", fmt.Sprintf("lap %d ticks, first %d", lap, first)}
				}
				last = s.Tick()
			}
		}
		if _, got := s.TenderMotion(); got != wait {
			return &PredicateFailure{"patrol-laps", fmt.Sprintf("gauge wait %d, want %d", got, wait)}
		}
		wait = max(0, wait-1)
		if visits == 3*len(stops) {
			return nil
		}
	}
	return &PredicateFailure{"patrol-laps", fmt.Sprintf("stalled after %d visits", visits)}
}

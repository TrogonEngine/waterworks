// Package autopilot produces ordinary input frames. The pilot never
// teleports entities or writes gameplay state.
package autopilot

import (
	"fmt"
	"math"

	"github.com/trogonengine/waterworks/game/session"
)

// Pilot sends frames through Step, which can be the simulation or its recorder.
type Pilot struct {
	Session *session.Session
	Step    func(session.Frame) error
}

func (p Pilot) send(f session.Frame) error {
	f.Tick = p.Session.Tick() + 1
	return p.Step(f)
}

// Walk targets a point in the horizontal plane, correcting for the current
// camera angle and for sliding at collisions and steps.
func (p Pilot) Walk(x, z float32, run bool, limit int) error {
	for i := 0; i <= limit; i++ {
		pos := p.Session.Position()
		dx, dz := float64(x-pos[0]), float64(z-pos[2])
		dist := math.Hypot(dx, dz)
		if dist <= .045 {
			return nil
		}
		if i == limit {
			break
		}
		yaw, _ := p.Session.Angles()
		sn, cs := math.Sincos(float64(yaw))
		f := session.Frame{Right: float32((cs*dx + sn*dz) / dist), Forward: float32((sn*dx - cs*dz) / dist), Run: run}
		if err := p.send(f); err != nil {
			return err
		}
	}
	return fmt.Errorf("tick %d: could not reach (%.2f, %.2f) from %v", p.Session.Tick(), x, z, p.Session.Position())
}

func (p Pilot) Wait(n int) error {
	for range n {
		if err := p.send(session.Frame{}); err != nil {
			return err
		}
	}
	return nil
}

func (p Pilot) Face(yaw float32) error {
	now, _ := p.Session.Angles()
	return p.send(session.Frame{Yaw: yaw - now})
}
func (p Pilot) Interact() error { return p.send(session.Frame{Interact: true}) }

// Hold presses interact and keeps it down for n ticks in all.
func (p Pilot) Hold(n int) error {
	for i := range n {
		if err := p.send(session.Frame{Interact: i == 0, Hold: true}); err != nil {
			return err
		}
	}
	return nil
}

// Offline processes any pending room request before the next free action
// slot. Headless routes and preview setup have no window Update loop.
// The resulting activation is recorded exactly like a live worker result.
func Offline(s *session.Session, step func(session.Frame) error) Pilot {
	return Pilot{Session: s, Step: func(f session.Frame) error {
		if req, ok := s.PendingRoom(); ok && f.Command == session.None && !s.Paused() {
			room, err := req.Prepare()
			if err != nil {
				return err
			}
			if err := s.StageRoom(room); err != nil {
				return err
			}
			f.Command = session.ActivateSluice
		}
		return step(f)
	}}
}

//god3:sim

package session

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

type Valves struct {
	Progress, Reset, Gate int
}

func ValveOrder() [3]int { return [3]int{2, 0, 1} }
func (b Block) IsNorthGate() bool {
	return b.ID == uuid.MustParse("463f6866-50c8-5342-bbac-30c5bedd6336")
}
func (b Block) IsMapGate() bool {
	return b.ID == uuid.MustParse("b2ea90e6-157e-5e69-8ce9-8915dcd950f4")
}

func (s *Session) MapDoor() mgl32.Vec3 {
	p := s.mapGate.Center
	p[1] += s.mapGate.Size[1] * float32(s.hall.MapGate) / 60
	return p
}

func (s *Session) mapApproach(feet mgl32.Vec3) (float32, bool) {
	d := feet.Sub(s.mapGate.Center)
	return d[2], d[0] >= -1.5 && d[0] <= 1.5 && d[1] >= -2 && d[1] <= 0
}

// MapGateLocked reports the blocked approach from the mezzanine.
func (s *Session) MapGateLocked() bool {
	if s.mapGate.ID == (uuid.UUID{}) || s.hall.Gallery.Solved() {
		return false
	}
	d, inLane := s.mapApproach(s.Position())
	return inLane && d >= 0 && d < 2.5 && s.hall.MapGate == 0
}

func (s *Session) mapGateTick(feet mgl32.Vec3) {
	d, inLane := s.mapApproach(feet)
	switch {
	case s.hall.Gallery.Solved() || inLane && d <= 0 && d >= -6:
		// A Keeper who started inside the map room can always leave.
		s.hall.MapGate = min(60, s.hall.MapGate+1)
	case inLane && d > 0 && d < .5:
		// Hold position until the capsule clears the threshold.
	default:
		s.hall.MapGate = max(0, s.hall.MapGate-1)
	}
}

func (b Block) IsLectern() bool {
	return b.ID == uuid.MustParse("f699d555-8d7e-5f4c-af1e-95749a7e4450")
}
func (s *Session) AtBook() bool {
	return s.book.ID != (uuid.UUID{}) && s.Position().Add(mgl32.Vec3{0, 1, 0}).Sub(s.book.Center).Len() < 1.65
}
func (s *Session) NorthDoor() mgl32.Vec3 {
	p := s.north.Center
	p[1] += float32(float32(s.hall.Valves.Gate) * .05)
	return p
}
func ValvePosition(i int) mgl32.Vec3 { return mgl32.Vec3{6 * float32(i-1), -3.2, -36.05} }
func (s *Session) Valve() int        { return s.valveAt(s.Position()) }
func (s *Session) valveAt(feet mgl32.Vec3) int {
	if !s.hall.Pumps || s.north.ID == (uuid.UUID{}) || s.hall.Valves.Progress == 3 {
		return -1
	}
	feet[1] += 1.3
	for i := range 3 {
		if feet.Sub(ValvePosition(i)).Len() < 1.55 {
			return i
		}
	}
	return -1
}
func (s *Session) valvesTick(feet mgl32.Vec3) {
	v := &s.hall.Valves
	v.Reset = max(0, v.Reset-1)
	if s.frame.Interact {
		if i := s.valveAt(feet); i >= 0 {
			if i == ValveOrder()[v.Progress] {
				v.Progress++
				v.Reset = 0
			} else {
				v.Progress = 0
				v.Reset = 90
			}
		}
	}
	if v.Progress == 3 {
		v.Gate = min(60, v.Gate+1)
	}
}

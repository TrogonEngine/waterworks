//god3:sim

package session

import (
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/physics"
)

// The sphere encloses the fuse's 9.5 × 16 × 9.5 cm half extents.
const fuseRadius float32 = .21
const dropMask = 1 | 16 | 32

// DropTrace reports the first placement attempt. FailureTick is zero when
// the requested spot succeeds. Fallback means the lattice found another spot.
// A zero trace means the frame never attempted placement (e.g. paused).
type DropTrace struct {
	Aim          mgl32.Vec3
	ContactStage string // "sweep", "support", or empty if no contact was observed
	FirstContact physics.Hit
	FailureTick  uint64
	Fallback     bool
}

// StepDrop submits a normal Drop frame with diagnostics enabled for that tick.
// The observer is neither checkpointed nor part of the simulation hash.
func (s *Session) StepDrop() (DropTrace, error) {
	var trace DropTrace
	s.dropTrace = &trace
	defer func() { s.dropTrace = nil }()
	err := s.Step(Frame{Tick: s.Tick() + 1, Command: Drop})
	return trace, err
}

// PlaceSphere discards rejected hits. Probe the same two segments before
// the lattice search changes the candidate. Only the original PlaceSphere
// result decides placement.
func (t *DropTrace) probe(sp physics.Space, hand mgl32.Vec3) {
	above := mgl32.Vec3{t.Aim[0], hand[1], t.Aim[2]}
	dir := above.Sub(hand)
	if h, ok := sp.SphereCast(hand, fuseRadius, dir, dir.Len(), dropMask); ok {
		t.ContactStage, t.FirstContact = "sweep", h
	} else if h, ok := sp.SphereCast(above, fuseRadius, mgl32.Vec3{0, -1, 0}, above[1]-t.Aim[1]+.5, dropMask); ok {
		t.ContactStage, t.FirstContact = "support", h
	}
}

func (s *Session) placeFuse(feet mgl32.Vec3) (mgl32.Vec3, uuid.UUID, bool) {
	sp, _ := physics.SpaceOf(s.w)
	hand := s.handAt(feet)
	sin, cos := math.Sincos(float64(s.yaw))
	aim := feet.Add(mgl32.Vec3{.8 * float32(sin), 0, -.8 * float32(cos)})
	var room uuid.UUID
	try := func(at mgl32.Vec3, trace *DropTrace) (mgl32.Vec3, bool) {
		delta := at.Sub(feet)
		if delta.LenSqr() < .52*.52 || delta.LenSqr() > 1 {
			return mgl32.Vec3{}, false
		}
		hit, ok := sp.PlaceSphere(hand, at, fuseRadius, dropMask)
		if trace != nil {
			trace.Aim = at
			if ok {
				trace.ContactStage, trace.FirstContact = "support", hit
			} else {
				trace.probe(sp, hand)
			}
		}
		if !ok {
			return mgl32.Vec3{}, false
		}
		pos := hit.Point.Add(mgl32.Vec3{0, .16, 0})
		if pos.Sub(feet).LenSqr() > 1.1*1.1 || s.inDoorSweep(pos) {
			return mgl32.Vec3{}, false
		}
		// Ownership follows the hit collider, including fallback spots across a seam.
		for _, b := range s.blocks {
			if b.ID == hit.Entity {
				room = b.Room
				return pos, true
			}
		}
		return mgl32.Vec3{}, false
	}
	if p, ok := try(aim, s.dropTrace); ok {
		return p, room, true
	}
	if s.dropTrace != nil {
		s.dropTrace.FailureTick = s.frame.Tick
	}
	// Search the local half-metre lattice. Minimize distance to the
	// requested spot, breaking ties by row then column.
	center := hubCell(feet)
	var best mgl32.Vec3
	dist := float32(math.MaxFloat32)
	for z := -2; z <= 2; z++ {
		for x := -2; x <= 2; x++ {
			cell := center
			cell.X += x
			cell.Z += z
			at := hubPosition(cell)
			at[1] = feet[1]
			d := aim.Sub(at).LenSqr()
			if d >= dist {
				continue
			}
			if pos, ok := try(at, nil); ok {
				best, dist = pos, d
			}
		}
	}
	ok := dist < math.MaxFloat32
	if s.dropTrace != nil {
		s.dropTrace.Fallback = ok
	}
	return best, room, ok
}

func (s *Session) inDoorSweep(pos mgl32.Vec3) bool {
	for _, b := range s.blocks {
		var travel mgl32.Vec3
		switch {
		case b.IsDoor():
			travel[0] = 2.1
		case b.IsGalleryGate():
			travel[2] = -2.1
		case b.IsNorthGate():
			travel[1] = 3
		case b.Seal() >= 0:
			travel[2] = -1.5
		default:
			continue
		}
		d := pos.Sub(b.Center.Add(travel.Mul(.5)))
		inside := true
		for i := range d {
			if absZ(d[i]) > float32((b.Size[i]+absZ(travel[i]))*.5)+fuseRadius {
				inside = false
				break
			}
		}
		if inside {
			return true
		}
	}
	return false
}

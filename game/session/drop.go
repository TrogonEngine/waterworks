//god3:sim

package session

import (
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/contracts/physics"
)

// The sphere encloses the fuse's 9.5 × 16 × 9.5 cm half extents.
const fuseRadius float32 = .21

func (s *Session) placeFuse(feet mgl32.Vec3) (mgl32.Vec3, uuid.UUID, bool) {
	sp, _ := physics.SpaceOf(s.w)
	hand := s.handAt(feet)
	sin, cos := math.Sincos(float64(s.yaw))
	aim := feet.Add(mgl32.Vec3{.8 * float32(sin), 0, -.8 * float32(cos)})
	var room uuid.UUID
	try := func(at mgl32.Vec3) (mgl32.Vec3, bool) {
		delta := at.Sub(feet)
		if delta.LenSqr() < .52*.52 || delta.LenSqr() > 1 {
			return mgl32.Vec3{}, false
		}
		hit, ok := sp.PlaceSphere(hand, at, fuseRadius, 1|16|32)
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
	if p, ok := try(aim); ok {
		return p, room, true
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
			if pos, ok := try(at); ok {
				best, dist = pos, d
			}
		}
	}
	return best, room, dist < math.MaxFloat32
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

package session

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/physics"
)

// Camera uses an interpolated foot position and look input queued since
// the last tick. Neither feeds back into the simulation.
func (s *Session) Camera(feet mgl32.Vec3, pendingYaw, pendingPitch float32) (mgl32.Vec3, mgl32.Quat) {
	yaw, pitch := s.yaw+pendingYaw, min(max(s.pitch+pendingPitch, -1.3), 1.3)
	rotation := mgl32.QuatRotate(-yaw, mgl32.Vec3{0, 1, 0}).Mul(mgl32.QuatRotate(-pitch, mgl32.Vec3{1, 0, 0}))
	target := feet.Add(mgl32.Vec3{0, 1.6, 0})
	dir := rotation.Rotate(mgl32.Vec3{0, 0, 1})
	distance := float32(3.5)
	if space, ok := physics.SpaceOf(s.w); ok {
		if hit, blocked := space.SphereCast(target, .22, dir, distance, 1); blocked {
			distance = max(0, hit.Distance-.01)
		}
	}
	return target.Add(dir.Mul(distance)), rotation
}

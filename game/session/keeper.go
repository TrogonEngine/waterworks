//god3:sim

package session

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/physics"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/anim"
	"github.com/trogonengine/waterworks/game/characters"
)

//go:embed keeper.json
var keeperAsset string

const (
	idle uint16 = iota
	walk
	run
	fall
	land
	carrying
)

type Motion struct {
	Clock, Last anim.Clock
	Footstep    uint16
}

func (m Motion) hash(h *core.StateHasher) {
	// Last is only used to interpolate the render pose.
	c := m.Clock
	h.Bool(c.Started)
	h.Uint64(uint64(c.Current))
	h.Uint64(uint64(c.Previous))
	h.Uint64(c.Time)
	h.Uint64(c.From)
	h.Uint64(uint64(c.Blended))
	h.Uint64(uint64(m.Footstep))
}

func (s *Session) loadKeeper() error {
	var states []anim.Clip
	dec := json.NewDecoder(bytes.NewBufferString(keeperAsset))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&states); err != nil {
		return err
	}
	if len(states) != 10 {
		return fmt.Errorf("expected 10 keeper states")
	}
	rig, hand, hash, err := characters.KeeperRig()
	if err != nil {
		return err
	}
	if len(rig.Clips) < len(states) {
		return fmt.Errorf("incomplete Keeper rig")
	}
	for i, state := range states {
		if state.Name != rig.Clips[i].Name || state.Duration != rig.Clips[i].Duration {
			return fmt.Errorf("Keeper clip mismatch %s/%d vs %s/%d", state.Name, state.Duration, rig.Clips[i].Name, rig.Clips[i].Duration)
		}
		rig.Clips[i] = state
	}
	s.rig, s.handR = rig, hand
	s.contentHash = sha256.Sum256(append(append(s.contentHash[:], hash[:]...), keeperAsset...))
	return rig.Validate()
}

func (m *Motion) advance(clips []anim.Clip, grounded, moving, sprint, carry bool) {
	m.Last = m.Clock
	target := idle
	switch {
	case !grounded:
		target = fall
	case m.Clock.Started && m.Clock.Current%carrying == fall:
		target = land
	case m.Clock.Current%carrying == land && m.Clock.Time < uint64(clips[m.Clock.Current].Duration)*anim.One:
		target = land
	case moving && sprint:
		target = run
	case moving:
		target = walk
	}
	if carry {
		target += carrying
	}
	m.Footstep = 0
	m.Clock.Advance(clips, target, uint32(anim.One), func(id uint16) { m.Footstep = id })
}

func (s *Session) animate() {
	b := s.objects().Get(s.keeper, physics.CharacterBodyComponentID).(*physics.CharacterBody)
	h := &s.hall
	h.Motion.advance(s.rig.Clips, b.OnFloor, s.frame.Right != 0 || s.frame.Forward != 0, s.frame.Run, h.Carrying || h.Store.Carry != (uuid.UUID{}))
}
func (s *Session) Hand() mgl32.Vec3 { return s.handAt(s.Position()) }
func (s *Session) handAt(feet mgl32.Vec3) mgl32.Vec3 {
	p := s.rig.Socket(s.hall.Motion.Clock, s.handR).Col(3).Vec3()
	return feet.Add(mgl32.QuatRotate(-s.yaw, mgl32.Vec3{0, 1, 0}).Rotate(p))
}

// KeeperHand evaluates just the socket chain even if the Keeper is hidden.
func (s *Session) KeeperHand(alpha float32) mgl32.Mat4 {
	m := s.hall.Motion
	current := s.rig.Socket(m.Clock, s.handR)
	if alpha >= 1 || s.paused {
		return current
	}
	return blendJoint(s.rig.Socket(m.Last, s.handR), current, alpha)
}

func blendJoint(a, b mgl32.Mat4, alpha float32) mgl32.Mat4 {
	p, q := a.Col(3), b.Col(3)
	m := mgl32.QuatSlerp(mgl32.Mat4ToQuat(a), mgl32.Mat4ToQuat(b), alpha).Mat4()
	m.SetCol(3, p.Add(q.Sub(p).Mul(alpha)))
	return m
}

// KeeperPose samples the visible Keeper into model-space matrices. The
// greybox has rigid joints and unit scales throughout its clips.
func (s *Session) KeeperPose(alpha float32, previous, current []mgl32.Mat4) {
	m := s.hall.Motion
	s.rig.Pose(m.Clock, current, nil)
	if alpha >= 1 || s.paused {
		return
	}
	s.rig.Pose(m.Last, previous, nil)
	for i := range s.rig.Joints {
		current[i] = blendJoint(previous[i], current[i], alpha)
	}
}

// OnFloor is the fixed-tick capsule contact used by the animation graph.
func (s *Session) OnFloor() bool {
	return s.objects().Get(s.keeper, physics.CharacterBodyComponentID).(*physics.CharacterBody).OnFloor
}

// Falling reports the current clip, including the carrying variant.
func (s *Session) Falling() bool {
	return s.hall.Motion.Clock.Current%carrying == fall
}

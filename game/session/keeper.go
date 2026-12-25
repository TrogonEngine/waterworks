//god3:sim

package session

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/animation"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/waterworks/game/characters"
)

//go:embed keeper.json
var keeperAsset string

const (
	holdTicks  = 5      // the carrying arm's fade
	slowest    = .2     // metres a second that count as walking
	gaitStep   = .3     // change of the blended speed in a tick
	footReach  = .36    // ground followed above and below the body, past a step
	footEase   = .25    // share of the way to new ground in a tick
	footLead   = 4      // ticks ahead that a foot looks for a step up
	footGround = 1 | 16 // solids, without other characters
	teleport   = .5     // metres in a tick, faster than anything moves
	tickRate   = float32(60)
	maxJoints  = 64 // of a pose on the stack
)

// Footing is the ground a foot follows, eased where it steps. Height is in
// the world, so it holds while the body climbs. Normal turns with the body.
type Footing struct {
	Height float32
	Normal mgl32.Vec3
}

// Stance is all that the Keeper's pose depends on.
type Stance struct {
	Graph anim.GraphState
	Hold  uint8 // of holdTicks, how far the arm carries
	Body  mgl32.Vec3
	Feet  [2]Footing
}

// Motion is the Keeper's animation. Last is only used to interpolate the
// render pose.
type Motion struct {
	Now, Last Stance
	Footstep  uint16
}

func (m *Motion) hash(h *core.StateHasher) {
	m.Now.Graph.Hash(h)
	h.Uint32(uint32(m.Now.Hold))
	for _, v := range m.Now.Body {
		h.Float32(v)
	}
	for _, f := range m.Now.Feet {
		h.Float32(f.Height)
		for _, v := range f.Normal {
			h.Float32(v)
		}
	}
	h.Uint64(uint64(m.Footstep))
}

// performance is an actor's authored clips and state machine.
type performance struct {
	Clips []anim.Clip
	Graph anim.GraphSpec
}

// compile replaces the rig's settings of the named clips by the authored
// ones. The rig must not change afterwards.
func (p *performance) compile(asset string, rig *anim.Rig) (*anim.Graph, error) {
	dec := json.NewDecoder(strings.NewReader(asset))
	dec.DisallowUnknownFields()
	if err := dec.Decode(p); err != nil {
		return nil, err
	}
	if len(rig.Joints) > maxJoints {
		return nil, fmt.Errorf("rig has %d joints, at most %d fit", len(rig.Joints), maxJoints)
	}
	for _, c := range p.Clips {
		i := slices.IndexFunc(rig.Clips, func(r anim.Clip) bool { return r.Name == c.Name })
		if i < 0 {
			return nil, fmt.Errorf("rig has no clip %s", c.Name)
		}
		if got := rig.Clips[i].Duration; got != c.Duration {
			return nil, fmt.Errorf("clip %s lasts %d ticks, the rig has %d", c.Name, c.Duration, got)
		}
		rig.Clips[i] = c
	}
	if err := rig.Validate(); err != nil {
		return nil, err
	}
	return p.Graph.Compile(rig)
}

// keeperRig is the Keeper's immutable animation data.
type keeperRig struct {
	rig              *anim.Rig
	graph            *anim.Graph
	grounded, moving anim.Bool
	speed            anim.Float
	hand             int
	carry            anim.Pose // the arm that carries, let through by arm
	arm              anim.Mask
	feet             anim.FootPlacement
	legs             [2]anim.Foot
	hash             [32]byte
}

func loadKeeper() (*keeperRig, error) {
	joints, err := characters.LoadKeeper()
	if err != nil {
		return nil, err
	}
	rig := joints.Rig
	k := &keeperRig{rig: rig, hand: joints.Hand, hash: joints.Hash}
	if k.graph, err = new(performance).compile(keeperAsset, k.rig); err != nil {
		return nil, fmt.Errorf("keeper: %w", err)
	}
	if k.grounded, err = k.graph.Bool("grounded"); err != nil {
		return nil, err
	}
	if k.moving, err = k.graph.Bool("moving"); err != nil {
		return nil, err
	}
	if k.speed, err = k.graph.Float("speed"); err != nil {
		return nil, err
	}
	clip := slices.IndexFunc(rig.Clips, func(c anim.Clip) bool { return c.Name == "idle_carry" })
	if clip < 0 {
		return nil, fmt.Errorf("keeper has no clip idle_carry")
	}
	k.carry = rig.NewPose()
	rig.SampleClip(k.carry, uint16(clip), 0)
	k.arm = rig.Branch(joints.Elbow, 1)
	for i, leg := range joints.Legs {
		k.legs[i] = anim.Foot{Weight: 1, Limb: anim.Limb{Upper: leg[0], Mid: leg[1], End: leg[2], Pole: mgl32.Vec3{0, 0, -1}, Soft: .01}}
	}
	k.feet = anim.FootPlacement{Pelvis: joints.Hips, Feet: k.legs[:], MaxDrop: footReach, MaxRise: footReach, MaxTilt: .6}
	if err := k.feet.Validate(k.rig); err != nil {
		return nil, fmt.Errorf("keeper: %w", err)
	}
	return k, nil
}

func (s *Session) loadKeeper() error {
	k, err := loadKeeper()
	if err != nil {
		return err
	}
	s.actor = k
	s.hall.Motion.Now.Graph = k.graph.Start()
	s.hall.Motion.Last = s.hall.Motion.Now
	s.contentHash = sha256.Sum256(slices.Concat(s.contentHash[:], k.hash[:], []byte(keeperAsset)))
	return nil
}

// advance plays one tick for a body that moves at speed, in metres a second.
func (k *keeperRig) advance(m *Motion, grounded, carry bool, speed float32) {
	m.Last = m.Now
	n, g := &m.Now, &m.Now.Graph
	moving := speed > slowest
	g.SetBool(k.grounded, grounded)
	g.SetBool(k.moving, moving)
	// The gait changes over a few ticks. From a standstill it starts right
	// away, and it holds while the steps fade out.
	if moving {
		blended := g.Floats[k.speed]
		if g.Playing > 1 || k.graph.Current(g) == "move" {
			speed = blended + min(max(speed-blended, -gaitStep), gaitStep)
		}
		g.SetFloat(k.speed, speed)
	}
	if carry {
		n.Hold = min(n.Hold+1, holdTicks)
	} else if n.Hold > 0 {
		n.Hold--
	}
	m.Footstep = 0
	k.graph.Advance(g, uint32(anim.One), func(id uint16) { m.Footstep = id })
}

func (s *Session) animate() {
	b := s.objects().Get(s.keeper, physics.CharacterBodyComponentID).(*physics.CharacterBody)
	h := &s.hall
	m := &h.Motion
	// Judge the steps by the ground covered, so a wall stops them.
	body, first := s.Position(), m.Now.Graph.Playing == 0
	moved := body.Sub(m.Now.Body)
	jump := first || moved.Len() > teleport
	if jump {
		moved = mgl32.Vec3{}
	}
	speed := mgl32.Vec2{moved[0], moved[2]}.Len() * tickRate
	s.actor.advance(m, b.OnFloor, h.Carrying || h.Store.Carry != (uuid.UUID{}), speed)
	m.Now.Body = body
	for i := range m.Now.Feet {
		f := &m.Now.Feet[i]
		ground := Footing{body[1], mgl32.Vec3{0, 1, 0}}
		if b.OnFloor {
			ground = s.footing(&m.Now, s.actor.legs[i].End, mgl32.Vec3{moved[0], 0, moved[2]}.Mul(footLead))
		} else {
			f.Height += moved[1] // in the air they go along
		}
		if jump {
			*f = ground
			continue
		}
		f.Height += float32((ground.Height - f.Height) * footEase)
		f.Normal = f.Normal.Add(ground.Normal.Sub(f.Normal).Mul(footEase))
	}
	if first {
		m.Last = m.Now
	}
}

// footing finds the ground under an animated ankle, or where lead takes it if
// that is higher, so a foot is up before it meets a step. Over an edge or
// inside a wall the foot stays level with the body.
func (s *Session) footing(n *Stance, ankle int, lead mgl32.Vec3) Footing {
	up := mgl32.Vec3{0, 1, 0}
	face := mgl32.QuatRotate(-s.yaw, up)
	at := n.Body.Add(face.Rotate(s.actor.graph.Socket(&n.Graph, ankle).Col(3).Vec3()))
	at[1] = n.Body[1] + footReach
	sp, _ := physics.SpaceOf(s.w)
	ground := Footing{n.Body[1], up}
	found := false
	for _, from := range [2]mgl32.Vec3{at, at.Add(lead)} {
		hit, ok := sp.RayCast(from, mgl32.Vec3{0, -1, 0}, 2*footReach, footGround)
		if ok && hit.Distance > 0 && hit.Normal[1] > .5 && (!found || hit.Point[1] > ground.Height) {
			ground, found = Footing{hit.Point[1], face.Conjugate().Rotate(hit.Normal)}, true
		}
		if lead == (mgl32.Vec3{}) {
			break
		}
	}
	return ground
}

// pose writes the joint-local pose of a stance.
func (k *keeperRig) pose(n *Stance, dst anim.Pose) {
	k.graph.Pose(&n.Graph, dst)
	dst.Blend(k.carry, float32(n.Hold)/holdTicks, k.arm)
	legs, feet := k.legs, k.feet
	for i, f := range n.Feet {
		legs[i].Height, legs[i].Normal = f.Height-n.Body[1], f.Normal
	}
	feet.Feet = legs[:]
	feet.Apply(k.rig, dst)
}

// socket places the right hand.
func (k *keeperRig) socket(n *Stance) mgl32.Mat4 {
	var buf [maxJoints]anim.Local
	p := anim.Pose(buf[:len(k.rig.Joints)])
	k.pose(n, p)
	return k.rig.Global(p, k.hand).Matrix()
}

func (s *Session) Hand() mgl32.Vec3 { return s.handAt(s.Position()) }
func (s *Session) handAt(feet mgl32.Vec3) mgl32.Vec3 {
	p := s.actor.socket(&s.hall.Motion.Now).Col(3).Vec3()
	return feet.Add(mgl32.QuatRotate(-s.yaw, mgl32.Vec3{0, 1, 0}).Rotate(p))
}

// KeeperHand evaluates just the hand even if the Keeper is hidden.
func (s *Session) KeeperHand(alpha float32) mgl32.Mat4 {
	m := &s.hall.Motion
	current := s.actor.socket(&m.Now)
	if alpha >= 1 || s.paused {
		return current
	}
	return blendJoint(s.actor.socket(&m.Last), current, alpha)
}

func blendJoint(a, b mgl32.Mat4, alpha float32) mgl32.Mat4 {
	p, q := a.Col(3), b.Col(3)
	m := mgl32.QuatSlerp(mgl32.Mat4ToQuat(a), mgl32.Mat4ToQuat(b), alpha).Mat4()
	m.SetCol(3, p.Add(q.Sub(p).Mul(alpha)))
	return m
}

// blendPose moves model matrices without scale from previous to current.
func blendPose(previous, current []mgl32.Mat4, alpha float32) {
	for i := range current {
		current[i] = blendJoint(previous[i], current[i], alpha)
	}
}

// KeeperPose samples the visible Keeper into model-space matrices. The
// greybox has rigid joints and unit scales throughout its clips.
func (s *Session) KeeperPose(alpha float32, previous, current []mgl32.Mat4) {
	k, m := s.actor, &s.hall.Motion
	var buf [maxJoints]anim.Local
	p := anim.Pose(buf[:len(k.rig.Joints)])
	k.pose(&m.Now, p)
	k.rig.Matrices(p, current, nil)
	if alpha >= 1 || s.paused {
		return
	}
	k.pose(&m.Last, p)
	k.rig.Matrices(p, previous, nil)
	blendPose(previous[:len(p)], current[:len(p)], alpha)
}

// OnFloor is the fixed-tick capsule contact used by the animation graph.
func (s *Session) OnFloor() bool {
	return s.objects().Get(s.keeper, physics.CharacterBodyComponentID).(*physics.CharacterBody).OnFloor
}

// Falling reports the pose of a Keeper in the air.
func (s *Session) Falling() bool {
	return s.actor.graph.Current(&s.hall.Motion.Now.Graph) == "fall"
}

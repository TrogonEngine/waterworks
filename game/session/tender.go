//god3:sim

package session

import (
	_ "embed"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/animation"
	"github.com/trogonengine/waterworks/game/characters"
)

//go:embed tender.json
var tenderAsset string

// tenderRig is the patrolling tender's immutable animation data.
type tenderRig struct {
	rig      *anim.Rig
	graph    *anim.Graph
	visiting anim.Bool
	rest     anim.Float
}

// tenderMotion is the patrolling tender's animation.
type tenderMotion struct{ now, last anim.GraphState }

func loadTender() (*tenderRig, error) {
	rig, err := characters.TenderRig()
	if err != nil {
		return nil, err
	}
	t := &tenderRig{rig: rig}
	if t.graph, err = new(performance).compile(tenderAsset, t.rig); err != nil {
		return nil, fmt.Errorf("tender: %w", err)
	}
	if t.visiting, err = t.graph.Bool("visiting"); err != nil {
		return nil, err
	}
	t.rest, err = t.graph.Float("rest")
	return t, err
}

// advance plays one tick. The tender stops for a tick at every cell of its
// path, so the graph counts the ticks at rest.
func (t *tenderRig) advance(m *tenderMotion, moving, visiting bool) {
	first := m.now.Playing == 0
	m.last = m.now
	rest := min(m.now.Floats[t.rest]+1, 60)
	if moving {
		rest = 0
	}
	m.now.SetFloat(t.rest, rest)
	m.now.SetBool(t.visiting, visiting)
	t.graph.Advance(&m.now, uint32(anim.One), nil)
	if first {
		m.last = m.now
	}
}

func (s *Session) animateTender() {
	velocity, wait := s.TenderMotion()
	s.tender.advance(&s.patrol.motion, velocity.LenSqr() > .001, wait > 0)
}

// TenderPose samples the patrolling tender into model-space matrices. Like
// the Keeper it has rigid joints.
func (s *Session) TenderPose(alpha float32, previous, current []mgl32.Mat4) {
	t, m := s.tender, &s.patrol.motion
	var buf [maxJoints]anim.Local
	p := anim.Pose(buf[:len(t.rig.Joints)])
	t.graph.Pose(&m.now, p)
	t.rig.Matrices(p, current, nil)
	if alpha >= 1 || s.paused {
		return
	}
	t.graph.Pose(&m.last, p)
	t.rig.Matrices(p, previous, nil)
	blendPose(previous[:len(p)], current[:len(p)], alpha)
}

package roomview

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/animation"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/characters"
	"github.com/trogonengine/waterworks/game/session"
)

type actors struct {
	renderer       gfx.Renderer
	keeper, tender *characters.Actor
	previous, pose []mgl32.Mat4
	feet, npc      point
	face           mgl32.Quat
	closeUp        bool
	tenderYaw      float32
}

func (a *actors) load(r gfx.Renderer) error {
	if a.renderer == r {
		return nil
	}
	// Device recovery closes the old renderer and all of its handles.
	keeper, err := characters.Load(r, "keeper")
	if err != nil {
		return err
	}
	tender, err := characters.Load(r, "tender")
	if err != nil {
		keeper.Close(r)
		return err
	}
	a.renderer, a.keeper, a.tender = r, keeper, tender
	a.previous = make([]mgl32.Mat4, len(keeper.Rig.Joints))
	a.pose = make([]mgl32.Mat4, len(a.previous))
	return nil
}

// Close releases presentation resources at the end of a game or Play session.
func (v *View) Close() {
	v.entry.close()
	v.maps.art.close()
	v.yard.close()
	a := &v.actors
	if a.renderer != nil {
		a.keeper.Close(a.renderer)
		a.tender.Close(a.renderer)
		*a = actors{}
	}
}

// Reverse-Z projection has an infinite far plane. A sphere touching any
// camera's frustum counts as visible, once even with multiple views.
func visible(views []gfx.View, center point, radius float32) bool {
	for i := range views {
		vp := views[i].Proj.Mul4(views[i].View)
		w := vp.Row(3)
		outside := false
		for _, plane := range [...]mgl32.Vec4{w.Add(vp.Row(0)), w.Sub(vp.Row(0)), w.Add(vp.Row(1)), w.Sub(vp.Row(1)), w.Sub(vp.Row(2))} {
			if plane.Dot(center.Vec4(1)) < -radius*plane.Vec3().Len() {
				outside = true
				break
			}
		}
		if !outside {
			return true
		}
	}
	return false
}

func (a *actors) append(p *gfx.FramePacket, s *session.Session, alpha float32, cull bool) {
	if !a.closeUp && (!cull || visible(p.Views, a.feet.Add(point{0, .9, 0}), 1.15)) {
		s.KeeperPose(alpha, a.previous, a.pose)
		model := a.face.Mat4()
		model.SetCol(3, a.feet.Vec4(1))
		a.keeper.AppendPose(p, a.pose, model)
	}
	velocity, wait := s.TenderMotion()
	if velocity.LenSqr() > .001 {
		a.tenderYaw = float32(math.Atan2(float64(-velocity[0]), float64(-velocity[2])))
	}
	if cull && !visible(p.Views, a.npc.Add(point{0, .6, 0}), 1) {
		return
	}
	clip, tick := "awake_idle", s.SimulationTick()
	if wait > 0 {
		clip, tick = "inspect", uint64(120-wait)
	} else if velocity.LenSqr() > .001 {
		clip = "walk"
	}
	for i, c := range a.tender.Rig.Clips {
		if c.Name == clip {
			model := mgl32.HomogRotate3DY(a.tenderYaw)
			model.SetCol(3, a.npc.Vec4(1))
			a.tender.Append(p, anim.Clock{Started: true, Current: uint16(i), Time: (tick % uint64(c.Duration)) * anim.One}, model)
			return
		}
	}
}

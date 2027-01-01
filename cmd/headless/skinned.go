package main

import (
	"fmt"
	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/animation"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/game/characters"
)

func skinnedScene(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
	a, err := characters.Load(r, "keeper")
	if err != nil {
		return nil, err
	}
	ground, err := r.CreateMesh(headless.Quad())
	if err != nil {
		return nil, err
	}
	p := &gfx.FramePacket{Frame: 1, Revision: 1, Views: []gfx.View{headless.Camera(w, h, mgl32.Vec3{2.1, 1.55, -2.7}, mgl32.Vec3{0, .86, 0}, 37)}, Sun: headless.Sun(mgl32.Vec3{-.85, -1, .2}.Normalize(), 2, true)}
	p.Sun.Ambient = .16
	p.Sun.ShadowDistance = 6
	floor := headless.Instance(ground, 0, mgl32.Scale3D(6, 1, 6))
	floor.Color = mgl32.Vec4{.29, .36, .4, 1}
	p.Instances = append(p.Instances, floor)
	for i, c := range a.Rig.Clips {
		if c.Name == "walk" {
			a.Append(p, anim.Clock{Started: true, Current: uint16(i), Time: 11 * anim.One}, mgl32.Ident4())
			return p, nil
		}
	}
	return nil, fmt.Errorf("missing walk clip")
}

// skinningLimitScene gives each character a separate walk phase and screen
// tile so a missing palette is observable even when draw batching succeeds.
func skinningLimitScene(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
	a, err := characters.Load(r, "keeper")
	if err != nil {
		return nil, err
	}
	p := &gfx.FramePacket{
		Frame: 1, Revision: 1,
		Views: []gfx.View{headless.Camera(w, h, mgl32.Vec3{0, 0, 20}, mgl32.Vec3{}, 43.6)},
		Sun:   headless.Sun(mgl32.Vec3{-.85, -1, -.5}.Normalize(), 2, false),
	}
	p.Sun.Ambient = .35
	for clip, c := range a.Rig.Clips {
		if c.Name != "walk" {
			continue
		}
		for i := range 64 {
			phase := anim.One * uint64(c.Duration) * uint64(i) / 64
			transform := mgl32.Translate3D(float32(2*(i%8)-7), float32(7-2*(i/8))-.86, 0).Mul4(mgl32.HomogRotate3DY(2.5))
			a.Append(p, anim.Clock{Started: true, Current: uint16(clip), Time: phase}, transform)
		}
		return p, nil
	}
	return nil, fmt.Errorf("missing walk clip")
}

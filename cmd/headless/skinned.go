package main

import (
	"fmt"
	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/anim"
	"github.com/trogonengine/trogon/plugins/render"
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

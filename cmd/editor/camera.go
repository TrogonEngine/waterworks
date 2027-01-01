package main

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// Middle drag orbits the current focus. Right drag rotates about the eye
// and moves it with WASD and Q/E. Both consume relative pointer motion.
type cameraDrag struct {
	button uint16
	dx, dy float32
	travel vec
}

func (e *editor) cameraButton(ev core.InputEvent, x, y float32) bool {
	if d := e.navigation; d != nil {
		if ev.Kind == core.InputRelease && ev.Code == d.button {
			e.endCamera()
		}
		return true
	}
	if ev.Kind != core.InputPress || (ev.Code != platform.MouseRight && ev.Code != platform.MouseMiddle) || e.box != nil || e.menu.group != "" || e.drag != nil || e.number != nil || e.split.part != 0 {
		return false
	}
	if e.win != nil {
		w, h := e.win.FramebufferSize()
		if w <= 0 || h <= 0 {
			return false
		}
		x *= float32(e.width) / float32(w)
		y *= float32(e.height) / float32(h)
	}
	l, r, b := e.dock.Sizes(e.width, e.height)
	if x < float32(l) || x >= float32(e.width-r) || y < ui.ViewTop || y >= float32(e.height-b) {
		return false
	}
	e.navigation = &cameraDrag{button: ev.Code}
	if e.win != nil {
		e.win.SetPointerLocked(true)
	}
	return true
}

func (e *editor) endCamera() {
	if e.navigation == nil {
		return
	}
	e.navigation = nil
	if e.win != nil {
		e.win.SetPointerLocked(false)
	}
}

func (d *cameraDrag) sample(in *core.InputSnapshot, seconds float32) {
	if !in.Focused() || !in.Down(core.DeviceMouse, d.button) {
		return
	}
	dx, dy := in.Motion()
	d.dx += dx
	d.dy += dy
	if d.button != platform.MouseRight {
		return
	}
	held := func(k uint16) float32 {
		if in.Down(core.DeviceKeyboard, k) {
			return 1
		}
		return 0
	}
	v := vec{held(platform.KeyD) - held(platform.KeyA), held(platform.KeyE) - held(platform.KeyQ), held(platform.KeyS) - held(platform.KeyW)}
	speed := float32(5)
	if held(platform.KeyLeftShift)+held(platform.KeyRightShift) > 0 {
		speed = 15
	}
	d.travel = d.travel.Add(v.Mul(speed * seconds / max(1, v.Len())))
}

func (e *editor) cameraRotation() mgl32.Quat {
	return mgl32.QuatRotate(e.angle, vec{0, 1, 0}).Mul(mgl32.QuatRotate(e.tilt-.58, vec{1, 0, 0}))
}

func (e *editor) moveCamera() {
	d := e.navigation
	if d == nil || d.dx == 0 && d.dy == 0 && d.travel == (vec{}) {
		return
	}
	offset := vec{0, 0, e.distance}
	before := e.cameraRotation().Rotate(offset)
	e.angle -= d.dx * .004
	e.tilt = max(-.96, min(2.12, e.tilt-d.dy*.004))
	rot := e.cameraRotation()
	if d.button == platform.MouseRight {
		delta := before.Sub(rot.Rotate(offset)).Add(rot.Rotate(d.travel))
		if e.play != nil {
			e.play.focus = e.play.focus.Add(delta)
		} else {
			e.focus = e.focus.Add(delta)
		}
	}
	*d = cameraDrag{button: d.button}
	e.layer = nil
	// Only the camera changed. Leave thousands of mesh proxies untouched.
	st, _ := world.StoreOf(e.view)
	e.poseCamera(st)
}

func (e *editor) poseCamera(st world.Store) {
	cam := st.Get(e.camera, world.TransformComponentID).(*world.Transform)
	cam.Rotation = e.cameraRotation()
	cam.Position = cam.Rotation.Rotate(vec{0, 0, e.distance}).Add(vec{0, .85, 0}).Add(e.focus)
	st.Touch() // edit worlds propagate only after a counted change
}

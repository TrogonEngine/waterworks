// Package input supplies The Waterworks' default bindings and its fixed
// tick action system. UI systems run before SystemName, gameplay after it.
package input

import (
	_ "embed"

	"github.com/trogonengine/trogon/core"
)

//go:embed actions.json
var defaults string

// SystemName is the point at which input becomes visible to gameplay.
const SystemName = "input.actions"

// Install registers an independent map per app. Before each tick the UI
// may set *core.InputCapture and change contexts on *core.ActionMap.
// Consumers read *core.ActionSnapshot until the next tick.
func Install(app *core.App) error {
	m, err := core.ParseActionMap([]byte(defaults))
	if err != nil {
		return err
	}
	err = app.AddSystem(core.FixedUpdate, core.System{
		Name:      SystemName,
		ReadsRes:  core.Types(core.T[*core.InputSnapshot]()),
		WritesRes: core.Types(core.T[*core.ActionMap](), core.T[*core.InputCapture](), core.T[*core.ActionSnapshot]()),
		Run: func(c *core.SystemCtx) {
			capture := c.MustResource[*core.InputCapture]()
			in := c.MustResource[*core.InputSnapshot]()
			a := c.MustResource[*core.ActionMap]().Step(in, *capture)
			if !capture.Gamepad {
				x, y := StickLook(in)
				a.LookX += x
				a.LookY += y
			}
			*c.MustResource[*core.ActionSnapshot]() = a
			*capture = core.InputCapture{}
		},
	})
	if err != nil {
		return err
	}
	app.SetResource(m)
	app.SetResource(new(core.InputCapture))
	app.SetResource(new(core.ActionSnapshot))
	return nil
}

// StickLook returns the right stick as mouse motion for one tick. Full
// deflection turns 2.5 radians a second at the default sensitivity, and
// the response is squared so small corrections stay precise.
func StickLook(in *core.InputSnapshot) (x, y float32) {
	if !in.Focused() {
		return 0, 0
	}
	const unitsPerTick = 2.5 / 60 / .0025
	curve := func(v float32) float32 { return v * max(v, -v) * unitsPerTick }
	return curve(in.Axis(2)), curve(in.Axis(3))
}

// InstallMenu routes the same input snapshot to the modal UI before
// gameplay. The independent button owners on both sides require release
// across context changes. The HUD leaves the existing capture untouched.
func InstallMenu(app *core.App, modal func() bool, out *core.ActionSnapshot) error {
	bindings, err := core.ParseActionMap([]byte(defaults))
	if err != nil {
		return err
	}
	bindings.SetContext("menu", true)
	all := core.InputCapture{Keyboard: true, Mouse: true, Gamepad: true}
	return app.AddSystem(core.FixedUpdate, core.System{
		Name: "input.menu", Before: []string{SystemName},
		ReadsRes:  core.Types(core.T[*core.InputSnapshot]()),
		WritesRes: core.Types(core.T[*core.InputCapture]()),
		Run: func(c *core.SystemCtx) {
			in := c.MustResource[*core.InputSnapshot]()
			capture := c.MustResource[*core.InputCapture]()
			if modal() {
				*out = bindings.Step(in, *capture)
				*capture = all
			} else {
				*out = bindings.Step(in, all)
			}
		},
	})
}

package main

import (
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/cmd/internal/gamepad"
	"github.com/trogonengine/waterworks/game/input"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// installPads connects the gamepads, if pads is not nil, to the client.
// takePause, if not nil, reports once that the player went away.
//
// A pad that goes away, a locked screen and a sleep each press the pause
// action, in the first tick after them. The client then handles them like
// the player's own pause, so the command is stamped with that tick and
// recorded (§15.14).
func installPads(app *core.App, c *client, pads *gamepad.Plugin, takePause func() bool) error {
	if err := app.AddSystem(core.FixedUpdate, core.System{
		Name: "client.device_pause", After: []string{input.SystemName}, Before: []string{"client.controls"},
		ReadsRes:  core.Types(core.T[*core.ActionMap]()),
		WritesRes: core.Types(core.T[*core.ActionSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			// Take both: outside play there is nothing to pause, and an old
			// request must not pause the game later.
			lost := pads != nil && pads.TakeDisconnect()
			away := takePause != nil && takePause()
			if c.menu.Screen() != menu.Play {
				return
			}
			if lost || away {
				ctx.MustResource[*core.ActionSnapshot]().Pressed |= ctx.MustResource[*core.ActionMap]().Action("pause")
			}
			if lost {
				c.menu.Warn("pad", "")
			}
		},
	}); err != nil {
		return err
	}
	if pads == nil {
		return nil
	}
	family := gamepad.Xbox // what the HUD's pad labels start as
	return app.AddSystem(core.PreUpdate, core.System{
		Name: "client.pad_labels", After: []string{gamepad.SystemName},
		ReadsRes: core.Types(core.T[*core.ActionMap](), core.T[platform.Window]()),
		Run: func(ctx *core.SystemCtx) {
			pads.SetDeadzone(c.prefs.StickDeadzone)
			// Wait for the HUD: the client loads it when the App starts.
			if pads.Connected() == 0 || pads.Family() == family || c.hud == nil {
				return
			}
			family = pads.Family()
			c.prompts.PadLabel = func(code uint16) string { return gamepad.Label(family, code, true) }
			w, _ := ctx.Resource[platform.Window]()
			c.loadHUD(ctx.MustResource[*core.ActionMap](), w)
		},
	})
}

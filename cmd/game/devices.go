//go:build !js

package main

import (
	"log/slog"
	"os"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/waterworks/cmd/internal/gamepad"
	desktop "github.com/trogonengine/waterworks/cmd/internal/session"
	"github.com/trogonengine/waterworks/game/input"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// newDevices returns the gamepad and desktop-session plugins for the
// windowed game. The session sets the app state before the client reads it
// to silence the audio, and before the pads decide whether to listen.
func newDevices(log *slog.Logger) (*gamepad.Plugin, *desktop.Plugin) {
	return gamepad.New(gamepad.Config{Logger: log, Mappings: os.Getenv("SDL_GAMECONTROLLERCONFIG")}),
		desktop.New(desktop.Config{Logger: log, Before: []string{"client.hit", gamepad.SystemName}})
}

// installDevices connects the plugins that are not nil to the client. Call
// it once the client's and the input package's systems are registered or
// will be: the order is resolved when the App starts.
//
// A pad that goes away, a locked screen and a sleep each press the pause
// action, in the first tick after them. The client then handles them like
// the player's own pause, so the command is stamped with that tick and
// recorded (§15.14).
func installDevices(app *core.App, c *client, pads *gamepad.Plugin, desk *desktop.Plugin) error {
	if err := app.AddSystem(core.FixedUpdate, core.System{
		Name: "client.device_pause", After: []string{input.SystemName}, Before: []string{"client.controls"},
		ReadsRes:  core.Types(core.T[*core.ActionMap]()),
		WritesRes: core.Types(core.T[*core.ActionSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			// Take both: outside play there is nothing to pause, and an old
			// request must not pause the game later.
			lost := pads != nil && pads.TakeDisconnect()
			away := desk != nil && desk.TakePause()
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
	if desk != nil {
		if err := app.AddSystem(core.PreUpdate, core.System{
			Name: "client.power", After: []string{desktop.SystemName},
			Run: func(*core.SystemCtx) { c.onBattery = desk.OnBattery() },
		}); err != nil {
			return err
		}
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

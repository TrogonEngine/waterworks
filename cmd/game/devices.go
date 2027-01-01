//go:build !js

package main

import (
	"log/slog"
	"os"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/waterworks/cmd/internal/gamepad"
	desktop "github.com/trogonengine/waterworks/cmd/internal/session"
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
func installDevices(app *core.App, c *client, pads *gamepad.Plugin, desk *desktop.Plugin) error {
	if desk == nil {
		return installPads(app, c, pads, nil)
	}
	if err := installPads(app, c, pads, desk.TakePause); err != nil {
		return err
	}
	return app.AddSystem(core.PreUpdate, core.System{
		Name: "client.power", After: []string{desktop.SystemName},
		Run: func(*core.SystemCtx) { c.onBattery = desk.OnBattery() },
	})
}

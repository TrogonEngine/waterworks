//go:build agentapi && !nullbackend

package main

import (
	"context"
	"image"
	"io/fs"

	"github.com/trogonengine/trogon/editor/uiscreen"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/ui/screen"
	"github.com/trogonengine/waterworks/cmd/internal/gamelook"
)

// drawScreens lets agents capture the world with a screen file of the
// project over it, in the game's colours (screen of viewport.capture).
func drawScreens(o *headless.Options) {
	o.Screen = func(_ context.Context, project fs.FS, name string, width, height int) (*image.RGBA, error) {
		return uiscreen.Picture(project, name, width, height, screen.Options{Look: gamelook.New()})
	}
}

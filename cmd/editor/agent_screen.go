//go:build agentapi

package main

import (
	"context"
	"image"
	"os"

	"github.com/trogonengine/trogon/editor/uiscreen"
	"github.com/trogonengine/ui/screen"
	"github.com/trogonengine/waterworks/cmd/internal/gamelook"
)

// agentScreen draws the project's screen files over agent captures, in the
// game's colours and as saved on disk. A link that leaves the project is not
// followed.
func agentScreen(project string) func(ctx context.Context, path string, width, height int) (*image.RGBA, error) {
	return func(_ context.Context, path string, width, height int) (*image.RGBA, error) {
		root, err := os.OpenRoot(project)
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		return uiscreen.Picture(root.FS(), path, width, height, screen.Options{Look: gamelook.New()})
	}
}

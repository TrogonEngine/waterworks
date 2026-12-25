//go:build agentapi

package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
)

var gameScreens = filepath.Join("..", "game", "screens")

func TestAgentScreen(t *testing.T) {
	project, outside := t.TempDir(), t.TempDir()
	if err := os.CopyFS(filepath.Join(project, "screens"), os.DirFS(gameScreens)); err != nil {
		t.Fatal(err)
	}
	draw := agentScreen(project)
	for _, name := range []string{"hud", "menu", "dialogue", "book"} {
		img, err := draw(t.Context(), "screens/"+name+".screen", 640, 360)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		ink := 0
		for i := 3; i < len(img.Pix); i += 4 {
			if img.Pix[i] > 0 {
				ink++
			}
		}
		if img.Rect != image.Rect(0, 0, 640, 360) || ink < 500 {
			t.Errorf("%s: %v with %d drawn pixels", name, img.Rect, ink)
		}
	}
	secret := filepath.Join(outside, "secret.screen")
	if err := os.WriteFile(secret, []byte(`Text { text: "secret" }`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(project, "link.screen")); err != nil {
		t.Skip("no symbolic links:", err)
	}
	if _, err := draw(t.Context(), "link.screen", 64, 36); err == nil {
		t.Error("a link out of the project was followed")
	}
}

// captureScreen captures the live editor's document with and without the
// HUD of the game: only the HUD's part of the picture differs.
func captureScreen(t *testing.T, c *agenthost.Conn, root string) {
	t.Helper()
	if err := os.CopyFS(filepath.Join(root, "screens"), os.DirFS(gameScreens)); err != nil {
		t.Fatal(err)
	}
	shot := func(screen string) image.Image {
		t.Helper()
		var res agent.CaptureResult
		c.OK(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:waterworks.scene", Width: 640, Height: 360, Settle: true, Screen: screen}, &res)
		img, err := png.Decode(bytes.NewReader(res.PNG))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	plain, with := shot(""), shot("screens/hud.screen")
	top, bottom := 0, 0
	for y := range 360 {
		for x := range 640 {
			if plain.At(x, y) == with.At(x, y) {
				continue
			}
			if y < 180 {
				top++
			} else {
				bottom++
			}
		}
	}
	if top != 0 || bottom < 500 {
		t.Errorf("the HUD changed %d pixels above the middle and %d below", top, bottom)
	}
}

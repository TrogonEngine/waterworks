//go:build agentapi && !nullbackend

package main

import (
	"bytes"
	"image/png"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
)

// TestAgentCapturesScreen: an agent sees the game's HUD over the world. The
// null backend draws nothing, so all of the picture's colour is the HUD's.
func TestAgentCapturesScreen(t *testing.T) {
	agenthost.Available(t)
	if testing.Short() {
		t.Skip("builds and runs the headless host; -short skips it")
	}
	bin := filepath.Join(t.TempDir(), "headless")
	agenthost.Build(t, bin, ".", "agentapi")
	h := startHost(t, bin, "null", "-agent-asset-root", filepath.Join("..", "game"))
	c := agenthost.Dial(t, h.socket)
	c.Open("builder", hostToken)
	c.OK(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	ink := func(screen string) (top, bottom int) {
		t.Helper()
		var res agent.CaptureResult
		c.OK(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1", Width: 320, Height: 180, Screen: screen}, &res)
		img, err := png.Decode(bytes.NewReader(res.PNG))
		if err != nil {
			t.Fatal(err)
		}
		for y := range 180 {
			for x := range 320 {
				if r, g, b, _ := img.At(x, y).RGBA(); r|g|b == 0 {
					continue
				} else if y < 90 {
					top++
				} else {
					bottom++
				}
			}
		}
		return top, bottom
	}
	if top, bottom := ink(""); top+bottom != 0 {
		t.Fatalf("the null backend drew %d pixels", top+bottom)
	}
	if top, bottom := ink("screens/hud.screen"); top != 0 || bottom < 500 {
		t.Errorf("the HUD has %d pixels above the middle and %d below", top, bottom)
	}
	if r := c.Call(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1", Screen: "screens/gone.screen"}); agenthost.Code(r) != "not_found" {
		t.Errorf("a screen that is not there: %+v", r.Error)
	}
}

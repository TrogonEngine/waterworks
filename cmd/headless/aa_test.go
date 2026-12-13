package main

import (
	"path/filepath"
	"testing"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render"
	"github.com/trogonengine/trogon/headless"
)

// The agent host never calls the PNG readback callback. Project flags
// must leave AA selection to the SDK so it is active during scene setup.
func TestAntiAliasingBeforeSceneBuild(t *testing.T) {
	var got render.AntiAliasing
	scenes := projectScenes()
	scenes["probe"] = func(app *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
		got = r.AntiAliasing()
		return headless.CubesScene(app, r, w, h)
	}
	cmd := headless.Command{Scenes: scenes, AddFlags: addProjectFlags}
	err := cmd.Run([]string{"-backend=null", "-scene=probe", "-aa=fxaa", "-width=64", "-height=36", "-out", filepath.Join(t.TempDir(), "probe.png")})
	if err != nil {
		t.Fatal(err)
	}
	if got != render.AAFXAA {
		t.Fatalf("scene built with %q, want fxaa", got)
	}
}

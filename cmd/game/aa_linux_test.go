//go:build linux && dev

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/render"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// Drive the actual menu, preset override and surface render pass in one window.
func TestAntiAliasingWindow(t *testing.T) {
	backend := os.Getenv("GOD3_TEST_PLATFORM")
	if backend == "" {
		t.Skip("requires an isolated display and a multisample-capable device")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	steps := []struct {
		screen menu.Screen
		focus  int
		mode   render.AntiAliasing
		key    uint16
	}{
		{menu.Main, 0, render.AAMSAA4x, platform.KeyDown},
		{menu.Main, 1, render.AAMSAA4x, platform.KeyEnter},
		{menu.Settings, 0, render.AAMSAA4x, platform.KeyDown},
		{menu.Settings, 1, render.AAMSAA4x, platform.KeyEnter},
		{menu.Video, 1, render.AAMSAA4x, platform.KeyDown},
		{menu.Video, 2, render.AAMSAA4x, platform.KeyDown},
		{menu.Video, 3, render.AAMSAA4x, platform.KeyDown},
		{menu.Video, 4, render.AAMSAA4x, platform.KeyRight},
		{menu.Video, 4, render.AAOff, platform.KeyRight},
		{menu.Video, 4, render.AAFXAA, platform.KeyRight},
		{menu.Video, 4, render.AAMSAA4x, platform.KeyLeft},
		{menu.Video, 4, render.AAFXAA, 0},
	}
	var after uint64
	var folder string
	stage := 0
	err := runClient(ctx, []string{"-platform=" + backend, "-preset=Default", "-aa=auto"}, func(c *client) {
		n := c.window.Stats().Images
		if stage >= len(steps) || n < after {
			return
		}
		step := steps[stage]
		if c.menu.Screen() != step.screen || c.menu.Panel(c.locale, c.prefs).Focus != step.focus {
			return
		}
		r := c.app.MustResource[gfx.Renderer]().(*render.Renderer)
		samples := r.Stats().SceneSamples
		if r.AntiAliasing() != step.mode || (step.mode == render.AAMSAA4x && samples != 4) || (step.mode != render.AAMSAA4x && samples != 1) {
			return
		}
		t.Logf("frame %d stage %d mode %s samples %d", n, stage, r.AntiAliasing(), samples)
		stage++
		after = n + 4
		if step.key == 0 {
			folder = c.dir
			c.app.RequestQuit()
			return
		}
		for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
			if !c.app.Input().Push(core.InputEvent{Kind: kind, Code: step.key, Device: core.DeviceKeyboard, Source: core.SourceAgent}) {
				c.fail(fmt.Errorf("input rejected at step %d", stage))
				return
			}
		}
	})
	if err != nil || stage != len(steps) {
		t.Fatal(stage, err)
	}
	saved, _, err := settings.Load(folder, settings.Defaults("en"))
	if err != nil || saved.AntiAliasing != "fxaa" {
		t.Fatal(saved, err)
	}
}

//go:build linux && dev

package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// TestPseudoLavapipe drives the real -pseudo launch and checks the
// composited menu and HUD against the labels tested by TestPseudoScreens.
//
//	GOD3_TEST_PSEUDO=1 VK_DRIVER_FILES=/usr/share/vulkan/icd.d/lvp_icd.x86_64.json \
//	  GOD3_GOLDEN_OUT=/tmp/pseudo go test -tags dev ./cmd/game -run '^TestPseudoLavapipe$' -count=1
func TestPseudoLavapipe(t *testing.T) {
	if os.Getenv("GOD3_TEST_PSEUDO") != "1" {
		t.Skip("requires isolated Xvfb and lavapipe")
	}
	const child = "GOD3_PSEUDO_CHILD"
	locale := os.Getenv(child)
	if locale == "" {
		for _, lang := range []string{"en", "pt-BR"} {
			t.Run(lang, func(t *testing.T) { runInXvfb(t, child, lang, lang, "TestPseudoLavapipe") })
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	out := os.Getenv("GOD3_GOLDEN_OUT")
	if out == "" {
		out = dir
	}
	if err := os.MkdirAll(out, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Second)
	defer cancel()
	steps := []struct {
		screen menu.Screen
		name   string
		next   uint16
	}{
		{menu.Notice, "notice", platform.KeyEnter}, // lavapipe is slow
		{menu.Main, "main", platform.KeyDown},
		{menu.Main, "", platform.KeyEnter},
		{menu.Settings, "settings", platform.KeyEnter},
		{menu.Audio, "audio", platform.KeyEscape},
		{menu.Settings, "", platform.KeyDown},
		{menu.Settings, "", platform.KeyEnter},
		{menu.Video, "video", platform.KeyEscape},
		{menu.Settings, "", platform.KeyEscape},
		{menu.Main, "", platform.KeyUp},
		{menu.Main, "", platform.KeyEnter},
		{menu.Play, "hud", platform.KeyEscape},
		{menu.Paused, "pause", 0},
	}
	stage := 0
	var after uint64
	var hudReady bool
	err := runClient(ctx, []string{"-platform=x11", "-preset=Low", "-pseudo"}, func(c *client) {
		n := c.window.Stats().Images
		// The first callback after preload sees the last presented
		// loading panel, before the main menu replaces it in Draw.
		if after == 0 {
			src := c.panel.Image()
			menus, ok := c.panel.(*screenHost)
			if c.sim.Tick() != 0 || src == nil || !ok || menus.last.Items[0].Key != "loading.progress" {
				c.fail(fmt.Errorf("expected a loading frame before the menu at tick zero"))
				return
			}
			path := filepath.Join(out, "m3-window-pseudo-"+locale+"-loading.png")
			if err := comparePresented(ctx, src, path, false); err != nil {
				c.fail(err)
				return
			}
			t.Logf("frame %d %s %v", n, path, src.Bounds().Size())
			after = n + 4
			return
		}
		if stage >= len(steps) || n < after {
			return
		}
		step := steps[stage]
		if c.menu.Screen() != step.screen {
			return
		}
		if stage == 0 {
			caps := c.app.MustResource[gfx.Renderer]().Caps()
			if caps.Backend != gfx.BackendVulkan || !strings.Contains(caps.Adapter, "llvmpipe") || c.prefs.Language != locale || !strings.HasPrefix(c.screen.Panel().Title, "[") {
				c.fail(fmt.Errorf("expected pseudo %s on lavapipe, got %s on %v", locale, c.prefs.Language, caps))
				return
			}
		}
		if step.name != "" {
			src := c.panel.Image()
			if step.screen == menu.Play {
				if c.screen.Fade != 0 {
					return
				}
				// The observer runs before draw. The previous present can
				// still contain a partial fade when the packet is opaque.
				if !hudReady {
					hudReady = true
					after = n + 2
					return
				}
				src = c.hud.Composite(&c.screen)
			}
			path := filepath.Join(out, "m3-window-pseudo-"+locale+"-"+step.name+".png")
			if err := comparePresented(ctx, src, path, step.screen == menu.Play); err != nil {
				c.fail(err)
				return
			}
			t.Logf("frame %d %s %v", n, path, src.Bounds().Size())
		}
		stage++
		after = n + 4
		if step.next == 0 {
			c.app.RequestQuit()
			return
		}
		for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
			if !c.app.Input().Push(core.InputEvent{Kind: kind, Code: step.next, Device: core.DeviceKeyboard, Source: core.SourceAgent}) {
				c.fail(fmt.Errorf("input rejected at %d", stage))
				return
			}
		}
	})
	if err != nil || stage != len(steps) {
		t.Fatalf("stage %d of %d: %v", stage, len(steps), err)
	}
}

func comparePresented(ctx context.Context, src *image.RGBA, path string, hud bool) error {
	if src == nil {
		return fmt.Errorf("%s missing overlay", path)
	}
	data, err := captureX11(ctx)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	screen, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if screen.Bounds() != image.Rect(0, 0, 1280, 720) {
		return fmt.Errorf("unexpected surface %v", screen.Bounds())
	}
	size := src.Bounds().Size()
	origin := screen.Bounds().Size().Sub(size).Div(2)
	if hud {
		origin.Y = 720 - size.Y - 34
	}
	got := image.NewRGBA(src.Bounds())
	draw.Draw(got, got.Bounds(), screen, origin, draw.Src)
	for i, want := range src.Pix {
		if a := src.Pix[i/4*4+3]; hud && a == 0 || !hud && a < 255 {
			continue // the scene shows through unused HUD rows, and around a menu
		}
		delta := int(want) - int(got.Pix[i])
		// HUD goes through an sRGB texture and tone mapper, menus do not.
		if delta != 0 && (!hud || delta < -1 || delta > 1) {
			return fmt.Errorf("%s pixel %d,%d channel %d got %d want %d", path, i/4%size.X, i/src.Stride, i%4, got.Pix[i], want)
		}
	}
	return nil
}

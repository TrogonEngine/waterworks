//go:build linux && dev

package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// Use a fresh process per backend on a disposable display. Keep the
// command-line selection, swapchain and menu drawing path intact.
func TestPlatformMenu(t *testing.T) {
	backend := os.Getenv("GOD3_TEST_PLATFORM")
	if backend == "" {
		t.Skip("set GOD3_TEST_PLATFORM to x11 or wayland in an isolated display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var images uint64
	err := runClient(ctx, []string{"-platform=" + backend}, func(c *client) {
		n := c.window.Stats().Images
		// A software driver's notice may already cover the main menu.
		if screen := c.menu.Screen(); n < 3 || screen != menu.Main && screen != menu.Notice || c.panel.Image() == nil {
			return
		}
		images = n
		c.app.RequestQuit()
	})
	if err != nil || images < 3 {
		t.Fatal(backend, images, err)
	}
	t.Logf("main menu on %s after %d swapchain images", backend, images)
}

// TestScaledX11Menu needs a focused, isolated X11 window with Xft.dpi 144.
// The X server must not receive physical mouse input during the test.
func TestScaledX11Menu(t *testing.T) {
	if os.Getenv("GOD3_TEST_SCALED_X11") != "1" {
		t.Skip("requires isolated X11 at scale 1.5")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	stage := 0
	var next uint64
	var yaw, pitch float32
	err := runClient(ctx, []string{"-platform=x11"}, func(c *client) {
		n := c.window.Stats().Images
		if !c.window.Focused() || n < 3 || n < next {
			return
		}
		w, h := c.window.FramebufferSize()
		if c.window.ScaleFactor() != 1.5 || w != 1920 || h != 1080 || c.uiScale() != 1.5 {
			t.Errorf("unexpected surface %dx%d DPI %v scale %v", w, h, c.window.ScaleFactor(), c.uiScale())
			c.app.RequestQuit()
			return
		}
		click := func(y float32) {
			// At x=1170 the pointer falls outside an unscaled 400 px panel.
			in := c.app.Input()
			in.Push(core.InputEvent{Kind: core.InputPointer, Device: core.DeviceMouse, X: 1170, Y: y})
			for _, k := range []core.InputKind{core.InputPress, core.InputRelease} {
				in.Push(core.InputEvent{Kind: k, Device: core.DeviceMouse})
			}
		}
		key := func(code uint16) {
			for _, k := range []core.InputKind{core.InputPress, core.InputRelease} {
				c.app.Input().Push(core.InputEvent{Kind: k, Device: core.DeviceKeyboard, Code: code})
			}
		}
		switch stage {
		case 0:
			click(436)
		case 1:
			if c.menu.Screen() != menu.Play {
				return
			}
			yaw, pitch = c.sim.Angles()
			next = n + 60
			stage++
			return
		case 2:
			if y, p := c.sim.Angles(); y != yaw || p != pitch || !c.window.PointerLocked() {
				t.Errorf("stationary look changed (%v,%v) to (%v,%v), locked %v", yaw, pitch, y, p, c.window.PointerLocked())
			}
			key(platform.KeyEscape)
		case 3:
			if c.menu.Screen() != menu.Paused {
				return
			}
			click(415)
		case 4:
			if c.menu.Screen() != menu.Play {
				return
			}
			c.app.RequestQuit()
		default:
			return
		}
		stage++
		next = n + 4
	})
	if err != nil || stage != 5 {
		t.Fatalf("stage %d: %v", stage, err)
	}
}

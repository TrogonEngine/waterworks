//go:build linux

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
	"github.com/trogonengine/waterworks/game/session"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// TestSwapInWindow replaces the session and the view world of the real
// game twice, then restarts the game and continues from the save.
func TestSwapInWindow(t *testing.T) {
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
	play := func(steps []func(c *client) bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		stage := 0
		var after uint64
		if err := runClient(ctx, []string{"-platform=" + backend, "-preset=Low"}, func(c *client) {
			n := c.window.Stats().Images
			if n < after || n < 3 {
				return
			}
			if stage == len(steps) {
				c.app.RequestQuit()
				return
			}
			if steps[stage](c) {
				stage++
				after = n + 3
			}
		}); err != nil || stage != len(steps) {
			t.Fatalf("stage %d: %v", stage, err)
		}
	}
	key := func(codes ...uint16) func(*client) bool {
		return func(c *client) bool {
			for _, code := range codes {
				for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
					c.app.Input().Push(core.InputEvent{Kind: kind, Code: code})
				}
			}
			return true
		}
	}
	playing := func(c *client) bool {
		return c.menu.Screen() == menu.Play && c.incoming == nil && !c.sim.Paused() && c.sim.Tick() > 20
	}
	// The game says so when it runs without a graphics card, as it does here
	// under a software driver.
	dismiss := func(c *client) bool {
		if c.menu.Screen() == menu.Notice {
			key(platform.KeyEnter)(c)
			return false
		}
		return c.menu.Screen() == menu.Main
	}
	settled := func(*client) bool { return true } // a notice opens in the first tick
	var first *session.Session
	var saved uint64
	play([]func(*client) bool{
		settled, dismiss, key(platform.KeyEnter), playing, key(platform.KeyEscape),
		key(platform.KeyDown), key(platform.KeyDown), key(platform.KeyDown), key(platform.KeyEnter), // save and return
		func(c *client) bool { first = c.sim; return c.menu.Screen() == menu.Main },
		key(platform.KeyUp), key(platform.KeyEnter), key(platform.KeyUp), key(platform.KeyEnter), // new game, yes
		func(c *client) bool { return playing(c) && c.sim != first },
		func(c *client) bool { saved = c.sim.Tick(); return true },
	})
	play([]func(*client) bool{
		settled, dismiss, func(c *client) bool { return c.menu.Saved == menu.GoodSave },
		key(platform.KeyEnter),
		func(c *client) bool { return playing(c) && c.sim.Tick() > saved },
	})
}

//go:build dev

package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/session"
)

// Run in an isolated window server. Only the events are injected. The
// renderer, cursor mode, menu, action map and recording are the game's.
func TestFocusLossPausesAndRecords(t *testing.T) {
	if os.Getenv("GOD3_TEST_POINTER") != "1" {
		t.Skip("requires an isolated display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	file := filepath.Join(dir, "focus.replay")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stage := 0
	var want session.Result
	err := runClient(ctx, []string{"-record", file}, func(c *client) {
		if !c.window.Focused() || c.window.Stats().Images == 0 {
			return
		}
		send := func(e core.InputEvent) {
			if !c.app.Input().Push(e) {
				t.Error("rejected input")
				c.app.RequestQuit()
			}
		}
		key := func(code uint16) {
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				send(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: code})
			}
		}
		locked := c.window.PointerLocked()
		switch stage {
		case 0:
			if locked || !c.prefs.PauseUnfocused {
				t.Error("unexpected main menu defaults")
			}
			key(platform.KeyEnter)
		case 1:
			if !locked {
				return
			}
			for _, x := range []float32{10, 24, -4} {
				send(core.InputEvent{Kind: core.InputMotion, X: x, Y: 2})
			}
		case 2:
			yaw, pitch := c.sim.Angles()
			if yaw == 0 {
				return
			}
			if math.Abs(float64(yaw)-.075) > .00001 || math.Abs(float64(pitch)-.015) > .00001 {
				t.Error("motion not summed", yaw, pitch)
			}
			send(core.InputEvent{Kind: core.InputFocus})
		case 3:
			if !c.sim.Paused() || locked {
				return
			}
			send(core.InputEvent{Kind: core.InputFocus, X: 1})
		case 4:
			key(platform.KeyEscape)
		case 5:
			if c.sim.Paused() || !locked {
				return
			}
			key(platform.KeyEscape)
		case 6:
			if !c.sim.Paused() || locked {
				return
			}
			want = session.Result{Ticks: c.sim.Tick(), Hash: c.sim.Hash()}
			c.app.RequestQuit()
		default:
			return
		}
		stage++
	})
	if err != nil || stage != 7 {
		t.Fatal("stage", stage, err)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := session.Replay(f)
	if err != nil || got != want {
		t.Fatal(got, want, err)
	}
	t.Logf("locked, paused on blur, resumed, unlocked, replay %d ticks %016x", got.Ticks, got.Hash)
}

// Run on an isolated display. Exercise real texture swaps every 120 frames
// after warming the menu, the HUD and the renderer.
func TestWindowHUDAllocations(t *testing.T) {
	if os.Getenv("GOD3_TEST_POINTER") != "1" {
		t.Skip("requires an isolated display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	started := false
	frames, n := 0, 0
	var objects, bytes uint64
	err := runClient(ctx, []string{"-measure-ui"}, func(c *client) {
		if !c.window.Focused() || c.window.Stats().Images == 0 {
			return
		}
		if !started {
			started = true
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				c.app.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: platform.KeyEnter})
			}
			return
		}
		if c.screen.Objective == 0 {
			return
		}
		frames++
		if frames <= 60 {
			return
		}
		if frames > 61 {
			fr := c.metrics.Stats().Last
			if fr.DrawHalves > 0 && fr.UISamples >= 2 {
				objects += fr.UIAllocs
				bytes += fr.UIBytes
				n++
				if n%120 == 1 {
					t.Log("swap", n, fr.UIAllocs, fr.UIBytes)
				}
			}
		}
		if n == 360 {
			c.app.RequestQuit()
			return
		}
		c.screen.Objective = c.hud.ID(objectives[n/120])
	})
	if err != nil || n != 360 {
		t.Fatal(n, err)
	}
	t.Logf("%d measured frames, %.2f objects and %.2f bytes/frame", n, float64(objects)/360, float64(bytes)/360)
	if objects > 32*360 || bytes > 4096*360 {
		t.Error("HUD exceeded average budget")
	}
}

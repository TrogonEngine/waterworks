//go:build dev

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// TestBookWindow walks the room 6 route and drives the actual modal input
// path. Run in an isolated display at 1x with a 1280x720 client area.
func TestBookWindow(t *testing.T) {
	backend := os.Getenv("GOD3_TEST_BOOK")
	if backend == "" {
		t.Skip("set GOD3_TEST_BOOK=x11 or wayland on an isolated display")
	}
	runBookWindow(t, backend, nil, nil)
}

// Observe each step after the corresponding panel reached the swapchain.
// An empty line at the last step means gameplay has resumed.
func runBookWindow(t *testing.T, backend string, flags []string, observe func(*client, int, string) error) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Chdir("../..")
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	var dev development
	dev.bench.room = "6"
	if err := dev.prepareBench(); err != nil {
		t.Fatal(err)
	}
	dev.route.Mutation = nil
	dev.route.Capture = true
	data, err := json.Marshal(dev.route)
	if err != nil {
		t.Fatal(err)
	}
	route := filepath.Join(dir, "book.json")
	if err := os.WriteFile(route, data, 0600); err != nil {
		t.Fatal(err)
	}
	timeout := 40 * time.Second
	if observe != nil {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	type step struct {
		line          string
		key           uint16
		wheel, clickX float32
	}
	steps := []step{
		{key: platform.KeyE},
		{line: "book.1.1", wheel: 3},
		{line: "book.1.4", key: platform.KeyPageDown},
		{line: "book.2.1", wheel: 3},
		{line: "book.2.4", clickX: 640},
		{line: "book.3.1", wheel: 3},
		{line: "book.3.4", key: platform.KeyPageUp},
		{line: "book.2.1", clickX: 872},
	}
	stage := 0
	// Allow the room materials to finish streaming before opening the book.
	after := uint64(60)
	var ready uint64
	var captureErr error
	capture := func(c *client, n uint64, line string) bool {
		if observe == nil {
			return true
		}
		if ready == 0 {
			ready = n + 3
			return false
		}
		if n < ready {
			return false
		}
		if captureErr = observe(c, stage, line); captureErr != nil {
			c.app.RequestQuit()
			return false
		}
		ready = 0
		return true
	}
	err = runClient(ctx, append([]string{"-platform=" + backend, "-preview-scenario=" + route}, flags...), func(c *client) {
		n := c.window.Stats().Images
		if captureErr != nil || n <= after || !c.sim.AtBook() {
			return
		}
		if stage == len(steps) {
			if c.menu.Screen() == menu.Play && !c.sim.Paused() && capture(c, n, "") {
				stage++
				c.app.RequestQuit()
			}
			return
		}
		if stage > len(steps) {
			return
		}
		s := steps[stage]
		if s.line == "" {
			if c.menu.Screen() != menu.Play {
				return
			}
		} else if c.menu.Screen() != menu.Book || !c.sim.Paused() || c.screen.Panel().Items[0].Key != s.line {
			return
		}
		if stage != 0 && !capture(c, n, s.line) {
			return
		}
		push := func(e core.InputEvent) {
			e.Source = core.SourceAgent
			if !c.app.Input().Push(e) {
				t.Error("input rejected")
				c.app.RequestQuit()
			}
		}
		switch {
		case s.wheel != 0:
			push(core.InputEvent{Kind: core.InputScroll, Device: core.DeviceMouse, Y: s.wheel})
		case s.clickX != 0:
			push(core.InputEvent{Kind: core.InputPointer, Device: core.DeviceMouse, X: s.clickX, Y: 478})
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				push(core.InputEvent{Kind: kind, Device: core.DeviceMouse})
			}
		default:
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: s.key})
			}
		}
		t.Logf("image %d step %d %s", n, stage, s.line)
		stage++
		after = n + 1
	})
	if captureErr != nil {
		t.Fatalf("step %d: %v", stage, captureErr)
	}
	if err != nil || stage != len(steps)+1 {
		t.Fatalf("step %d: %v", stage, err)
	}
}

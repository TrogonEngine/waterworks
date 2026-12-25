//go:build linux && dev

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/session"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// TestTenderWindow starts at the socket after a complete walk from the
// entry. Gamepad south accepts the greeting, E powers the pumps, and
// Enter dismisses the two-line sample code.
func TestTenderWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_TENDER") != "1" {
		t.Skip("requires Xvfb and Vulkan")
	}
	const child = "GOD3_TENDER_CHILD"
	name := os.Getenv(child)
	if name == "" {
		for _, lang := range []string{"en", "pt-BR"} {
			for _, variant := range []string{lang, lang + "-pseudo"} {
				t.Run(variant, func(t *testing.T) { runInXvfb(t, child, variant, lang, "TestTenderWindow") })
			}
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
	data, err := json.Marshal(socketRoute(t))
	if err != nil {
		t.Fatal(err)
	}
	route := filepath.Join(dir, "socket.json")
	if err := os.WriteFile(route, data, 0600); err != nil {
		t.Fatal(err)
	}
	flags := []string{"-platform=x11", "-preset=Low", "-preview-scenario=" + route}
	if strings.HasSuffix(name, "-pseudo") {
		flags = append(flags, "-pseudo")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Second)
	defer cancel()
	stage := 0
	var ready uint64
	err = runClient(ctx, flags, func(c *client) {
		n := c.window.Stats().Images
		if n < ready {
			return
		}
		tap := func(device core.InputDevice, code uint16) {
			for _, k := range []core.InputKind{core.InputPress, core.InputRelease} {
				if !c.app.Input().Push(core.InputEvent{Kind: k, Source: core.SourceAgent, Device: device, Code: code}) {
					c.fail(fmt.Errorf("input rejected"))
				}
			}
			stage++
			ready = n + 4
		}
		switch stage {
		case 0, 2:
			if c.menu.Screen() != menu.Dialogue {
				return
			}
			if ready == 0 {
				ready = n + 5
				return
			}
			line := session.TenderGreeting
			if stage == 2 {
				line = session.TenderCode
			}
			panel := c.screen.Panel()
			if c.prefs.Language != strings.TrimSuffix(name, "-pseudo") || strings.HasPrefix(panel.Title, "[") != strings.HasSuffix(name, "-pseudo") {
				c.fail(fmt.Errorf("variant %s rendered %q in %s", name, panel.Title, c.prefs.Language))
				return
			}
			if !c.sim.Paused() || c.sim.ActiveDialogue() != line || panel.Count != int(line)+1 {
				c.fail(fmt.Errorf("wrong dialogue at stage %d", stage))
				return
			}
			file := filepath.Join(out, fmt.Sprintf("m3-window-%s-tender-%d.png", name, line))
			if err := comparePresented(ctx, c.panel.Image(), file, false); err != nil {
				c.fail(err)
				return
			}
			t.Logf("image %d at tick %d: %s", n, c.sim.Tick(), file)
			if stage == 0 {
				tap(core.DeviceGamepad, 0)
			} else {
				tap(core.DeviceKeyboard, platform.KeyEnter)
			}
		case 1:
			if c.menu.Screen() != menu.Play || c.sim.Paused() {
				return
			}
			if !c.sim.Hall().Carrying || c.sim.Hall().Pumps {
				c.fail(fmt.Errorf("continue used the fuse"))
				return
			}
			id := c.hud.Variant("hud.insert", int(core.DeviceGamepad))
			if id == c.hud.ID("hud.insert") || c.screen.Prompt != id || c.screen.Objective != c.hud.Variant("hud.socket", int(core.DeviceGamepad)) || c.screen.Subtitle != c.hud.ID("dialogue.greeting") || c.screen.Carried != menu.FuseIcon {
				c.fail(fmt.Errorf("expected gamepad insert prompt %d, got %d", id, c.screen.Prompt))
				return
			}
			file := filepath.Join(out, "m3-window-"+name+"-insert-pad.png")
			if err := comparePresented(ctx, c.hud.Composite(&c.screen), file, true); err != nil {
				c.fail(err)
				return
			}
			tap(core.DeviceKeyboard, platform.KeyE)
		case 3:
			if c.menu.Screen() == menu.Play && !c.sim.Paused() && c.sim.Hall().Pumps && c.sim.ActiveDialogue() == 0 {
				if c.screen.Caption == 0 || c.screen.Caption != c.hud.ID("hud.pumpsStart") || c.screen.Subtitle != c.hud.ID("hud.store") {
					c.fail(fmt.Errorf("missing pump caption or sample code"))
					return
				}
				file := filepath.Join(out, "m3-window-"+name+"-pumps.png")
				if err := comparePresented(ctx, c.hud.Composite(&c.screen), file, true); err != nil {
					c.fail(err)
					return
				}
				stage++
				c.app.RequestQuit()
			}
		}
	})
	if err != nil || stage != 4 {
		t.Fatalf("stage %d: %v", stage, err)
	}
}

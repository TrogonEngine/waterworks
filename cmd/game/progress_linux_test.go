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
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// Run on a private display with a disposable profile. Exercise normal game
// startup, input bindings, menu layout and the first tick after Continue.
func TestCampaignWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_CAMPAIGN") != "1" {
		t.Skip("set GOD3_TEST_CAMPAIGN=1 for an isolated Xvfb run")
	}
	const child = "WATERWORKS_CAMPAIGN_DISPLAY"
	if os.Getenv(child) == "" {
		runInXvfb(t, child, "continue", "pt-BR", "TestCampaignWindow")
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Chdir("../..")
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	paths, err := core.PreparePaths(settings.AppID, nil)
	if err != nil {
		t.Fatal(err)
	}
	files := campaignFiles{dir: paths.Saves}
	want := session.Progress{Powered: true, Pumps: true}
	if err := files.save(want); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	var first uint64
	var sent, resumed bool
	err = runClient(ctx, []string{"-platform=x11", "-preset=Low", "-campaign"}, func(c *client) {
		n := c.window.Stats().Images
		if sent {
			if c.menu.Screen() == menu.Play && c.sim.SimulationTick() > 0 {
				resumed = c.sim.Progress() == want
				t.Logf("resumed on image %d at %v, power %v, pumps %v", n, c.sim.Position(), c.sim.Hall().Powered, c.sim.Hall().Pumps)
				c.app.RequestQuit()
			}
			return
		}
		if first == 0 {
			first = n
			return
		}
		if n < first+5 {
			return
		}
		p := c.screen.Panel()
		if c.menu.Screen() != menu.Main || p.Action(1) != "menu.continue" || p.Focus != 1 {
			t.Error("Continue not selected", p.Action(1), c.saveNotice)
			c.app.RequestQuit()
			return
		}
		if out := os.Getenv("GOD3_GOLDEN_OUT"); out != "" {
			data, e := captureX11(ctx)
			if e == nil {
				e = os.WriteFile(filepath.Join(out, "continue.png"), data, 0600)
			}
			if e != nil {
				t.Error(e)
			}
		}
		sent = true
		c.app.Input().SetAccepted(core.Sources(core.SourceAgent))
		for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
			if !c.app.Input().Push(core.InputEvent{Source: core.SourceAgent, Kind: kind, Device: core.DeviceKeyboard, Code: platform.KeyEnter}) {
				t.Error("Enter rejected")
				c.app.RequestQuit()
			}
		}
	})
	if err != nil || !resumed {
		t.Fatalf("pressed Enter %v, resumed %v: %v", sent, resumed, err)
	}
}

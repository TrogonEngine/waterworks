// Command game, built for the browser, runs rooms 1 to 3 of The Waterworks
// in the page that cmd/web builds and serves (§15.17, §16.7).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	worldplugin "github.com/trogonengine/trogon/core/world"
	diag "github.com/trogonengine/trogon/diagnostics"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/scenerender"
	"github.com/trogonengine/trogon/render/wgpu"
	"github.com/trogonengine/trogon/render/window"
	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/cmd/internal/buildinfo"
	"github.com/trogonengine/waterworks/cmd/internal/gamepad"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/game/content"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// heapBudget is the most memory the browser build may use (§15.17). Pages
// a wasm program once took never go back to the browser, so the limit is
// set before anything loads. TestBrowser checks it over rooms 1 to 3.
const heapBudget = 256 << 20

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "game:", err)
		hostPage.Call("failed", err.Error())
		os.Exit(1)
	}
}

func run() (err error) {
	debug.SetMemoryLimit(heapBudget)
	log := slog.New(core.NewRedactHandler(slog.NewTextHandler(os.Stderr, nil)))
	pak := hostPage.Get("pak")
	content.Use(pagePak{pak}, pak.Get("size").Int())

	var dev development
	if err := dev.open(); err != nil {
		return err
	}
	defaults := settings.Defaults(text.FirstRunLocale(os.Getenv, "en", "pt-BR"))
	defaults.Preset = "" // the adapter chooses it, as on a desktop
	prefs, err := loadPrefs(defaults)
	if err != nil {
		return err
	}
	cat, err := text.Load(loc.Files, prefs.Language, false, log)
	if err != nil {
		return err
	}
	// The page is full size and the browser paces its frames. It has no
	// software driver to fall back to: the page says so before it loads this.
	win := window.New(window.Config{
		Title: cat.Format("game.title", 0, nil), AppID: settings.AppID,
		Width: 1280, Height: 720, NoFallback: true, Logger: log,
	})
	src := assets.NewMemSource()
	var startup startupLoad
	for _, mesh := range testscene.WaterworksAssets() {
		if err := errors.Join(startup.add(mesh), src.Put(mesh)); err != nil {
			return err
		}
	}
	choosePreset := prefs.Preset == ""
	if choosePreset {
		prefs.Preset = "Default"
	}
	sim, err := session.NewStreaming(dev.seed(), prefs)
	if err != nil {
		return err
	}
	live := func() *session.Session { return sim }
	defer func() { err = errors.Join(err, live().Close()) }()
	if err := sim.UseWindowDriver(); err != nil {
		return err
	}
	journal, err := save.NewJournal(sim, true, prefs)
	if err != nil {
		return err
	}
	files, every := dev.screens()
	menus, err := newScreenHost(newPanelHost(), files, every)
	if err != nil {
		return err
	}
	defer menus.Close()
	hud, err := newHUDScreen(files, every)
	if err != nil {
		return err
	}
	defer hud.Close()
	c := &client{
		buildLabel: buildinfo.Current().Label(),
		audioMode:  "stereo", loading: &startup, choosePreset: choosePreset, window: win, sim: sim, prefs: prefs,
		locale: cat, dev: &dev, panel: menus, hud: &gameHUD{hudScreen: hud}, monitor: sim.ScriptMonitor(),
	}
	live = func() *session.Session { return c.sim }
	if c.menu.Licences, err = creditLines(); err != nil {
		return err
	}
	c.saves = newSaver(journal, "", c.buildLabel, log)
	c.saves.slot.Store = pageFiles{hostPage.Get("files")}
	c.refreshSaves()
	c.menu.ShowMain()
	// No reports: there is no directory for them, and the one thread that
	// hangs would be the watchdog's too.
	metrics := diag.New(diag.Config{HitchThreshold: -1, HangLimit: -1})
	c.metrics = metrics
	pads := gamepad.New(gamepad.Config{Logger: log})
	app := core.NewApp(pads, metrics, win, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(render.Config{Logger: log}), worldplugin.New(),
		assets.NewPlugin(assets.Config{Source: src, Log: log}), scenerender.New(scenerender.Config{Surface: true, World: "view", Log: log}), c)
	if err := errors.Join(trogon.ParallelSystems(app, 0), input.Install(app), installPads(app, c, pads, nil), c.followPage(app), c.watchPage(app, log), dev.page(app, c)); err != nil {
		return err
	}
	err = errors.Join(win.Drive(context.Background(), app), c.err, c.saves.Err())
	logAudioStats(log, c.audioMode, c.output)
	return err
}

// watchPage tells the page when the menu can be used, which ends the load
// the gate measures, and warns once when the game passes its heap budget.
func (c *client) watchPage(app *core.App, log *slog.Logger) error {
	ready, over := false, false
	frame := 0
	return app.AddSystem(core.Update, core.System{Name: "client.page", After: []string{"client.menu"}, Run: func(*core.SystemCtx) {
		if c.loading != nil {
			return
		}
		if !ready {
			ready = true
			hostPage.Call("ready")
		}
		if frame++; over || frame%600 != 0 {
			return
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		if m.Sys > heapBudget {
			over = true
			log.Warn("over the heap budget", "bytes", m.Sys, "budget", heapBudget)
		}
	}})
}

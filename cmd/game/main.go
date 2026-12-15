// Command game runs The Waterworks. Build with -tags dev to record or
// verify input. The release binary has no recording or profiling flags.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/trogonengine/assets"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/perf"
	"github.com/trogonengine/core/script"
	worldplugin "github.com/trogonengine/core/world"
	diag "github.com/trogonengine/diagnostics"
	audio "github.com/trogonengine/mixer"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/scenerender"
	"github.com/trogonengine/render/wgpu"
	"github.com/trogonengine/render/window"
	"github.com/trogonengine/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/cmd/internal/buildinfo"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/cmd/internal/windowcfg"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func init() { runtime.LockOSThread() }

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "game:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	return runClient(context.Background(), args, nil)
}

func runClient(ctx context.Context, args []string, observe func(*client)) (err error) {
	fs := flag.NewFlagSet("game", flag.ContinueOnError)
	platform := fs.String("platform", os.Getenv("GOD3_PLATFORM"), "Linux window platform (x11 or wayland)")
	soundMode := fs.String("audio-mode", "stereo", "spatial output (stereo, headphones, quad, 5.1, 7.1 or 7.1.4)")
	aa := windowcfg.AntiAliasing(fs, "saved setting")
	preset := fs.String("preset", "", "video preset (Low, Default or High)")
	budget := fs.Uint("vram-mib", 1024, "VRAM budget in MiB; the device's own report applies when it is lower (zero for the report alone)")
	scale := fs.Float64("resolution-scale", 1, "3D resolution scale (0.5, 0.75 or 1)")
	pathsOnly := fs.Bool("print-paths", false, "show resolved user directories and exit")
	version := fs.Bool("version", false, "print build and linked module revisions as JSON and exit")
	var dev development
	dev.flags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *version {
		return json.NewEncoder(os.Stdout).Encode(buildinfo.Current())
	}
	if _, err := audio.SpatialChannels(*soundMode); err != nil {
		return err
	}
	if *budget > 1<<20 {
		return fmt.Errorf("invalid VRAM budget")
	}
	if *scale != .5 && *scale != .75 && *scale != 1 {
		return fmt.Errorf("invalid resolution scale %g", *scale)
	}
	if ok, err := dev.playback(); ok {
		return err
	}
	log := slog.New(core.NewRedactHandler(slog.NewTextHandler(os.Stderr, nil)))
	paths, err := core.PreparePaths(settings.AppID, log)
	if err != nil {
		return err
	}
	if *pathsOnly {
		return json.NewEncoder(os.Stdout).Encode(writtenPaths(paths))
	}
	// One running copy per user, so saves never interleave (§15.19).
	lock, err := lockInstance(paths.Lock)
	if err != nil {
		return err
	}
	if lock != nil {
		defer lock.Close()
	}
	reports, log := openReports(paths, log)
	defer func() { reports.close(err) }()
	defer reports.onPanic()
	locale := text.FirstRunLocale(os.Getenv, "en", "pt-BR")
	defaults := settings.Defaults(locale)
	// Leave the preset unset until the adapter has been selected. An
	// existing valid preference and an explicit bench preset take priority.
	defaults.Preset = ""
	prefs, backup, err := settings.Load(paths.Settings, defaults)
	if err != nil {
		return err
	}
	if backup != "" {
		log.Warn("moved corrupt settings", "backup", backup)
	}
	files, language := dev.catalogue(loc.Files, prefs.Language)
	cat, err := text.Load(files, language, dev.pseudo(), log)
	if err != nil {
		return err
	}
	if err := selectPlatform(*platform, log); err != nil {
		return err
	}
	wc := windowConfig(cat.Format("game.title", 0, nil), prefs.VSync, log)
	dev.window(&wc, &prefs)
	if *aa != "" {
		prefs.AntiAliasing = string(*aa)
	}
	if *preset != "" {
		switch *preset {
		case "Low", "Default", "High":
			prefs.Preset = *preset
		default:
			return fmt.Errorf("invalid preset %q", *preset)
		}
	}
	var resolutionScale float32
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "resolution-scale" {
			resolutionScale = float32(*scale)
		}
	})
	win := window.New(wc)
	src := assets.NewMemSource()
	var startup startupLoad
	for _, mesh := range testscene.WaterworksAssets() {
		if err := startup.add(mesh); err != nil {
			return err
		}
		if err := src.Put(mesh); err != nil {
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
	defer func() { live().Close() }()
	if err := sim.UseWindowDriver(); err != nil {
		return err
	}
	journal, err := save.NewJournal(sim, true, prefs)
	if err != nil {
		return err
	}
	client := &client{
		buildLabel: buildinfo.Current().Label(),
		audioMode:  *soundMode, loading: &startup, choosePreset: choosePreset, window: win, sim: sim, prefs: prefs,
		locale: cat, dir: paths.Settings, dev: &dev, panel: newPanelHost(), hud: &gameHUD{},
		monitor: sim.ScriptMonitor(), scaleFlag: resolutionScale,
	}
	live = func() *session.Session { return client.sim }
	if client.menu.Licences, err = creditLines(); err != nil {
		return err
	}
	// Scripted runs neither offer nor replace the player's save.
	if !dev.scripted() {
		client.saves = newSaver(journal, paths.Saves, buildinfo.Current().Label(), log)
		client.refreshSaves()
		client.menu.ShowMain()
	}
	dc := diagnosticConfig("", sim.ScriptMonitor())
	dev.observe(&dc, win)
	// The benchmark warmup must run on the loaded scene. Otherwise a
	// slow shader build can consume the traversal's first menu action.
	if onFrame := dc.OnFrame; onFrame != nil {
		dc.OnFrame = func(f perf.FrameStats) {
			if client.loading == nil {
				onFrame(f)
			}
		}
	}
	metrics := reports.attach(dc, live, func() bool { return client.loading == nil })
	client.metrics = metrics
	pads, desk := newDevices(log)
	app := core.NewApp(desk, pads, metrics, win, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(render.Config{Logger: log, VRAMBudget: uint64(*budget) << 20, ResolutionScale: resolutionScale}), worldplugin.New(), assets.NewPlugin(assets.Config{Source: src, Log: log}), scenerender.New(scenerender.Config{Surface: true, World: "view", Log: log}), client)
	if err := input.Install(app); err != nil {
		return err
	}
	if err := installDevices(app, client, pads, desk); err != nil {
		return err
	}
	if err := dev.setup(app, client); err != nil {
		return err
	}
	if observe != nil {
		if err := app.AddSystem(core.Update, core.System{Name: "client.observe", After: []string{"client.menu"}, Run: func(*core.SystemCtx) {
			if client.loading == nil {
				observe(client)
			}
		}}); err != nil {
			return errors.Join(err, dev.close())
		}
	}
	stopSignals := quitOnSignal(app, log)
	err = reports.drive(func() error { return errors.Join(win.Drive(ctx, app), client.err) })
	stopSignals()
	if client.saves != nil {
		err = errors.Join(err, client.saves.Err())
	}
	s := metrics.Stats()
	if s.Render.OutputWidth > 0 {
		log.Info("perf.stats", "vram_bytes", s.Render.Memory.Total, "vram_budget", s.Render.Memory.Budget, "texture_bytes", s.Render.Memory.Live[gfx.MemTexture], "dropped_mips", s.Render.Memory.DroppedMips)
		log.Info("perf.stats", "anti_aliasing", client.prefs.AntiAliasing, "scene_samples", s.Render.SceneSamples, "preset", s.Render.Preset, "internal_width", s.Render.InternalWidth, "internal_height", s.Render.InternalHeight, "output_width", s.Render.OutputWidth, "output_height", s.Render.OutputHeight)
	}
	if w := s.Recent; w.UIFrames > 0 {
		log.Info("perf.stats", "ui_frames", w.UIFrames, "ui_allocs_avg", w.UIAllocsAvg, "ui_bytes_avg", w.UIBytesAvg)
	}
	if s.InputPresentSamples > 0 {
		log.Info("perf.stats", "input_present_samples", s.InputPresentSamples, "input_present_upper_p99_ns", s.InputPresentP99.Nanoseconds())
	}
	logAudioStats(log, client.audioMode, client.output)
	return errors.Join(err, dev.close())
}

// quitOnSignal makes SIGTERM (logout, shutdown) and Ctrl-C quit like the
// menu's Quit, so the client saves and waits for a pending save (§15.6).
// The returned function stops listening.
func quitOnSignal(app *core.App, log *slog.Logger) (stop func()) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, os.Interrupt)
	g := core.NewTaskGroup(context.Background(), "waterworks.signals", nil)
	_ = g.Go("signals", func(ctx context.Context) error {
		select {
		case sig := <-signals:
			log.Info("quitting on signal", "signal", sig.String())
			app.RequestQuit()
		case <-ctx.Done():
		}
		return nil
	})
	return func() {
		signal.Stop(signals)
		_ = g.Shutdown(time.Second)
	}
}

// Call after the device has closed so final callbacks are included.
func logAudioStats(log *slog.Logger, mode string, out *audio.Output) {
	if out != nil {
		a := out.Stats()
		log.Info("perf.stats", "audio_mode", mode, "audio_device_frames", a.DeviceFrames, "audio_silent_frames", a.SilentFrames,
			"audio_starts", a.Starts, "audio_start_failures", a.StartFailures, "audio_device_losses", a.Losses,
			"audio_dropped_commands", out.Mixer.Dropped(), "audio_voice_steals", out.Mixer.Steals(),
			"audio_stream_starvations", out.Mixer.Starvations())
		if count, measured := audioUnderruns(out); measured {
			log.Info("perf.stats", "audio_underruns", count)
		}
	}
}

func audioUnderruns(out *audio.Output) (uint64, bool) {
	if counter, ok := out.Device.(interface{ Underruns() (uint64, bool) }); ok {
		return counter.Underruns()
	}
	return 0, false
}

// gogpu selects Wayland first when both display variables are present.
// Only this game process changes its preference, before the window opens.
func selectPlatform(name string, log *slog.Logger) error {
	if runtime.GOOS != "linux" && name == "" {
		return nil
	}
	switch name {
	case "":
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			name = "wayland"
		} else {
			name = "x11"
		}
	case "x11":
		if os.Getenv("DISPLAY") == "" {
			return errors.New("x11 requested without DISPLAY")
		}
		if err := os.Unsetenv("WAYLAND_DISPLAY"); err != nil {
			return err
		}
	case "wayland":
		if os.Getenv("WAYLAND_DISPLAY") == "" {
			return errors.New("wayland requested without WAYLAND_DISPLAY")
		}
	default:
		return fmt.Errorf("unknown platform %q", name)
	}
	if err := windowcfg.Prepare(); err != nil {
		return err
	}
	log.Info("game window", "platform", name)
	return nil
}

// windowConfig is the game window's configuration. Its application ID is
// the one the XDG directories and the release archive's desktop entry
// and icon use, so the desktop shows the game's name and icon for its
// window (§13 M6.2, §15.16).
func windowConfig(title string, vsync bool, log *slog.Logger) window.Config {
	return window.Config{Title: title, AppID: settings.AppID, Width: 1280, Height: 720, NoVSync: !vsync, Logger: log}
}

func diagnostics(dir string, monitor *script.Monitor) *diag.Plugin {
	return diag.New(diagnosticConfig(dir, monitor))
}
func diagnosticConfig(dir string, monitor *script.Monitor) diag.Config {
	return diag.Config{Dir: dir, Scripts: monitor, OnRunaway: func() { os.Exit(70) }}
}

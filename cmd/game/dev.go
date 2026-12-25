//go:build dev

package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/trogonengine/trogon/core"
	a "github.com/trogonengine/trogon/core/contracts/audio"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/cmd/internal/playback"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
)

type development struct {
	bench                    benchRun
	soak                     windowSoak
	musicPath                string
	pendingMusic             *a.Clip
	musicReady               <-chan struct{}
	preview                  string
	route                    *autopilot.Scenario
	record, replay, scenario string
	measureUI, stretch, demo bool
	testLocale, screenDir    string
	seconds                  time.Duration
	file                     *os.File
	recorder                 *session.Recorder
	sim                      *session.Session
	hot                      hotGame
}

func (d *development) flags(fs *flag.FlagSet) {
	d.soak.flags(fs)
	fs.StringVar(&d.bench.room, "bench", "", "traverse refgame.slice or refgame.r5.find, measure room 1 to 8 or refgame.stress.scripts (three 30s sweeps), or refgame.soak.pbr (30 min)")
	fs.DurationVar(&d.bench.hold, "bench-hold", 0, "keep playing at the end of a live traversal for this long (e.g. 10m)")
	fs.BoolVar(&d.bench.uncapped, "bench-uncapped", false, "measure rooms without VSync, so the intervals show the cost of a frame")
	fs.StringVar(&d.musicPath, "music", "", "preview a local Ogg Vorbis track with optional .ogg.meta loop points")
	fs.StringVar(&d.preview, "preview-scenario", "", "open the game at the end of a JSON scenario")
	fs.StringVar(&d.scenario, "scenario", "", "run a Waterworks JSON scenario without a window")
	fs.StringVar(&d.record, "record", "", "record post-capture actions to a new file")
	fs.StringVar(&d.replay, "replay", "", "verify a Waterworks recording and exit")
	fs.BoolVar(&d.measureUI, "measure-ui", false, "measure UI allocations (stops the world, affects timing)")
	fs.BoolVar(&d.demo, "demo", false, "exercise entry hall movement, pause, audio and resume with scripted input")
	fs.BoolVar(&d.stretch, "pseudo", false, "expand and bracket UI labels")
	fs.StringVar(&d.testLocale, "test-locale", "", "use a test-only catalogue from testdata/loc over English (ar, he)")
	fs.StringVar(&d.screenDir, "screens", "", "read the menus and the HUD from a folder, such as cmd/game/screens, and show changes when it is saved")
	fs.DurationVar(&d.seconds, "duration", 0, "stop after a duration (e.g. 10s)")
}

// screens returns the folder with the screen files, and how often to look for
// changes.
func (d *development) screens() (files fs.FS, every time.Duration) {
	if d.screenDir == "" {
		return ownScreens(), 0
	}
	return os.DirFS(d.screenDir), 250 * time.Millisecond
}

func (d *development) playback() (bool, error) {
	if d.musicPath != "" && (d.scenario != "" || d.replay != "") {
		return true, errors.New("-music requires a windowed session")
	}
	if d.bench.hold != 0 && d.bench.room == "" {
		return true, errors.New("-bench-hold requires a live traversal")
	}
	if d.soak.on() {
		if d.bench.room != "" || d.preview != "" || d.record != "" || d.demo || d.scenario != "" || d.replay != "" || d.seconds != 0 {
			return true, errors.New("-soak requires an independent session")
		}
		return false, d.soak.prepare()
	}
	if d.bench.room != "" {
		if d.measureUI {
			return true, errors.New("-measure-ui stops the world and would distort -bench timings")
		}
		return false, d.prepareBench()
	}
	if d.preview != "" {
		if d.record != "" || d.demo || d.scenario != "" || d.replay != "" {
			return true, errors.New("preview-scenario needs an independent session")
		}
		f, err := os.Open(d.preview)
		if err != nil {
			return true, err
		}
		defer f.Close()
		sc, err := autopilot.Parse(f)
		if err != nil {
			return true, err
		}
		d.route = &sc
	}
	if d.scenario != "" {
		if d.replay != "" || d.demo {
			return true, errors.New("-scenario cannot be combined with -replay or -demo")
		}
		return true, playback.Scenario(d.scenario, d.record)
	}
	if d.replay == "" {
		return false, nil
	}
	if d.record != "" {
		return true, errors.New("-record and -replay are mutually exclusive")
	}
	return true, playback.Run(d.replay)
}
func (d *development) setup(app *core.App, c *client) error {
	sim := c.sim
	if d.soak.on() {
		return d.soak.install(app, c)
	}
	if d.bench.traversal != nil {
		d.bench.traversal.client = c
		if err := d.bench.installTraversal(app, sim, *d.route); err != nil {
			return err
		}
	} else if d.route != nil {
		pilot := autopilot.Offline(sim, sim.Step)
		if err := pilot.Run(*d.route, false); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "preview %s tick=%d hash=%016x\n", d.route.Name, sim.Tick(), sim.Hash())
		started := false
		if err := app.AddSystem(core.Update, core.System{Name: "preview.start", After: []string{"client.menu"}, Run: func(*core.SystemCtx) {
			if started || c.loading != nil {
				return
			}
			started = true
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				app.Input().Push(core.InputEvent{Source: core.SourceAgent, Kind: kind, Code: platform.KeyEnter})
			}
		}}); err != nil {
			return err
		}
		if d.bench.room != "" {
			if d.bench.room == "refgame.stress.scripts" {
				stress, err := sim.StartGalleryStress()
				if err != nil {
					return err
				}
				d.bench.stress = stress
			}
			return d.bench.install(app)
		}
		var frame int
		if err := app.AddSystem(core.Render, core.System{Name: "preview.stats", After: []string{render.SystemDraw}, ReadsRes: core.Types(core.T[gfx.Renderer]()), Run: func(ctx *core.SystemCtx) {
			frame++
			if frame == 12 || frame == 60 || frame%300 == 0 {
				stats := ctx.MustResource[gfx.Renderer]().Stats()
				fmt.Fprintf(os.Stderr, "preview frame=%d lights=%+v\n", frame, stats.Lights)
			}
		}}); err != nil {
			return err
		}
	}
	if d.demo {
		app.Input().SetAccepted(core.Sources(core.SourceAgent))
		var demoTick uint64
		if err := app.AddSystem(core.FixedUpdate, core.System{Name: "demo.events", After: []string{"client.controls"}, Run: func(ctx *core.SystemCtx) {
			// Events pushed during tick n are delivered on tick n+1.
			push := func(kind core.InputKind, key uint16) {
				app.Input().Push(core.InputEvent{Source: core.SourceAgent, Kind: kind, Code: key})
			}
			tap := func(key uint16) { push(core.InputPress, key); push(core.InputRelease, key) }
			if c.loading != nil {
				return
			}
			demoTick++
			switch demoTick {
			case 1:
				tap(platform.KeyEnter)
			case 3:
				push(core.InputPress, platform.KeyW)
			case 60:
				push(core.InputRelease, platform.KeyW)
			case 65:
				tap(platform.KeyEscape)
			case 72:
				tap(platform.KeyDown)
			case 77, 80:
				tap(platform.KeyEnter)
			case 82:
				tap(platform.KeyLeft)
			case 92, 96, 100:
				tap(platform.KeyEscape)
			case 102:
				push(core.InputPress, platform.KeyD)
			case 130:
				push(core.InputRelease, platform.KeyD)
			case 150:
				app.RequestQuit()
			}
		}}); err != nil {
			return err
		}
	}
	if d.seconds > 0 {
		time.AfterFunc(d.seconds, app.RequestQuit)
	}
	if err := d.hot.install(app, c); err != nil {
		return err
	}
	if d.record == "" {
		return nil
	}
	f, err := os.OpenFile(d.record, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	r, err := sim.Record(f)
	if err != nil {
		f.Close()
		return err
	}
	d.file, d.recorder, d.sim = f, r, sim
	return nil
}
func (d *development) step(s *session.Session, f session.Frame) error {
	if d.soak.on() {
		return d.soak.step(s, f)
	}
	if d.bench.room != "" {
		d.bench.yaw += float64(f.Yaw)
	}
	if d.recorder == nil {
		return s.Step(f)
	}
	return d.recorder.Step(f)
}
func (d *development) pseudo() bool { return d.stretch }

// scripted runs drive the menus themselves from a fresh session.
func (d *development) scripted() bool {
	return d.demo || d.soak.on() || d.bench.room != "" || d.preview != "" || d.record != ""
}

// swapped ends a recording with the session it belongs to.
func (d *development) swapped() error {
	if d.recorder == nil {
		return nil
	}
	err := errors.Join(d.recorder.Close(), d.file.Sync(), d.file.Close())
	d.recorder = nil
	return err
}
func (d *development) close() error {
	err := d.hot.close()
	if d.recorder != nil {
		err = errors.Join(err, d.recorder.Close(), d.file.Sync(), d.file.Close())
	}
	if d.bench.room != "" {
		return errors.Join(err, d.bench.report())
	}
	if d.soak.on() && d.soak.client != nil {
		return errors.Join(err, d.soak.report())
	}
	if err == nil && d.recorder != nil {
		fmt.Printf("record ticks=%d hash=%016x\n", d.sim.Tick(), d.sim.Hash())
	}
	return err
}

func (d *development) seed() uint64 {
	if d.route != nil {
		return d.route.Seed
	}
	return 1
}

// Runs with an injected start, recorded input or scripted controls must
// never read or overwrite the player's campaign.
func (d *development) campaignEnabled() bool {
	return !d.scripted() && d.replay == "" && d.scenario == "" && !d.measureUI
}

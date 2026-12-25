//go:build dev

package main

import (
	"bytes"
	"context"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	a "github.com/trogonengine/trogon/core/contracts/audio"
	audio "github.com/trogonengine/trogon/mixer"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	"github.com/trogonengine/waterworks/game/ui"
)

// Deliberately hold each activation for seven ticks. Replaying a planner's
// activation instead of the actual loader result would bypass this delay.
func TestBenchTraversal(t *testing.T) {
	t.Chdir("../..")
	for _, name := range []string{"refgame.slice", "refgame.r5.find"} {
		t.Run(name, func(t *testing.T) {
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			var dev development
			dev.bench.room = name
			check(dev.prepareBench())
			tr := dev.bench.traversal
			p := settings.Defaults("en")
			s, err := session.NewStreaming(dev.seed(), p)
			check(err)
			defer s.Close()
			check(s.UseWindowDriver())
			var recording bytes.Buffer
			dev.recorder, err = s.Record(&recording)
			check(err)
			tr.sim, tr.origin = s, s.Position()
			tr.frames, err = planTraversal(*dev.route)
			check(err)
			app := core.NewApp()
			c := client{sim: s, app: app, dev: &dev, prefs: p, click: -1}
			check(input.Install(app))
			check(input.InstallMenu(app, func() bool { return c.menu.Screen() != ui.Play }, &c.menuActions))
			check(app.AddSystem(core.FixedUpdate, core.System{
				Name: "client.controls", After: []string{input.SystemName},
				ReadsRes:  core.Types(core.T[*core.InputSnapshot](), core.T[*core.ActionSnapshot]()),
				WritesRes: core.Types(core.T[*core.ActionMap]()),
				Run:       c.tick,
			}))
			check(app.Start())
			defer app.Shutdown()
			for range len(tr.frames) + 10 {
				check((core.ManualDriver{}).Step(app))
				check(c.err)
				tick := app.Clock().Tick()
				tr.advance(app.Input(), tick, time.Unix(0, int64(tick)*int64(time.Second)/60))
				if req, ok := s.PendingRoom(); ok && s.Tick()-req.Tick() >= 6 {
					room, err := req.Prepare()
					check(err)
					check(s.StageRoom(room))
					c.loader.request, c.loader.ready = req, session.ActivateSluice
				}
				if tr.done {
					break
				}
			}
			check(tr.err)
			metrics := map[string]int64{}
			tr.metrics(metrics)
			if !tr.done || tr.control != tr.start+1 || tr.plate == 0 || tr.activated < tr.plate+7 || tr.opening < tr.plate+7 || tr.doorWait < 110*time.Millisecond || !s.Hall().Pumps {
				t.Fatal(metrics, s.Tick(), s.Position(), s.Hall())
			}
			if _, ok := metrics["music_starvations"]; ok {
				t.Fatal("reported stream health without a music stream")
			}
			if name == "refgame.r5.find" && (tr.unloaded == 0 || tr.reloaded <= tr.unloaded || !s.Hall().Store.Analysed) {
				t.Fatal(metrics, s.Position())
			}
			verifySluiceRecording(t, s, dev.recorder, &recording)
			dev.recorder = nil
			// Reproduce two more fixed ticks in the last presentation frame.
			tick, hash := s.Tick(), s.Hash()
			for range 2 {
				check((core.ManualDriver{}).Step(app))
				check(c.err)
			}
			if s.Tick() != tick+2 || tr.routeTick != tick || tr.routeHash != hash || s.Hash() == hash {
				t.Fatalf("route %d/%016x, want %d/%016x, shutdown %d/%016x", tr.routeTick, tr.routeHash, tick, hash, s.Tick(), s.Hash())
			}
			t.Logf("route %d/%016x, shutdown %d/%016x", tr.routeTick, tr.routeHash, s.Tick(), s.Hash())
			t.Log(metrics)
		})
	}
}

func TestBenchHold(t *testing.T) {
	t.Chdir("../..")
	for _, room := range []string{"", "3", "refgame.stress.scripts", soakPBR} {
		d := development{bench: benchRun{room: room, hold: time.Minute}}
		if _, err := d.playback(); err == nil {
			t.Fatal("hold accepted for", room)
		}
	}
	d := development{bench: benchRun{room: "refgame.slice", hold: -time.Second}}
	if _, err := d.playback(); err == nil {
		t.Fatal("negative hold")
	}
	d.bench.hold = 10 * time.Minute
	if _, err := d.playback(); err != nil {
		t.Fatal(err)
	}
	tr := d.bench.traversal
	if tr.finished(time.Second) || !tr.finished(time.Minute) {
		t.Fatal("timeout extended on unfinished route")
	}
	tr.done = true
	const route = 13 * time.Second
	if tr.finished(route) || tr.finished(route+10*time.Minute-time.Nanosecond) || !tr.finished(route+10*time.Minute) || tr.routeSpan != route {
		t.Fatal("hold must start after the route and end after the specified interval")
	}
	tr.err = context.Canceled
	if !tr.finished(route + time.Second) {
		t.Fatal("held a failed route")
	}
}

type benchDevice struct {
	a.Device
	count    uint64
	measured bool
}

func (d benchDevice) Underruns() (uint64, bool) { return d.count, d.measured }

func TestTraversalAudio(t *testing.T) {
	out := &audio.Output{Mixer: audio.New(a.Format{Rate: 48000, Channels: 2}, 1)}
	report := func() string {
		var log bytes.Buffer
		logAudioStats(slog.New(slog.NewTextHandler(&log, nil)), "stereo", out)
		return log.String()
	}
	for _, device := range []a.Device{nil, benchDevice{count: 4}} {
		out.Device = device
		if _, ok := traversalAudio(out)["underruns"]; ok || strings.Contains(report(), "audio_underruns") {
			t.Fatal("counted a server without an observation")
		}
	}
	for _, count := range []uint64{0, 4} {
		out.Device = benchDevice{count: count, measured: true}
		if n, ok := traversalAudio(out)["underruns"]; !ok || n != count {
			t.Fatal("missing server observation", n, ok)
		}
		if stats := report(); !strings.Contains(stats, "msg=perf.stats audio_underruns="+strconv.FormatUint(count, 10)+"\n") {
			t.Fatal("missing perf.stats server observation", stats)
		}
	}
}

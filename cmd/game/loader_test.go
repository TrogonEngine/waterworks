//go:build dev

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/contracts/platform"
	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/text"
	"github.com/trogonengine/trogon/plugins/ui"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func atSluice(t *testing.T) (*session.Session, *session.Recorder, *bytes.Buffer, autopilot.Scenario) {
	t.Helper()
	f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	s, err := session.NewStreaming(sc.Seed, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := s.UseWindowDriver(); err != nil {
		t.Fatal(err)
	}
	buf := new(bytes.Buffer)
	rec, err := s.Record(buf)
	if err != nil {
		t.Fatal(err)
	}
	for i, step := range sc.Steps {
		if step.Assert != "plate" {
			continue
		}
		prefix := sc
		prefix.Steps = sc.Steps[:i+1]
		p := autopilot.Pilot{Session: s, Step: rec.Step}
		if err := p.Run(prefix, false); err != nil {
			t.Fatal(err)
		}
		sc.Steps = sc.Steps[i+1:]
		break
	}
	if _, ok := s.PendingRoom(); !ok || s.Hall().Door != 0 {
		t.Fatal("plate did not request closed door", s.Hall())
	}
	return s, rec, buf, sc
}

func verifySluiceRecording(t *testing.T, s *session.Session, rec *session.Recorder, buf *bytes.Buffer) {
	t.Helper()
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := session.Replay(bytes.NewReader(buf.Bytes()))
	if err != nil || result.Hash != s.Hash() || result.Ticks != s.Tick() {
		t.Fatal(result, err)
	}
	t.Logf("replay %d ticks, hash %016x", result.Ticks, result.Hash)
}

func TestSubSceneReplay(t *testing.T) {
	s, rec, buf, tail := atSluice(t)
	base := len(s.Blocks())
	g := core.NewTaskGroup(context.Background(), "test.rooms", nil)
	defer func() {
		if err := g.Shutdown(time.Second); err != nil {
			t.Error(err)
		}
	}()
	l := roomLoader{group: g}
	l.update(s)
	deadline := time.Now().Add(5 * time.Second)
	for l.ready == session.None && time.Now().Before(deadline) {
		runtime.Gosched()
		l.update(s)
	}
	if l.ready != session.ActivateSluice || len(s.Blocks()) != base {
		t.Fatal(l.ready, len(s.Blocks()), base)
	}
	if err := rec.Step(session.Frame{Tick: s.Tick() + 1, Command: l.take(s)}); err != nil {
		t.Fatal(err)
	}
	if len(s.Blocks()) <= base || s.Hall().Door != 1 {
		t.Fatal("no activation", s.Hall().Door)
	}
	t.Log("activation tick", s.Tick(), "new bodies", len(s.Blocks())-base)
	p := autopilot.Pilot{Session: s, Step: rec.Step}
	if err := p.Run(tail, false); err != nil {
		t.Fatal(err)
	}
	if !s.Hall().Pumps {
		t.Fatal("never crossed the loaded room")
	}
	verifySluiceRecording(t, s, rec, buf)
}

func TestSlowRoomLoadShowsIndicator(t *testing.T) {
	s, rec, buf, _ := atSluice(t)
	req, _ := s.PendingRoom()
	before := s.Tick()
	yaw, _ := s.Angles()
	for range 40 {
		if err := rec.Step(session.Frame{Tick: s.Tick() + 1, Yaw: .001}); err != nil {
			t.Fatal(err)
		}
		if s.LoadingIndicator() != (s.Tick()-req.Tick() >= 30) {
			t.Fatal("indicator threshold", s.Tick()-before)
		}
		if s.Hall().Door != 0 {
			t.Fatal("premature open")
		}
	}
	after, _ := s.Angles()
	if after == yaw || !s.LoadingIndicator() {
		t.Fatal("no input or indicator", s.Tick()-before)
	}
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	m := app.MustResource[*core.ActionMap]()
	for _, lang := range []string{"en", "pt-BR"} {
		cat, err := text.Load(loc.Files, lang, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		hud := &ui.Prompt{}
		c := client{locale: cat, sim: s, prefs: settings.Defaults(lang), hud: hud}
		c.loadHUD(m, nil)
		c.menu.Tick(core.ActionSnapshot{Pressed: m.Action("activate")}, m, &c.prefs, false, -1)
		c.prepareUI()
		if c.screen.Objective != c.hud.ID("hud.loading") || hud.Image(c.screen.Objective) == nil {
			t.Fatal(lang, "missing indicator")
		}
	}
	room, err := req.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	if err = s.StageRoom(room); err != nil {
		t.Fatal(err)
	}
	if err = rec.Step(session.Frame{Tick: s.Tick() + 1, Command: session.ActivateSluice}); err != nil {
		t.Fatal(err)
	}
	if s.Hall().Door != 1 || s.LoadingIndicator() {
		t.Fatal("did not clear loading indicator")
	}
	verifySluiceRecording(t, s, rec, buf)
}

func TestRoomLoadFailure(t *testing.T) {
	for _, retry := range []bool{false, true} {
		s, rec, buf, _ := atSluice(t)
		before := len(s.Blocks())
		req, _ := s.PendingRoom()
		result := make(chan roomResult, 1)
		result <- roomResult{err: errors.New("corrupt scene")}
		l := roomLoader{request: req, waiting: result}
		l.update(s)
		cmd := l.take(s)
		l.update(s)
		if cmd != session.FailSluice || l.take(s) != session.None {
			t.Fatal("failure delivery")
		}
		step := func(cmd session.Command) {
			t.Helper()
			if err := rec.Step(session.Frame{Tick: s.Tick() + 1, Command: cmd}); err != nil {
				t.Fatal(err)
			}
		}
		step(cmd)
		if !s.RoomFailed() || !s.Paused() || len(s.Blocks()) != before {
			t.Fatal("partial activation")
		}
		var ui menu.Menu
		ui.ShowLoadError()
		app := core.NewApp()
		if err := input.Install(app); err != nil {
			t.Fatal(err)
		}
		m := app.MustResource[*core.ActionMap]()
		prefs := settings.Defaults("pt-BR")
		cat, err := text.Load(loc.Files, "pt-BR", false, nil)
		if err != nil {
			t.Fatal(err)
		}
		p := ui.Panel(cat, prefs)
		if p.Count != 2 || p.Items[0].Text != "Tentar novamente" || p.Items[1].Text != "Menu principal" {
			t.Fatal(p)
		}
		if !retry {
			ui.Tick(core.ActionSnapshot{Pressed: m.Action("menu.down")}, m, &prefs, false, -1)
			step(session.None)
		}
		step(ui.Tick(core.ActionSnapshot{Pressed: m.Action("activate")}, m, &prefs, false, -1).Command)
		if s.RoomFailed() || s.Paused() {
			t.Fatal("stuck after error")
		}
		if retry {
			current, ok := s.PendingRoom()
			if !ok || current.Same(req) || ui.Screen() != menu.Play {
				t.Fatal("retry")
			}
			room, err := current.Prepare()
			if err != nil {
				t.Fatal(err)
			}
			if err = s.StageRoom(room); err != nil {
				t.Fatal(err)
			}
			step(session.ActivateSluice)
			if len(s.Blocks()) <= before || s.Hall().Door != 1 {
				t.Fatal("retry failed")
			}
		} else {
			if ui.Screen() != menu.Main || s.Hall().Powered || s.Position()[2] != 3.2 {
				t.Fatal("not reset", s.Position())
			}
			step(session.None)
		}
		verifySluiceRecording(t, s, rec, buf)
	}
}

func TestSluiceRewind(t *testing.T) {
	s, _, _, _ := atSluice(t)
	base := len(s.Blocks())
	req, _ := s.PendingRoom()
	pending, err := s.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	room, err := req.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StageRoom(room); err != nil {
		t.Fatal(err)
	}
	if err := s.Step(session.Frame{Tick: s.Tick() + 1, Command: session.ActivateSluice}); err != nil {
		t.Fatal(err)
	}
	active, err := s.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	hash := s.Hash()
	if err := s.Restore(pending); err != nil {
		t.Fatal(err)
	}
	if len(s.Blocks()) != base || s.StageRoom(room) == nil {
		t.Fatal("late worker activated after restore")
	}
	if err := s.Restore(active); err != nil {
		t.Fatal(err)
	}
	if len(s.Blocks()) <= base || s.Hash() != hash {
		t.Fatal("lost active checkpoint")
	}
}

// Use the ordinary window client, worker and recording path. Drive the
// approach with the slice pilot, then let window ticks control the gate.
func TestSubSceneWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_POINTER") != "1" {
		t.Skip("requires isolated display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	file := filepath.Join(dir, "sluice.replay")
	data, err := os.ReadFile("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	sc, err := autopilot.Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for i, step := range sc.Steps {
		if step.Assert == "plate" {
			sc.Steps = sc.Steps[:i+1]
			break
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stage, base := 0, 0
	var start, opened uint64
	var want session.Result
	err = runClient(ctx, []string{"-record", file}, func(c *client) {
		if !c.window.Focused() || c.window.Stats().Images == 0 {
			return
		}
		s := c.sim
		switch stage {
		case 0:
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				c.app.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: platform.KeyEnter})
			}
		case 1:
			if c.menu.Screen() != menu.Play {
				return
			}
			base = len(s.Blocks())
			pilot := autopilot.Pilot{Session: s, Step: c.dev.recorder.Step}
			if err := pilot.Run(sc, false); err != nil {
				c.fail(err)
				return
			}
			if _, ok := s.PendingRoom(); !ok || s.Hall().Door != 0 {
				c.fail(errors.New("no pending room"))
				return
			}
			start = s.Tick()
		case 2:
			if s.Hall().Door == 0 {
				return
			}
			opened = s.Tick()
			if len(s.Blocks()) <= base {
				c.fail(errors.New("opened over absent floor"))
				return
			}
		case 3:
			if s.Hall().Door < 60 || c.room.Streaming(s) {
				return
			}
			st, _ := world.StoreOf(c.view)
			for _, block := range s.Blocks()[base:] {
				e, ok := st.Lookup(block.ID)
				if !ok {
					c.fail(errors.New("missing room mesh"))
					return
				}
				tr := st.Get(e, world.TransformComponentID).(*world.Transform)
				if tr.Position != block.Center || tr.Rotation != block.Rotation || tr.Scale != block.Size.Mul(.5) {
					c.fail(errors.New("mesh and collider differ"))
					return
				}
			}
			t.Logf("%d bodies and mesh transforms, plate tick %d, door moving by %d", len(s.Blocks())-base, start, opened)
			want = session.Result{Ticks: s.Tick(), Hash: s.Hash()}
			c.app.RequestQuit()
		}
		stage++
	})
	if err != nil || stage != 4 {
		t.Fatal(stage, err)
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
	t.Logf("%d ticks %016x", got.Ticks, got.Hash)
}

func TestStoreReturnReload(t *testing.T) {
	s, rec, buf, _ := atSluice(t)
	data, err := os.ReadFile("../../testdata/scenarios/refgame/store.json")
	if err != nil {
		t.Fatal(err)
	}
	sc, err := autopilot.Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for i, step := range sc.Steps {
		if step.Assert == "plate" {
			sc.Steps = sc.Steps[i+1:]
			break
		}
	}
	base := len(s.Blocks())
	loads, unloads := 0, 0
	p := autopilot.Pilot{Session: s, Step: func(f session.Frame) error {
		active := s.SluiceActive()
		if req, ok := s.PendingRoom(); ok {
			if loads == 1 && s.Hall().Store.Carry != s.SampleID() {
				t.Fatal("lost carried bottle during unload")
			}
			if loads == 1 && s.Position()[0] > 14 {
				if err := rec.Step(f); err != nil {
					return err
				}
				if s.Hall().Store.Doors[0] != 0 {
					t.Fatal("outer seal opened while approaching")
				}
				return nil
			}
			if loads == 1 {
				for range 45 {
					if err := rec.Step(session.Frame{Tick: s.Tick() + 1}); err != nil {
						return err
					}
					if s.Hall().Store.Doors[0] != 0 {
						t.Fatal("outer seal opened before activation")
					}
				}
				f.Tick = s.Tick() + 1
			}
			room, err := req.Prepare()
			if err != nil {
				return err
			}
			if err = s.StageRoom(room); err != nil {
				return err
			}
			f.Command = session.ActivateSluice
			loads++
		}
		if err := rec.Step(f); err != nil {
			return err
		}
		if active && !s.SluiceActive() {
			unloads++
			if len(s.Blocks()) != base {
				t.Fatal("collision bodies still loaded")
			}
		}
		if !s.SluiceActive() && s.Hall().Store.Doors[0] != 0 {
			t.Fatal("outer seal opened early")
		}
		return nil
	}}
	if err := p.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	if loads != 2 || unloads != 1 || !s.Hall().Store.Analysed || len(s.Blocks()) <= base {
		t.Fatal(loads, unloads, s.Hall().Store)
	}
	verifySluiceRecording(t, s, rec, buf)
}

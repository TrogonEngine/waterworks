package main

import (
	"bufio"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// slowWrite makes every save take d before it is written, so quitting
// always lands in the middle of one.
func slowWrite(d time.Duration, started chan<- struct{}) func(save.Slot, []byte) error {
	return func(s save.Slot, b []byte) error {
		if started != nil {
			select {
			case started <- struct{}{}:
			default:
			}
		}
		time.Sleep(d)
		return s.Write(b)
	}
}

func TestSavesFollowCaptureOrder(t *testing.T) {
	g := newNullGame(t, "en")
	j, err := save.NewJournal(g.sim, true, g.prefs)
	if err != nil {
		t.Fatal(err)
	}
	s := newSaver(j, t.TempDir(), "test", slog.New(slog.DiscardHandler))
	s.inhibit = nil
	var ticks []uint64
	s.write = func(_ save.Slot, data []byte) error {
		f, err := save.Decode(data, save.DefaultLimits())
		if err != nil {
			return err
		}
		ticks = append(ticks, f.Tick)
		return nil
	}
	const count = 24
	for tick := uint64(1); tick <= count; tick++ {
		if err := j.Step(session.Frame{Tick: tick}); err != nil {
			t.Fatal(err)
		}
		s.save()
	}
	if !s.wait(shutdownSaveWait) || s.Err() != nil {
		t.Fatal("writes did not finish cleanly", s.Err())
	}
	if len(ticks) != count {
		t.Fatalf("wrote %d saves, want %d", len(ticks), count)
	}
	for i, tick := range ticks {
		if tick != uint64(i+1) {
			t.Fatalf("saves reached storage out of order: %v", ticks)
		}
	}
}

// TestCloseDuringSave: closing the window (the app's quit, then the
// client's Shutdown) while an autosave is being written waits for it,
// saves the final state and leaves a save that restores to the tick the
// game quit at (§15.6).
func TestCloseDuringSave(t *testing.T) {
	g := newNullGame(t, "en")
	j, err := save.NewJournal(g.sim, true, g.prefs)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	g.saves = newSaver(j, dir, "test", slog.New(slog.DiscardHandler))
	started := make(chan struct{}, 1)
	g.saves.write = slowWrite(300*time.Millisecond, started)
	g.saves.inhibit = nil
	g.step()
	g.key(platform.KeyEnter) // New game
	if g.menu.Screen() != menu.Play {
		t.Fatalf("screen %d", g.menu.Screen())
	}
	g.step(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyW})
	for range 90 {
		g.step()
	}
	g.saves.save() // an autosave in flight
	<-started
	for range 30 {
		g.step()
	}
	quitTick, quitHash := g.sim.Tick(), g.sim.Hash()
	begin := time.Now()
	g.finishSaves() // what Shutdown runs when the window closes
	took := time.Since(begin)
	if took > shutdownSaveWait+200*time.Millisecond {
		t.Errorf("quit waited %v", took)
	}
	if g.saves.Err() != nil || g.saves.written != 2 {
		t.Fatalf("%d saves written, err %v", g.saves.written, g.saves.Err())
	}
	l, err := save.Slot{Dir: dir, Name: "auto"}.Load(save.DefaultLimits())
	if err != nil || l.Previous {
		t.Fatalf("%+v %v", l, err)
	}
	if l.File.Tick != quitTick || l.File.Hash != quitHash {
		t.Fatalf("saved tick %d, quit at %d", l.File.Tick, quitTick)
	}
	r, err := save.Restore(l.File)
	if err != nil {
		t.Fatal(err)
	}
	r.Session().Close()
	t.Logf("quit at tick %d during a save; waited %v for both writes", quitTick, took.Round(time.Millisecond))
}

// TestSigtermDuringSaveChild is the child of TestSigtermDuringSave: a
// journaled session with a slow autosave in flight, quitting through the
// game's own signal handling and shutdown path.
func TestSigtermDuringSaveChild(t *testing.T) {
	dir := os.Getenv("GAME_SIGTERM_DIR")
	if dir == "" {
		t.Skip("child of TestSigtermDuringSave")
	}
	s, err := session.NewStreaming(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	j, err := save.NewJournal(s, true, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	sv := newSaver(j, dir, "test", slog.New(slog.DiscardHandler))
	started := make(chan struct{}, 1)
	sv.write = slowWrite(400*time.Millisecond, started)
	app := core.NewApp()
	stop := quitOnSignal(app, slog.New(slog.DiscardHandler))
	defer stop()
	for i := range 600 {
		if err := j.Step(session.Frame{Tick: s.Tick() + 1, Forward: .8, Run: i%3 == 0}); err != nil {
			t.Fatal(err)
		}
	}
	sv.save()
	<-started
	os.Stdout.WriteString("saving\n")
	for !app.QuitRequested() {
		if err := j.Step(session.Frame{Tick: s.Tick() + 1, Forward: .5}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	sv.save() // as finishSaves does on the way out
	if !sv.wait(shutdownSaveWait) || sv.Err() != nil {
		t.Fatal("save did not finish", sv.Err())
	}
	os.Stdout.WriteString("quit at " + strconv.FormatUint(s.Tick(), 10) + "\n")
}

// TestSigtermDuringSave: SIGTERM while a save is written quits cleanly:
// the pending save finishes, the final one is written, the process exits
// 0 within a second of the signal, and the slot holds the final state.
func TestSigtermDuringSave(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a child process")
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSigtermDuringSaveChild$", "-test.v")
	cmd.Env = append(os.Environ(), "GAME_SIGTERM_DIR="+dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	var log strings.Builder
	for lines.Scan() {
		log.WriteString(lines.Text() + "\n")
		if lines.Text() == "saving" {
			break
		}
	}
	begin := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	rest, _ := io.ReadAll(out)
	log.Write(rest)
	err = cmd.Wait()
	took := time.Since(begin)
	if err != nil {
		t.Fatalf("child: %v\n%s", err, log.String())
	}
	if took > 1500*time.Millisecond {
		t.Errorf("exit took %v after SIGTERM", took)
	}
	var quit uint64
	for _, l := range strings.Split(log.String(), "\n") {
		if v, ok := strings.CutPrefix(l, "quit at "); ok {
			quit, _ = strconv.ParseUint(v, 10, 64)
		}
	}
	l, err := save.Slot{Dir: dir, Name: "auto"}.Load(save.DefaultLimits())
	if err != nil || l.File.Tick != quit || quit == 0 {
		t.Fatalf("slot %+v %v, quit at %d\n%s", l, err, quit, log.String())
	}
	t.Logf("SIGTERM during a save: exited in %v with the save at tick %d", took.Round(time.Millisecond), quit)
}

// TestSecondInstance: a second lock on the instance file fails with
// a message naming the running copy, and frees when the first closes.
func TestSecondInstance(t *testing.T) {
	p := filepath.Join(t.TempDir(), "run", "game.lock")
	first, err := lockInstance(p)
	if err != nil || first == nil {
		t.Skipf("no instance lock on this platform: %v", err)
	}
	if _, err := lockInstance(p); err == nil || !strings.Contains(err.Error(), "already running") || !strings.Contains(err.Error(), "process") {
		t.Fatalf("second lock: %v", err)
	}
	first.Close()
	again, err := lockInstance(p)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
}

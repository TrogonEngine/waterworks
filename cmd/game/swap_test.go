package main

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/save"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// savedGame is a client with a save slot, as runClient builds it.
func savedGame(t *testing.T, dir string) *nullGame {
	t.Helper()
	g := newNullGame(t, "en")
	j, err := save.NewJournal(g.sim, true, g.prefs)
	if err != nil {
		t.Fatal(err)
	}
	g.saves = newSaver(j, dir, "test", slog.New(slog.DiscardHandler))
	g.saves.inhibit = nil
	g.refreshSaves()
	g.menu.ShowMain()
	first := g.sim
	t.Cleanup(func() {
		// newNullGame closes the first session. The swap has closed it
		// already when there is another.
		if g.sim != first {
			g.sim.Close()
		}
	})
	g.step()
	return g
}

func (g *nullGame) row(key string) {
	g.t.Helper()
	p := g.host.Panel
	for i := range p.Count {
		if p.Items[i].Key == key {
			g.clickRow(i)
			return
		}
	}
	g.t.Fatalf("no row %q on screen %d", key, g.menu.Screen())
}

// settle steps until the background load has been swapped in.
func (g *nullGame) settle() {
	g.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); g.incoming != nil; {
		if time.Now().After(deadline) {
			g.t.Fatal("load never finished")
		}
		g.pollLoad()
		g.step()
		time.Sleep(time.Millisecond)
	}
	g.step()
	g.step()
}

func (g *nullGame) walk(ticks int) {
	g.t.Helper()
	g.step(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyW})
	for range ticks {
		g.step()
	}
	g.step(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: platform.KeyW})
}

func TestContinueLoadsSave(t *testing.T) {
	dir := t.TempDir()
	g := savedGame(t, dir)
	if g.menu.Saved != menu.NoSave {
		t.Fatal("found a save in an empty directory")
	}
	g.key(platform.KeyEnter)
	g.walk(90)
	g.key(platform.KeyEscape)
	g.row("pause.save")
	place, tick := g.sim.Position(), g.sim.Tick()
	if !g.saves.wait(time.Second) || g.saves.Err() != nil {
		t.Fatal(g.saves.Err())
	}

	// Another start of the game.
	g = savedGame(t, dir)
	g.expect(menu.Main, "menu.continue", 5)
	if err := g.sim.UseWindowDriver(); err != nil {
		t.Fatal(err)
	}
	old := g.sim
	g.key(platform.KeyEnter)
	if g.incoming == nil || g.host.Panel.Title != g.locale.Format("loading.title", 0, nil) {
		t.Fatal("no loading screen")
	}
	g.settle()
	if g.sim == old || g.menu.Screen() != menu.Play || g.sim.Paused() || g.sim.Position() != place || g.sim.Tick() < tick {
		t.Fatalf("at %v tick %d screen %d paused %v, saved at %v tick %d", g.sim.Position(), g.sim.Tick(), g.menu.Screen(), g.sim.Paused(), place, tick)
	}
	// The restored game journals on, and its next save loads too.
	g.walk(30)
	g.key(platform.KeyEscape)
	g.row("pause.exit")
	g.expect(menu.Main, "menu.continue", 5)
	want := g.sim.Hash()
	if !g.saves.wait(time.Second) || g.saves.Err() != nil {
		t.Fatal(g.saves.Err())
	}
	l, err := g.saves.slot.Load(save.DefaultLimits())
	if err != nil || l.File.Hash != want {
		t.Fatal(err)
	}
	r, err := save.Restore(l.File)
	if err != nil {
		t.Fatal(err)
	}
	r.Session().Close()
}

// Save and return to menu keeps the game in memory, so Continue is
// immediate, and a new game starts in fresh rooms.
func TestReturnToMenuThenNewGame(t *testing.T) {
	g := savedGame(t, t.TempDir())
	start := g.sim.Position()
	g.key(platform.KeyEnter)
	g.walk(60)
	g.key(platform.KeyEscape)
	g.row("pause.exit")
	at, sim := g.sim.Position(), g.sim
	for range 30 {
		g.step()
	}
	if g.sim.Position() != at {
		t.Fatal("the game ran behind the main menu")
	}
	g.row("menu.continue")
	g.step()
	if g.sim != sim || g.incoming != nil || g.sim.Paused() || g.menu.Screen() != menu.Play {
		t.Fatal("continue did not resume at once")
	}
	g.key(platform.KeyEscape)
	g.row("pause.exit")
	g.row("menu.new")
	g.expect(menu.Confirm, "confirm.cancel", 2)
	g.row("confirm.new.yes")
	g.settle()
	if g.sim == sim || g.sim.Position() != start || g.menu.Screen() != menu.Play || g.sim.Paused() || g.sim.Tick() > 10 {
		t.Fatal("not a fresh game", g.sim.Position(), g.sim.Tick())
	}
	g.walk(10)
	if g.err != nil || g.sim.Position() == start {
		t.Fatal("new game does not run", g.err)
	}
	g.finishSaves()
	if g.saves.Err() != nil {
		t.Fatal(g.saves.Err())
	}
}

func TestCorruptSaveFallsBack(t *testing.T) {
	dir := t.TempDir()
	g := savedGame(t, dir)
	g.key(platform.KeyEnter)
	g.walk(60)
	g.saves.save()
	older := g.sim.Tick()
	g.walk(60)
	g.saves.save()
	if !g.saves.wait(time.Second) || g.saves.Err() != nil {
		t.Fatal(g.saves.Err())
	}
	slot := g.saves.slot
	damage := func(name string) []byte {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		b[len(b)/2] ^= 0xff
		if err := os.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
		return b
	}
	bad := damage(slot.Current())

	g = savedGame(t, dir)
	g.expect(menu.Main, "menu.continue", 5)
	g.key(platform.KeyEnter)
	g.settle()
	if g.sim.Tick() < older || g.sim.Tick() > older+5 {
		t.Fatal("not the previous save", g.sim.Tick(), older)
	}
	g.expect(menu.Notice, "notice.ok", 1)
	if g.host.Panel.Title != g.locale.Format("notice.previous", 0, nil) || !g.sim.Paused() {
		t.Fatal("no word about the damaged save", g.host.Panel.Title)
	}
	g.key(platform.KeyEnter)
	if g.menu.Screen() != menu.Play || g.sim.Paused() {
		t.Fatal("the notice did not give the game back")
	}

	prev := damage(slot.Previous())
	g = savedGame(t, dir)
	g.expect(menu.Main, "menu.new", 5)
	if g.menu.Saved != menu.DamagedSave || !g.host.Panel.Items[1].Disabled {
		t.Fatal("offered a save that cannot load")
	}
	for name, want := range map[string][]byte{slot.Current(): bad, slot.Previous(): prev} {
		if got, err := os.ReadFile(name); err != nil || string(got) != string(want) {
			t.Error("a damaged save was changed", filepath.Base(name), err)
		}
	}
}

func TestQuitWithoutSaving(t *testing.T) {
	g := savedGame(t, t.TempDir())
	g.key(platform.KeyEnter)
	g.walk(30)
	g.key(platform.KeyEscape)
	g.row("menu.quit")
	g.row("confirm.quit.discard")
	if !g.app.QuitRequested() {
		t.Fatal("did not quit")
	}
	g.finishSaves()
	if _, err := g.saves.slot.Load(save.DefaultLimits()); !errors.Is(err, save.ErrNoSave) {
		t.Fatal("saved anyway", err)
	}
}

// A failed save is worth a word: the player would otherwise lose the
// progress without knowing.
func TestSaveFailureWarns(t *testing.T) {
	g := savedGame(t, t.TempDir())
	g.saves.write = func(save.Slot, []byte) error { return errors.New("disk full") }
	g.key(platform.KeyEnter)
	g.walk(5)
	g.saves.save()
	if !g.saves.wait(time.Second) {
		t.Fatal("save hung")
	}
	g.warnSaveError()
	g.step()
	g.expect(menu.Notice, "notice.ok", 1)
	g.key(platform.KeyEnter)
	g.warnSaveError()
	g.step()
	if g.menu.Screen() != menu.Play {
		t.Fatal("the same failure was shown twice")
	}
}

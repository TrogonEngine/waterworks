package main

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/session"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func campaignClient(t *testing.T, dir string) *nullGame {
	t.Helper()
	g := newNullGame(t, "pt-BR")
	g.openCampaign(dir, slog.Default())
	t.Cleanup(func() {
		if err := g.closeCampaign(); err != nil {
			t.Error(err)
		}
	})
	g.step()
	return g
}

func TestCampaignMenu(t *testing.T) {
	dir := t.TempDir()
	first := campaignClient(t, dir)
	first.expect(menu.Main, "menu.new", 5)
	first.key(platform.KeyEnter)
	first.walkTo("pumps")
	first.step()
	saved := first.sim.Progress()
	if !saved.Pumps || !saved.Powered || saved.Fuse {
		t.Fatal(saved)
	}
	if err := first.closeCampaign(); err != nil {
		t.Fatal(err)
	}
	// Starting over and immediately leaving must not erase progress.
	fresh := campaignClient(t, dir)
	fresh.expect(menu.Main, "menu.continue", 5)
	fresh.clickRow(2)
	fresh.expect(menu.Settings, "settings.audio", 8)
	fresh.key(platform.KeyEscape)
	fresh.expect(menu.Main, "menu.settings", 5)
	fresh.clickRow(0)
	fresh.expect(menu.Confirm, "confirm.cancel", 2)
	fresh.clickRow(0)
	if fresh.menu.Screen() != menu.Play || fresh.sim.Hall().Powered {
		t.Fatal("new game continued")
	}
	fresh.step()
	if err := fresh.closeCampaign(); err != nil {
		t.Fatal(err)
	}
	reopened := campaignClient(t, dir)
	reopened.expect(menu.Main, "menu.continue", 5)
	entry := reopened.sim.Position()
	reopened.key(platform.KeyEnter)
	if reopened.sim.Progress() != saved || reopened.sim.Position() != entry || reopened.sim.SimulationTick() != 0 ||
		reopened.sim.SluiceActive() || reopened.menu.Screen() != menu.Play {
		t.Fatal("incomplete resume")
	}
	reopened.step()
	if !reopened.sim.Hall().Pumps || reopened.sim.SimulationTick() != 1 {
		t.Fatal("resume stalled")
	}
	t.Logf("resumed from entrance %v with power and pumps after tick %d", entry, first.sim.Tick())
}

func TestCampaignLoadFailure(t *testing.T) {
	g := campaignClient(t, t.TempDir())
	g.key(platform.KeyEnter)
	g.walkTo("plate")
	req, ok := g.sim.PendingRoom()
	if !ok {
		t.Fatal("no pending load")
	}
	g.loader = roomLoader{request: req, ready: session.FailSluice}
	g.step()
	g.expect(menu.LoadError, "load.retry", 2)
	g.clickRow(1)
	g.expect(menu.Main, "menu.continue", 5)
	if g.sim.Hall().Powered {
		t.Fatal("reset failed")
	}
	g.clickRow(1)
	if !g.sim.Hall().Powered || g.sim.Paused() {
		t.Fatal("lost campaign during retry")
	}
}

func TestCampaignSingleWriter(t *testing.T) {
	dir := t.TempDir()
	g := campaignClient(t, dir)
	second, _, err := openAutosave(dir, g.sim)
	if !errors.Is(err, core.ErrInstanceLocked) || second != nil {
		t.Fatalf("second writer %v", err)
	}
	if err := g.closeCampaign(); err != nil {
		t.Fatal(err)
	}
	third, _, err := openAutosave(dir, g.sim)
	if err != nil {
		t.Fatal(err)
	}
	if err := third.close(); err != nil {
		t.Fatal(err)
	}
}

// Exiting at the publication boundary leaves a complete private temporary
// file on disk, just like a process killed between fsync and rename.
func TestCampaignInterruptedWrite(t *testing.T) {
	a := session.Progress{Powered: true}
	b := session.Progress{Powered: true, Fuse: true}
	c := session.Progress{Powered: true, Pumps: true}
	if dir := os.Getenv("WATERWORKS_CRASH_FIXTURE"); dir != "" {
		files := campaignFiles{dir: dir, last: campaignRecord{progressSchema, 2, b},
			beforeRename: func() error { os.Exit(81); return nil }}
		t.Fatal(files.save(c))
	}
	dir := t.TempDir()
	f := campaignFiles{dir: dir}
	if err := f.save(a); err != nil {
		t.Fatal(err)
	}
	if err := f.save(b); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCampaignInterruptedWrite$")
	cmd.Env = append(os.Environ(), "WATERWORKS_CRASH_FIXTURE="+dir)
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 81 {
		t.Fatalf("crash hook: %v", err)
	}
	tmp, err := filepath.Glob(filepath.Join(dir, ".campaign-1.json.tmp.*"))
	if err != nil || len(tmp) != 1 {
		t.Fatal("missing staged record", tmp, err)
	}
	if r, err := readProgress(tmp[0]); err != nil || r.Game != c {
		t.Fatal("staged data", r, err)
	}
	g := campaignClient(t, dir)
	g.expect(menu.Main, "menu.continue", 5)
	g.clickRow(1)
	if g.sim.Progress() != b {
		t.Fatal("loaded uncommitted record")
	}
	if err := g.closeCampaign(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.path(2), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	backup := campaignClient(t, dir)
	backup.expect(menu.Main, "menu.continue", 5)
	if backup.saveNotice != "save.recovered" || backup.autosave.saved != a {
		t.Fatal("lost backup")
	}
	backup.key(platform.KeyEnter)
	if backup.sim.Progress() != a {
		t.Fatal("failed recovery")
	}
	t.Log("staged generation 3 ignored, generation 2 resumed, truncated generation 2 recovered from 1")
}

func TestCampaignRejectFuture(t *testing.T) {
	dir := t.TempDir()
	f := campaignFiles{dir: dir}
	if err := f.save(session.Progress{Powered: true}); err != nil {
		t.Fatal(err)
	}
	future := []byte(`{"schema_version":2,"game":"new representation"}`)
	if err := os.WriteFile(f.path(2), future, 0600); err != nil {
		t.Fatal(err)
	}
	g := campaignClient(t, dir)
	g.expect(menu.Main, "menu.new", 5)
	if g.autosave != nil || g.saveNotice != "save.unsupported" {
		t.Fatal("overwriting a future format")
	}
	g.key(platform.KeyEnter)
	g.walkTo("powered")
	g.step()
	if data, err := os.ReadFile(f.path(2)); err != nil || !bytes.Equal(data, future) {
		t.Fatal("changed future save", err)
	}
}

func TestCampaignDamage(t *testing.T) {
	dir := t.TempDir()
	f := campaignFiles{dir: dir}
	if err := f.save(session.Progress{Powered: true}); err != nil {
		t.Fatal(err)
	}
	path := f.path(1)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{bytes.Replace(data, []byte("true"), []byte("false"), 1),
		bytes.Replace(data, []byte(`"generation":1`), []byte(`"generation":3`), 1), append(data, '}')} {
		if err := os.WriteFile(path, bad, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readProgress(path); err == nil {
			t.Fatal("accepted damaged save")
		}
	}
	g := campaignClient(t, dir)
	if g.autosave != nil || g.saveNotice != "save.unavailable" {
		t.Fatal("overwrote only copy")
	}
}

// Hold the first write before rename so the window thread must replace a
// queued progress record without waiting for disk or losing the last change.
func TestCampaignSlowDisk(t *testing.T) {
	dir := t.TempDir()
	lock, err := core.LockInstance(dir)
	if err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	files := campaignFiles{dir: dir}
	files.beforeRename = func() error {
		if files.last.Generation == 0 {
			close(entered)
			<-release
		}
		return nil
	}
	a, err := files.startWriter(lock)
	if err != nil {
		t.Fatal(err)
	}
	first := session.Progress{Powered: true}
	a.capture(first)
	a.flush()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("writer never reached rename", a.close())
	}
	last := session.Progress{Powered: true, Pumps: true, Valves: 3}
	sent := make(chan struct{})
	go func() {
		for i := range 100 {
			a.capture(session.Progress{Powered: true, Pumps: true, Valves: i % 3})
			a.flush()
		}
		a.capture(last)
		a.flush()
		close(sent)
	}()
	select {
	case <-sent:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("stalled scheduling progress")
	}
	close(release)
	if err := a.close(); err != nil {
		t.Fatal(err)
	}
	if files.last.Generation != 2 || files.last.Game != last {
		t.Fatal(files.last)
	}
	if r, err := readProgress(files.path(1)); err != nil || r.Game != first {
		t.Fatal("lost backup", r, err)
	}
}

func TestCampaignDiskFailure(t *testing.T) {
	dir := t.TempDir()
	g := newNullGame(t, "en")
	lock, err := core.LockInstance(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := campaignFiles{dir: dir, beforeRename: func() error { return errors.New("simulated disk full") }}
	g.autosave, err = files.startWriter(lock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := g.closeCampaign(); err != nil {
			t.Error(err)
		}
	})
	want := session.Progress{Powered: true}
	g.autosave.capture(want)
	g.autosave.flush()
	g.refreshSaves()
	g.menu.ShowMain()
	deadline := time.Now().Add(5 * time.Second)
	for !g.autosave.stopped && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		g.step()
	}
	g.expect(menu.Main, "menu.continue", 5)
	if g.saveNotice != "save.unavailable" {
		t.Fatal("missing warning")
	}
	g.key(platform.KeyEnter)
	if g.sim.Progress() != want {
		t.Fatal("lost in-memory progress")
	}
	if _, err := os.Stat(files.path(1)); !os.IsNotExist(err) {
		t.Fatal("published failed save", err)
	}
}

// Quit may arrive after a fixed tick but before the frame update flushes it.
func TestCampaignCloseBeforeFrame(t *testing.T) {
	dir := t.TempDir()
	g := campaignClient(t, dir)
	want := session.Progress{Powered: true}
	g.autosave.capture(want)
	if err := g.closeCampaign(); err != nil {
		t.Fatal(err)
	}
	reopened := campaignClient(t, dir)
	if reopened.autosave == nil || reopened.autosave.saved != want {
		t.Fatal("last fixed tick was lost at shutdown")
	}
}

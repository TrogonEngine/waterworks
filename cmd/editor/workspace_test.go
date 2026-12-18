package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
)

// Interrupt normal editing after a background checkpoint, or Save All
// while waiting for a conflict choice. Also model the disk state after
// only the first scene was replaced. No path enters Play or runs editor
// shutdown, so a clean-exit session file cannot mask a lost edit.
func TestInterruptedRoomSession(t *testing.T) {
	for _, mode := range []string{"editing", "saving", "published"} {
		t.Run(mode, func(t *testing.T) { interruptRoomSession(t, mode) })
	}
}

func interruptRoomSession(t *testing.T, mode string) {
	const child = "TROGON_TEST_INTERRUPTED_PROJECT"
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func(root, name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, name))
		check(err)
		return data
	}
	if root := os.Getenv(child); root != "" {
		e := launchWorkspace(t, root, false)
		e.ready = true
		e.journals = core.NewTaskGroup(t.Context(), "workspace", nil)
		check(e.toggleHierarchy())
		b, err := e.levelSources()
		check(err)
		row := func(name string) int {
			t.Helper()
			i := slices.IndexFunc(e.rows, func(r entry) bool { return r.name == name })
			if i < 0 {
				t.Fatalf("missing row %q", name)
			}
			return i
		}
		check(e.activateRoom("store.scene", b))
		e.selectRow(row("07/03/bottle 47"), false, false)
		e.shortcut(ctrl(platform.KeyT))
		if !e.doc.Dirty() {
			t.Fatal("override failed", e.status)
		}
		now := time.Now()
		check(e.checkpointWorkspace(now))
		check(e.activateRoom("maps.scene", b))
		e.selectRow(row("map north"), false, false)
		e.shortcut(key(platform.KeyRight))
		if !e.doc.Dirty() {
			t.Fatal("map edit failed", e.status)
		}
		e.selectRow(row("map entrance 1"), true, false)
		e.setFilter("map")
		switch mode {
		case "published":
			// Reproduce the first Save All rename without a save marker
			// or a second scene rename. The journal must not apply twice.
			check(e.saveWorkspace())
			data, err := e.doc.Snapshot()
			check(err)
			check(core.WriteFileAtomic(filepath.Join(root, e.file), data))
		case "saving":
			// Save before the next periodic checkpoint. The in-flight store
			// checkpoint must never replace the newer map selection.
			disk := read(root, e.file)
			other := bytes.Replace(disk, []byte("[-10.6, 1.5, -62.5]"), []byte("[-13.6, 1.5, -62.5]"), 1)
			if bytes.Equal(disk, other) {
				t.Fatal("missing map transform")
			}
			check(os.WriteFile(filepath.Join(root, e.file), other, 0600))
			e.shortcut(chord{platform.KeyA, true, true})
			if e.conflict == nil {
				t.Fatal("save must wait for a choice", e.status)
			}
		default:
			// Let the regular journal and session writers finish, without
			// invoking a forced flush or touching the authored scene files.
			deadline := now.Add(10 * time.Second)
			for {
				check(e.checkpointWorkspace(time.Now()))
				if e.doc.PendingJournal() == 0 && e.opened["store.scene"].PendingJournal() == 0 &&
					e.checkpoints.pending == nil && bytes.Contains(e.checkpoints.latest, []byte(`"Active":"maps.scene"`)) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("checkpoint stalled")
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		os.Exit(73)
	}

	root := playEditor(t).root
	storeBase, mapBase := read(root, "store.scene"), read(root, "maps.scene")
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInterruptedRoomSession$/^"+mode+"$")
	cmd.Env = append(os.Environ(), child+"="+root)
	log, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatalf("child: %v %s", err, log)
	}
	e := launchWorkspace(t, root, true)
	store := e.opened["store.scene"]
	// Recovery seals the save marker when the published bytes already
	// match the replayed draft. Only the other room is still dirty.
	if e.file != "maps.scene" || store == nil || !store.Dirty() || e.doc.Dirty() != (mode != "published") || len(e.hierarchy) != len(e.opened) {
		t.Fatalf("lost room or history: %s, %d groups, %d documents", e.file, len(e.hierarchy), len(e.opened))
	}
	for e.buildingHierarchy() {
		if e.indexRooms() == 0 && e.buildingHierarchy() {
			t.Fatal("hierarchy stalled")
		}
	}
	if !e.packet().LevelView || e.filter != "map" || e.rows[e.selected].name != "map entrance 1" ||
		len(e.extra) != 1 || !slices.ContainsFunc(e.rows, func(r entry) bool { return r.name == "map north" && e.extra[r.id] }) {
		t.Fatal("lost hierarchy or multi-selection", e.filter, e.extra)
	}
	override, err := store.Snapshot()
	check(err)
	if bytes.Count(override, []byte(`"field": "color"`)) != 1 || !bytes.Equal(storeBase, read(root, "store.scene")) {
		t.Fatal("lost or prematurely saved prefab override")
	}
	if mode == "published" {
		disk := read(root, e.file)
		replayed, err := e.doc.Snapshot()
		check(err)
		if bytes.Equal(mapBase, disk) || !bytes.Equal(replayed, disk) {
			t.Fatal("already-published map edit was lost or applied twice")
		}
		check(e.doc.Undo())
		undone, err := e.doc.Snapshot()
		check(err)
		if !bytes.Equal(undone, mapBase) || !e.doc.Dirty() || !bytes.Equal(disk, read(root, e.file)) {
			t.Fatal("partial publication lost its undo history")
		}
		check(e.doc.Redo())
		redone, err := e.doc.Snapshot()
		check(err)
		if !bytes.Equal(redone, disk) || e.doc.Dirty() || !store.Dirty() {
			t.Fatal("redo changed the recovered save boundary")
		}
		e.shortcut(chord{platform.KeyA, true, true})
		if e.conflict != nil || e.doc.Dirty() || store.Dirty() || !bytes.Equal(disk, read(root, e.file)) || !bytes.Equal(override, read(root, "store.scene")) {
			t.Fatal("resuming partial publication failed", e.status)
		}
		return
	}
	if mode == "saving" {
		disk := read(root, e.file)
		if !e.doc.PendingMerge() || !strings.Contains(e.status, "maps.scene before saving") || bytes.Equal(disk, mapBase) {
			t.Fatal("external change was hidden", e.status)
		}
		save := chord{platform.KeyA, true, true}
		e.shortcut(save)
		if p := e.packet().Conflict; p == nil || !strings.Contains(p.Theirs, "-13.6") {
			t.Fatal("expected explicit map conflict", p, e.status)
		}
		e.shortcut(key(platform.KeyEscape))
		if !e.doc.Dirty() || !store.Dirty() || !bytes.Equal(disk, read(root, e.file)) || !bytes.Equal(storeBase, read(root, "store.scene")) {
			t.Fatal("cancelling must preserve both sides")
		}
		e.shortcut(save)
		e.shortcut(key(platform.KeyRight))
		if e.conflict != nil || e.doc.Dirty() || store.Dirty() || !bytes.Equal(disk, read(root, e.file)) || !bytes.Equal(override, read(root, "store.scene")) {
			t.Fatal("explicit disk choice did not save both rooms", e.status)
		}
		return
	}
	check(e.doc.Undo())
	after, err := e.doc.Snapshot()
	check(err)
	if !bytes.Equal(mapBase, after) || !bytes.Equal(mapBase, read(root, e.file)) || !store.Dirty() {
		t.Fatal("map undo crossed documents")
	}
	check(store.Undo())
	base, err := store.Snapshot()
	check(err)
	if !bytes.Equal(storeBase, base) || store.Dirty() {
		t.Fatal("override undo lost base")
	}
	check(store.Redo())
	again, err := store.Snapshot()
	check(err)
	if !bytes.Equal(again, override) {
		t.Fatal("override redo changed bytes")
	}
}

func TestWorkspaceCheckpointRetry(t *testing.T) {
	e := playEditor(t)
	e.ready = true
	if err := e.nextRoom(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := e.checkpointWorkspace(now); err != nil || e.checkpoints.latest != nil {
		t.Fatal("untouched launch displaced an older session", err)
	}
	e.shortcut(key(platform.KeyRight))
	if !e.doc.Dirty() {
		t.Fatal("room edit failed", e.status)
	}
	// Block the session directory for one write. The same navigation
	// must be retried, without requiring another user interaction.
	dir := filepath.Dir(e.workspacePath())
	if err := os.WriteFile(dir, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.checkpointWorkspace(now.Add(time.Second)); err == nil {
		t.Fatal("failed checkpoint was reported as saved")
	}
	if err := os.Rename(dir, dir+".blocked"); err != nil {
		t.Fatal(err)
	}
	if err := e.checkpointWorkspace(now.Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(e.workspacePath())
	if err != nil || !bytes.Equal(data, e.checkpoints.latest) {
		t.Fatal("failed checkpoint was not retried", err)
	}
}

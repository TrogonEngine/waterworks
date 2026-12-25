package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/trogon/editor/material"
)

func materialProject(t *testing.T) string {
	t.Helper()
	_, root := newTestEditor(t)
	dir := filepath.Join(root, "assets")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"crate.material", "crate.material.meta"} {
		data, err := os.ReadFile(filepath.Join("../../assets/rooms/room1", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestMaterialCrashRecovery(t *testing.T) {
	const env = "GOD3_TEST_MATERIAL_CRASH"
	if root := os.Getenv(env); root != "" {
		e := launchWorkspace(t, root, false)
		e.journals = core.NewTaskGroup(t.Context(), "material recovery", nil)
		e.shortcut(ctrl(platform.KeyM))
		if e.mat == nil || e.mat.pending {
			t.Fatal(e.status)
		}
		for range 8 {
			e.shortcut(key(platform.KeyUp))
		}
		e.shortcut(ctrl(platform.KeyZ))
		if e.mat.doc.Session().Revision() != 9 {
			t.Fatal(e.status)
		}
		if err := e.saveWorkspace(); err != nil {
			t.Fatal(err)
		}
		// No Shutdown, no material save, and no deferred cleanup.
		os.Exit(74)
	}
	root := materialProject(t)
	path := filepath.Join(root, "assets", "crate.material")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMaterialCrashRecovery$")
	cmd.Env = append(os.Environ(), env+"="+root)
	log, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 74 {
		t.Fatalf("child %v: %s", err, log)
	}
	// Opening an unrequested recovery offers it without modifying the source.
	first := launchWorkspace(t, root, false)
	first.shortcut(ctrl(platform.KeyM))
	if first.mat == nil || !first.mat.pending {
		t.Fatal(first.status)
	}
	first.shortcut(key(platform.KeyUp))
	first.shortcut(key(platform.KeyEscape))
	if first.mat != nil {
		t.Fatal("pending recovery consumed")
	}
	if _, found := first.doc.World().App().World("edit:assets/crate.material"); found {
		t.Fatal("leaked world on declined recovery")
	}
	e := launchWorkspace(t, root, true)
	if e.mat == nil || e.mat.pending || !e.mat.doc.Dirty() || e.doc.Dirty() {
		t.Fatal("missing material or scene changed", e.status)
	}
	session := e.mat.doc.Session()
	w := session.World()
	if w.Name() != "edit:assets/crate.material" || w.Mode() != core.WorldEdit || w.MustResource[*material.Document]() != e.mat.doc || session.Revision() != 9 {
		t.Fatal(w.Name(), session.Revision())
	}
	if got := e.mat.packet().Emission; got != [3]float32{1.75, 1.75, 1.75} {
		t.Fatal("recovered", got)
	}
	if current, err := os.ReadFile(path); err != nil || !bytes.Equal(before, current) {
		t.Fatal("source changed during recovery", err)
	}
	e.shortcut(ctrl(platform.KeyY))
	if got := e.mat.packet().Emission[0]; got != 2 {
		t.Fatal("redo", got, e.status)
	}
	e.shortcut(ctrl(platform.KeyS))
	e.shortcut(key(platform.KeyEscape))
	if e.mat != nil || w.Alive() {
		t.Fatal("did not close", e.status)
	}
	e.shortcut(ctrl(platform.KeyM))
	if e.mat == nil || e.mat.pending || e.mat.doc.Dirty() || e.mat.packet().Emission[0] != 2 {
		t.Fatal("saved marker", e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if e.mat.packet().Emission[0] != 1.75 || !e.mat.doc.Dirty() {
		t.Fatal("saved undo", e.status)
	}
	e.shortcut(ctrl(platform.KeyBackspace))
	e.shortcut(ctrl(platform.KeyM))
	if e.mat == nil || e.mat.pending || e.mat.doc.Dirty() || e.mat.packet().Emission[0] != 2 {
		t.Fatal("discard resurrected", e.status)
	}
}

func TestMaterialRecoveryExternal(t *testing.T) {
	root := materialProject(t)
	path := filepath.Join(root, "assets", "crate.material")
	first := launchWorkspace(t, root, false)
	first.shortcut(ctrl(platform.KeyM))
	if first.mat == nil {
		t.Fatal(first.status)
	}
	first.shortcut(key(platform.KeyUp))
	if err := first.mat.doc.Close(false); err != nil {
		t.Fatal(err)
	}
	external := []byte("{\"schema_version\":1,\"emissive\":[2,3,4]}\n")
	if err := os.WriteFile(path, external, 0600); err != nil {
		t.Fatal(err)
	}
	e := launchWorkspace(t, root, false)
	e.shortcut(ctrl(platform.KeyM))
	if e.mat == nil || !e.mat.pending {
		t.Fatal("missing recovery prompt", e.status)
	}
	e.shortcut(key(platform.KeyEnter))
	if e.mat.pending || !e.mat.doc.Session().PendingMerge() || e.mat.packet().Emission[0] != .25 {
		t.Fatal("missing isolated replay", e.status)
	}
	if err := e.mat.doc.Save(); !errors.Is(err, document.ErrExternal) || !e.mat.doc.Dirty() {
		t.Fatal("stale save", err)
	}
	e.shortcut(ctrl(platform.KeyBackspace))
	e.shortcut(ctrl(platform.KeyM))
	if e.mat == nil || e.mat.pending || e.mat.doc.Dirty() || e.mat.packet().Emission != [3]float32{2, 3, 4} {
		t.Fatal("external edit lost", e.status)
	}
	if current, err := os.ReadFile(path); err != nil || !bytes.Equal(external, current) {
		t.Fatal("overwrote external edit", err)
	}
}

func TestMaterialRecoverySafe(t *testing.T) {
	root := materialProject(t)
	e := launchWorkspace(t, root, false)
	e.shortcut(ctrl(platform.KeyM))
	if e.mat == nil {
		t.Fatal(e.status)
	}
	id := e.mat.id
	e.shortcut(key(platform.KeyUp))
	e.shortcut(ctrl(platform.KeyS))
	e.shortcut(key(platform.KeyUp))
	if err := e.mat.doc.Close(false); err != nil {
		t.Fatal(err)
	}
	tails, err := filepath.Glob(filepath.Join(root, ".engine", "journal", "*.part-*"))
	if err != nil || len(tails) != 1 {
		t.Fatal(tails, err)
	}
	tail, err := os.OpenFile(tails[0], os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tail.WriteString(`{"Hash":`); err != nil {
		t.Fatal(err)
	}
	if err = tail.Close(); err != nil {
		t.Fatal(err)
	}
	// Recovery must follow the material GUID when an asset is renamed.
	dir := filepath.Join(root, "assets")
	for _, suffix := range []string{"", ".meta"} {
		if err := os.Rename(filepath.Join(dir, "crate.material"+suffix), filepath.Join(dir, "steel.material"+suffix)); err != nil {
			t.Fatal(err)
		}
	}
	r := launchWorkspace(t, root, false)
	if err := r.editMaterialWith(id, document.Recovery{Replay: true}); !errors.Is(err, document.ErrRecovery) {
		t.Fatal("torn tail accepted", err)
	}
	if err := r.editMaterialWith(id, document.Recovery{Safe: true}); err != nil {
		t.Fatal(err)
	}
	if r.mat.packet().Emission[0] != .5 || len(r.reports) != 1 || r.mat.doc.Session().World().Name() != "edit:assets/steel.material" {
		t.Fatal(r.status, r.reports)
	}
	if _, err := os.Stat(filepath.Join(root, ".engine", "journal", "archive", r.reports[0].Archive)); err != nil {
		t.Fatal(err)
	}
	// An unrelated replacement at the same path must not inherit the output.
	metaPath := filepath.Join(dir, "steel.material.meta")
	meta, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	other := bytes.Replace(meta, []byte(id.String()), []byte("2735c7bd-fdf2-490b-a545-8bd7b0042681"), 1)
	if err := os.WriteFile(metaPath, other, 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.mat.doc.Save(); !errors.Is(err, document.ErrExternal) || !r.mat.doc.Dirty() {
		t.Fatal("stale GUID", err)
	}
	if err := os.WriteFile(metaPath, meta, 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.mat.doc.Save(); err != nil {
		t.Fatal("retry", err)
	}
	saved, err := material.Open(root, id)
	if err != nil || saved.Values().Emissive[0] != .5 {
		t.Fatal("saved value missing", err)
	}
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
)

func TestLinkedRoomLifecycle(t *testing.T) {
	e := playEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	names := func() []string { t.Helper(); b, err := e.levelSources(); check(err); return b.RoomFiles }
	original := names()
	e.shortcut(ctrl(platform.KeyN))
	for _, c := range []uint16{platform.KeyE, platform.KeyA, platform.KeyS, platform.KeyT, platform.KeyEnter} {
		e.shortcut(key(c))
	}
	if e.file != "east.scene" || len(e.rows) != 1 || e.rows[0].name != "east" || !e.opened[e.level].Dirty() {
		t.Fatal(e.file, e.status)
	}
	last := len(original) // east.scene's index once linked
	if got := names(); len(got) != last+1 || got[last] != e.file {
		t.Fatal(got)
	}
	id := e.rows[0].id
	e.shortcut(ctrl(platform.KeyPageUp))
	if names()[last-1] != "east.scene" {
		t.Fatal("reorder", e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if names()[last] != "east.scene" {
		t.Fatal("undo reorder", e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if e.file != e.level || !slices.Equal(names(), original) || e.opened["east.scene"] != nil {
		t.Fatal("undo link", e.file, names(), e.status)
	}
	if _, err := os.Stat(filepath.Join(e.root, "east.scene")); err != nil {
		t.Fatal("undo deleted asset", err)
	}
	e.shortcut(ctrl(platform.KeyY))
	e.shortcut(ctrl(platform.KeyY))
	if names()[last-1] != "east.scene" {
		t.Fatal("redo", e.status)
	}
	b, err := e.levelSources()
	check(err)
	check(e.activateRoom("east.scene", b))
	e.shortcut(key(platform.KeyRight))
	e.shortcut(ctrl(platform.KeyU))
	if e.file != "east.scene" || !e.doc.Dirty() {
		t.Fatal("unloaded dirty room")
	}
	check(e.saveWorkspace())
	for _, d := range e.opened {
		check(d.Close())
	}
	e = launchWorkspace(t, e.root, true)
	if e.file != "east.scene" || names()[last-1] != e.file || e.rows[0].id != id || e.position()[0] != .1 {
		t.Fatal("relaunch", e.file, names())
	}
	check(e.saveAll())
	e.shortcut(ctrl(platform.KeyU))
	if e.file != e.level || e.opened["east.scene"] != nil {
		t.Fatal("unload", e.status)
	}
	if _, ok := e.doc.World().App().World("edit:east.scene"); ok {
		t.Fatal("edit world retained")
	}
	for range last { // the level, then the rooms up to east.scene
		check(e.nextRoom())
	}
	if e.file != "east.scene" || e.rows[0].id != id || e.position()[0] != .1 {
		t.Fatal("load after save", e.file)
	}
	check(e.startPlay())
	check(e.stopPlay())
	data, err := os.ReadFile(filepath.Join(e.root, e.file))
	check(err)
	st, _ := world.StoreOf(e.doc.World())
	sc, err := world.ParseScene(data, st.Types(), world.SceneMigrations())
	check(err)
	canonical, err := world.MarshalScene(sc, st.Types())
	check(err)
	if !bytes.Equal(data, canonical) {
		t.Fatal("not canonical")
	}
}

func TestLinkedRoomExclusive(t *testing.T) {
	e := playEditor(t)
	for _, name := range []string{"../out", "", "maps", "Foo", "one.two", "a/b"} {
		if err := e.createRoom(name); err == nil {
			t.Fatal("allowed", name)
		}
	}
	file := filepath.Join(e.root, "taken.scene")
	if err := os.WriteFile(file, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.createRoom("taken"); err == nil {
		t.Fatal("overwrote file")
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "existing" || e.doc.Dirty() {
		t.Fatal(string(data), err)
	}
	if _, err := os.Stat(file + ".meta"); !os.IsNotExist(err) {
		t.Fatal("sidecar created", err)
	}
}

func TestRoomUndoProtectsDirtyAndMissing(t *testing.T) {
	e := playEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(e.createRoom("west"))
	e.shortcut(key(platform.KeyRight))
	check(e.saveAll())
	check(e.navigateScenes(false))
	if !e.doc.Dirty() {
		t.Fatal("expected dirty room")
	}
	if err := e.navigateScenes(false); err == nil || e.file != "west.scene" || !e.doc.Dirty() {
		t.Fatal("unlinked dirty scene", err)
	}
	check(e.saveAll())
	check(e.navigateScenes(false))
	file := filepath.Join(e.root, "west.scene")
	check(os.Rename(file, file+".moved"))
	if err := e.navigateScenes(true); err == nil {
		t.Fatal("linked a missing scene")
	}
	check(os.Rename(file+".moved", file))
	check(e.navigateScenes(true))
	b, err := e.levelSources()
	check(err)
	if !slices.Contains(b.RoomFiles, "west.scene") {
		t.Fatal("lost redo after restoring scene")
	}
}

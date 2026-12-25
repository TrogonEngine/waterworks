package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/rooms"
)

func TestPrefabDocumentRecovery(t *testing.T) {
	const child = "GOD3_PREFAB_RECOVERY_PROJECT"
	tint := [4]float32{.125, .5, .25, 1}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if dir := os.Getenv(child); dir != "" {
		e := launchWorkspace(t, dir, false)
		level := e.doc
		e.shortcut(ctrl(platform.KeyO))
		for _, k := range []uint16{platform.KeyB, platform.KeyO, platform.KeyT, platform.KeyEnter} {
			e.shortcut(key(k))
		}
		if e.file != "bottle.prefab" || e.doc == level || e.doc.World().Name() != "edit:bottle.prefab" {
			t.Fatal(e.file, e.status)
		}
		if !e.rows[0].bottle || e.distance != 2 {
			t.Fatal("bottle preview", e.distance)
		}
		check(e.doc.Edit("Tint bottle", core.SetField(e.rows[0].id, gfx.MeshInstanceComponentID, 3, core.Vec4Value(tint))))
		if !e.doc.Dirty() || e.doc.Revision() != 1 || level.Dirty() || level.Revision() != 0 {
			t.Fatal("history leaked")
		}
		// Keep a dependent document open across recovery too.
		e.shortcut(ctrl(platform.KeyO))
		for _, k := range []uint16{platform.KeyS, platform.KeyH, platform.KeyEnter} {
			e.shortcut(key(k))
		}
		if e.file != "shelf.prefab" || len(e.rows) != 76 {
			t.Fatal(e.file, len(e.rows), e.status)
		}
		e.shortcut(ctrl(platform.KeyO))
		for _, k := range []uint16{platform.KeyB, platform.KeyO, platform.KeyT, platform.KeyEnter} {
			e.shortcut(key(k))
		}
		check(e.saveWorkspace())
		os.Exit(73) // No shutdown, save or document close.
	}
	project := playEditor(t)
	dir := project.root
	path := filepath.Join(dir, "bottle.prefab")
	disk, err := os.ReadFile(path)
	check(err)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPrefabDocumentRecovery$")
	cmd.Env = append(os.Environ(), child+"="+dir)
	output, err := cmd.CombinedOutput()
	var status *exec.ExitError
	if !errors.As(err, &status) || status.ExitCode() != 73 {
		t.Fatalf("child %v %s", err, output)
	}
	e := launchWorkspace(t, dir, true)
	d := e.doc
	if e.file != "bottle.prefab" || !d.Dirty() || d.Revision() != 1 || e.opened[e.level].Dirty() {
		t.Fatal(e.file, d.Revision(), d.Dirty())
	}
	sh := e.opened["shelf.prefab"]
	if sh == nil || sh.Dirty() {
		t.Fatal("shelf history")
	}
	st, _ := world.StoreOf(sh.World())
	inherited := 0
	for i := range st.Len() {
		if mesh, ok := st.Get(st.At(i), gfx.MeshInstanceComponentID).(*gfx.MeshInstance); ok && mesh.Color == tint {
			inherited++
		}
	}
	if inherited != 75 {
		t.Fatalf("%d restored bottle tints", inherited)
	}
	b, err := e.levelSources()
	check(err)
	before := rooms.ContentHash(b)
	check(e.startPlay())
	if got := e.play.sim.Inventory().Tint[0][0][0]; got != tint {
		t.Fatal("unsaved prefab missing in Play", got)
	}
	check(e.stopPlay())
	e.shortcut(ctrl(platform.KeyZ))
	if d.Dirty() {
		t.Fatal("undo", e.status)
	}
	b, err = e.levelSources()
	check(err)
	if rooms.ContentHash(b) == before {
		t.Fatal("stale prefab hash")
	}
	check(e.startPlay())
	if got := e.play.sim.Inventory().Tint[0][0][0]; got != [4]float32{1, 1, 1, 1} {
		t.Fatal("stale cached inventory", got)
	}
	check(e.stopPlay())
	got, err := os.ReadFile(path)
	check(err)
	if !bytes.Equal(got, disk) {
		t.Fatal("Play published unsaved changes")
	}
	e.shortcut(ctrl(platform.KeyY))
	check(d.Save())
	saved, err := os.ReadFile(path)
	check(err)
	if d.Dirty() || bytes.Equal(saved, disk) {
		t.Fatal("save marker")
	}
	restored := launchWorkspace(t, dir, true)
	if restored.doc.Dirty() || restored.file != "bottle.prefab" {
		t.Fatal("replayed saved tail")
	}
}

func TestStandaloneNestedPrefab(t *testing.T) {
	e := playEditor(t)
	e.file = "shelf.prefab"
	d, err := e.openInitial(e.view.App())
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(d.World())
	if st.Len() != 76 || d.World().Name() != "edit:shelf.prefab" {
		t.Fatal(st.Len())
	}
	original, err := os.ReadFile(filepath.Join(e.root, e.file))
	if err != nil {
		t.Fatal(err)
	}
	for i := range st.Len() {
		id := st.ID(st.At(i))
		if !d.IsInstance(id) {
			continue
		}
		if err := d.Edit("Move bottle", core.SetField(id, world.TransformComponentID, 1, core.Vec3Value(vec{1, 2, 3}))); err != nil {
			t.Fatal(err)
		}
		if err := d.Save(); err != nil {
			t.Fatal(err)
		}
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
		d, err = e.openInitial(e.view.App())
		if err != nil {
			t.Fatal(err)
		}
		st, _ = world.StoreOf(d.World())
		obj, ok := st.Lookup(id)
		if !ok || st.Get(obj, world.TransformComponentID).(*world.Transform).Position != (vec{1, 2, 3}) {
			t.Fatal("lost override")
		}
		if err := d.Undo(); err != nil {
			t.Fatal(err)
		}
		after, err := d.Snapshot()
		if err != nil || !bytes.Equal(original, after) {
			t.Fatal("nested undo changed source", err)
		}
		return
	}
	t.Fatal("no nested instance")
}

func TestPrefabRestoreOrder(t *testing.T) {
	e := playEditor(t)
	b, err := e.levelSources()
	if err != nil {
		t.Fatal(err)
	}
	order, err := e.restoreOrder([]string{"rack.prefab", "store.scene", "shelf.prefab", "bottle.prefab"}, b)
	if err != nil || !slices.Equal(order, []string{"bottle.prefab", "shelf.prefab", "rack.prefab", "store.scene"}) {
		t.Fatal(order, err)
	}
	order, err = e.restoreOrder([]string{"rack.prefab", "bottle.prefab"}, b)
	if err != nil || !slices.Equal(order, []string{"bottle.prefab", "rack.prefab"}) {
		t.Fatal(order, err)
	}
	for _, invalid := range []string{"../bottle.prefab", "other.prefab", "./rack.prefab"} {
		if _, err := e.restoreOrder([]string{invalid}, b); err == nil {
			t.Fatal(invalid)
		}
	}
}

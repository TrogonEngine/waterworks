package main

import (
	"bytes"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

func TestLevelHierarchy(t *testing.T) {
	e := playEditor(t)
	start := time.Now()
	e.shortcut(ctrl(platform.KeyH))
	b, err := e.levelSources()
	if err != nil {
		t.Fatal(err)
	}
	if len(e.hierarchy) != len(b.RoomFiles)+1 { // the level, then its rooms
		t.Fatal(e.status, len(e.hierarchy), b.RoomFiles)
	}
	frames := 0
	for e.buildingHierarchy() {
		if n := e.indexRooms(); n == 0 || n > 2000 || frames > 12 {
			t.Fatal(n, frames)
		}
		frames++
	}
	count := e.rowCount()
	t.Log("total rows", count, "build frames", frames, "elapsed", time.Since(start))
	store := -1
	for i := range count {
		file, _, row := e.rowAt(i)
		if row.bottle && store < 0 {
			store = i
		}
		st, _ := world.StoreOf(e.opened[file].World())
		if _, ok := st.Lookup(row.id); !ok {
			t.Fatal(file, row.name)
		}
	}
	if store < 0 || count < 9000 {
		t.Fatal(store, count)
	}
	e.paintOverlay(1440, 900)
	e.handle(core.InputEvent{Device: core.DeviceMouse, Kind: core.InputScroll, Y: 1}, false, 50, 150)
	if !e.needsDraw() || e.paintOverlay(1440, 900).Empty() || e.needsDraw() {
		t.Fatal("scroll dirty region")
	}
	if !bytes.Equal(e.layer.Pix, widgets.EditorOverlay(e.packet()).Pix) {
		t.Fatal("partial update mismatch")
	}
	index := store + 8999
	file, _, bottle := e.rowAt(index)
	if err := e.selectHierarchy(index, false, false); err != nil {
		t.Fatal(err)
	}
	if e.file != file || e.rows[e.selected].id != bottle.id || e.primaryRow() != index {
		t.Fatal("wrong selection", e.file, e.primaryRow(), index)
	}
	e.toggleVisibility()
	for _, target := range []int{0, index} {
		if err := e.selectHierarchy(target, false, false); err != nil {
			t.Fatal(err)
		}
	}
	if !e.rows[e.selected].hidden || e.rowCount() != count {
		t.Fatal("lost visibility or rows")
	}
	e.shortcut(ctrl(platform.KeyH))
	if len(e.hierarchy) != 0 || e.rowCount() != len(e.rows) || e.rows[e.selected].id != bottle.id {
		t.Fatal("collapse")
	}
}

func TestLevelHierarchyScrollBudget(t *testing.T) {
	e := playEditor(t)
	if err := e.toggleHierarchy(); err != nil {
		t.Fatal(err)
	}
	for e.buildingHierarchy() {
		e.indexRooms()
	}
	if err := e.fillHierarchyFixture(); err != nil {
		t.Fatal(err)
	}
	e.paintOverlay(1440, 900)
	samples := make([]time.Duration, 0, e.rowCount()/3)
	for e.first()+e.pageSize() < e.rowCount() {
		top := e.first()
		before := time.Now()
		e.handle(core.InputEvent{Device: core.DeviceMouse, Kind: core.InputScroll, Y: 1}, false, 50, 150)
		if e.first() <= top {
			t.Fatal("scroll stalled", top)
		}
		if e.paintOverlay(1440, 900).Empty() {
			t.Fatal("full redraw", e.first())
		}
		samples = append(samples, time.Since(before))
	}
	slices.Sort(samples)
	t.Logf("%d visible window updates over %d rows, CPU p99 %s", len(samples), e.rowCount(), samples[len(samples)*99/100])
}

// Only in a disposable test project, expand the real rows to the roadmap's
// stress size using ordinary clipboard commands. Never pad production data.
func (e *editor) fillHierarchyFixture() error {
	for e.rowCount() < 10100 {
		n := min(10100-e.rowCount(), len(e.rows))
		ids := make([]uuid.UUID, n)
		for j := range ids {
			ids[j] = e.rows[j].id
		}
		clip, err := e.doc.Copy(ids)
		if err != nil {
			return err
		}
		if _, err = e.doc.Paste(clip); err != nil {
			return err
		}
		if err = e.syncRows(nil); err != nil {
			return err
		}
	}
	e.refresh()
	return nil
}

func TestLevelHierarchyRestart(t *testing.T) {
	e := playEditor(t)
	if err := e.toggleHierarchy(); err != nil {
		t.Fatal(err)
	}
	e.indexRooms()
	for i := range e.hierarchy {
		g := &e.hierarchy[i]
		if g.complete || g.cursor == 0 {
			continue
		}
		d := e.opened[g.file]
		w := d.World()
		cp, err := w.CheckpointResources()
		if err != nil {
			t.Fatal(err)
		}
		if err = w.RestoreResources(cp); err != nil {
			t.Fatal(err)
		}
		if e.indexRooms() != 2000 || g.cursor != 2000 || g.epoch != w.Epoch() || g.complete {
			t.Fatal("mixed epochs", g.cursor)
		}
		if err = d.Edit("Move", core.SetField(g.rows[0].id, world.TransformComponentID, 1, core.Vec3Value(vec{1, 2, 3}))); err != nil {
			t.Fatal(err)
		}
		if e.indexRooms() != 2000 || g.cursor != 2000 || g.revision != d.Revision() || g.complete {
			t.Fatal("mixed revisions", g.cursor)
		}
		for range 6 {
			e.indexRooms()
		}
		if e.buildingHierarchy() || len(g.rows) < 9000 {
			t.Fatal("incomplete after restart", len(g.rows))
		}
		return
	}
	t.Fatal("expected a partially indexed room")
}

func TestPanelBatchTenThousand(t *testing.T) {
	checkPanelBatch(t, playEditor(t), nil)
}

func checkPanelBatch(t *testing.T, e *editor, check func(*core.World, map[uuid.UUID]bool)) {
	t.Helper()
	if err := e.toggleHierarchy(); err != nil {
		t.Fatal(err)
	}
	for e.buildingHierarchy() {
		e.indexRooms()
	}
	e.paintOverlay(1440, 900)
	before := e.rowCount()
	first, last := &e.hierarchy[1], &e.hierarchy[len(e.hierarchy)-1]
	d := e.opened[first.file]
	// Create one structural edit, leaving the viewport, inspector and
	// hierarchy on the original room while the inactive document changes.
	source, err := e.view.App().CreateWorld(core.WorldConfig{Name: "panel-source", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(source)
	ids := make([]uuid.UUID, 10000)
	for i := range ids {
		ids[i] = world.DeriveID(818, uint64(i+1))
		obj, err := st.Spawn(ids[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.Add(obj, world.TransformComponentID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.KeepSpawned(st, ids); err != nil {
		t.Fatal(err)
	}
	if err := source.App().DestroyWorld(source); err != nil {
		t.Fatal(err)
	}
	w := e.opened[last.file].World()
	cp, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.RestoreResources(cp); err != nil {
		t.Fatal(err)
	}
	updates := 0
	for e.buildingHierarchy() {
		n := e.indexRooms()
		if n < 1 || n > 2000 || updates >= 12 {
			t.Fatal(n, updates)
		}
		if updates == 0 && (last.complete || last.epoch != w.Epoch() || first.complete) {
			t.Fatal("stale panel survived budget exhaustion")
		}
		e.paintOverlay(1440, 900)
		if len(e.packet().Rows) > e.pageSize() {
			t.Fatal("unbounded visible list")
		}
		updates++
	}
	if e.rowCount() != before+len(ids) {
		t.Fatal(e.rowCount(), before)
	}
	current, _ := world.StoreOf(d.World())
	seen := map[uuid.UUID]bool{}
	for _, row := range first.rows {
		if _, ok := current.Lookup(row.id); !ok || seen[row.id] {
			t.Fatal("missing or duplicate row", row.id)
		}
		seen[row.id] = true
	}
	for i := range current.Len() {
		obj := current.At(i)
		if current.Has(obj, world.TransformComponentID) && !seen[current.ID(obj)] {
			t.Fatal("entity missing from panel")
		}
	}
	if check != nil {
		check(d.World(), seen)
	}
	if err := d.Undo(); err != nil {
		t.Fatal(err)
	}
	e.indexRooms()
	if e.rowCount() != before {
		t.Fatal("stale rows after undo")
	}
	t.Logf("10000 new rows in %d updates, panel and world IDs agree", updates)
}

func TestHierarchyEvents(t *testing.T) {
	e := playEditor(t)
	if err := e.toggleHierarchy(); err != nil {
		t.Fatal(err)
	}
	for e.buildingHierarchy() {
		e.indexRooms()
	}
	var g *roomRows
	for i := range e.hierarchy {
		if len(e.hierarchy[i].rows) > 9000 {
			g = &e.hierarchy[i]
		}
	}
	if g == nil {
		t.Fatal("store missing")
	}
	d := e.opened[g.file]
	n := len(g.rows)
	i := slices.IndexFunc(g.rows, func(r entry) bool { return r.bottle })
	g.rows[i].hidden = true
	row := g.rows[i]
	rename := func(id uuid.UUID, name string) {
		t.Helper()
		if err := d.Edit("Rename", core.SetField(id, world.NameComponentID, 1, core.TextValue(core.MustText(name)))); err != nil {
			t.Fatal(err)
		}
	}
	rename(row.id, "!first")
	if copied := e.indexRooms(); copied != 1 || !g.complete || len(g.rows) != n || g.rows[0].id != row.id || !g.rows[0].hidden {
		t.Fatal("rename", copied, g.rows[0])
	}
	if err := d.Undo(); err != nil {
		t.Fatal(err)
	}
	if e.indexRooms() != 1 || g.rows[i] != row {
		t.Fatal("undo lost state")
	}
	rename(row.labelParents[0], "shelf changed")
	copied := e.indexRooms()
	if copied <= 1 || copied >= n || !slices.IsSortedFunc(g.rows, compareRows) {
		t.Fatal("shelf", copied)
	}
	st, _ := world.StoreOf(d.World())
	for _, r := range g.rows {
		obj, ok := st.Lookup(r.id)
		if !ok || describeRow(st, obj).name != r.name {
			t.Fatal("stale label", r.name)
		}
	}
	if err := d.Edit("Move", core.SetField(row.id, world.TransformComponentID, 1, core.Vec3Value(vec{1, 2, 3}))); err != nil {
		t.Fatal(err)
	}
	if e.indexRooms() != 0 || e.buildingHierarchy() {
		t.Fatal("position reindexed rows")
	}
	b, err := e.levelSources()
	if err != nil {
		t.Fatal(err)
	}
	if err = e.activateRoom(g.file, b); err != nil {
		t.Fatal(err)
	}
	i = slices.IndexFunc(e.rows, func(r entry) bool { return r.id == row.id })
	e.selectRow(i, false, false)
	other := e.rows[i+1].id
	e.extra = map[uuid.UUID]bool{other: true}
	proxy := e.rows[i].proxy
	rename(row.id, "!first")
	e.refresh()
	if e.selected != 0 || e.anchor != 0 || !e.extra[other] || !e.rows[0].hidden || e.rows[0].proxy != proxy || e.rows[0].id != row.id {
		t.Fatal("selection, visibility or proxy changed")
	}
	t.Logf("%d rows, one bottle rename, %d affected by shelf rename, no rows for position", n, copied)
}

func TestHierarchyScrollMatchesFullPaint(t *testing.T) {
	e := playEditor(t)
	if err := e.toggleHierarchy(); err != nil {
		t.Fatal(err)
	}
	for e.buildingHierarchy() {
		e.indexRooms()
	}
	if len(e.rows) < 3 {
		t.Fatal("missing hierarchy fixture")
	}
	e.rows[1].hidden = true
	e.selectRow(2, false, false)
	e.selectRow(0, true, false)
	e.scroll = 0
	e.paintOverlay(1440, 900)
	for _, step := range []int{3, -2, 9, -10, 30, 2, -3} {
		e.scroll += step
		dirty := e.paintOverlay(1440, 900)
		if dirty.Empty() != (step >= e.pageSize()) {
			t.Fatalf("step %d, unexpected dirty rectangle %v", step, dirty)
		}
		p := e.packet()
		q := &e.drawnUI
		if !slices.Equal(p.Rows, q.Rows) || !slices.Equal(p.Hidden, q.Hidden) || !slices.Equal(p.Marked, q.Marked) || !slices.Equal(p.Icons, q.Icons) || p.Selected != q.Selected {
			t.Fatalf("stale hierarchy at %d", e.first())
		}
		if want := e.painter.Overlay(p); !bytes.Equal(want.Pix, e.layer.Pix) {
			for i, b := range want.Pix {
				if b != e.layer.Pix[i] {
					t.Fatalf("step %d, mismatch at (%d,%d)", step, i%want.Stride/4, i/want.Stride)
				}
			}
		}
	}
}

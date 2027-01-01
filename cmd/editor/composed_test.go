package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/editor/document"
	gamecomponents "github.com/trogonengine/waterworks/game/components"
)

func TestComposedUndo(t *testing.T) {
	e := playEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func(d *document.Document) []byte { t.Helper(); b, err := d.Snapshot(); check(err); return b }
	a := e.doc
	e.shortcut(key(platform.KeyRight))
	a1 := snapshot(a)
	check(e.nextRoom())
	b := e.doc
	b0 := snapshot(b)
	e.shortcut(key(platform.KeyLeft))
	b1 := snapshot(b)
	id := e.rows[e.selected].id
	if !a.Dirty() || !b.Dirty() {
		t.Fatal("both edits expected")
	}
	e.shortcut(ctrl(platform.KeyJ))
	if e.menu.group != moveScene {
		t.Fatal(e.status)
	}
	e.shortcut(key(platform.KeyEnter))
	if e.menu.group != "" {
		t.Fatal(e.status)
	}
	has := func(d *document.Document) bool { st, _ := world.StoreOf(d.World()); _, ok := st.Lookup(id); return ok }
	if !has(a) || has(b) {
		t.Fatal("not transferred", e.status)
	}
	if !errors.Is(b.Undo(), document.ErrPaired) {
		t.Fatal("allowed one-sided undo")
	}
	check(e.saveWorkspace())
	for _, d := range e.opened {
		check(d.Close())
	}
	e = launchWorkspace(t, e.root, true)
	a, b = e.opened["waterworks.scene"], e.opened["sluice.scene"]
	if !has(a) || has(b) {
		t.Fatal("move did not recover")
	}
	e.shortcut(ctrl(platform.KeyZ))
	if has(a) || !has(b) || !bytes.Equal(a1, snapshot(a)) || !bytes.Equal(b1, snapshot(b)) {
		t.Fatal("incomplete undo", e.status)
	}
	bundle, err := e.levelSources()
	check(err)
	check(e.activateRoom("waterworks.scene", bundle))
	e.shortcut(ctrl(platform.KeyZ))
	if !a.Dirty() || b.Dirty() || !bytes.Equal(b0, snapshot(b)) || !bytes.Equal(a1, snapshot(a)) {
		t.Fatal("undo order", e.status)
	}
	e.shortcut(ctrl(platform.KeyY))
	e.shortcut(ctrl(platform.KeyY))
	if !has(a) || has(b) {
		t.Fatal("redo", e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	e.shortcut(ctrl(platform.KeyZ))
	e.shortcut(key(platform.KeyRight))
	if !errors.Is(document.Navigate(e.sceneDocuments(), true), document.ErrHistory) {
		t.Fatal("foreign redo survived new branch")
	}
	e.shortcut(ctrl(platform.KeyZ))
	e.shortcut(ctrl(platform.KeyY))
	if !errors.Is(document.Navigate(e.sceneDocuments(), true), document.ErrHistory) {
		t.Fatal("stale branch restored")
	}
}

type targetPlugin struct{ core.BasePlugin }

// gamePlugin registers the game's components, as the editor's Build does.
type gamePlugin struct{ core.BasePlugin }

func (gamePlugin) ID() string                  { return "test.game-components" }
func (gamePlugin) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (gamePlugin) Build(a *core.App) error     { return gamecomponents.Register(a) }

func (targetPlugin) ID() string                  { return "test.room-target" }
func (targetPlugin) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (targetPlugin) Build(a *core.App) error {
	return world.Register(a, world.Define[worldtest.Body](worldtest.Body{}))
}

func TestMoveWithUnloadedReferrer(t *testing.T) {
	e := playEditorPlugins(t, targetPlugin{})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range e.rows {
		if r.name == "crate" {
			e.selectRow(i, false, false)
			break
		}
	}
	id := e.rows[e.selected].id
	st, _ := world.StoreOf(e.doc.World())
	obj, _ := st.Lookup(id)
	parent := *st.Get(obj, world.ParentComponentID).(*world.Parent)
	global := *st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
	path := filepath.Join(e.root, "maps.scene")
	data, err := os.ReadFile(path)
	check(err)
	data = bytes.Replace(data, []byte(`"components": {`), []byte(`"components": {"worldtest.body":{"target":"`+id.String()+`"},`), 1)
	check(os.WriteFile(path, data, 0600))
	owner := func() uuid.UUID {
		t.Helper()
		b, err := e.levelSources()
		check(err)
		idx, err := e.roomIndex(b)
		check(err)
		refs := idx.RefsTo(id)
		if len(refs) != 1 || refs[0].Field != "target" || refs[0].From.Scene != b.SceneIDs[5] || e.opened["maps.scene"] != nil {
			t.Fatal("missing closed referrer", refs)
		}
		guid, ok := idx.Scene(id)
		if !ok {
			t.Fatal("missing owner")
		}
		return guid
	}
	source := owner()
	if err := e.moveSelection("pumps.scene", true); err == nil || !strings.Contains(err.Error(), "worldtest.body") || e.doc.Dirty() {
		t.Fatal("on_refs fail", err)
	}
	check(e.moveSelection("pumps.scene", false))
	if owner() != uuid.MustParse("12eaf527-2ee2-5c2b-9288-764cb7797f9a") {
		t.Fatal("owner")
	}
	dst, _ := world.StoreOf(e.opened["pumps.scene"].World())
	moved, ok := dst.Lookup(id)
	if !ok || dst.Has(moved, world.ParentComponentID) || *dst.Get(moved, world.GlobalTransformComponentID).(*world.GlobalTransform) != global {
		t.Fatal("wrong detached transform")
	}
	e.shortcut(ctrl(platform.KeyZ))
	obj, ok = st.Lookup(id)
	if !ok || *st.Get(obj, world.ParentComponentID).(*world.Parent) != parent || owner() != source {
		t.Fatal("undo", e.status)
	}
	after, err := os.ReadFile(path)
	check(err)
	if !bytes.Equal(after, data) {
		t.Fatal("UUID-only referrer rewritten")
	}
}

func TestSaveMovedRooms(t *testing.T) {
	e := playEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range e.rows {
		if r.name == "crate" {
			e.selectRow(i, false, false)
			break
		}
	}
	id := e.rows[e.selected].id
	file := func(name string) string { return filepath.Join(e.root, name) }
	read := func(name string) []byte { b, err := os.ReadFile(file(name)); check(err); return b }
	original := read(e.file)
	before := read("pumps.scene")
	check(e.moveSelection("pumps.scene", false))
	if !errors.Is(e.doc.Save(), document.ErrPaired) {
		t.Fatal("saved just the source")
	}
	if !errors.Is(document.SaveAll([]*document.Document{e.doc}), document.ErrPaired) {
		t.Fatal("missing peer accepted")
	}
	external := append(bytes.Clone(before), ' ')
	check(os.WriteFile(file("pumps.scene"), external, 0600))
	if !errors.Is(e.saveAll(), document.ErrExternal) || !bytes.Equal(read(e.file), original) || !bytes.Equal(read("pumps.scene"), external) {
		t.Fatal("partial conflict save")
	}
	check(os.WriteFile(file("pumps.scene"), before, 0600))
	e.shortcut(chord{platform.KeyA, true, true})
	if e.doc.Dirty() || e.opened["pumps.scene"].Dirty() || bytes.Contains(read(e.file), []byte(id.String())) || !bytes.Contains(read("pumps.scene"), []byte(id.String())) {
		t.Fatal("save all", e.status)
	}
	check(e.saveWorkspace())
	for _, d := range e.opened {
		check(d.Close())
	}
	e = launchWorkspace(t, e.root, true)
	e.shortcut(ctrl(platform.KeyZ))
	if !errors.Is(e.doc.Save(), document.ErrPaired) {
		t.Fatal("undo must be saved together", e.status)
	}
	check(e.saveAll())
	if !bytes.Equal(read(e.file), original) || !bytes.Equal(read("pumps.scene"), before) {
		t.Fatal("paired save changed original bytes")
	}
}

func TestHierarchyReparent(t *testing.T) {
	e := playEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	find := func(name string) int {
		for i, r := range e.rows {
			if r.name == name {
				return i
			}
		}
		t.Fatal(name)
		return -1
	}
	crate, wall := find("crate"), find("wall east")
	st, _ := world.StoreOf(e.doc.World())
	source, target := e.rows[crate].id, e.rows[wall].id
	obj, _ := st.Lookup(source)
	dest, _ := st.Lookup(target)
	global := *st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
	before, err := e.doc.Snapshot()
	check(err)
	dragRoomRow(e, crate, wall)
	if st.Get(obj, world.ParentComponentID).(*world.Parent).Entity != target || e.doc.Revision() != 1 {
		t.Fatal(e.status)
	}
	pos := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform).Position
	if pos.Sub(global.Position).Len() > .00001 {
		t.Fatal("moved", pos)
	}
	dragRoomRow(e, wall, crate)
	if !strings.Contains(e.status, "cycle") || e.doc.Revision() != 1 {
		t.Fatal("cycle", e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	after, err := e.doc.Snapshot()
	check(err)
	if !bytes.Equal(before, after) {
		t.Fatal("undo changed bytes")
	}
	raw, err := st.Add(dest, world.EditorInfoComponentID)
	check(err)
	raw.(*world.EditorInfo).Locked = true
	dragRoomRow(e, crate, wall)
	if !strings.Contains(e.status, "locked") || e.doc.Dirty() {
		t.Fatal(e.status)
	}
}

func dragRoomRow(e *editor, from, to int) {
	for i, k := range []core.InputKind{core.InputPress, core.InputPointer, core.InputRelease} {
		row := to
		if i == 0 {
			row = from
		}
		e.handle(core.InputEvent{Device: core.DeviceMouse, Kind: k}, false, 55, float32(ui.HierarchyFirst+row*ui.EditorRow+10))
	}
}

func TestHierarchyCrossRoomDrag(t *testing.T) {
	e := playEditor(t)
	if err := e.toggleHierarchy(); err != nil {
		t.Fatal(err)
	}
	for e.buildingHierarchy() {
		e.indexRooms()
	}
	var from int
	for i, r := range e.rows {
		if r.name == "crate" {
			from = i
		}
	}
	id := e.rows[from].id
	dragRoomRow(e, from, len(e.rows))
	dest, _ := world.StoreOf(e.opened["sluice.scene"].World())
	if _, ok := dest.Lookup(id); !ok {
		t.Fatal(e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if _, ok := dest.Lookup(id); ok || e.doc.Dirty() {
		t.Fatal("drag undo", e.status)
	}
}

func TestRootReparentJournal(t *testing.T) {
	e := playEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(e.nextRoom())
	before, err := e.doc.Snapshot()
	check(err)
	dragRoomRow(e, 0, 1)
	after, err := e.doc.Snapshot()
	check(err)
	if bytes.Equal(before, after) {
		t.Fatal(e.status)
	}
	check(e.saveWorkspace())
	for _, d := range e.opened {
		check(d.Close())
	}
	e = launchWorkspace(t, e.root, true)
	e.shortcut(ctrl(platform.KeyZ))
	undone, err := e.doc.Snapshot()
	check(err)
	if !bytes.Equal(undone, before) {
		t.Fatal("parent component retained", e.status)
	}
	e.shortcut(ctrl(platform.KeyY))
	redone, err := e.doc.Snapshot()
	check(err)
	if !bytes.Equal(redone, after) {
		t.Fatal("failed to restore parent", e.status)
	}
}

// doorReferrer selects the crate and gives maps.scene, which no test
// opens first, a door whose switch is the crate, linked to the crate's
// room. link reads that link back from the file.
func doorReferrer(t *testing.T, e *editor) (id, source uuid.UUID, link func() uuid.UUID) {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range e.rows {
		if r.name == "crate" {
			e.selectRow(i, false, false)
			break
		}
	}
	id = e.rows[e.selected].id
	b, err := e.levelSources()
	check(err)
	idx, err := e.roomIndex(b)
	check(err)
	source, ok := idx.Scene(id)
	if !ok {
		t.Fatal("crate has no room")
	}
	path := filepath.Join(e.root, "maps.scene")
	data, err := os.ReadFile(path)
	check(err)
	data = bytes.Replace(data, []byte(`"components": {`), []byte(`"components": {"game.door":{"switch":"`+id.String()+`"},`), 1)
	data = bytes.Replace(data, []byte("{"), []byte(`{"links": {"`+id.String()+`": "`+source.String()+`"},`), 1)
	check(os.WriteFile(path, data, 0600))
	st, _ := world.StoreOf(e.doc.World())
	link = func() uuid.UUID {
		t.Helper()
		raw, err := os.ReadFile(path)
		check(err)
		sc, err := world.ParseScene(raw, st.Types(), nil)
		check(err)
		if len(sc.Links) != 1 {
			t.Fatal("links", sc.Links)
		}
		return sc.Links[id]
	}
	if link() != source {
		t.Fatal("fixture link")
	}
	return id, source, link
}

var pumpsScene = uuid.MustParse("12eaf527-2ee2-5c2b-9288-764cb7797f9a")

// TestRelinkClosedReferrer: a scene that is not open links to an entity
// in another room. Saving a move of that entity rewrites the link to the
// new room, and saving its undo restores it; the rest of the file keeps
// its meaning.
func TestRelinkClosedReferrer(t *testing.T) {
	e := playEditorPlugins(t, gamePlugin{})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id, source, link := doorReferrer(t, e)
	check(e.moveSelection("pumps.scene", false))
	if e.opened["maps.scene"] != nil || link() != source {
		t.Fatal("rewrote a closed scene before the move was saved")
	}
	check(e.saveAll())
	if got := link(); got != pumpsScene {
		t.Fatal("closed referrer not relinked", got)
	}
	b, err := e.levelSources()
	check(err)
	idx, err := e.roomIndex(b)
	check(err)
	if stale := idx.StaleLinks(); slices.Contains(stale, b.SceneIDs[slices.Index(b.RoomFiles, "maps.scene")+1]) {
		t.Fatal("maps.scene still stale")
	}
	if refs := idx.RefsTo(id); len(refs) != 1 || refs[0].Field != "switch" {
		t.Fatal("reference lost", refs)
	}
	e.shortcut(ctrl(platform.KeyZ))
	check(e.saveAll())
	if got := link(); got != source {
		t.Fatal("undo not relinked", got)
	}
}

// TestRelinkOpenReferrer: a third room is open but takes no part in the
// move. Save All writes it with the new link, without an undo step or a
// lasting dirty mark, and saving the undo writes the old link back.
func TestRelinkOpenReferrer(t *testing.T) {
	e := playEditorPlugins(t, gamePlugin{})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, source, link := doorReferrer(t, e)
	b, err := e.levelSources()
	check(err)
	maps, err := e.roomDocument(filepath.Join(filepath.Dir(e.level), "maps.scene"), b)
	check(err)
	if e.opened["maps.scene"] != maps || maps.Dirty() {
		t.Fatal("third room not open and clean")
	}
	revision := maps.Revision()
	check(e.moveSelection("pumps.scene", false))
	if maps.Dirty() || maps.Revision() != revision || link() != source {
		t.Fatal("the move touched the third room")
	}
	check(e.saveAll())
	if got := link(); got != pumpsScene {
		t.Fatal("open referrer saved with a stale link", got)
	}
	if maps.Dirty() || maps.Revision() != revision {
		t.Fatal("relink left the room dirty or added an edit", maps.Dirty(), maps.Revision())
	}
	e.shortcut(ctrl(platform.KeyZ))
	check(e.saveAll())
	if got := link(); got != source {
		t.Fatal("undo not relinked in the open room", got)
	}
}

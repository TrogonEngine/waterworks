package main

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/waterworks/game/rooms"
)

func TestTypedReferenceDocument(t *testing.T) {
	e, root := newTestEditor(t)
	e.root = root
	defer e.browser.close()
	dir := filepath.Join(root, "assets")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	item, err := assetCommand(t.Context(), root, "../../assets/rooms/room1/block.gltf", "", "block.gltf")
	if err != nil {
		t.Fatal(err)
	}
	mesh := meshID(item)
	w := e.doc.World()
	st, _ := world.StoreOf(w)
	types := st.Types()
	if err := e.indexAssetKinds(types); err != nil {
		t.Fatal(err)
	}
	if types.AssetKind(mesh) != "asset:mesh" || types.AssetKind(item.ID.UUID()) != "asset:model" {
		t.Fatal("mesh and model collapsed")
	}
	material, err := assetCommand(t.Context(), root, "../../assets/rooms/room1/crate.material", "", "crate.material")
	if err != nil {
		t.Fatal(err)
	}
	mat := material.ID.UUID()
	if types.AssetKind(mat) != "" {
		t.Fatal("asset index changed before refresh")
	}
	e.showAssets(0)
	deadline := time.Now().Add(5 * time.Second)
	for e.browser.done != nil && time.Now().Before(deadline) {
		e.pollAssets()
		time.Sleep(time.Millisecond)
	}
	if types.AssetKind(mat) != "asset:material" {
		t.Fatal("material not indexed after refresh", e.browser.page.status)
	}
	var id uuid.UUID
	for i := range st.Len() {
		ent := st.At(i)
		if st.Has(ent, gfx.MeshInstanceComponentID) && st.Has(ent, world.ParentComponentID) && st.Has(ent, world.TransformComponentID) {
			id = st.ID(ent)
			break
		}
	}
	if id == (uuid.UUID{}) {
		t.Fatal("no mesh instance")
	}
	write := func(field core.FieldID, v uuid.UUID) core.Command {
		return core.SetField(id, gfx.MeshInstanceComponentID, field, core.UUIDValue(v))
	}
	read := func() []byte {
		t.Helper()
		data, err := e.doc.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := read()
	first := core.SetField(id, world.TransformComponentID, 1, core.Vec3Value([3]float32{1, 2, 3}))
	for _, bad := range []core.Command{
		write(1, id), write(1, mat), write(1, item.ID.UUID()), write(2, mesh),
		core.SetField(id, world.ParentComponentID, 1, core.UUIDValue(mat)),
	} {
		if err := e.doc.Edit("wrong target", first, bad); core.CodeOf(err) != core.CodeInvalid || !strings.Contains(err.Error(), "requires ") {
			t.Fatal("invalid reference", bad, err)
		}
		if e.doc.Dirty() || e.doc.Revision() != 0 || !bytes.Equal(read(), before) {
			t.Fatal("rejected edit published a change")
		}
	}
	if !errors.Is(e.doc.Undo(), document.ErrHistory) {
		t.Fatal("rejected edit entered undo history")
	}
	if err := e.doc.Edit("mesh and material", write(1, mesh), write(2, mat)); err != nil {
		t.Fatal(err)
	}
	after := read()
	if bytes.Equal(before, after) || !bytes.Contains(after, []byte(mat.String())) || !bytes.Contains(after, []byte(mesh.String())) {
		t.Fatal("valid targets not written")
	}
	if err := e.doc.Undo(); err != nil || !bytes.Equal(read(), before) || e.doc.Dirty() {
		t.Fatal("undo", err)
	}
	if err := e.doc.Redo(); err != nil || !bytes.Equal(read(), after) {
		t.Fatal("redo", err)
	}
	if err := e.doc.Save(); err != nil {
		t.Fatal(err)
	}
	if err := e.doc.Close(); err != nil {
		t.Fatal(err)
	}
	e.doc, err = e.openInitial(e.view.App())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, read()) {
		t.Fatal("reopened with different targets")
	}
}

func TestTypedReferenceScene(t *testing.T) {
	e, _ := newTestEditor(t)
	st, _ := world.StoreOf(e.doc.World())
	types := st.Types()
	scene, err := world.ParseScene(rooms.Level(), types, nil)
	if err != nil {
		t.Fatal(err)
	}
	var field *world.SceneField
	for i := range scene.Entities {
		for _, c := range scene.Entities[i].Components {
			if c.Name == "gfx.mesh_instance" {
				field = &c.Fields[0]
				break
			}
		}
		if field != nil {
			break
		}
	}
	if field == nil || field.ID != 1 {
		t.Fatal("missing mesh slot")
	}
	guid := field.Value.UUID()
	// A reference to an absent source round-trips until there is type information.
	good, err := world.MarshalScene(scene, types)
	if err != nil || !bytes.Contains(good, []byte(`"mesh": "`+guid.String()+`"`)) {
		t.Fatal("missing asset must retain its GUID", err)
	}
	reloaded, err := world.ParseScene(good, types, nil)
	if err != nil {
		t.Fatal(err)
	}
	if next, err := world.MarshalScene(reloaded, types); err != nil || !bytes.Equal(next, good) {
		t.Fatal("canonical scene changed with an unresolved asset", err)
	}
	last := scene.Entities[len(scene.Entities)-1].ID
	bad := bytes.Replace(good, []byte(guid.String()), []byte(last.String()), 1)
	if _, err := world.ParseScene(bad, types, nil); !errors.Is(err, world.ErrScene) || !strings.Contains(err.Error(), "got entity") {
		t.Fatal("forward entity reference", err)
	}
	catalog := map[uuid.UUID]string{guid: "asset:material"}
	types.SetAssetKinds(catalog)
	catalog[guid] = "asset:mesh"
	if _, err := world.ParseScene(good, types, nil); !errors.Is(err, world.ErrScene) {
		t.Fatal("accepted material in mesh slot", err)
	}
	if _, err := world.MarshalScene(scene, types); !errors.Is(err, world.ErrScene) {
		t.Fatal("saved invalid mesh", err)
	}
	w, err := e.view.App().CreateWorld(core.WorldConfig{Name: "edit:bad", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	dst, _ := world.StoreOf(w)
	if _, err := world.Instantiate(dst, scene, core.ScenePersist); !errors.Is(err, world.ErrScene) || dst.Len() != 0 {
		t.Fatal("partial instantiation", dst.Len(), err)
	}
	types.SetAssetKinds(catalog)
	if _, err := world.Instantiate(dst, scene, core.ScenePersist); err != nil || dst.Len() != len(scene.Entities) {
		t.Fatal("valid targets failed", err)
	}
}

func TestTypedReferenceQueued(t *testing.T) {
	e, _ := newTestEditor(t)
	w := e.doc.World()
	st, _ := world.StoreOf(w)
	id := st.ID(st.At(0))
	for i := range st.Len() {
		if st.Has(st.At(i), gfx.MeshInstanceComponentID) {
			id = st.ID(st.At(i))
			break
		}
	}
	b := w.Commands()
	target := uuid.MustParse("079cf490-e1ad-4f4c-a23a-40c8ac813b91")
	batch := core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 1}, Commands: []core.Command{core.SetField(id, gfx.MeshInstanceComponentID, 1, core.UUIDValue(target))}}
	kinds := map[uuid.UUID]string{target: "asset:mesh"}
	st.Types().SetAssetKinds(kinds)
	if _, err := b.Submit(&batch); err != nil {
		t.Fatal(err)
	}
	kinds[target] = "asset:material"
	st.Types().SetAssetKinds(kinds)
	if err := (core.ManualDriver{}).Step(w.App()); err != nil {
		t.Fatal(err)
	}
	if b.Rejected() != 1 || b.Revision() != 0 || b.Pending() != 0 {
		t.Fatal("stale queued target", b.Rejected(), b.Revision(), b.Pending())
	}
	if bid, err := b.Submit(&batch); bid != 0 || core.CodeOf(err) != core.CodeInvalid {
		t.Fatal("invalid submission got an ID", bid, err)
	}
}

// Check in-memory scenes as well as JSON. Even an invalid value on the
// last entity must be caught before Instantiate creates the first entity.
func TestTypedReferenceLateField(t *testing.T) {
	e, _ := newTestEditor(t)
	app := e.view.App()
	st, _ := world.StoreOf(e.doc.World())
	types := st.Types()
	a, b := st.ID(st.At(0)), st.ID(st.At(1))
	for _, tc := range []struct {
		name  string
		id    core.FieldID
		value core.Value
	}{
		{"shape", 1, core.UintValue(uint64(physics.ShapeCompound) + 1)},
		{"radius", 4, core.Float32Value(float32(math.Inf(1)))},
		{"layer", 8, core.UintValue(1 << 32)},
		{"mesh", 10, core.UUIDValue(a)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, err := app.CreateWorld(core.WorldConfig{Name: "edit:bad-" + tc.name, Mode: core.WorldEdit})
			if err != nil {
				t.Fatal(err)
			}
			dst, _ := world.StoreOf(w)
			c := world.SceneComponent{Name: "physics.collider", Fields: []world.SceneField{{ID: tc.id, Value: tc.value}}}
			scene := &world.Scene{Entities: []world.SceneEntity{{ID: a}, {ID: b, Components: []world.SceneComponent{c}}}}
			if _, err := world.Instantiate(dst, scene, core.ScenePersist); !errors.Is(err, world.ErrScene) || dst.Len() != 0 {
				t.Fatal("partial instantiation", dst.Len(), err)
			}
			if _, err := world.MarshalScene(scene, types); !errors.Is(err, world.ErrScene) {
				t.Fatal("saved invalid field", err)
			}
		})
	}
}

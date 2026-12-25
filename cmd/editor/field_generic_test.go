package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// refFixture is a test-only component with the two UUID shapes the
// shipped schemas do not cover: plain UUID data with no declared meaning,
// and a reference to an asset type other than meshes and materials.
type refFixture struct{ Tag, Texture uuid.UUID }

const refFixtureID core.ComponentID = 60901

func (refFixture) Schema() core.ComponentSchema {
	return core.ComponentSchema{ID: refFixtureID, Name: "test.refs", Version: 1, Fields: []core.FieldSchema{
		{ID: 1, Name: "tag", Kind: core.KindUUID, Class: core.Authored},
		{ID: 2, Name: "texture", Kind: core.KindUUID, Class: core.Authored, Reference: "asset:texture"},
	}}
}
func (r *refFixture) field(id core.FieldID) *uuid.UUID {
	switch id {
	case 1:
		return &r.Tag
	case 2:
		return &r.Texture
	}
	return nil
}
func (r *refFixture) GetField(id core.FieldID) (core.Value, bool) {
	if f := r.field(id); f != nil {
		return core.UUIDValue(*f), true
	}
	return core.Value{}, false
}
func (r *refFixture) SetField(id core.FieldID, v core.Value) error {
	s := r.Schema()
	f, ok := s.Field(id)
	if !ok {
		return core.UnknownField(s.Name, id)
	}
	if err := f.ValidateValue(v); err != nil {
		return err
	}
	*r.field(id) = v.UUID()
	return nil
}
func (r *refFixture) HashState(h *core.StateHasher) {
	h.Uint32(uint32(refFixtureID))
	h.Value(core.UUIDValue(r.Tag))
	h.Value(core.UUIDValue(r.Texture))
}
func (r *refFixture) AppendState(dst []byte, m core.ClassMask) []byte {
	if m.Has(core.Authored) {
		dst = core.AppendField(dst, 1, core.UUIDValue(r.Tag))
		dst = core.AppendField(dst, 2, core.UUIDValue(r.Texture))
	}
	return dst
}
func (r *refFixture) DecodeState(src []byte, m core.ClassMask) error {
	d := core.NewFieldDecoder(src)
	for d.Next() {
		if r.field(d.Field()) == nil {
			continue
		}
		if !m.Has(core.Authored) {
			return core.ClassNotStored("test.refs", d.Field(), core.Authored)
		}
		if err := r.SetField(d.Field(), d.Value()); err != nil {
			return err
		}
	}
	return d.Err()
}

type refPlugin struct{ core.BasePlugin }

func (refPlugin) ID() string                  { return "test.refs" }
func (refPlugin) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (refPlugin) Build(app *core.App) error   { return world.Register(app, world.Define(refFixture{})) }

// Every UUID field is editable: plain UUID data by typing, and any asset
// reference through a picker filtered to that asset type.
func TestInspectorGenericUUIDs(t *testing.T) {
	e, root := testEditorPlugins(t, refPlugin{})
	e.root = root
	if err := os.Mkdir(filepath.Join(root, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "swatch.png")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	tex, err := assetCommand(t.Context(), root, src, "", "Swatch.png")
	if err != nil {
		t.Fatal(err)
	}
	mat, err := assetCommand(t.Context(), root, "../../assets/rooms/room1/crate.material", "", "Crate.material")
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(e.doc.World())
	e.selectRow(0, false, false)
	obj, _ := st.Lookup(e.rows[0].id)
	if _, err := st.Add(obj, refFixtureID); err != nil {
		t.Fatal(err)
	}
	get := func() *refFixture {
		obj, _ := st.Lookup(e.rows[0].id)
		return st.Get(obj, refFixtureID).(*refFixture)
	}
	open := func(field core.FieldID) *schemaPanel {
		t.Helper()
		e.fields = nil
		e.shortcut(ctrl(platform.KeyI))
		for i, r := range e.fields.rows {
			if r.Component == refFixtureID && r.Schema.ID == field {
				e.fields.selected = i
				if pk := e.fields.packet(1440, 900); pk.Rows[pk.Selected].ReadOnly {
					t.Fatal("read-only field", r.Label)
				}
				e.shortcut(key(platform.KeyEnter))
				return e.fields
			}
		}
		t.Fatal("missing field", field)
		return nil
	}
	rev := e.doc.Revision()
	// Plain UUID data: typed, validated, one revision, undoable.
	p := open(1)
	if p.history == nil {
		t.Fatal("plain UUID did not open a text edit", p.message)
	}
	want := uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")
	enterText(e, "nonsense")
	e.shortcut(key(platform.KeyEnter))
	if get().Tag != (uuid.UUID{}) || e.doc.Revision() != rev {
		t.Fatal("accepted malformed UUID")
	}
	e.shortcut(ctrl(platform.KeyA))
	enterText(e, want.String())
	e.shortcut(key(platform.KeyEnter))
	if get().Tag != want || e.doc.Revision() != rev+1 {
		t.Fatal("typed UUID", get().Tag, e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if get().Tag != (uuid.UUID{}) {
		t.Fatal("undo typed UUID")
	}
	// Texture reference: a picker of None plus textures only.
	p = open(2)
	if p.back == nil || len(p.choices) != 2 || p.choices[0].id != (uuid.UUID{}) || p.choices[1].id != tex.ID.UUID() {
		t.Fatal("texture picker", p.message, len(p.choices))
	}
	if err := e.checkReference(p.back.row(p.back.selected), referenceChoice{mat.ID.UUID(), mat}); err == nil {
		t.Fatal("material accepted as a texture")
	}
	p.selected = 1
	e.shortcut(key(platform.KeyEnter))
	if get().Texture != tex.ID.UUID() {
		t.Fatal("texture binding", e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if get().Texture != (uuid.UUID{}) || e.doc.Dirty() {
		t.Fatal("texture undo")
	}
}

package components_test

import (
	"bytes"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	cw "github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/tools/schemagen/schemalock"
	store "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/waterworks/game/components"
)

type gamePlugin struct{ core.BasePlugin }

func (gamePlugin) ID() string                  { return "game.components" }
func (gamePlugin) Requires() []core.Capability { return []core.Capability{cw.Capability} }
func (gamePlugin) Build(a *core.App) error {
	return cw.RegisterGame(a, components.FirstComponentID, components.Types()...)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func startApp(t *testing.T) *core.App {
	t.Helper()
	a := core.NewApp(store.New(), gamePlugin{})
	must(t, a.Start())
	t.Cleanup(func() {
		if err := a.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	return a
}

// TestGameSchemaLock checks the game's checked-in lock against what the
// game registers at run time, next to the engine's lock, and that the two
// namespaces stay disjoint in both registration orders.
func TestGameSchemaLock(t *testing.T) {
	a := startApp(t)
	engineLock := engineLockPath(t)
	all := a.Schemas().Components()
	n := len(cw.EngineTypes())
	if len(all) != n+4 || all[n].ID != components.FirstComponentID {
		t.Fatalf("registered %d components", len(all))
	}
	for path, schemas := range map[string][]core.ComponentSchema{
		engineLock:       all[:n],
		"../schema.lock": all[n:],
	} {
		lock, err := schemalock.Load(path)
		must(t, err)
		must(t, lock.Check(schemas))
	}
	game, err := schemalock.Load("../schema.lock")
	must(t, err)
	engine, err := schemalock.Load(engineLock)
	must(t, err)
	if game.FirstID != uint32(components.FirstComponentID) || engine.FirstID != 0 {
		t.Fatal("namespace boundary not recorded", game.FirstID, engine.FirstID)
	}
	for _, c := range engine.Components {
		if c.ID >= game.FirstID {
			t.Fatalf("engine lock issued %d inside the game namespace", c.ID)
		}
	}
	// The bare generated schemas carry the semantics the lock records.
	var bare core.SchemaRegistry
	must(t, cw.RegisterSchemas(&bare))
	must(t, components.RegisterSchemas(&bare))
	if bare.Hash() != a.Schemas().Hash() {
		t.Fatal("generated and defined schemas differ")
	}
	must(t, game.Check(bare.Components()[n:]))
	// A game registered first still refuses an engine ID inside its range,
	// and a game ID cannot be registered as an engine component.
	var reversed core.SchemaRegistry
	must(t, components.RegisterSchemas(&reversed))
	must(t, cw.RegisterSchemas(&reversed))
	if err := reversed.Register(components.Door{}.Schema()); err == nil {
		t.Fatal("registered a game component twice")
	}
	if err := components.RegisterSchemas(&reversed); err == nil || reversed.Len() != n+4 {
		t.Fatal("a refused game batch changed the registry", err)
	}
}

func text(t *testing.T, s string) core.Value {
	t.Helper()
	x, err := core.NewText(s)
	must(t, err)
	return core.TextValue(x)
}

func array(t *testing.T, k core.ValueKind, items ...core.Value) core.Value {
	t.Helper()
	a, err := core.NewArray(k, items)
	must(t, err)
	return core.ArrayValue(a)
}

var (
	roomID  = uuid.MustParse("6d1f0e7a-1c55-4f3e-9b8a-1f2a3b4c5d01")
	leverID = uuid.MustParse("6d1f0e7a-1c55-4f3e-9b8a-1f2a3b4c5d02")
	meshID  = uuid.MustParse("6d1f0e7a-1c55-4f3e-9b8a-1f2a3b4c5d03")
	matID   = uuid.MustParse("6d1f0e7a-1c55-4f3e-9b8a-1f2a3b4c5d04")
	leafID  = uuid.MustParse("6d1f0e7a-1c55-4f3e-9b8a-1f2a3b4c5d05")
)

const room = `{"schema_version":1,"entities":[
{"id":"ROOM","components":{
 "game.patrol_route":{"stops":[[1,0,2],[3,0,4]],"wait":2,"loop":true},
 "game.door":{"state":0,"swing":1,"switch":"LEVER","mesh":"MESH"},
 "game.pump":{"materials":["MAT"],"lamp":[1,0.5,0],"rate":1},
 "game.bay_list":{"bays":["LEVER"],"labels":["north"],"tints":[[1,1,1,1]],"doors":[2]}}},
{"id":"LEVER","components":{"world.transform":{}}}]}`

// edits sets every field of every game component to a new value.
func edits(t *testing.T) []core.Command {
	set := func(c core.ComponentID, f core.FieldID, v core.Value) core.Command {
		return core.SetField(roomID, c, f, v)
	}
	return []core.Command{
		set(components.PatrolRouteComponentID, 1, array(t, core.KindVec3,
			core.Vec3Value([3]float32{1, 0, 2}), core.Vec3Value([3]float32{5, 0, 6}), core.Vec3Value([3]float32{3, 0, 4}))),
		set(components.PatrolRouteComponentID, 2, core.Float32Value(4.5)),
		set(components.PatrolRouteComponentID, 3, core.BoolValue(false)),
		set(components.DoorComponentID, 1, core.UintValue(uint64(components.DoorClosing))),
		set(components.DoorComponentID, 2, core.UintValue(3)),
		set(components.DoorComponentID, 3, core.UUIDValue(roomID)),
		set(components.DoorComponentID, 4, core.UUIDValue(leafID)),
		set(components.PumpComponentID, 1, array(t, core.KindUUID, core.UUIDValue(matID), core.UUIDValue(meshID))),
		set(components.PumpComponentID, 2, core.Vec3Value([3]float32{0, 2, 8})),
		set(components.PumpComponentID, 3, core.Float64Value(0.25)),
		set(components.BayListComponentID, 1, array(t, core.KindUUID, core.UUIDValue(roomID), core.UUIDValue(leverID))),
		set(components.BayListComponentID, 2, array(t, core.KindText, text(t, "north"), text(t, "south"))),
		set(components.BayListComponentID, 3, array(t, core.KindVec4, core.Vec4Value([4]float32{0.2, 0.4, 1, 1}))),
		set(components.BayListComponentID, 4, array(t, core.KindUint, core.UintValue(0), core.UintValue(3))),
	}
}

func openRoom(t *testing.T, a *core.App, root string, replay bool) *document.Document {
	t.Helper()
	d, err := document.Open(a, root, "room.scene", replay)
	must(t, err)
	return d
}

func field(t *testing.T, d *document.Document, c core.ComponentID, f core.FieldID) core.Value {
	t.Helper()
	s, _ := cw.StoreOf(d.World())
	e, ok := s.Lookup(roomID)
	if !ok {
		t.Fatal("lost the room entity")
	}
	v, ok := s.Get(e, c).(interface {
		GetField(core.FieldID) (core.Value, bool)
	}).GetField(f)
	if !ok {
		t.Fatal("missing field", c, f)
	}
	return v
}

func scene() []byte {
	return []byte(strings.NewReplacer("ROOM", roomID.String(), "LEVER", leverID.String(),
		"MESH", meshID.String(), "MAT", matID.String()).Replace(room))
}

// TestGameKindsRoundTrip edits every field of the game's components, of
// every §7 kind, as one undo step, then checks JSON, the journal, undo,
// redo, save, reload and the binary encoding.
func TestGameKindsRoundTrip(t *testing.T) {
	a := startApp(t)
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "room.scene"), scene(), 0o600))
	d := openRoom(t, a, root, false)
	base, err := d.Snapshot()
	must(t, err)
	cmds := edits(t)
	must(t, d.Edit("every kind", cmds...))
	check := func(d *document.Document, want bool) {
		t.Helper()
		for _, c := range cmds {
			if got := field(t, d, c.Field.Component, c.Field.Field); (got == c.Value) != want {
				t.Fatalf("%v: got %v, want %v (%v)", c.Field, got, c.Value, want)
			}
		}
	}
	check(d, true)
	edited, err := d.Snapshot()
	must(t, err)
	for _, want := range []string{`"state": 3`, `"swing": 3`, `"doors": [`, `"south"`, `"rate": 0.25`} {
		if !bytes.Contains(edited, []byte(want)) {
			t.Fatalf("scene lacks %s:\n%s", want, edited)
		}
	}
	must(t, d.Undo())
	check(d, false)
	if undone, err := d.Snapshot(); err != nil || !bytes.Equal(undone, base) {
		t.Fatalf("undo did not restore the scene: %v\n%s", err, undone)
	}
	must(t, d.Redo())
	check(d, true)
	must(t, d.Close())
	d = openRoom(t, a, root, true) // the journal replays the step
	check(d, true)
	must(t, d.Save())
	saved, err := d.Snapshot()
	must(t, err)
	if !bytes.Equal(saved, edited) {
		t.Fatal("saved scene differs from the edited one")
	}
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	defer d.Close()
	check(d, true)
	disk, err := os.ReadFile(filepath.Join(root, "room.scene"))
	must(t, err)
	if !bytes.Equal(disk, saved) {
		t.Fatal("reload changed the saved bytes")
	}

	// The binary form and the state hash round-trip through the
	// generated codec, independent of array handles.
	s, _ := cw.StoreOf(d.World())
	e, _ := s.Lookup(roomID)
	for _, c := range []interface {
		AppendState([]byte, core.ClassMask) []byte
		HashState(*core.StateHasher)
	}{
		s.Get(e, components.PatrolRouteComponentID).(*components.PatrolRoute),
		s.Get(e, components.DoorComponentID).(*components.Door),
		s.Get(e, components.PumpComponentID).(*components.Pump),
		s.Get(e, components.BayListComponentID).(*components.BayList),
	} {
		data := c.AppendState(nil, core.ScenePersist)
		var fresh interface {
			DecodeState([]byte, core.ClassMask) error
			HashState(*core.StateHasher)
		}
		switch c.(type) {
		case *components.PatrolRoute:
			fresh = &components.PatrolRoute{}
		case *components.Door:
			fresh = &components.Door{}
		case *components.Pump:
			fresh = &components.Pump{}
		case *components.BayList:
			fresh = &components.BayList{}
		}
		must(t, fresh.DecodeState(data, core.ScenePersist))
		h1, h2 := core.NewStateHasher(0), core.NewStateHasher(0)
		c.HashState(&h1)
		fresh.HashState(&h2)
		if h1.Sum64() != h2.Sum64() {
			t.Fatalf("%T: binary round trip changed the state hash", c)
		}
	}
}

// TestGameKindsRejected sends invalid values of each kind and checks that
// none reaches the world: no batch, no revision, no undo step.
func TestGameKindsRejected(t *testing.T) {
	a := startApp(t)
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "room.scene"), scene(), 0o600))
	d := openRoom(t, a, root, false)
	defer d.Close()
	base, err := d.Snapshot()
	must(t, err)
	stops := make([]core.Value, 33)
	for i := range stops {
		stops[i] = core.Vec3Value([3]float32{float32(i), 0, 0})
	}
	tooMany, err := core.NewArray(core.KindVec3, stops)
	must(t, err)
	set := func(c core.ComponentID, f core.FieldID, v core.Value) core.Command {
		return core.SetField(roomID, c, f, v)
	}
	bad := map[string]core.Command{
		"enum out of range":          set(components.DoorComponentID, 1, core.UintValue(4)),
		"enum element out of range":  set(components.BayListComponentID, 4, array(t, core.KindUint, core.UintValue(1), core.UintValue(4))),
		"unnamed flag bit":           set(components.DoorComponentID, 2, core.UintValue(4)),
		"entity used as a mesh":      set(components.DoorComponentID, 4, core.UUIDValue(leverID)),
		"entity used as a material":  set(components.PumpComponentID, 1, array(t, core.KindUUID, core.UUIDValue(roomID))),
		"NaN rate":                   set(components.PumpComponentID, 3, core.Float64Value(math.NaN())),
		"infinite rate":              set(components.PumpComponentID, 3, core.Float64Value(math.Inf(1))),
		"negative infinite lamp":     set(components.PumpComponentID, 2, core.Vec3Value([3]float32{float32(math.Inf(-1)), 0, 0})),
		"negative colour":            set(components.BayListComponentID, 3, array(t, core.KindVec4, core.Vec4Value([4]float32{-1, 0, 0, 1}))),
		"wait above its range":       set(components.PatrolRouteComponentID, 2, core.Float32Value(61)),
		"too many stops":             set(components.PatrolRouteComponentID, 1, core.ArrayValue(tooMany)),
		"wrong element kind":         set(components.PatrolRouteComponentID, 1, array(t, core.KindVec4)),
		"text where an array is due": set(components.BayListComponentID, 2, text(t, "north")),
	}
	// A tint that is NaN cannot even be built: arrays refuse non-finite
	// elements before any field sees them.
	if _, err := core.NewArray(core.KindVec4, []core.Value{core.Vec4Value([4]float32{float32(math.NaN()), 0, 0, 1})}); err == nil {
		t.Fatal("built an array holding NaN")
	}
	rev := d.Revision()
	for name, cmd := range bad {
		// A valid edit first in the same batch must not land either.
		valid := set(components.PumpComponentID, 3, core.Float64Value(9))
		if err := d.Edit(name, valid, cmd); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if d.Revision() != rev || field(t, d, components.PumpComponentID, 3) != core.Float64Value(1) {
			t.Fatalf("%s: the refused batch changed the world", name)
		}
	}
	if err := d.Undo(); err == nil {
		t.Fatal("a refused edit left an undo step")
	}
	if after, err := d.Snapshot(); err != nil || !bytes.Equal(after, base) {
		t.Fatal("refused edits changed the scene", err)
	}
	// The same values are refused when read from a scene file.
	for from, to := range map[string]string{
		`"state":0`:          `"state":4`,
		`"swing":1`:          `"swing":4`,
		`"doors":[2]`:        `"doors":[7]`,
		`"rate":1`:           `"rate":-1`,
		`"labels":["north"]`: `"labels":[1]`,
	} {
		bad := bytes.Replace(scene(), []byte(from), []byte(to), 1)
		if _, err := cw.ParseScene(bad, mustTypes(t), cw.SceneMigrations()); err == nil {
			t.Errorf("scene with %s loaded", to)
		}
	}
}

func mustTypes(t *testing.T) *cw.Types {
	t.Helper()
	types := cw.NewTypes()
	for _, ct := range append(cw.EngineTypes(), components.Types()...) {
		must(t, types.Add(ct))
	}
	return types
}

// engineLockPath finds the engine's schema.lock in the Trogon module the
// game builds against (the workspace checkout or the module cache).
func engineLockPath(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-f", "{{.Dir}}", "github.com/trogonengine/trogon/core").Output()
	if err != nil {
		t.Fatalf("locating the core package: %v", err)
	}
	return filepath.Join(strings.TrimSpace(string(out)), "schema.lock")
}

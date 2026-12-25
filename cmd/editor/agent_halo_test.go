package main

import (
	"errors"
	"image"
	"math"
	"slices"
	"testing"
	"time"
	"uuid"

	loader "github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
)

// fakeAgents stands in for the agent API.
type fakeAgents struct {
	version uint64
	list    []agentPresence
}

func (f *fakeAgents) feed() *agentFeed {
	return &agentFeed{
		version: func() uint64 { return f.version },
		read:    func(string) []agentPresence { return slices.Clone(f.list) },
		pause: func(session uint32, paused bool) error {
			for i := range f.list {
				if f.list[i].session == session {
					f.list[i].paused = paused
					f.version++
					return nil
				}
			}
			return errors.New("no session")
		},
	}
}

func rowNamed(t *testing.T, e *editor, name string) *entry {
	t.Helper()
	for i := range e.rows {
		if e.rows[i].name == name {
			return &e.rows[i]
		}
	}
	t.Fatalf("no row %q", name)
	return nil
}

// covers tests a point against a convex outline.
func covers(outline [][2]float32, x, y float32) bool {
	var pos, neg bool
	for i, a := range outline {
		b := outline[(i+1)%len(outline)]
		c := (b[0]-a[0])*(y-a[1]) - (b[1]-a[1])*(x-a[0])
		pos, neg = pos || c > .01, neg || c < -.01
	}
	return len(outline) > 2 && !(pos && neg)
}

func TestAgentHalo(t *testing.T) {
	e, _ := newTestEditor(t)
	now := time.Unix(1000, 0)
	crate := rowNamed(t, e, "crate")
	fake := &fakeAgents{version: 1, list: []agentPresence{{session: 7, name: "claude", active: now, selection: []uuid.UUID{crate.id, crate.id, uuid.New()}}}}
	e.agents.feed = fake.feed()

	e.pollAgents(now)
	p := e.packet()
	if len(p.Halos) != 1 || p.Halos[0].Label != "claude" || p.Halos[0].Strong {
		t.Fatalf("halos of a selection: %+v", p.Halos)
	}
	// The halo is where a click picks the crate, and only there.
	outline := p.Halos[0].Outline
	for y := ui.ViewTop + 5; y < e.height-ui.EditorBottom; y += 9 {
		for x := ui.EditorLeft + 5; x < e.width-ui.EditorRight; x += 9 {
			if e.pick(float32(x), float32(y)) && e.rows[e.selected].id == crate.id && !covers(outline, float32(x), float32(y)) {
				t.Fatalf("crate at %d,%d is outside its halo %v", x, y, outline)
			}
		}
	}
	if covers(outline, 260, 140) {
		t.Errorf("halo covers the whole view: %v", outline)
	}
	if p.Agents == nil || p.Agents.Paused || p.Agents.Name != "claude" || p.Agents.Detail != "Selected crate" {
		t.Errorf("bar: %+v", p.Agents)
	}

	// Nothing new: no repaint. Time alone ends the glow, then the halo.
	e.paintOverlay(e.width, e.height)
	e.pollAgents(now.Add(agentWorking - 1))
	if e.layer == nil {
		t.Error("repainted with nothing new")
	}
	e.pollAgents(now.Add(agentWorking))
	if e.layer != nil || e.agents.bar != nil || len(e.halos()) != 1 {
		t.Errorf("idle agent: layer kept %v, bar %v, %d halos", e.layer != nil, e.agents.bar, len(e.halos()))
	}
	e.pollAgents(now.Add(agentPointing))
	if n := len(e.halos()); n != 0 {
		t.Errorf("%d halos long after the agent left", n)
	}
}

// An edit the editor did not make itself reaches the 3D view and glows.
func TestAgentEditMovesPreview(t *testing.T) {
	e, _ := newTestEditor(t)
	now := time.Unix(1000, 0)
	crate := *rowNamed(t, e, "crate")
	fake := &fakeAgents{version: 1}
	e.agents.feed = fake.feed()
	e.pollAgents(now)
	v, _ := world.StoreOf(e.view)
	before := v.Get(crate.proxy, world.TransformComponentID).(*world.Transform).Position
	if err := e.doc.Edit("Move", core.SetField(crate.id, world.TransformComponentID, 1, core.Vec3Value(before.Add(vec{0, 2, 0})))); err != nil {
		t.Fatal(err)
	}
	fake.version++
	fake.list = []agentPresence{{session: 1, name: "claude", active: now, edited: []uuid.UUID{crate.id}, editedAt: now, label: "Make it\n\x1b bigger"}}
	e.pollAgents(now)
	if got := v.Get(crate.proxy, world.TransformComponentID).(*world.Transform).Position; got == before {
		t.Error("the 3D view still shows the crate where it was")
	}
	if h := e.halos(); len(h) != 1 || !h[0].Strong || h[0].Label != "claude · Make it bigger" {
		t.Errorf("halos of an edit: %+v", h)
	}
	if b := e.agents.bar; b == nil || b.Detail != "Make it bigger · crate" {
		t.Errorf("bar after an edit: %+v", b)
	}
	if e.status != "claude: Make it bigger · crate" {
		t.Errorf("status %q", e.status)
	}
	// One change is told once.
	e.status = ""
	fake.version++
	e.pollAgents(now)
	if e.status != "" {
		t.Errorf("told again: %q", e.status)
	}
	e.pollAgents(now.Add(agentEditShown))
	if h := e.halos(); len(h) != 0 {
		t.Errorf("edit still glows: %+v", h)
	}
}

func TestAgentPause(t *testing.T) {
	e, _ := newTestEditor(t)
	now := time.Unix(1000, 0)
	fake := &fakeAgents{version: 1, list: []agentPresence{{session: 3, name: "claude", active: now}, {session: 4, name: "codex"}}}
	e.agents.feed = fake.feed()
	e.pollAgents(now)
	p := e.packet()
	c := p.Controls()
	click := func(pt image.Point) bool {
		return e.agentInput(press{event: core.InputEvent{Device: core.DeviceMouse, Kind: core.InputPress}, x: float32(pt.X), y: float32(pt.Y)})
	}
	if click(image.Pt(600, 400)) {
		t.Error("the bar took a click on the scene")
	}
	if !click(c.AgentBar.Min.Add(image.Pt(5, 5))) || fake.list[0].paused {
		t.Error("a click beside the button must stop at the bar and pause nobody")
	}
	button := c.AgentPause.Min.Add(image.Pt(10, 10))
	e.menu.group = "File"
	if click(button) {
		t.Error("the bar took a click from an open menu")
	}
	e.menu.group = ""
	if !click(button) || !fake.list[0].paused || !fake.list[1].paused {
		t.Fatalf("not every agent is paused: %+v", fake.list)
	}
	e.pollAgents(now)
	if b := e.agents.bar; b == nil || !b.Paused || b.Name != "2 agents" || b.Detail != "Paused" {
		t.Fatalf("bar while paused: %+v", b)
	}
	e.pollAgents(now.Add(time.Hour))
	if e.agents.bar == nil || !click(button) || fake.list[0].paused || fake.list[1].paused {
		t.Errorf("paused agents cannot be resumed: %+v", fake.list)
	}
}

// A group is outlined by the meshes below it, an entity without any by a
// ring on its pivot.
func TestAgentHaloWithoutMesh(t *testing.T) {
	e, _ := newTestEditor(t)
	now := time.Unix(1000, 0)
	empty := []world.SceneComponent{{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(vec{1, 1, 0})}}}}
	group, err := e.doc.Spawn("Group", empty)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := e.doc.Spawn("Leaf", empty)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.doc.Reparent([]uuid.UUID{rowNamed(t, e, "crate").id}, group); err != nil {
		t.Fatal(err)
	}
	e.refresh()
	fake := &fakeAgents{version: 1, list: []agentPresence{{session: 1, name: "claude", active: now, selection: []uuid.UUID{group, leaf}}}}
	e.agents.feed = fake.feed()
	e.pollAgents(now)
	if m := e.agents.marks; len(m) != 2 || len(m[0].parts) == 0 || len(m[1].parts) != 0 {
		t.Fatalf("marks: %+v", m)
	}
	h := e.halos()
	if len(h) != 2 || len(h[1].Outline) != 8 {
		t.Fatalf("halos: %+v", h)
	}
	if w := h[1].Outline; math.Abs(float64(slices.MaxFunc(w, func(a, b [2]float32) int { return int(a[0] - b[0]) })[0]-slices.MinFunc(w, func(a, b [2]float32) int { return int(a[0] - b[0]) })[0])-36) > .5 {
		t.Errorf("ring is not 36 pixels wide: %v", w)
	}
}

func TestConvexHull(t *testing.T) {
	nan := math.NaN()
	got := convexHull([][2]float64{{0, 0}, {4, 0}, {2, 1}, {4, 4}, {0, 4}, {4, 0}, {2, 0}, {nan, 1}, {1, math.Inf(1)}})
	want := [][2]float32{{0, 0}, {4, 0}, {4, 4}, {0, 4}}
	if !slices.Equal(got, want) {
		t.Errorf("hull %v, want %v", got, want)
	}
	for _, n := range []int{0, 1, 2} {
		if got := convexHull([][2]float64{{1, 2}, {3, 4}}[:n]); len(got) != n {
			t.Errorf("hull of %d points: %v", n, got)
		}
	}
}

func TestCutNear(t *testing.T) {
	// A floor running from ahead of the camera to behind it.
	got := cutNear([]vec{{-1, -1, -10}, {1, -1, -10}, {-1, -1, 10}, {1, -1, 10}})
	if len(got) != 6 {
		t.Fatalf("%d points: %v", len(got), got)
	}
	for _, p := range got {
		if p[2] > -outlineNear {
			t.Errorf("%v is behind the near plane", p)
		}
	}
	if got := cutNear([]vec{{0, 0, 1}, {1, 0, 2}}); len(got) != 0 {
		t.Errorf("behind the camera: %v", got)
	}
}

// The outline of a real mesh reaches about as far as the mesh on every
// side, and never further.
func TestMeshOutline(t *testing.T) {
	src := loader.NewMemSource()
	for _, b := range testscene.WaterworksAssets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	e := &editor{meshes: &meshLibrary{source: src}}
	for _, shape := range []testscene.Shape{testscene.ShapeCube, testscene.ShapeBottle} {
		id := testscene.MeshGUID(shape)
		data, err := src.Open(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		_, mesh, err := assets.DecodeMesh(data, assets.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		points := e.outline(&entry{shape: id.UUID()})
		if len(points) < 8 || len(points) > outlineDirections {
			t.Errorf("shape %v: %d points", shape, len(points))
		}
		for k := range 3 {
			lo, hi := float32(math.MaxFloat32), float32(-math.MaxFloat32)
			for _, p := range points {
				lo, hi = min(lo, p[k]), max(hi, p[k])
			}
			size := mesh.Bounds.Max[k] - mesh.Bounds.Min[k]
			if lo < mesh.Bounds.Min[k] || hi > mesh.Bounds.Max[k] || hi-lo < .97*size {
				t.Errorf("shape %v axis %d: outline [%v %v], bounds %+v", shape, k, lo, hi, mesh.Bounds)
			}
		}
	}
}

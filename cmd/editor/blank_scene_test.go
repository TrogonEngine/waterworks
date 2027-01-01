package main

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

func TestBlankSceneFirstBlock(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "waterworks.scene")
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"entities":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	e := launchWorkspace(t, root, false)
	e.refresh()
	empty := func() {
		t.Helper()
		p := e.packet()
		if !p.Empty || p.Selected != -1 || p.SelectionCount != 0 || p.Name != "" || p.ID != "" || p.Handles != ([3]ui.Handle{}) || p.RowCount != 0 || e.doc.Dirty() {
			t.Fatal("phantom selection or edit", p.Name, p.ID, p.Selected, p.SelectionCount, e.status)
		}
		if widgets.EditorOverlay(p).RGBAAt(720, 450).A != 0 {
			t.Fatal("viewport obscured")
		}
	}
	empty()
	for _, id := range []string{"edit.move", "edit.hide", "edit.next", "edit.previous", "edit.lightAdd", "tools.less", "tools.more", "view.focus", "file.material", "view.fields"} {
		e.chromeCommand(id)
	}
	empty()
	p := e.packet()
	b := p.Controls().AddBlock
	if b.Empty() {
		t.Fatal("missing add block control")
	}
	pt := b.Min.Add(b.Max).Div(2)
	e.handle(core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse}, false, float32(pt.X), float32(pt.Y))
	if got := e.packet(); got.Empty || got.SelectionCount != 1 || got.RowCount != 1 || got.Name != "Block 1" || !e.doc.Dirty() {
		t.Fatal("first click", got.Name, e.status)
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	first, err := e.doc.Snapshot()
	check(err)
	e.shortcut(ctrl(platform.KeyZ))
	empty()
	e.shortcut(ctrl(platform.KeyY))
	second, err := e.doc.Snapshot()
	check(err)
	if !bytes.Equal(first, second) {
		t.Fatal("redo changed block")
	}
	e.shortcut(ctrl(platform.KeyZ))
	empty()
	firstButton := p.Controls().FirstBlock
	hit := firstButton.Min.Add(firstButton.Max).Div(2)
	if firstButton.Empty() || !e.chromeClick(core.InputPress, hit.X, hit.Y) || len(e.rows) != 1 {
		t.Fatal("empty inspector action")
	}
	e.shortcut(ctrl(platform.KeyZ))
	empty()
	e.shortcut(chord{platform.KeyN, true, true})
	e.shortcut(key(platform.KeyRight))
	if e.position()[0] != .1 {
		t.Fatal("first block did not accept nudge")
	}
	id := e.rows[0].id
	e.shortcut(ctrl(platform.KeyS))
	if e.doc.Dirty() {
		t.Fatal(e.status)
	}
	check(e.doc.Close())
	reopened := launchWorkspace(t, root, false)
	if len(reopened.rows) != 1 || reopened.rows[0].id != id || reopened.position()[0] != .1 {
		t.Fatal("first authored entity not preserved")
	}
}

// The top bar's undo and redo buttons run the same commands as Ctrl+Z/Y.
func TestUndoRedoButtons(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "waterworks.scene"), []byte(`{"schema_version":1,"entities":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	e := launchWorkspace(t, root, false)
	e.width, e.height = 1440, 900
	e.chromeCommand("edit.addBlock")
	p := e.packet()
	c := p.Controls()
	click := func(b image.Rectangle) {
		t.Helper()
		pt := b.Min.Add(b.Max).Div(2)
		if b.Empty() || !e.chromeClick(core.InputPress, pt.X, pt.Y) {
			t.Fatal("missing button", b)
		}
	}
	click(c.Undo)
	if len(e.rows) != 0 {
		t.Fatal("undo button", e.status)
	}
	click(c.Redo)
	if len(e.rows) != 1 {
		t.Fatal("redo button", e.status)
	}
	// The viewport toolbar runs the tool, space and frame commands.
	p = e.packet()
	c = p.Controls()
	click(c.Tools[2])
	if e.mode != rotate {
		t.Fatal("rotate tool button", e.mode)
	}
	local := e.local
	click(c.Space)
	if e.local == local {
		t.Fatal("space button")
	}
	click(c.Frame)
	gap := image.Pt(c.Space.Max.X+4, c.Space.Min.Y+4)
	if !e.chromeClick(core.InputPress, gap.X, gap.Y) || len(e.rows) != 1 {
		t.Fatal("toolbar gap passed through to the viewport")
	}
}

// Clicking a view cube face turns the camera to look at it squarely, and
// the cube then shows that face head-on.
func TestViewCubeSnap(t *testing.T) {
	e, _ := newTestEditor(t)
	e.width, e.height = 1440, 900
	center := func(f ui.CubeFace) image.Point {
		var x, y float32
		for _, c := range f.Corners {
			x, y = x+c[0]/4, y+c[1]/4
		}
		return image.Pt(int(x), int(y))
	}
	clicks := 0
	for _, want := range []int{4, 0, 2, 5, 1} {
		p := e.packet()
		faces := p.ViewCube()
		if len(faces) == 0 {
			t.Fatal("no view cube")
		}
		// Click the face when it shows, else its compass axis tip.
		var pt image.Point
		found := false
		for _, f := range faces {
			if f.Face == want {
				pt, found = center(f), true
			}
		}
		if !found && want%2 == 0 {
			v := e.orientation()[want/2]
			c := ui.CompassCenter(p.Dock.Viewport(p.Width, p.Height))
			pt, found = c.Add(image.Pt(int(v[0]*ui.CompassReach), int(-v[1]*ui.CompassReach))), true
		}
		if !found {
			e.snapView(want)
		} else if !e.chromeClick(core.InputPress, pt.X, pt.Y) {
			t.Fatal("cube click ignored", want, pt)
		} else {
			clicks++
		}
		axis, sign := want/2, float32(1-2*(want%2))
		o := e.orientation()
		if sign*o[axis][2] < .99 {
			t.Fatal("face", want, "not head-on", o)
		}
		p = e.packet()
		if got := p.ViewCube(); got[len(got)-1].Face != want {
			t.Fatal("front face", got[len(got)-1].Face, "want", want)
		}
	}
	if e.doc.Revision() != 0 || clicks < 3 {
		t.Fatal("snapping edited the document, or too few clicks", clicks)
	}
}

package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
)

// pressKey sends a key press through the editor's input path, as the window
// does, which also ends a commit group.
func pressKey(e *editor, code uint16, ctrl bool) {
	dispatch(e, core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: code}, ctrl)
}

// dispatch routes an event as the editor's input system does.
func dispatch(e *editor, ev core.InputEvent, ctrl bool) {
	e.dispatchPress(press{ev, ctrl, e.shift, 0, 0})
}

// typeText sends committed text through the dispatch path.
func typeText(e *editor, s string) {
	for _, r := range s {
		dispatch(e, core.InputEvent{Kind: core.InputText, Device: core.DeviceKeyboard, X: float32(r)}, false)
	}
}

// fakeTextInput records the editor's input method requests.
type fakeTextInput struct{ calls []string }

func (f *fakeTextInput) SetTextInput(on bool) { f.calls = append(f.calls, fmt.Sprint("on ", on)) }
func (f *fakeTextInput) SetTextInputArea(x, y, w, h float32) {
	f.calls = append(f.calls, fmt.Sprintf("area %v %v %v %v", x, y, w, h))
}
func (f *fakeTextInput) SetTextInputSurrounding(text string, caret, anchor int) {
	f.calls = append(f.calls, fmt.Sprintf("surrounding %q %d %d", text, caret, anchor))
}
func (f *fakeTextInput) CancelComposition() { f.calls = append(f.calls, "cancel") }

func (f *fakeTextInput) take() []string {
	c := f.calls
	f.calls = nil
	return c
}

func (f *fakeTextInput) has(prefix string) bool {
	return strings.Contains(strings.Join(f.calls, "\n"), prefix)
}

func compose(e *editor, text string, start, end int) {
	for _, ev := range core.ComposeEvents(text, start, end) {
		dispatch(e, ev, false)
	}
}

func composeCode(e *editor, code core.ComposeCode, x, y float32) {
	dispatch(e, core.InputEvent{Kind: core.InputCompose, Device: core.DeviceKeyboard, Code: uint16(code), X: x, Y: y}, false)
}

// commit sends a commit as the window does: ComposeEnd, then the text.
func commit(e *editor, s string) {
	composeCode(e, core.ComposeEnd, 0, 0)
	typeText(e, s)
}

// TestInspectorIME composes, cancels and commits 給水ポンプ in the name
// field (M4a.16): the preedit is shown underlined without changing the
// field, a cancel leaves it as it was, and the commit is one undo step.
func TestInspectorIME(t *testing.T) {
	e, _ := newTestEditor(t)
	e.width, e.height = 1440, 900
	ti := &fakeTextInput{}
	e.textInput = ti
	startName(t, e)
	typeText(e, "A")
	before := fieldState(e)
	history := len(e.fields.history)
	if !ti.has("on true") || !ti.has(`surrounding "A" 1 1`) || !ti.has("area ") {
		t.Fatalf("field focus sent %q", ti.calls)
	}
	ti.take()

	compose(e, "きゅう", 9, 9)
	f := e.packet().Fields
	row := f.Rows[f.Selected]
	if row.Value != "Aきゅう" || f.Preedit != [2]int{1, 10} || f.Caret != 10 || f.NoCaret {
		t.Fatalf("preedit row %q, preedit %v caret %d hidden %v", row.Value, f.Preedit, f.Caret, f.NoCaret)
	}
	if fieldState(e) != before || len(e.fields.history) != history {
		t.Fatal("the preedit changed the field", fieldState(e))
	}
	// The candidate window follows the caret inside the preedit.
	if !ti.has("area ") {
		t.Fatalf("no caret area while composing: %q", ti.calls)
	}
	compose(e, "給水", 0, 3)
	if f := e.packet().Fields; f.Caret != 1 || f.Anchor != 4 {
		t.Fatalf("IME selection %d..%d", f.Caret, f.Anchor)
	}
	compose(e, "ぽ", -1, -1)
	if f := e.packet().Fields; !f.NoCaret {
		t.Fatal("hidden IME cursor is drawn")
	}
	composeCode(e, core.ComposeCancel, 0, 0)
	if f := e.packet().Fields; f.Rows[f.Selected].Value != "A" || f.Preedit != [2]int{} || fieldState(e) != before {
		t.Fatalf("cancel left %q %v", f.Rows[f.Selected].Value, f.Preedit)
	}

	compose(e, "給水ぽんぷ", 15, 15)
	compose(e, "給水ポンプ", 15, 15)
	commit(e, "給水ポンプ")
	if v := fieldState(e); v.text != "A給水ポンプ" || v.caret != len(v.text) {
		t.Fatalf("committed %+v", v)
	}
	if len(e.fields.history) != history+1 {
		t.Fatalf("commit made %d undo steps", len(e.fields.history)-history)
	}
	pressKey(e, platform.KeyZ, true)
	if fieldState(e).text != "A" {
		t.Fatal("one undo did not remove the commit", fieldState(e))
	}
	pressKey(e, platform.KeyY, true)
	if fieldState(e).text != "A給水ポンプ" {
		t.Fatal("redo", fieldState(e))
	}

	// The input method deletes the A and commits a replacement: one step.
	composeCode(e, core.ComposeDelete, float32(len("A給水ポンプ")), 0)
	commit(e, "水")
	if v := fieldState(e); v.text != "水" || len(e.fields.history) != history+2 {
		t.Fatalf("delete and commit %+v, %d steps", v, len(e.fields.history)-history)
	}
	pressKey(e, platform.KeyZ, true)
	if fieldState(e).text != "A給水ポンプ" {
		t.Fatal("undo of delete and commit", fieldState(e))
	}
	// A selection is replaced by the commit.
	e.shift = true
	dispatch(e, core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyLeft}, false)
	e.shift = false
	commit(e, "缶")
	if v := fieldState(e); v.text != "A給水ポン缶" {
		t.Fatalf("selection replaced %q", v.text)
	}
	// A delete that ends inside a character is clamped to its start.
	composeCode(e, core.ComposeDelete, 1, 1)
	if v := fieldState(e); v.text != "A給水ポン" {
		t.Fatalf("clamped delete %q", v.text)
	}

	pressKey(e, platform.KeyEnter, false)
	if got := e.rows[e.selected].name; got != "A給水ポン" {
		t.Fatalf("saved name %q", got)
	}

	// Leaving the field during a composition cancels it and turns the
	// input method off; the name is unchanged.
	startName(t, e)
	ti.take()
	compose(e, "ぽ", 3, 3)
	pressKey(e, platform.KeyEscape, false)
	if e.ime.comp.Active || !reflect.DeepEqual(ti.calls[len(ti.calls)-2:], []string{"cancel", "on false"}) {
		t.Fatalf("Escape while composing: active %v, calls %q", e.ime.comp.Active, ti.calls)
	}
	// Composition with no text field focused does nothing.
	compose(e, "x", 1, 1)
	if e.ime.comp.Active || e.rows[e.selected].name != "A給水ポン" {
		t.Fatal("composition without a field", e.rows[e.selected].name)
	}
}

// TestFilterIME composes into the hierarchy filter.
func TestFilterIME(t *testing.T) {
	e, _ := newTestEditor(t)
	e.width, e.height = 1440, 900
	ti := &fakeTextInput{}
	e.textInput = ti
	p0 := e.packet()
	c := p0.Controls()
	if !e.chromeClick(core.InputPress, c.Filter.Min.X+8, c.Filter.Min.Y+8) || !e.filterFocus {
		t.Fatal("filter did not take focus")
	}
	typeText(e, "ab")
	compose(e, "きゅう", 9, 9)
	if p := e.packet(); p.Filter != "abきゅう" || e.filter != "ab" {
		t.Fatalf("filter preedit %q (%q)", p.Filter, e.filter)
	}
	if !ti.has("on true") || !ti.has(`surrounding "ab" 2 2`) || !ti.has("area ") {
		t.Fatalf("filter focus sent %q", ti.calls)
	}
	composeCode(e, core.ComposeDelete, 1, 0)
	commit(e, "水")
	if e.filter != "a水" {
		t.Fatalf("filter %q", e.filter)
	}
	pressKey(e, platform.KeyEscape, false)
	if e.filterFocus || !ti.has("on false") {
		t.Fatalf("leaving the filter: %q", ti.calls)
	}
}

// hidpiTextInput is a window at scale 2: its framebuffer is twice the
// editor's layer.
type hidpiTextInput struct{ fakeTextInput }

func (*hidpiTextInput) FramebufferSize() (int, int) { return 2880, 1800 }

// TestIMEAreaScale sends the caret in framebuffer pixels when the overlay
// layer is stretched to a HiDPI framebuffer.
func TestIMEAreaScale(t *testing.T) {
	area := func(ti platform.TextInput) string {
		e, _ := newTestEditor(t)
		e.width, e.height = 1440, 900
		e.textInput = ti
		startName(t, e)
		typeText(e, "A")
		return fmt.Sprint(e.ime.area)
	}
	low, high := &fakeTextInput{}, &hidpiTextInput{}
	if area(low) != area(high) {
		t.Fatal("layer area differs")
	}
	last := func(calls []string) (x, y, w, h float32) {
		for _, c := range calls {
			fmt.Sscanf(c, "area %g %g %g %g", &x, &y, &w, &h)
		}
		return
	}
	x1, y1, w1, h1 := last(low.calls)
	x2, y2, w2, h2 := last(high.calls)
	if x1 == 0 || x2 != 2*x1 || y2 != 2*y1 || w2 != 2*w1 || h2 != 2*h1 {
		t.Fatalf("scale 1 area %v %v %v %v, scale 2 area %v %v %v %v", x1, y1, w1, h1, x2, y2, w2, h2)
	}
}

func TestRuneBounds(t *testing.T) {
	s := "a給b"
	for _, tc := range []struct{ i, floor, ceil int }{
		{-1, 0, 0}, {0, 0, 0}, {2, 1, 4}, {4, 4, 4}, {9, 5, 5},
	} {
		if f, c := runeFloor(s, tc.i), runeCeil(s, tc.i); f != tc.floor || c != tc.ceil {
			t.Errorf("%d: floor %d ceil %d, want %d %d", tc.i, f, c, tc.floor, tc.ceil)
		}
	}
}

type resizableTextInput struct {
	fakeTextInput
	scale int
}

func (ti *resizableTextInput) FramebufferSize() (int, int) { return ti.scale * 1440, ti.scale * 900 }

func TestCompositionShortcutIsolation(t *testing.T) {
	e, _ := newTestEditor(t)
	ti := &resizableTextInput{scale: 1}
	e.textInput = ti
	startName(t, e)
	typeText(e, "Bomb")
	before, rev := fieldState(e), e.doc.Revision()
	compose(e, "ã", 3, 3)
	for _, k := range []chord{key(platform.KeyLeft), key(platform.KeyBackspace), ctrl(platform.KeyZ), key(platform.KeyEnter)} {
		pressKey(e, k.key, k.ctrl)
		if !e.ime.comp.Active || e.fields == nil || e.fields.history == nil || fieldState(e) != before || e.doc.Revision() != rev {
			t.Fatalf("candidate key %v escaped composition", k)
		}
	}
	ti.take()
	ti.scale = 2
	e.syncTextInput()
	r := e.ime.area
	want := fmt.Sprintf("area %d %d %d %d", 2*r.Min.X, 2*r.Min.Y, 2*r.Dx(), 2*r.Dy())
	if !reflect.DeepEqual(ti.take(), []string{want}) {
		t.Fatal("scale change did not re-anchor the candidate window", want)
	}
	e.syncTextInput()
	if len(ti.take()) != 0 {
		t.Fatal("unchanged area was resent")
	}
	commit(e, "ão")
	if fieldState(e).text != "Bombão" {
		t.Fatal(fieldState(e))
	}
	pressKey(e, platform.KeyZ, true)
	if fieldState(e) != before || e.doc.Revision() != rev {
		t.Fatal("undo left the focused field")
	}
	pressKey(e, platform.KeyEscape, false)
	pressKey(e, platform.KeyEscape, false)
	pos := e.position()
	pressKey(e, platform.KeyRight, false)
	if e.position() == pos || e.doc.Revision() != rev+1 {
		t.Fatal("viewport did not regain shortcuts", e.status)
	}
	pressKey(e, platform.KeyZ, true)
	if e.position() != pos || e.doc.Dirty() {
		t.Fatal("scene undo did not return to the original position")
	}
}

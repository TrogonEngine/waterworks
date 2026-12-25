package main

import (
	"testing"

	"github.com/trogonengine/trogon/core/contracts/platform"
)

func fieldState(e *editor) fieldEdit { return e.fields.history[e.fields.cursor] }

// TestInspectorGraphemes moves and deletes by extended grapheme cluster:
// a letter with its combining marks, and a ZWJ emoji sequence, are one
// step for the arrows, Backspace and Delete.
func TestInspectorGraphemes(t *testing.T) {
	e, _ := newTestEditor(t)
	startName(t, e)
	const family = "👨‍👩‍👧"
	enterText(e, "é"+family+"x")
	for _, want := range []int{len("é" + family), len("é"), 0, 0} {
		e.shortcut(key(platform.KeyLeft))
		if v := fieldState(e); v.caret != want || v.anchor != want {
			t.Fatalf("Left: caret %d anchor %d, want %d", v.caret, v.anchor, want)
		}
	}
	e.shortcut(chord{key: platform.KeyRight, shift: true})
	if v := fieldState(e); v.caret != len("é") || v.anchor != 0 {
		t.Fatal("Shift+Right did not select é whole", v)
	}
	e.shortcut(key(platform.KeyEnd))
	for _, want := range []string{"é" + family, "é", ""} {
		e.shortcut(key(platform.KeyBackspace))
		if v := fieldState(e); v.text != want || v.caret != len(want) {
			t.Fatalf("Backspace left %q, want %q", v.text, want)
		}
	}
	e.shortcut(ctrl(platform.KeyZ))
	e.shortcut(ctrl(platform.KeyZ))
	e.shortcut(key(platform.KeyHome))
	e.shortcut(key(platform.KeyDelete))
	if v := fieldState(e); v.text != family || v.caret != 0 {
		t.Fatalf("Delete left %q", v.text)
	}
}

// TestInspectorRTLField edits Arabic with harakat. In a right-to-left
// field Left reads forward through the text and Right backward; selection,
// copy, Delete and typing work on whole clusters.
func TestInspectorRTLField(t *testing.T) {
	e, _ := newTestEditor(t)
	startName(t, e)
	clip := new(fieldClipTest)
	e.fields.clip = clip
	const s = "بِسْمِ" // three clusters of 4 bytes
	enterText(e, s)
	e.shortcut(key(platform.KeyHome))
	e.shortcut(key(platform.KeyLeft))
	if v := fieldState(e); v.caret != 4 {
		t.Fatal("Left in an RTL field should move forward", v.caret)
	}
	e.shortcut(chord{key: platform.KeyLeft, shift: true})
	e.shortcut(ctrl(platform.KeyC))
	if clip.text != "سْ" {
		t.Fatalf("copied %q", clip.text)
	}
	// Right without Shift collapses to the logical start of the selection.
	e.shortcut(key(platform.KeyRight))
	if v := fieldState(e); v.caret != 4 || v.anchor != 4 {
		t.Fatal("Right collapse", v)
	}
	e.shortcut(key(platform.KeyDelete))
	if v := fieldState(e); v.text != "بِمِ" {
		t.Fatalf("Delete left %q", v.text)
	}
	e.shortcut(key(platform.KeyRight))
	if v := fieldState(e); v.caret != 0 {
		t.Fatal("Right in an RTL field should move backward", v.caret)
	}
	enterText(e, "و")
	e.shortcut(key(platform.KeyEnter))
	if got := e.rows[e.selected].name; got != "وبِمِ" {
		t.Fatalf("saved name %q", got)
	}
	// A left-to-right field keeps Left as backward.
	startName(t, e)
	enterText(e, "ab")
	e.shortcut(key(platform.KeyLeft))
	if v := fieldState(e); v.caret != 1 {
		t.Fatal("LTR Left", v.caret)
	}
}

// The final cluster combines two consonants, a virama and a vowel sign.
// A selection or edit within it would leave a broken conjunct.
func TestInspectorDevanagariField(t *testing.T) {
	e, _ := newTestEditor(t)
	startName(t, e)
	clip := new(fieldClipTest)
	e.fields.clip = clip
	const name = "नमस्ते"
	enterText(e, name)
	e.shortcut(chord{key: platform.KeyLeft, shift: true})
	e.shortcut(ctrl(platform.KeyC))
	if clip.text != "स्ते" {
		t.Fatalf("copied %q", clip.text)
	}
	e.shortcut(key(platform.KeyBackspace))
	if v := fieldState(e); v.text != "नम" || v.caret != len("नम") {
		t.Fatal(v)
	}
	e.shortcut(ctrl(platform.KeyZ))
	e.shortcut(key(platform.KeyEnter))
	if got := e.rows[e.selected].name; got != name {
		t.Fatalf("saved name %q", got)
	}
}

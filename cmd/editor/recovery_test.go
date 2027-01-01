package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/editor/document"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

func TestSafeRecoveryPanel(t *testing.T) {
	e, root := newTestEditor(t)
	for range 4 {
		e.shortcut(key(platform.KeyRight))
	}
	if err := e.doc.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, ".engine", "journal", "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if filepath.Ext(file) != "" {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil || bytes.Count(data, []byte{'\n'}) != 4 {
			t.Fatal(err)
		}
		if err = os.Truncate(file, int64(len(data)-15)); err != nil {
			t.Fatal(err)
		}
	}
	e.doc, err = document.OpenWithRecovery(e.view.App(), root, e.file, document.Recovery{Safe: true})
	if err != nil {
		t.Fatal(err)
	}
	e.showRecovery(e.file, e.doc)
	p := e.packet()
	if p.Recovery == nil || p.Recovery.Record != 4 || p.Recovery.Document != e.file {
		t.Fatal(p.Recovery)
	}
	if _, err = os.Stat(filepath.Join(root, ".engine", "journal", "archive", p.Recovery.Archive)); err != nil {
		t.Fatal(err)
	}
	before := e.doc.Revision()
	e.shortcut(key(platform.KeyRight))
	e.handle(core.InputEvent{Device: core.DeviceMouse, Kind: core.InputPress}, false, 40, 206)
	if e.doc.Revision() != before || e.rows[e.selected].id.String()[:13] != p.ID {
		t.Fatal("input passed through report")
	}
	e.shortcut(key(platform.KeyEnter))
	if e.packet().Recovery != nil || bytes.Equal(widgets.EditorOverlay(p).Pix, widgets.EditorOverlay(e.packet()).Pix) {
		t.Fatal("report did not render or dismiss")
	}
}

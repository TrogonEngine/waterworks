//go:build agentapi

package main

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/editor/document"
)

// TestEditorPrefabRoot: the host hook asks the document that owns the
// world (Document.PrefabRoot's own tests cover instances), and answers
// nothing for a world no document owns.
func TestEditorPrefabRoot(t *testing.T) {
	e, _ := newTestEditor(t)
	id := uuid.New()
	if _, ok := e.prefabRoot(e.view, id); ok {
		t.Fatal("the preview world has no documents")
	}
	if _, ok := e.prefabRoot(e.doc.World(), id); ok {
		t.Fatal("an unknown entity has a prefab root")
	}
	e.opened = map[string]*document.Document{e.file: e.doc, "closed": nil}
	if _, ok := e.prefabRoot(e.doc.World(), id); ok {
		t.Fatal("an unknown entity has a prefab root in an opened document")
	}
}

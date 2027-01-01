package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/trogon/editor/merge"
)

func TestGitConflictView(t *testing.T) {
	e, root := newTestEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := e.doc.Source().Path
	disk, err := os.ReadFile(path)
	check(err)
	edit := func(value string) []byte { return bytes.Replace(disk, []byte("wall east"), []byte(value), 1) }
	st, _ := world.StoreOf(e.doc.World())
	base, theirs := edit("wall old"), edit("wall new")
	data, err := merge.MarshalGitSidecar(st.Types(), e.file, base, disk, theirs)
	check(err)
	check(os.Mkdir(filepath.Join(root, ".git"), 0700))
	check(os.WriteFile(filepath.Join(root, ".git", "MERGE_HEAD"), nil, 0600))
	check(os.WriteFile(path+merge.GitSidecarSuffix, data, 0600))

	var monitor sceneMonitor
	sources := []document.Source{e.doc.Source()}
	for i := range 2 {
		changes, err := monitor.scan(sources)
		check(err)
		if len(changes) != i {
			t.Fatalf("scan %d: %v", i, changes)
		}
		if i == 1 {
			check(e.reviewExternal(changes))
		}
	}
	p := e.packet()
	if p.Conflict == nil || p.Conflict.Ours != `"wall east"` || p.Conflict.Theirs != `"wall new"` {
		t.Fatal("companion did not reach the view", p.Conflict, e.status)
	}
	e.shortcut(key(platform.KeyEscape))
	if e.conflict != nil || e.doc.Dirty() {
		t.Fatal("cancel")
	}
	got, err := os.ReadFile(path)
	check(err)
	if !bytes.Equal(got, disk) {
		t.Fatal("cancel wrote the scene")
	}
	e.shortcut(ctrl(platform.KeyS))
	if e.conflict == nil {
		t.Fatal("save skipped companion", e.status)
	}
	e.shortcut(key(platform.KeyRight))
	got, err = os.ReadFile(path)
	check(err)
	if e.conflict != nil || e.doc.Dirty() || !bytes.Equal(got, theirs) {
		t.Fatal("did not save theirs", e.status)
	}
	snapshot, err := e.doc.Snapshot()
	check(err)
	if !bytes.Equal(snapshot, theirs) {
		t.Fatal("edited world still holds ours")
	}
}

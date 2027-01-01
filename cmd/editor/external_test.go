package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/editor/checkout"
	"github.com/trogonengine/trogon/editor/document"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

func TestCheckoutReview(t *testing.T) {
	e, root := newTestEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	original, err := os.ReadFile(e.doc.Source().Path)
	check(err)
	e.shortcut(key(platform.KeyRight))
	var sources []document.Source
	docs := []*document.Document{e.doc}
	e.opened = map[string]*document.Document{e.file: e.doc}
	for _, name := range []string{"other.scene", "clean.scene", "untouched.scene"} {
		check(os.WriteFile(filepath.Join(root, name), original, 0600))
		d, err := document.Open(e.doc.World().App(), root, name, false)
		check(err)
		docs = append(docs, d)
		e.opened[name] = d
		if name != "clean.scene" {
			e.doc = d
			e.shortcut(key(platform.KeyRight))
		}
	}
	e.doc = docs[0]
	for _, d := range docs {
		sources = append(sources, d.Source())
	}
	var monitor sceneMonitor
	poll := func(n int) []diskChange {
		t.Helper()
		c, err := monitor.scan(sources)
		check(err)
		if len(c) != n {
			t.Fatalf("got %d changes, expected %d", len(c), n)
		}
		return c
	}
	control := filepath.Join(root, "admin")
	check(os.Mkdir(control, 0700))
	check(os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: admin\n"), 0600))
	lock := filepath.Join(control, "index.lock")
	check(os.WriteFile(lock, nil, 0600))
	next := bytes.Replace(original, []byte("wall east"), []byte("wall east branch"), 1)
	for _, s := range sources[:3] {
		check(os.WriteFile(s.Path, next, 0600))
	}
	if _, err := monitor.scan(sources); !errors.Is(err, checkout.ErrBusy) {
		t.Fatal("scan during git", err)
	}
	check(os.Remove(lock))
	poll(0)
	batch := poll(3)
	check(e.reviewExternal(batch))
	if e.checkout == nil || len(e.checkout.docs) != 2 || docs[2].Source().Base == sources[2].Base {
		t.Fatal("wrong batch", e.status)
	}
	p := e.packet()
	if p.Checkout.Total != 2 || widgets.EditorOverlay(p).RGBAAt(720, 450).A == 0 {
		t.Fatal("missing overlay")
	}
	for _, s := range sources[:3] {
		data, err := os.ReadFile(s.Path)
		check(err)
		if !bytes.Equal(data, next) {
			t.Fatal("review wrote user edits")
		}
	}
	e.shortcut(key(platform.KeyEnter))
	if e.checkout != nil || e.conflict != nil || docs[0].Dirty() || docs[1].Dirty() || !docs[3].Dirty() {
		t.Fatal(e.status)
	}
	for _, d := range docs[:2] {
		data, err := os.ReadFile(d.Source().Path)
		check(err)
		if !bytes.Contains(data, []byte("wall east branch")) || bytes.Equal(data, next) {
			t.Fatal("lost edits")
		}
	}
}

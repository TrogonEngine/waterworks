package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestJoin(t *testing.T) {
	a := []edge{{"a.F", "a.G", 3, 900}, {"a.F", "a.H", 4, 100}, {"main.run", "a.F", 1, 5000}}
	b := []edge{{"a.F", "a.G", 3, 1}, {"b.F", "b.G", -2, 2}}
	got := join(a, b)
	want := []edge{{"a.F", "a.G", 3, 620000}, {"b.F", "b.G", -2, 330000}, {"a.F", "a.H", 4, 50000}}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
	var out strings.Builder
	if n := compare(got, want, io.Discard); n < .999 {
		t.Error("identical profiles share", n)
	}
	if n := compare(want[:2], []edge{{"a.F", "a.G", 3, 1}}, &out); n < .65 || n > .66 || !strings.Contains(out.String(), "b.F -> b.G") {
		t.Error(n, out.String())
	}
	if _, err := parse(strings.NewReader("other\n")); err == nil {
		t.Error("read a file that is no profile list")
	}
}

// The toolchain must read back what encode wrote.
func TestEncode(t *testing.T) {
	want := []edge{{"a.F", "b.(*T[go.shape.int]).G", 12, 500}, {"b.(*T[go.shape.int]).G", "a.F", 0, 90}, {"a.F", "c.H", -4, 7}}
	data := encode(want)
	if !bytes.Equal(data, encode(want)) {
		t.Fatal("two files for one profile")
	}
	path := filepath.Join(t.TempDir(), "default.pgo")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readProfile(t.Context(), path)
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
}

// Both programs are built with the committed profile.
func TestCommittedProfile(t *testing.T) {
	var last []byte
	for _, name := range []string{"game", "headless"} {
		path := filepath.Join("..", name, "default.pgo")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		edges, err := readProfile(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(edges, order)
		if !bytes.Equal(data, encode(edges)) || last != nil && !bytes.Equal(data, last) {
			t.Errorf("%s was not written by cmd/pgo", path)
		}
		last = data
		for _, want := range []string{"game/session.", "/render.", "/physics."} {
			if !slices.ContainsFunc(edges, func(e edge) bool { return strings.Contains(e.callee, want) }) {
				t.Errorf("%s has no call into %s", path, want)
			}
		}
	}
}

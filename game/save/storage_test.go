package save_test

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"testing"

	"github.com/trogonengine/waterworks/game/save"
)

// memory is a storage without a file system, like the browser's.
type memory map[string][]byte

func (m memory) Read(name string) ([]byte, error) {
	b, ok := m[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return b, nil
}

func (m memory) Replace(name, keep string, data []byte) error {
	if old, ok := m[name]; ok && keep != "" {
		m[keep] = old
	}
	m[name] = bytes.Clone(data)
	return nil
}

// TestStorageFallback: the generations, the fallback and the refusal to
// overwrite a newer save are the slot's, so they hold in any storage.
func TestStorageFallback(t *testing.T) {
	m := memory{}
	slot := save.Slot{Name: "auto", Store: m}
	if _, err := slot.Load(save.DefaultLimits()); !errors.Is(err, save.ErrNoSave) {
		t.Fatalf("empty storage: %v", err)
	}
	for seed := range uint64(2) {
		if err := slot.Write(encode(t, synthetic(seed+1, 100))); err != nil {
			t.Fatal(err)
		}
	}
	m["auto.sav"][80] ^= 0xff
	l, err := slot.Load(save.DefaultLimits())
	if err != nil || !l.Previous || l.File.Seed != 1 || !errors.Is(l.Problem, save.ErrFormat) {
		t.Fatalf("damaged current save: %+v %v", l, err)
	}
	if err := slot.Write(encode(t, synthetic(3, 50))); err != nil {
		t.Fatal(err)
	}
	if f, err := save.Decode(m["auto.prev.sav"], save.DefaultLimits()); err != nil || f.Seed != 1 {
		t.Fatalf("a damaged save replaced the good generation: %v", err)
	}
	m["auto.sav"][8] = save.FormatVersion + 1
	before := maps.Clone(m)
	if err := slot.Write(encode(t, synthetic(4, 50))); !errors.Is(err, save.ErrNewer) {
		t.Fatalf("write over a newer save: %v", err)
	}
	if !maps.EqualFunc(m, before, bytes.Equal) {
		t.Fatal("the newer save was touched")
	}
}

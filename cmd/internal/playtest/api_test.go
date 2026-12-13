package playtest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/waterworks/game/rooms"
)

// TestHostMatchesRunSuite runs the whole M3 corpus through the agent API
// host and through RunSuite, with fault checks, and requires the same
// cases and faults (M5.4).
func TestHostMatchesRunSuite(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the whole corpus twice")
	}
	root := filepath.Join("..", "..", "..")
	names, err := Files(root)
	if err != nil {
		t.Fatal(err)
	}
	level := testLevel(t)
	type outcome struct {
		c Case
		f *Fault
	}
	var want []outcome
	ctx := context.Background()
	if err := RunSuite(ctx, root, level, names, true, func(c Case, f *Fault) { want = append(want, outcome{c, f}) }); err != nil {
		t.Fatal(err)
	}
	h := NewHost(root, func() (*rooms.Bundle, error) { return level, nil })
	detected := 0
	for i, name := range names {
		data, err := os.ReadFile(filepath.Join(h.Dir, name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		c, f, err := h.Run(ctx, name, data, true)
		w := want[i]
		if err != nil || c != w.c || (f == nil) != (w.f == nil) || f != nil && *f != *w.f {
			t.Errorf("%s: host %+v %+v %v, runner %+v %+v", name, c, f, err, w.c, w.f)
		}
		if f != nil && f.Status == Detected {
			detected++
		}
		// Without the fault check, the host reports no fault.
		if c, f, err := h.Run(ctx, name, data, false); err != nil || f != nil || c != w.c {
			t.Errorf("%s without fault check: %+v %+v %v", name, c, f, err)
		}
	}
	// Every route's mutation is detected, the simulation faults included.
	if detected != len(names) {
		t.Errorf("%d of %d mutations detected", detected, len(names))
	}
	t.Logf("%d scenarios, %d mutations detected", len(names), detected)
}

func TestHostLevelErrors(t *testing.T) {
	calls := 0
	h := NewHost(t.TempDir(), func() (*rooms.Bundle, error) { calls++; return nil, errors.New("no rooms") })
	for range 2 {
		if _, _, err := h.Run(context.Background(), "x", []byte("{}"), false); err == nil {
			t.Fatal("ran without a level")
		}
	}
	if calls != 1 {
		t.Fatalf("level loaded %d times", calls)
	}
	h = NewHost(t.TempDir(), func() (*rooms.Bundle, error) { return &rooms.Bundle{}, nil })
	if _, _, err := h.Run(context.Background(), "x", []byte("{}"), false); err == nil {
		t.Fatal("ran on an empty level")
	}
}

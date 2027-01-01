package save_test

import (
	"errors"
	"testing"

	"github.com/trogonengine/waterworks/game/save"
)

// TestExtend: a restored session plays on to a later save of the same game,
// and stays as it is for one that went another way.
func TestExtend(t *testing.T) {
	j := newJournal(t, true)
	walk(t, j, 200)
	r, err := save.Restore(j.Save("test"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Session().Close()
	walk(t, j, 150)
	for range 2 { // the second time there is nothing left to play
		if ok, err := r.Extend(j.Save("test")); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if r.Session().Tick() != j.Session().Tick() || r.Session().Hash() != j.Session().Hash() {
			t.Fatalf("at tick %d, want %d", r.Session().Tick(), j.Session().Tick())
		}
	}

	other := newJournal(t, true)
	walk(t, other, 20)
	tick, hash := r.Session().Tick(), r.Session().Hash()
	later := j.Save("test")
	later.Seed++
	for _, f := range []*save.File{other.Save("test"), later} {
		if ok, err := r.Extend(f); ok || err != nil || r.Session().Tick() != tick || r.Session().Hash() != hash {
			t.Fatal("extended by another game", ok, err)
		}
	}
}

// TestChangedRules: other rules lead to another state, which is an error only
// for those who do not ask for it.
func TestChangedRules(t *testing.T) {
	j := newJournal(t, true)
	walk(t, j, 100)
	f := j.Save("test")
	f.Hash ^= 1 // what another build got
	if _, err := save.Restore(f); !errors.Is(err, save.ErrDiverged) {
		t.Fatalf("restored with %v", err)
	}
	r, err := save.Restore(f, save.RestoreOptions{Changed: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Session().Close()
	if r.Session().Tick() != 100 || r.Save("test").Hash != r.Session().Hash() {
		t.Fatal("the next save does not have the state of this build")
	}
}

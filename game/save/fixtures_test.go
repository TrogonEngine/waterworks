package save_test

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/waterworks/game/save"
)

var updateFixtures = flag.String("update-fixtures", "", "write the save fixtures for this build label (a release tag, or dev before the first)")

// fixtureDir holds one directory of saves per tagged build (§13 M6.3,
// §15.6), each with a save at every room checkpoint of the playthrough.
const fixtureDir = "../../testdata/saves"

// TestSaveFixtures loads every save fixture of every build and restores
// it: the file decodes, and this build replays it to the recorded tick and
// state hash. A fixture whose format is newer than this build is refused
// and left untouched.
//
// Before 1.0 nothing is released and formats change in place (AGENTS.md):
// a change to the simulation re-records the fixtures with
//
//	go test ./game/save -run TestSaveFixtures -update-fixtures=dev
//
// From the first tag on, each tag adds its own directory and keeps the
// older ones loading.
func TestSaveFixtures(t *testing.T) {
	if *updateFixtures != "" {
		writeFixtures(t, *updateFixtures)
	}
	builds, err := os.ReadDir(fixtureDir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, b := range builds {
		files, _ := filepath.Glob(filepath.Join(fixtureDir, b.Name(), "*.sav"))
		for _, p := range files {
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			f, err := save.Decode(data, save.DefaultLimits())
			if errors.Is(err, save.ErrNewer) {
				continue
			}
			if err != nil {
				t.Errorf("%s: %v", p, err)
				continue
			}
			j, err := save.Restore(f)
			if err != nil {
				t.Errorf("%s: %v (re-record with -update-fixtures=dev before 1.0)", p, err)
				continue
			}
			_ = j.Session().Close()
			n++
		}
	}
	if n < 14 {
		t.Fatalf("%d fixtures loaded; the playthrough has 14 checkpoints", n)
	}
	t.Logf("%d save fixtures restored", n)
}

func writeFixtures(t *testing.T, label string) {
	sc := readScenario(t, "playthrough")
	j := newJournalSeed(t, sc.Seed)
	dir := filepath.Join(fixtureDir, label)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := pilot(j.Session(), j.Step)
	count := 0
	for i, st := range sc.Steps {
		if st.Start != "" {
			if err := j.Start(st.Start); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := p.RunStep(st, false); err != nil {
			t.Fatalf("step %d: %v", i+1, err)
		}
		if !st.Checkpoint {
			continue
		}
		count++
		b, err := save.Encode(j.Save(label))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("checkpoint-%02d.sav", count)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

package autopilot_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestScenarios(t *testing.T) {
	files, err := filepath.Glob("../../testdata/scenarios/refgame/*.json")
	if err != nil || len(files) == 0 {
		t.Fatal("missing scenarios", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			sc := readScenario(t, file)
			var hashes []uint64
			run := func(restore bool) (uint64, uint64) {
				s, err := session.New(sc.Seed, settings.Defaults("en"))
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				p := autopilot.Pilot{Session: s, Step: func(frame session.Frame) error {
					if err := s.Step(frame); err != nil {
						return err
					}
					h := s.Hash()
					if !restore {
						hashes = append(hashes, h)
					} else if frame.Tick > uint64(len(hashes)) || h != hashes[frame.Tick-1] {
						t.Fatalf("diverged at tick %d, restored hash %x", frame.Tick, h)
					}
					return nil
				}}
				if err := p.Run(sc, restore); err != nil {
					t.Fatal(err)
				}
				return s.Tick(), s.Hash()
			}
			n, want := run(false)
			if m, got := run(true); n != m || got != want {
				t.Fatalf("restored %d/%x straight %d/%x", m, got, n, want)
			}
			t.Logf("ticks=%d hash=%016x", n, want)
		})
	}
}

func readScenario(t *testing.T, file string) autopilot.Scenario {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func TestScenarioSchemaMigrations(t *testing.T) {
	old := readScenario(t, "testdata/slice-v0.json")
	current := readScenario(t, "../../testdata/scenarios/refgame/slice.json")
	if !reflect.DeepEqual(old, current) {
		t.Fatal("legacy route or mutation differs")
	}
	data, err := os.ReadFile("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = autopilot.Parse(strings.NewReader(string(data) + strings.Repeat(" ", 1<<20))); err == nil {
		t.Fatal("accepted oversized scenario")
	}
	for _, change := range [][2]string{{`"schema_version": 1`, `"schema_version": 99`}, {"skip-interaction", "invalid"}, {`"step": 30`, `"step": 999`}, {`"step": 30`, `"step": 0`}, {`"expect": "pumps"`, `"expect": "other"`}} {
		if _, err = autopilot.Parse(strings.NewReader(strings.Replace(string(data), change[0], change[1], 1))); err == nil {
			t.Fatal("accepted", change)
		}
	}
}

func TestMeasurementSchema(t *testing.T) {
	data, err := os.ReadFile("../../testdata/scenarios/refgame/stairs.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{"snap-half", "risers-40"},
		{"snap-half", "swap-waypoints"},
		{"risers-40", "invalid"},
		{"stairs-walk", "invented"},
		{`"measure":"stairs-run"`, `"measure":"stairs-run","wait":1`},
		{`"expect": "stairs-run"`, `"expect": "stairs-walk"`},
		{`"step": 19`, `"step": 18`},
	} {
		if _, err := autopilot.Parse(strings.NewReader(strings.Replace(string(data), change[0], change[1], 1))); err == nil {
			t.Fatal("accepted invalid measurement", change)
		}
	}
}

func TestMeasurementStreaming(t *testing.T) {
	for _, name := range []string{"stairs", "ramps", "limits", "patrol"} {
		t.Run(name, func(t *testing.T) {
			sc := readScenario(t, "../../testdata/scenarios/refgame/"+name+".json")
			s, err := session.NewStreaming(sc.Seed, settings.Defaults("en"))
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			p := autopilot.Offline(s, s.Step)
			if err := p.Run(sc, false); err != nil {
				t.Fatal(err)
			}
			t.Logf("ticks=%d", s.Tick())
		})
	}
}

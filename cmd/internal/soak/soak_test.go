package soak

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
)

func scenario(t *testing.T, name string) autopilot.Scenario {
	t.Helper()
	f, err := os.Open("../../../testdata/scenarios/refgame/" + name + ".json")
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

// refgame.soak: two worlds per seed, each looping the playthrough past
// 10,000 ticks. GOD3_SOAK_SEEDS sets the number of seeds for a nightly
// run; `headless -soak` runs the same checks outside the test binary.
func TestRefgameSoak(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("loops the whole game")
	}
	seeds := 2
	if v := os.Getenv("GOD3_SOAK_SEEDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			t.Fatalf("GOD3_SOAK_SEEDS=%q", v)
		}
		seeds = n
	}
	r, err := Run(context.Background(), scenario(t, "playthrough"), Options{
		Seeds: Seeds(seeds), Loops: 3, MinTicks: 10000,
		Report: func(s Seed) {
			t.Logf("seed %d: %d loops, %d ticks, chain %s, heap %d (%.2f%%), %.1f s", s.Seed, s.Loops, s.Ticks, s.Chain, s.Heap, s.HeapDrift*100, s.Seconds)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d ticks, closed heap moved %.2f%%, %d goroutines over baseline, %d leaked", r.Ticks, r.HeapDrift*100, r.Goroutines, r.Leaked)
	for _, s := range r.Seeds {
		if s.Ticks < 10000 || s.RoomCycles == 0 {
			t.Errorf("seed %d ran %d ticks with %d room cycles", s.Seed, s.Ticks, s.RoomCycles)
		}
	}
}

// Each planted fault must fail the soak, for its own reason.
func TestSoakDetects(t *testing.T) {
	if raceEnabled {
		t.Skip("the race runtime changes the heap sizes")
	}
	sc := scenario(t, "slice")
	type stepFunc = func(session.Frame) error
	var kept [][]byte
	worlds := 0
	for _, tc := range []struct {
		name, want string
		step       func(*session.Session, stepFunc) stepFunc
	}{
		{"nothing", "", nil},
		{"heap", "live heap moved", func(_ *session.Session, next stepFunc) stepFunc {
			return func(f session.Frame) error {
				kept = append(kept, make([]byte, 512))
				return next(f)
			}
		}},
		{"goroutine", "1 leaked goroutines", func(_ *session.Session, next stepFunc) stepFunc {
			if worlds++; worlds == 1 {
				stuck := make(chan struct{})
				go func() { <-stuck }()
			}
			return next
		}},
		// One input differs in the second world only.
		{"divergence", "worlds disagree", func(s *session.Session, next stepFunc) stepFunc {
			worlds++
			other := worlds == 2
			return func(f session.Frame) error {
				if other && f.Tick == 10 {
					f.Yaw += .25
				}
				return next(f)
			}
		}},
		// State that a rewind does not reset.
		{"drift", "loop 2 ended at", func(s *session.Session, next stepFunc) stepFunc {
			steps := 0
			return func(f session.Frame) error {
				if steps++; steps == 1000 {
					f.Pitch += .25
				}
				return next(f)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worlds = 0
			_, err := Run(context.Background(), sc, Options{Seeds: []uint64{42}, Loops: 2, step: tc.step})
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
			t.Log(strings.SplitN(err.Error(), "\n", 2)[0])
		})
	}
	_ = kept
}

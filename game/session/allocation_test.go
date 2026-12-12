package session_test

import (
	"testing"

	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func BenchmarkGameplayTick(b *testing.B) {
	s, err := session.New(42, settings.Defaults("en"))
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	step := func() {
		if err := s.Step(session.Frame{Tick: s.Tick() + 1, Forward: 1, Yaw: .025}); err != nil {
			b.Fatal(err)
		}
	}
	for range 60 {
		step()
	}
	b.ReportAllocs()
	for b.Loop() {
		step()
	}
}

// Measure the whole fixed step including both registered world systems,
// physics and pose advancement. Count one full second as one sample so
// even a single allocation cannot round down to zero. The warmup and
// measured intervals lie between patrol path submissions.
func TestGameTickAllocations(t *testing.T) {
	s := start(t, settings.Defaults("en"))
	step := func() {
		if err := s.Step(session.Frame{Tick: s.Tick() + 1, Forward: 1, Yaw: .025}); err != nil {
			t.Fatal(err)
		}
	}
	for range 10 {
		step()
	}
	n := testing.AllocsPerRun(1, func() {
		for range 60 {
			step()
		}
	})
	if n != 0 || s.SimulationTick() != 130 {
		t.Fatalf("ticks 71–130: %v allocations, ended at %d", n, s.SimulationTick())
	}
}

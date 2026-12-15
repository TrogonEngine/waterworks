package session_test

import (
	"os"
	"runtime"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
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

// The declared cap on what game code allocates (§1, M7.2). An ordinary tick
// allocates nothing. The patrol, the foreman and the tenders plan a path now
// and then, a room arrives, a script starts. The first search of a room's
// grid also allocates navigation's pooled table, 88 KiB for the largest one.
// The pool is per processor, so a second may hold two of them, 3 KiB a tick;
// any other comes to no more than 1 KiB.
const (
	capTickBytes   = 4 << 10 // a tick, averaged over any second
	capSpikeBytes  = 96 << 10
	capBusyTicks   = 100 // of the playthrough's 10,363
	allocSkipTicks = 60  // the first one builds the collision world
)

func TestGameCodeAllocationCap(t *testing.T) {
	f, err := os.Open("../../testdata/scenarios/refgame/playthrough.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	route, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	s, err := session.New(route.Seed, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var a, b runtime.MemStats
	var second [60]uint64
	var sum, total, worst, spike uint64
	var ticks, busy int
	pilot := autopilot.Offline(s, func(f session.Frame) error {
		runtime.ReadMemStats(&a)
		err := s.Step(f)
		runtime.ReadMemStats(&b)
		if ticks++; err != nil || ticks <= allocSkipTicks {
			return err
		}
		n := b.TotalAlloc - a.TotalAlloc
		if n > 0 {
			busy++
		}
		i := ticks % len(second)
		sum += n - second[i]
		second[i] = n
		total += n
		worst, spike = max(worst, sum/uint64(len(second))), max(spike, n)
		return nil
	})
	if err := pilot.Run(route, false); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d of %d ticks allocate; %d bytes a tick, %d in the worst second, %d in the worst tick",
		busy, ticks, total/uint64(ticks), worst, spike)
	if ticks < 10000 || busy > capBusyTicks || worst > capTickBytes || spike > capSpikeBytes {
		t.Error("game code allocates more than its declared cap")
	}
}

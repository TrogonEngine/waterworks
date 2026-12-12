package session

import (
	"math"
	"os"
	"runtime"
	"testing"

	"github.com/trogonengine/waterworks/game/settings"
)

// Run one room per process with GOMAXPROCS=1 to isolate retained heap
// from unrelated tests. This measures simulation bodies, not GPU assets.
func TestRoomBodyHeap(t *testing.T) {
	name := os.Getenv("GOD3_TEST_ROOM_HEAP")
	if name == "" {
		t.Skip("set GOD3_TEST_ROOM_HEAP to a room basename in a dedicated test process")
	}
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const cycles = 200
	var samples [cycles]float64
	var mem runtime.MemStats
	var sumXY, sumXX float64
	initial := s.Hash()
	count := s.objects().Len()
	var bodies int
	for i := range samples {
		bodies, err = s.CycleBodiesForTest(name)
		if err != nil {
			t.Fatal(err)
		}
		if s.objects().Len() != count || s.Hash() != initial {
			t.Fatalf("cycle %d changed simulation", i+1)
		}
		// Collect twice to drop the previous generation of sync.Pool entries.
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&mem)
		samples[i] = float64(mem.HeapAlloc)
		x := float64(i) - float64(cycles-1)/2
		sumXY += x * samples[i]
		sumXX += x * x
	}
	first, last := samples[0], samples[cycles-1]
	slope := sumXY / sumXX
	drift := (last - first) / first
	trend := slope * (cycles - 1) / first
	t.Logf("room=%s bodies=%d cycles=%d first=%.0f last=%.0f change=%.4f%% slope=%.2f B/cycle fitted_change=%.4f%%", name, bodies, cycles, first, last, drift*100, slope, trend*100)
	if math.Abs(drift) > .01 || math.Abs(trend) > .01 {
		t.Error("endpoint or fitted heap change exceeds 1%")
	}
}

package playtest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/trogonengine/waterworks/game/rooms"
)

// TestFarmPoolReuse: a pooled farm's second run takes the first run's
// workers, starts no process and gives the same cases.
func TestFarmPoolReuse(t *testing.T) {
	data := readSlice(t)
	pool := &Pool{}
	defer pool.Close()
	f := testFarm()
	f.Workers, f.Pool = 2, pool
	seeds := []uint64{1, 2, 3, 4}
	first, err := f.Run(t.Context(), "slice", data, seeds, 0)
	if err != nil || first.Started != 2 || pool.Len() != 2 {
		t.Fatalf("first run: started %d, %d idle, %v", first.Started, pool.Len(), err)
	}
	second, err := f.Run(t.Context(), "slice", data, seeds, 1)
	if err != nil || second.Started != 0 || second.Workers != 1 || pool.Len() != 2 {
		t.Fatalf("second run: started %d, %d idle, %v", second.Started, pool.Len(), err)
	}
	for i := range seeds {
		if first.Results[i] != second.Results[i] {
			t.Errorf("seed %d: %+v, then %+v", seeds[i], first.Results[i], second.Results[i])
		}
	}

	// The start-up cost: a scenario that fails at once leaves only the
	// process start and the level load.
	bad := []byte("{")
	cold := testFarm("FARM_COLD=1") // another environment: no idle workers
	cold.Workers, cold.Pool = 2, pool
	c1, err := cold.Run(t.Context(), "bad", bad, []uint64{1, 2}, 0)
	if err != nil || c1.Started != 2 {
		t.Fatalf("cold run: %+v %v", c1, err)
	}
	c2, err := cold.Run(t.Context(), "bad", bad, []uint64{1, 2}, 0)
	if err != nil || c2.Started != 0 {
		t.Fatalf("warm run: %+v %v", c2, err)
	}
	t.Logf("two seeds on two workers: %v with new processes, %v with pooled ones", c1.Elapsed, c2.Elapsed)
}

// TestFarmPoolCrash: a crashed worker is replaced and never pooled.
func TestFarmPoolCrash(t *testing.T) {
	data := readSlice(t)
	pool := &Pool{}
	defer pool.Close()
	f := testFarm("FARM_EXIT_SEED=3")
	f.Workers, f.Pool = 2, pool
	rep, err := f.Run(t.Context(), "slice", data, []uint64{1, 2, 3, 4, 5}, 0)
	if err != nil || !rep.Results[2].Crashed || rep.Restarts > 1 || pool.Len() > 2 {
		t.Fatalf("crash: %+v, %d idle, %v", rep, pool.Len(), err)
	}
	for i, r := range rep.Results {
		if i != 2 && (r.Crashed || r.Case.Failure != "") {
			t.Errorf("seed %d: %+v", r.Seed, r)
		}
	}
	rep, err = f.Run(t.Context(), "slice", data, []uint64{1, 2}, 0)
	if err != nil || rep.Started != 0 || rep.Results[1].Crashed {
		t.Fatalf("after the crash: %+v %v", rep, err)
	}
}

// TestFarmPoolExpiry: idle workers exit after Pool.Idle.
func TestFarmPoolExpiry(t *testing.T) {
	pool := &Pool{Idle: 100 * time.Millisecond}
	defer pool.Close()
	f := testFarm()
	f.Workers, f.Pool = 2, pool
	if _, err := f.Run(t.Context(), "bad", []byte("{"), []uint64{1, 2}, 0); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for pool.Len() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%d workers still idle", pool.Len())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rep, err := f.Run(t.Context(), "bad", []byte("{"), []uint64{1}, 0); err != nil || rep.Started != 1 {
		t.Fatalf("after expiry: %+v %v", rep, err)
	}
}

// TestFarmPoolDeadlineAndClose: a run cut off by its deadline keeps none
// of its busy workers; Close ends idle and running workers, and the run
// it cut off fails; a closed pool runs nothing.
func TestFarmPoolDeadlineAndClose(t *testing.T) {
	pool := &Pool{}
	f := testFarm("FARM_SLOW_MS=300")
	f.Workers, f.Pool, f.Timeout = 2, pool, time.Second
	seeds := make([]uint64, 20)
	rep, err := f.Run(t.Context(), "bad", []byte("{"), seeds, 0)
	if err != nil || !rep.Truncated || pool.Len() != 0 {
		t.Fatalf("deadline: truncated %v, %d idle, %v", rep.Truncated, pool.Len(), err)
	}

	f.Timeout = 0
	time.AfterFunc(time.Second, func() { _ = pool.Close() })
	if _, err := f.Run(t.Context(), "bad", []byte("{"), seeds, 0); !errors.Is(err, errPoolClosed) {
		t.Fatalf("closed while running: %v", err)
	}
	if _, err := f.Run(t.Context(), "bad", []byte("{"), seeds, 0); !errors.Is(err, errPoolClosed) {
		t.Fatalf("closed: %v", err)
	}

	// Idle workers end at Close; one returned after it is ended too.
	pool = &Pool{}
	f = testFarm()
	f.Workers, f.Pool = 1, pool
	if _, err := f.Run(t.Context(), "bad", []byte("{"), []uint64{1}, 0); err != nil || pool.Len() != 1 {
		t.Fatalf("pooled: %d idle, %v", pool.Len(), err)
	}
	w, err := f.start(t.Context(), f.Env)
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Close(); err != nil || pool.Len() != 0 {
		t.Fatalf("close: %d idle, %v", pool.Len(), err)
	}
	pool.put("late", w)
	if pool.Len() != 0 {
		t.Fatal("a closed pool kept a worker")
	}
	// A pool closed before its first use runs nothing either.
	early := &Pool{}
	_ = early.Close()
	if early.base().Err() == nil {
		t.Fatal("a closed pool's processes would live")
	}
}

func TestTickEstimate(t *testing.T) {
	data := readSlice(t)
	level := testLevel(t)
	h := NewHost("", func() (*rooms.Bundle, error) { return level, nil })
	est := &TickEstimate{Host: h}
	n, err := est.Ticks(t.Context(), "slice", data)
	want, _, _ := h.Run(t.Context(), "slice", data, false)
	if err != nil || n <= 0 || n != int64(want.Tick) {
		t.Fatalf("ticks %d %v, want %d", n, err, want.Tick)
	}
	t.Logf("slice runs %d ticks", n)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if m, err := est.Ticks(cancelled, "slice", data); err != nil || m != n {
		t.Fatalf("not remembered: %d %v", m, err)
	}
	if _, err := est.Ticks(t.Context(), "a/b", []byte("{1}")); err == nil {
		t.Fatal("estimated an invalid name")
	}
	// The memory is bounded.
	for i := range maxTickEntries + 1 {
		if _, err := est.Ticks(t.Context(), "bad", fmt.Appendf(nil, "{%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if len(est.ticks) > maxTickEntries {
		t.Fatalf("%d entries", len(est.ticks))
	}
}

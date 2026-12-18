package main

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
)

// The process-kill save test lives with the client: game/ may not start
// processes (arch_game_imports_test.go).

// synthetic returns a save of n frames whose values carry id, for store
// tests that need many distinct saves without a simulation.
func synthetic(id uint64, n int) *save.File {
	f := &save.File{Version: save.FormatVersion, Seed: id, Tick: uint64(n), Hash: id * 7, Audio: [5]float32{1, .8, .7, .6, .5}, Label: "test"}
	for i := range n {
		fr := session.Frame{Tick: uint64(i + 1), Forward: 1}
		if i%3 == 0 {
			fr.Value = float32((id*31+uint64(i))%1000) / 1000
		}
		f.Frames = append(f.Frames, fr)
	}
	return f
}

func encodeSave(t testing.TB, f *save.File) []byte {
	t.Helper()
	b, err := save.Encode(f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// runChild runs this test binary's test named by pattern with env added,
// kills it with SIGKILL after d, and returns what it printed.
func runChild(t testing.TB, pattern string, d time.Duration, env ...string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run="+pattern)
	cmd.Env = append(os.Environ(), env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	time.Sleep(d)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if bytes.Contains(out.Bytes(), []byte("--- FAIL")) {
		t.Fatalf("child failed:\n%s", out.Bytes())
	}
	return out.Bytes(), nil
}

// TestSaveKillDuringWriteChild is the child of TestSaveKillDuringWrite.
// It writes saves numbered from SAVE_KILL_FROM upwards, alternating sizes,
// and prints each number once its write returned.
func TestSaveKillDuringWriteChild(t *testing.T) {
	dir := os.Getenv("SAVE_KILL_DIR")
	if dir == "" {
		t.Skip("child of TestSaveKillDuringWrite")
	}
	from, _ := strconv.ParseUint(os.Getenv("SAVE_KILL_FROM"), 10, 64)
	slot := save.Slot{Dir: dir, Name: "auto"}
	for id := from; ; id++ {
		if err := slot.Write(encodeSave(t, synthetic(id, 2000+int(id%7)*3000))); err != nil {
			t.Fatal(err)
		}
		fmt.Printf("wrote %d\n", id)
	}
}

// TestSaveKillDuringWrite: a child process writing saves is killed with
// SIGKILL at random points until 1,000 saves have been written; after
// every kill the slot loads the last save the child finished or the one
// it was writing, never a torn file and never nothing (§13 M6.3).
func TestSaveKillDuringWrite(t *testing.T) {
	if testing.Short() {
		t.Skip("starts child processes")
	}
	dir := t.TempDir()
	slot := save.Slot{Dir: dir, Name: "auto"}
	if err := slot.Write(encodeSave(t, synthetic(1, 100))); err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(6, 3))
	next, kills := uint64(2), 0
	for next <= 1000 {
		out, err := runChild(t, "^TestSaveKillDuringWriteChild$", time.Duration(rng.IntN(40_000))*time.Microsecond,
			"SAVE_KILL_DIR="+dir, "SAVE_KILL_FROM="+strconv.FormatUint(next, 10))
		if err != nil {
			t.Fatal(err)
		}
		kills++
		done := next - 1 // the last save known complete
		for line := range bytes.Lines(out) {
			var id uint64
			if _, err := fmt.Sscanf(string(line), "wrote %d", &id); err == nil {
				done = id
			}
		}
		l, err := slot.Load(save.DefaultLimits())
		if err != nil {
			t.Fatalf("kill %d: %v", kills, err)
		}
		if got := l.File.Seed; got != done && got != done+1 {
			t.Fatalf("kill %d: loaded save %d; the child had finished %d", kills, got, done)
		}
		if l.Previous && l.File.Seed != done {
			t.Fatalf("kill %d: fell back to %d, finished %d", kills, l.File.Seed, done)
		}
		next = l.File.Seed + 1
	}
	t.Logf("%d saves over %d kills", next-1, kills)
}

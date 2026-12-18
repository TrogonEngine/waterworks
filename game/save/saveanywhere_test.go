package save_test

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
)

// TestPlaythroughSaveAnywhere is refgame.playthrough.saveanywhere (§13
// M6.3, §14 save model): the whole playthrough, saved at seeded random
// ticks, not only at room checkpoints. Each save goes through the file
// format and is restored into a fresh session that then receives every
// later frame; at the credits every restored session has the straight
// run's tick and state hash. The nightly job sets GOD3_SAVEANYWHERE_SAVES
// for more save points; pull requests run 4.
func TestPlaythroughSaveAnywhere(t *testing.T) {
	if testing.Short() {
		t.Skip("plays the whole game several times over")
	}
	n := 4
	if v := os.Getenv("GOD3_SAVEANYWHERE_SAVES"); v == "24" {
		n = 24
	}
	sc := readScenario(t, "playthrough")
	j := newJournalSeed(t, sc.Seed)
	// A first run measures the length, so save points cover the game.
	length := func() uint64 {
		k := newJournalSeed(t, sc.Seed)
		p := pilot(k.Session(), k.Step)
		if err := p.Run(sc, false); err != nil {
			t.Fatal(err)
		}
		return k.Session().Tick()
	}()
	rng := rand.New(rand.NewPCG(sc.Seed, uint64(n)))
	var at []uint64
	for range n {
		at = append(at, 1+rng.Uint64N(length-1))
	}
	slices.Sort(at)
	t.Logf("%d ticks; saving at %v", length, at)

	var restored []*save.Journal
	var load time.Duration
	var sizes []int
	step := func(f session.Frame) error {
		for _, r := range restored {
			if err := r.Step(f); err != nil {
				return err
			}
		}
		if err := j.Step(f); err != nil {
			return err
		}
		for len(at) > 0 && at[0] == j.Session().Tick() {
			at = at[1:]
			b, err := save.Encode(j.Save("test"))
			if err != nil {
				return err
			}
			sizes = append(sizes, len(b))
			begin := time.Now()
			file, err := save.Decode(b, save.DefaultLimits())
			if err != nil {
				return err
			}
			r, err := save.Restore(file)
			if err != nil {
				return err
			}
			load = max(load, time.Since(begin))
			restored = append(restored, r)
		}
		return nil
	}
	if sc.Steps[0].Start != "" {
		if err := j.Start(sc.Steps[0].Start); err != nil {
			t.Fatal(err)
		}
		sc.Steps = sc.Steps[1:]
	}
	p := pilot(j.Session(), step)
	if err := p.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	if !j.Session().Hall().Yard.Credits() {
		t.Fatal("no credits")
	}
	for i, r := range restored {
		if r.Session().Tick() != j.Session().Tick() || r.Session().Hash() != j.Session().Hash() {
			t.Errorf("save %d ended at %d/%016x, straight run at %d/%016x", i, r.Session().Tick(), r.Session().Hash(), j.Session().Tick(), j.Session().Hash())
		}
		_ = r.Session().Close()
	}
	t.Logf("%d saves restored and played to the credits; slowest load %v; save sizes %v bytes", len(restored), load.Round(time.Millisecond), sizes)
}

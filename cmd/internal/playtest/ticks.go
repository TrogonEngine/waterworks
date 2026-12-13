package playtest

import (
	"context"
	"crypto/sha256"
	"sync"
)

// maxTickEntries bounds [TickEstimate]'s memory of scenarios.
const maxTickEntries = 256

// TickEstimate tells the agent API's sim.farm how many ticks one seed of
// a scenario runs, so the farm is charged against the session's tick
// quota before any worker starts (blueprint §15.9). It runs the scenario
// once in this process, with its own seed, and remembers the answer by
// the scenario's bytes. Seeds can run a little longer or shorter: the
// charge is an estimate, not a bound.
type TickEstimate struct {
	Host *Host

	mu    sync.Mutex
	ticks map[[32]byte]int64
}

// Ticks returns the ticks the scenario ran to its end or its failure.
// The error is for an invalid request, a missing level or cancellation.
func (t *TickEstimate) Ticks(ctx context.Context, name string, data []byte) (int64, error) {
	key := sha256.Sum256(data)
	t.mu.Lock()
	n, ok := t.ticks[key]
	t.mu.Unlock()
	if ok {
		return n, nil
	}
	c, _, err := t.Host.Run(ctx, name, data, false)
	if err != nil {
		return 0, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ticks == nil || len(t.ticks) >= maxTickEntries {
		t.ticks = map[[32]byte]int64{}
	}
	t.ticks[key] = int64(c.Tick)
	return int64(c.Tick), nil
}

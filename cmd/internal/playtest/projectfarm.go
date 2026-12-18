package playtest

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"slices"
	"sync"

	"github.com/trogonengine/waterworks/game/rooms"
)

// levelEnv names the level a project's farm worker must load, by its
// [rooms.ContentHash].
const levelEnv = "WATERWORKS_FARM_LEVEL"

// ProjectFarm is a [Farm] for a host that edits the project's files: every
// run plays the level as it is on disk when the run starts. Workers call
// [Project.ServeWorker]. A pool keeps them only for as long as the level
// stays the same.
type ProjectFarm struct {
	Project *Project
	Farm    Farm

	mu       sync.Mutex
	level    [32]byte
	estimate *TickEstimate
}

// Run is [Farm.Run] on the project's level.
func (f *ProjectFarm) Run(ctx context.Context, name string, data []byte, seeds []uint64, workers int) (FarmReport, error) {
	b, err := f.Project.Bundle(nil)
	if err != nil {
		return FarmReport{}, err
	}
	level := rooms.ContentHash(b)
	farm := f.Farm
	farm.Env = append(slices.Clone(farm.Env), levelEnv+"="+hex.EncodeToString(level[:]))
	return farm.Run(ctx, name, data, seeds, workers)
}

// Ticks is [TickEstimate.Ticks] on the project's level.
func (f *ProjectFarm) Ticks(ctx context.Context, name string, data []byte) (int64, error) {
	b, err := f.Project.Bundle(nil)
	if err != nil {
		return 0, err
	}
	level := rooms.ContentHash(b)
	f.mu.Lock()
	if f.estimate == nil || f.level != level {
		f.level, f.estimate = level, &TickEstimate{Host: NewHost("", func() (*rooms.Bundle, error) { return b, nil })}
	}
	e := f.estimate
	f.mu.Unlock()
	return e.Ticks(ctx, name, data)
}

// ServeWorker is [ServeWorker] on the project's level. It refuses to start
// on another level than the run began with, so that all seeds of a run
// play the same one.
func (p *Project) ServeWorker(ctx context.Context, in io.Reader, out io.Writer) error {
	return ServeWorker(ctx, func() (*rooms.Bundle, error) {
		b, err := p.Bundle(nil)
		if err != nil {
			return nil, err
		}
		level := rooms.ContentHash(b)
		if want := os.Getenv(levelEnv); want != "" && want != hex.EncodeToString(level[:]) {
			return nil, errors.New("the level was saved while the farm ran: run it again")
		}
		return b, nil
	}, in, out)
}

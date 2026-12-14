package playtest

import (
	"context"
	"errors"
	"sync"

	"github.com/trogonengine/waterworks/game/rooms"
)

// Host serves the agent API's test.run and test.save (M5.4): Dir is the
// corpus under the project root and Run runs one scenario's bytes exactly
// as [RunSuite] runs a file of the corpus. level, called once on first
// use, supplies the rooms the scenarios play in.
type Host struct {
	Dir string

	level func() (*rooms.Bundle, error)
	once  sync.Once
	b     *rooms.Bundle
	err   error
}

// NewHost serves the corpus under root against level.
func NewHost(root string, level func() (*rooms.Bundle, error)) *Host {
	return &Host{Dir: directory(root), level: level}
}

// Run runs one scenario given as bytes, with its mutation check when
// fault is set.
func (h *Host) Run(ctx context.Context, name string, data []byte, fault bool) (Case, *Fault, error) {
	h.once.Do(func() {
		h.b, h.err = h.level()
		if h.err == nil && (h.b == nil || len(h.b.Scenes) == 0) {
			h.err = errors.New("missing level")
		}
	})
	if h.err != nil {
		return Case{}, nil, h.err
	}
	return NewSuite(h.b, Options{CheckFaults: fault}).RunData(ctx, name, data)
}

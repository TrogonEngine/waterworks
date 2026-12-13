package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/trogonengine/waterworks/game/session"
)

func TestPatrolDoorReplay(t *testing.T) {
	var out bytes.Buffer
	if err := run(t.Context(), t.TempDir(), []string{"-patrol-door"}, &out, io.Discard); err != nil {
		t.Fatal(err, out.String())
	}
	var r session.PatrolReplay
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	c, o := r.Closed, r.Reopened
	if !r.Replayed || r.Checkpoint != 100 || r.Tick <= o.Ready || r.Hash == "" || r.Failure != "" ||
		c.Cell.X != -1 || c.Cell.Z != r.Goal.Z || c.Open || c.Changed != 101 || c.Invalidated != c.Changed || c.Ready != 104 ||
		!c.Partial || len(c.Replacement) == 0 || c.Replacement[len(c.Replacement)-1].X != 0 || r.MinX < -11.65 || r.MinX > -11.4 ||
		!o.Open || o.Cell != c.Cell || o.Changed != 760 || o.Invalidated != o.Changed || o.Ready != 763 ||
		o.Partial || len(o.Replacement) == 0 || o.Replacement[len(o.Replacement)-1] != r.Goal {
		t.Fatal(out.String())
	}
}

func TestPatrolDoorUsage(t *testing.T) {
	for _, args := range [][]string{{"-patrol-door", "-scenario", "slice"}, {"-patrol-door", "-farm", "2"}, {"-patrol-door", "unexpected"}} {
		var out bytes.Buffer
		if err := run(t.Context(), ".", args, &out, io.Discard); err == nil || out.Len() != 0 {
			t.Fatal(args, err, out.String())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out bytes.Buffer
	args := []string{"-patrol-door"}
	err := run(ctx, ".", args, &out, io.Discard)
	var r session.PatrolReplay
	if !errors.Is(err, context.Canceled) || json.Unmarshal(out.Bytes(), &r) != nil || r.Failure == "" || r.Replayed {
		t.Fatal(err, out.String())
	}
	if err := run(ctx, ".", args, closedWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

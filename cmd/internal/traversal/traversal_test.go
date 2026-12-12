package traversal

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/trogonengine/waterworks/game/rooms"
)

func TestTraversal(t *testing.T) {
	minCM, maxCM := 20, 55
	if testing.Short() {
		minCM, maxCM = 38, 39
	}
	r, err := Run(t.Context(), minCM, maxCM)
	if err != nil {
		t.Fatal(err)
	}
	if r.Runs != (maxCM-minCM+1)*6 || len(r.Routes) != 3 || len(r.ContentHash) != 64 {
		t.Fatal(r.Summary())
	}
	if !slices.Equal(r.PassingRanges, []Range{{max(29, minCM), 38}}) {
		t.Fatal(r.PassingRanges)
	}
	for i, expected := range []Range{{max(29, minCM), maxCM}, {minCM, min(43, maxCM)}, {minCM, 38}} {
		route := r.Routes[i]
		if !slices.Equal(route.Matches, []Range{expected}) {
			t.Errorf("%s: got %+v want %+v", route.Name, route.Matches, expected)
		}
		if len(route.Samples) != maxCM-minCM+1 || len(route.StartHash) != 16 || route.StartTick == 0 {
			t.Fatal(route.Name)
		}
		sample := route.Samples[39-minCM]
		if sample.Observed.Action != []string{"climb", "stop", "climb"}[i] || len(sample.Hash) != 16 || sample.Steps == 0 {
			t.Fatal(route.Name, sample)
		}
	}
}

func TestContextAndLimits(t *testing.T) {
	src, err := rooms.Sources()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []Range{{-1, 0}, {1, 0}, {20, 101}} {
		if _, err := RunLevel(t.Context(), v.MinCM, v.MaxCM, src); err == nil {
			t.Fatal(v)
		}
	}
	if _, err := RunLevel(t.Context(), 1, 10, nil); err == nil {
		t.Fatal("missing level accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Run(ctx, 20, 55); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSharedLevelIndependentRuns(t *testing.T) {
	src, err := rooms.Sources()
	if err != nil {
		t.Fatal(err)
	}
	before := rooms.ContentHash(src)
	type response struct {
		r   Result
		err error
	}
	results := make(chan response, 2)
	for range 2 {
		go func() {
			r, err := RunLevel(t.Context(), 38, 38, src)
			results <- response{r, err}
		}()
	}
	a, b := <-results, <-results
	for _, x := range []response{a, b} {
		if x.err != nil || !slices.Equal(x.r.PassingRanges, []Range{{38, 38}}) {
			t.Fatal(x.err, x.r.PassingRanges)
		}
	}
	for i, route := range a.r.Routes {
		if !slices.Equal(route.Samples, b.r.Routes[i].Samples) {
			t.Fatal(route.Name)
		}
	}
	if src.Cache != nil || src.Stock != nil || rooms.ContentHash(src) != before {
		t.Fatal("modified editor bundle")
	}
}

func TestDisjointMatches(t *testing.T) {
	got := ranges(8, 20, func(i int) bool { return i == 0 || i == 4 || i == 5 || i == 7 })
	if !slices.Equal(got, []Range{{20, 20}, {24, 25}, {27, 27}}) {
		t.Fatal(got)
	}
}

// An unsaved edit to the obstacle changes which routes pass. A runner
// that silently reopened the embedded files would still see the shortcut.
func TestUnsavedObstacle(t *testing.T) {
	src, err := rooms.Sources()
	if err != nil {
		t.Fatal(err)
	}
	before := rooms.ContentHash(src)
	i := slices.Index(src.RoomFiles, "sluice.scene")
	if i < 0 {
		t.Fatal("missing sluice")
	}
	src.Scenes[i+1] = bytes.Replace(src.Scenes[i+1], []byte("-4.275"), []byte("-4.175"), 1)
	if rooms.ContentHash(src) == before {
		t.Fatal("missing 45 cm obstacle")
	}
	r, err := RunLevel(t.Context(), 39, 39, src)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.PassingRanges, []Range{{39, 39}}) {
		t.Fatalf("expected side approach to stop at raised obstacle: %+v", r)
	}
}

package playtest

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// traceRoute runs one scenario file as the corpus scenario slice.
func traceRoute(t *testing.T, path string) (Case, *Trace) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeScenario(t, root, "slice", data)
	var c Case
	var trace *Trace
	if err := RunTraced(context.Background(), root, testLevel(t), []string{"slice"}, func(got Case, tr *Trace) { c, trace = got, tr }); err != nil {
		t.Fatal(err)
	}
	return c, trace
}

// The fuse example: the slice route edited to leave the fuse behind still
// reaches the socket, and the pumps fail at tick 729. The first changed
// tick is the skipped pickup at 529.
func TestFirstChangeOnFuseExample(t *testing.T) {
	pass, base := traceRoute(t, filepath.Join(directory("../../.."), "slice.json"))
	fail, run := traceRoute(t, "../../../testdata/lab/slice-without-fuse.json")
	if pass.Failure != "" || fail.Failure == "" || fail.Predicate != "pumps" || fail.Step != 32 || fail.Tick != 729 {
		t.Fatalf("baseline %+v, failure %+v", pass, fail)
	}
	if base.Cut || run.Cut || base.Ticks() != pass.Tick || run.Ticks() != fail.Tick {
		t.Fatal("capture does not cover the run", base.Ticks(), run.Ticks())
	}
	got := FirstChange(base, run)
	if got != (Change{Tick: 529, Matched: 528}) {
		t.Fatalf("first change %+v", got)
	}
	if step, action := base.Step(got.Tick); step != 23 || action != "Interact" {
		t.Fatal("baseline step", step, action)
	}
	if step, action := run.Step(got.Tick); step != 23 || action != "Wait 1 tick" {
		t.Fatal("failing step", step, action)
	}
	// The fallback without a baseline: the last check that held and the
	// nearest checkpoint before the failure.
	if step, tick := run.Last(run.Checks, fail.Step); step != 22 || tick != 528 {
		t.Fatal("last check", step, tick)
	}
	if step, tick := run.Last(run.Checkpoints, fail.Step); step != 30 || tick != 728 {
		t.Fatal("nearest checkpoint", step, tick)
	}

	// A failure against the baseline names the change; a run that never
	// left it names how far it matched.
	if got := departure(base, run, fail.Tick); got != "first changed tick 529, 200 ticks before the failure: step 23 ran Wait 1 tick where the baseline ran Interact" {
		t.Fatal(got)
	}
	if got := departure(run, run, fail.Tick); got != "matched the baseline through tick 729" {
		t.Fatal(got)
	}
	later := *base
	later.Hashes = slices.Clone(base.Hashes)
	later.Hashes[599]++
	if got := departure(&later, run, fail.Tick); !strings.HasPrefix(got, "first changed tick 529") {
		t.Fatal(got)
	}
	walk := *run
	walk.Hashes = slices.Clone(run.Hashes)
	walk.Hashes[99]++
	if step, _ := run.Step(100); departure(run, &walk, fail.Tick) != fmt.Sprintf("first changed tick 100, 629 ticks before the failure, during step %d: %s", step, run.Actions[step-1]) {
		t.Fatal(departure(run, &walk, fail.Tick))
	}

	// The same route as bytes traces the same capture.
	data, err := os.ReadFile("../../../testdata/lab/slice-without-fuse.json")
	if err != nil {
		t.Fatal(err)
	}
	again, trace, err := TraceData(t.Context(), testLevel(t), "slice", data)
	if err != nil || again != fail || !slices.Equal(trace.Hashes, run.Hashes) || !slices.Equal(trace.Actions, run.Actions) {
		t.Fatal("TraceData differs from RunTraced", err)
	}
	if _, _, err := TraceData(t.Context(), nil, "slice", data); err == nil {
		t.Fatal("missing level accepted")
	}

	// Without a passing capture nothing matches, and a capture cut short
	// reports how far it agreed instead of a changed tick.
	if got := FirstChange(nil, run); got != (Change{}) {
		t.Fatal("missing baseline", got)
	}
	short := *base
	short.Hashes, short.Cut = base.Hashes[:400], true
	if got := FirstChange(&short, run); got != (Change{Matched: 400}) {
		t.Fatal("cut baseline", got)
	}
}

func TestTraceBounds(t *testing.T) {
	var tr Trace
	tr.record(1, 7)
	tr.record(3, 9) // a gap: ticks ran outside the recorder
	tr.record(4, 9)
	if tr.Ticks() != 1 || !tr.Cut {
		t.Fatal(tr)
	}
	tr = Trace{Hashes: make([]uint64, maxTraceTicks)}
	tr.record(maxTraceTicks+1, 1)
	if tr.Ticks() != maxTraceTicks || !tr.Cut {
		t.Fatal("unbounded capture")
	}
	var none *Trace
	if s, a := none.Step(1); s != 0 || a != "" || none.Ticks() != 0 {
		t.Fatal("nil trace")
	}
	if s, tick := none.Last([]int{1}, 5); s != 0 || tick != 0 {
		t.Fatal("nil checkpoint")
	}
	tr = Trace{Ends: []uint64{3}, Actions: []string{"Walk"}}
	if s, _ := tr.Step(4); s != 0 {
		t.Fatal("tick past the last step")
	}
	if s, _ := tr.Last(nil, 1); s != 0 {
		t.Fatal("no checkpoint")
	}
	if s, tick := tr.Last([]int{1, 2}, 1); s != 1 || tick != 3 {
		t.Fatal("later step chosen", s, tick)
	}
	if err := RunTraced(context.Background(), t.TempDir(), testLevel(t), []string{"x"}, nil); err == nil {
		t.Fatal("nil reporter accepted")
	}
	if err := RunTraced(context.Background(), t.TempDir(), nil, []string{"x"}, func(Case, *Trace) {}); err == nil {
		t.Fatal("missing level accepted")
	}
}

func TestIncompleteComparison(t *testing.T) {
	valid := &Trace{Hashes: []uint64{1, 2}, capture: &recording{}}
	cut := &Trace{Hashes: []uint64{1}, Cut: true, capture: &recording{}}
	for _, b := range []*Trace{nil, cut, valid} {
		var report Comparison
		report.compare(valid, b)
		if !report.Incomplete || report.Replayed || report.Control != nil || len(report.Window) != 0 {
			t.Fatalf("assumed complete evidence: %+v", report)
		}
	}
}

func TestComparisonRejectsDifferentSeed(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(directory("../../.."), "slice.json"))
	if err != nil {
		t.Fatal(err)
	}
	other := bytes.Replace(data, []byte(`"seed": 42`), []byte(`"seed": 43`), 1)
	if _, err := CompareRoutes(t.Context(), testLevel(t), "slice", data, other); err == nil || err.Error() != "route name and seed must match" {
		t.Fatal(err)
	}
}

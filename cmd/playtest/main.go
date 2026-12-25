// Command playtest emits one machine-readable record per scenario.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	runner "github.com/trogonengine/trogon/playtest"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/session"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, ".", os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, root string, args []string, out, diagnostics io.Writer) error {
	flags := flag.NewFlagSet("playtest", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	name := flags.String("scenario", "", "one scenario: a corpus stem or a .json file; the entire corpus when omitted")
	check := flags.Bool("check-faults", false, "verify authored skip-interaction faults after successful replays")
	compare := flags.String("compare", "", "with -scenario: compare a second JSON route against a passing baseline")
	door := flags.Bool("patrol-door", false, "trace a closing gallery gate and replay from the open approach")
	fault := flags.Bool("fault", false, "with -scenario: apply the authored fault to the run, which then fails on purpose")
	baseline := flags.String("baseline", "", "with -scenario: a passing route (stem or .json file); a failure names the first tick that left it")
	report := flags.String("report", "", "write the first failed case as a regression bundle to this file")
	suggestion := flags.String("suggestion", "", "with -report: JSON file with the agent, prompt and reply that produced the scenario")
	conversation := flags.Bool("include-conversation", false, "with -report: keep the suggestion's prompt and model reply (never credentials)")
	again := flags.String("reproduce", "", "replay a -report bundle and compare its first mismatch")
	farm := addFarmFlags(flags)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *compare != "" {
		if flags.NFlag() != 2 || flags.NArg() != 0 || *name == "" {
			return errors.New("-compare requires only -scenario NAME -compare FILE")
		}
		return compareRoute(ctx, root, *name, *compare, out)
	}
	if *door {
		if flags.NFlag() != 1 || flags.NArg() != 0 {
			return errors.New("-patrol-door must be used on its own")
		}
		trace, err := session.ReplayPatrolDoor(ctx)
		if err != nil {
			trace.Failure = err.Error()
		}
		if writeErr := json.NewEncoder(out).Encode(trace); writeErr != nil {
			return writeErr
		}
		return err
	}
	if *again != "" {
		if flags.NFlag() != 1 || flags.NArg() != 0 {
			return errors.New("-reproduce must be used on its own")
		}
		return reproduce(ctx, root, *again, out)
	}
	if handled, err := farm(ctx, root, *name, *check || *fault || *report != "" || *baseline != "", out); handled {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if *fault && (*name == "" || *check) {
		return errors.New("-fault needs one -scenario and runs without -check-faults")
	}
	if *baseline != "" && *name == "" {
		return errors.New("-baseline needs one -scenario")
	}
	if *report == "" && (*suggestion != "" || *conversation) {
		return errors.New("-suggestion and -include-conversation need -report")
	}
	var origin *runner.Suggestion
	if *suggestion != "" {
		var err error
		if origin, err = readSuggestion(*suggestion); err != nil {
			return err
		}
	}
	var one scenarioFile
	var names []string
	var err error
	if *name != "" {
		if one, err = readScenario(root, *name); err != nil {
			return err
		}
		names = []string{one.name}
	} else if names, err = playtest.Files(root); err != nil {
		return err
	}
	level, sources, err := readLevel()
	if err != nil {
		return err
	}
	opts := playtest.Options{CheckFaults: *check, Fault: *fault}
	var base *baselineRun
	if *baseline != "" {
		b, err := readScenario(root, *baseline)
		if err != nil {
			return err
		}
		c, trace, err := playtest.TraceData(ctx, level, b.name, b.data)
		if err != nil {
			return err
		}
		if c.Failure != "" {
			return fmt.Errorf("baseline %s does not pass: %s", b.name, c.Failure)
		}
		base = &baselineRun{c, trace}
		opts.Baseline = trace
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	enc := json.NewEncoder(out)
	failed, detected := 0, 0
	var writeErr error
	var first *playtest.Case
	visit := func(c playtest.Case, fault *playtest.Fault) {
		if fault != nil && fault.Status == playtest.Detected {
			detected++
		}
		if c.Failure != "" || (fault != nil && fault.Status == playtest.Failed) {
			failed++
		}
		// A scenario that did not parse has no input to replay.
		if c.Failure != "" && c.ScenarioHash != "" && first == nil {
			first = &c
		}
		record := struct {
			playtest.Case
			Fault *playtest.Fault `json:"fault,omitempty"`
		}{c, fault}
		if writeErr = enc.Encode(record); writeErr != nil {
			cancel()
		}
	}
	if *name != "" {
		var c playtest.Case
		var f *playtest.Fault
		if c, f, err = playtest.NewSuite(level, opts).RunData(ctx, one.name, one.data); err == nil {
			visit(c, f)
		}
	} else {
		err = playtest.RunSuite(ctx, root, level, names, *check, visit)
	}
	if writeErr != nil {
		return writeErr
	}
	if err != nil {
		return err
	}
	if *report != "" && first != nil {
		if *name == "" {
			if one, err = readScenario(root, first.Name); err != nil {
				return err
			}
		}
		f := failedRun{scenario: one, c: *first, level: sources, fault: *fault, baseline: base,
			suggestion: origin, conversation: *conversation}
		if err := writeReport(root, *report, f); err != nil {
			return err
		}
		fmt.Fprintf(diagnostics, "first failure written to %s\n", *report)
	} else if *report != "" && failed > 0 {
		fmt.Fprintln(diagnostics, "no failure to export: only invalid scenarios or fault checks failed")
	}
	if failed > 0 {
		return fmt.Errorf("failed scenarios: %d of %d", failed, len(names))
	}
	if *check && detected == 0 {
		return errors.New("no skip-interaction faults to check")
	}
	return nil
}

// maxScenarioBytes is the suite's limit on one scenario file.
const maxScenarioBytes = 1 << 20

// scenarioFile is a scenario as the run read it.
type scenarioFile struct {
	name string // the case name: the file stem
	path string
	data []byte
}

// readScenario reads a corpus stem, or a path ending in .json relative to
// the working directory. Links are refused, as the suite refuses them.
func readScenario(root, arg string) (scenarioFile, error) {
	s := scenarioFile{name: strings.TrimSuffix(filepath.Base(arg), ".json"), path: arg}
	if !strings.HasSuffix(arg, ".json") {
		if !filepath.IsLocal(arg) || strings.ContainsAny(arg, `/\`) {
			return s, errors.New("invalid scenario name")
		}
		s.name, s.path = arg, filepath.Join(root, "testdata", "scenarios", "refgame", arg+".json")
	}
	info, err := os.Lstat(s.path)
	if err != nil || !info.Mode().IsRegular() {
		return s, fmt.Errorf("cannot read scenario %q", arg)
	}
	f, err := os.Open(s.path)
	if err != nil {
		return s, fmt.Errorf("cannot read scenario %q", arg)
	}
	defer f.Close()
	if s.data, err = io.ReadAll(io.LimitReader(f, maxScenarioBytes+1)); err != nil || len(s.data) > maxScenarioBytes {
		return s, fmt.Errorf("cannot read scenario %q", arg)
	}
	return s, nil
}

func readSuggestion(path string) (*runner.Suggestion, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read suggestion")
	}
	var s runner.Suggestion
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&s) != nil || dec.More() {
		return nil, errors.New(`invalid suggestion: want {"agent", "prompt", "reply"}`)
	}
	return &s, nil
}

// Command playtest emits one machine-readable record per scenario.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/rooms"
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
	name := flags.String("scenario", "", "one scenario stem, or the entire corpus when omitted")
	check := flags.Bool("check-faults", false, "verify authored skip-interaction faults after successful replays")
	compare := flags.String("compare", "", "with -scenario: compare a second JSON route against a passing baseline")
	door := flags.Bool("patrol-door", false, "trace a closing gallery gate and replay from the open approach")
	fault := flags.Bool("fault", false, "with -scenario: apply the authored fault to the run, which then fails on purpose")
	report := flags.String("report", "", "write the first failed case, the build and the replay command to this file")
	again := flags.String("reproduce", "", "replay the case in a -report file and compare every measured field")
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
	if handled, err := farm(ctx, root, *name, *check || *fault || *report != "", out); handled {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if *fault && (*name == "" || *check) {
		return errors.New("-fault needs one -scenario and runs without -check-faults")
	}
	names, err := playtest.Files(root)
	if err != nil {
		return err
	}
	if *name != "" {
		names = []string{*name}
	}
	level, err := rooms.Sources()
	if err != nil {
		return err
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
		if c.Failure != "" && first == nil {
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
	if *fault {
		var c playtest.Case
		if c, err = playtest.Replay(ctx, root, level, *name, nil, true); err == nil {
			visit(c, nil)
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
		if err := writeReport(root, *report, *first, *fault); err != nil {
			return err
		}
		fmt.Fprintf(diagnostics, "first failure written to %s\n", *report)
	}
	if failed > 0 {
		return fmt.Errorf("failed scenarios: %d of %d", failed, len(names))
	}
	if *check && detected == 0 {
		return errors.New("no skip-interaction faults to check")
	}
	return nil
}

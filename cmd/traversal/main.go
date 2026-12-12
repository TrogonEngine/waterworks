// Command traversal tests a range of player step heights in The Waterworks.
// Its stdout is a single JSON report suitable for development agents.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/trogonengine/waterworks/cmd/internal/traversal"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		if err == flag.ErrHelp {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out, diagnostics io.Writer) error {
	flags := flag.NewFlagSet("traversal", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	low := flags.Int("min", 20, "lowest step height in cm, inclusive")
	high := flags.Int("max", 55, "highest step height in cm, inclusive")
	details := flags.Bool("details", false, "include per-value observations and final state hashes")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	result, err := traversal.Run(ctx, *low, *high)
	if err != nil {
		return err
	}
	if !*details {
		for i := range result.Routes {
			result.Routes[i].Samples = nil
		}
	}
	return json.NewEncoder(out).Encode(struct {
		Summary string `json:"summary"`
		traversal.Result
	}{result.Summary(), result})
}

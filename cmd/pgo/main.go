// Command pgo refreshes the profile the game is compiled with.
//
//	go run ./cmd/pgo [-backend vulkan] [-check 60]
//
// It takes CPU profiles of three sessions: the playthrough looped without
// drawing, the playthrough with every tick drawn on the null device, and a
// part of it drawn on -backend, the last two by cmd/headless built without
// a profile.
// It joins them into cmd/game/default.pgo and cmd/headless/default.pgo,
// which go build picks up by name.
//
// The file holds only what the compiler reads, which is calls and their
// weights, in a fixed order and with rounded weights. Addresses, times and
// machine details are left out, so a refresh without a real change is a
// small change. To read one, or to compare two:
//
//	go tool preprofile -i cmd/game/default.pgo
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/pprof"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

const playthrough = "testdata/scenarios/refgame/playthrough.json"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "pgo:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("pgo", flag.ContinueOnError)
	backend := fs.String("backend", "vulkan", "device of the drawn session (a software driver will do)")
	check := fs.Int("check", 0, "write nothing; fail when the committed profile and a new one share less than this percentage of their weight")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *check < 0 || *check > 100 {
		return errors.New("usage: pgo [-backend NAME] [-check PERCENT]")
	}
	dir, err := os.MkdirTemp("", "waterworks-pgo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	next, err := collect(ctx, dir, *backend, out)
	if err != nil {
		return err
	}
	targets := []string{"cmd/game/default.pgo", "cmd/headless/default.pgo"}
	var shared float64
	if _, err := os.Stat(targets[0]); err == nil {
		old, err := readProfile(ctx, targets[0])
		if err != nil {
			return err
		}
		shared = 100 * compare(old, next, out)
		fmt.Fprintf(out, "the committed profile shares %.0f%% of the weight\n", shared)
	}
	if *check > 0 {
		if shared < float64(*check) {
			return fmt.Errorf("the committed profile is out of date: refresh it with go run ./cmd/pgo")
		}
		return nil
	}
	data := encode(next)
	for _, path := range targets {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s: %d calls, %d bytes\n", path, len(next), len(data))
	}
	return nil
}

// collect runs the sessions. Each weighs the same, however long it took, so
// a slow software driver does not decide what is hot.
func collect(ctx context.Context, dir, backend string, out io.Writer) ([]edge, error) {
	bin := filepath.Join(dir, "headless")
	if err := command(ctx, out, "go", "build", "-pgo=off", "-o", bin, "./cmd/headless"); err != nil {
		return nil, err
	}
	frames := func(backend, every string) func(string) error {
		return func(path string) error {
			return command(ctx, io.Discard, bin, "-route", playthrough, "-route-every", every, "-route-profile", path,
				"-backend", backend, "-width", "320", "-height", "180", "-out", filepath.Join(dir, "last.png"))
		}
	}
	var all [][]edge
	for _, s := range []struct {
		name    string
		profile func(string) error
	}{
		{"simulation", func(path string) error { return simulate(ctx, path) }},
		{"frames on the null device", frames("null", "1")},
		{"frames on " + backend, frames(backend, "20")},
	} {
		path := filepath.Join(dir, fmt.Sprintf("%d.pprof", len(all)))
		fmt.Fprintln(out, "profiling the", s.name)
		if err := s.profile(path); err != nil {
			return nil, fmt.Errorf("%s: %w", s.name, err)
		}
		edges, err := readProfile(ctx, path)
		if err != nil {
			return nil, err
		}
		all = append(all, edges)
	}
	return join(all...), nil
}

// simulate profiles the playthrough in ten worlds, one after the other.
func simulate(ctx context.Context, path string) error {
	f, err := os.Open(playthrough)
	if err != nil {
		return err
	}
	defer f.Close()
	route, err := autopilot.Parse(f)
	if err != nil {
		return err
	}
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := pprof.StartCPUProfile(out); err != nil {
		return err
	}
	defer pprof.StopCPUProfile()
	for seed := range uint64(10) {
		s, err := session.New(route.Seed+seed, settings.Defaults("en"))
		if err != nil {
			return err
		}
		pilot := autopilot.Offline(s, func(f session.Frame) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return s.Step(f)
		})
		if err := errors.Join(pilot.Run(route, false), s.Close()); err != nil {
			return err
		}
	}
	return nil
}

func command(ctx context.Context, out io.Writer, name string, args ...string) error {
	var tail bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = out, &tail
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w\n%s", filepath.Base(name), err, tail.Bytes())
	}
	return nil
}

// readProfile lists a profile's calls the way the compiler reads them.
func readProfile(ctx context.Context, path string) ([]edge, error) {
	var list bytes.Buffer
	if err := command(ctx, &list, "go", "tool", "preprofile", "-i", path); err != nil {
		return nil, err
	}
	return parse(&list)
}

// Command canary looks for lost determinism: it plays every scenario twice
// in the headless build and once each in the editor and the game, and
// fails when two of them end in different states.
//
//	go run ./cmd/canary [-scenarios GLOB] [-play=false]
//
// Those are the built programs, so it also covers what build tags and
// linked packages change. Then it runs TestPlayCanary, which compares the
// editor's Play with a headless session after every tick.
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
	"strings"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "canary:", err)
		os.Exit(1)
	}
}

// player is one way to run a scenario: the program takes -scenario FILE and
// prints one line that ends in the number of ticks and the state hash.
type player struct {
	name string
	args []string
}

func run(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("canary", flag.ContinueOnError)
	glob := fs.String("scenarios", "testdata/scenarios/refgame/*.json", "scenarios to play")
	play := fs.Bool("play", true, "also compare the editor's Play after every tick")
	if err := fs.Parse(args); err != nil {
		return err
	}
	files, err := filepath.Glob(*glob)
	if err != nil {
		return err
	}
	if fs.NArg() != 0 || len(files) == 0 {
		return fmt.Errorf("no scenario matches %q", *glob)
	}
	dir, err := os.MkdirTemp("", "waterworks-canary-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	bin := map[string]string{}
	for _, b := range []struct{ name, tags string }{{"headless", "dev nullbackend"}, {"editor", "dev"}, {"game", "dev"}} {
		bin[b.name] = filepath.Join(dir, b.name)
		cmd := exec.CommandContext(ctx, "go", "build", "-tags", b.tags, "-o", bin[b.name], "./cmd/"+b.name)
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if text, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("build %s: %w\n%s", b.name, err, text)
		}
	}
	players := []player{
		{"headless", []string{bin["headless"]}},
		{"headless again", []string{bin["headless"]}},
		{"editor", []string{bin["editor"]}},
		{"game", []string{bin["game"]}},
	}
	var errs []error
	for _, file := range files {
		line, err := agree(ctx, players, file)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", file, err))
			continue
		}
		fmt.Fprintln(out, line)
	}
	if *play {
		cmd := exec.CommandContext(ctx, "go", "test", "-count=1", "-run", "^TestPlayCanary$", "./cmd/editor")
		if text, err := cmd.CombinedOutput(); err != nil {
			errs = append(errs, fmt.Errorf("the editor's Play: %w\n%s", err, text))
		} else {
			fmt.Fprintln(out, "the editor's Play agrees after every tick")
		}
	}
	if len(errs) == 0 {
		fmt.Fprintf(out, "%d scenarios agree in %d runs each\n", len(files), len(players))
	}
	return errors.Join(errs...)
}

// agree runs the players side by side and returns the line all of them end
// with, or an error with every line.
func agree(ctx context.Context, players []player, file string) (string, error) {
	cmds := make([]*exec.Cmd, len(players))
	output := make([]bytes.Buffer, len(players))
	var errs []error
	for i, p := range players {
		args := append(append([]string(nil), p.args[1:]...), "-scenario", file)
		cmds[i] = exec.CommandContext(ctx, p.args[0], args...)
		cmds[i].Stdout, cmds[i].Stderr = &output[i], &output[i]
		if err := cmds[i].Start(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.name, err))
		}
	}
	lines := make([]string, len(players))
	same := true
	for i, p := range players {
		if cmds[i].Process == nil {
			continue
		}
		err := cmds[i].Wait()
		text := strings.TrimSpace(output[i].String())
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w\n%s", p.name, err, text))
			continue
		}
		lines[i] = text[strings.LastIndexByte(text, '\n')+1:]
		same = same && lines[i] == lines[0]
		if !strings.Contains(lines[i], " hash=") {
			errs = append(errs, fmt.Errorf("%s: printed no hash: %q", p.name, text))
		}
	}
	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	if !same {
		var all strings.Builder
		for i, p := range players {
			fmt.Fprintf(&all, "\n\t%-15s %s", p.name, lines[i])
		}
		return "", errors.New("the runs end in different states" + all.String())
	}
	return lines[0], nil
}

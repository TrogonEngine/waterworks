package main

// The build-lint-scenario loop gate of M5 (blueprint §13): after an agent
// changes gameplay code, `go build ./cmd/headless`, `go vet` with the
// engine's analyzers (simlint among them) over game/, and
// refgame.r7.walk120 together take under 10 s.
//
// The bench copies the module's tracked files, warms the build cache once,
// then for each round writes a new constant into game/rooms (so every
// package that imports it rebuilds and is vetted again) and times the three
// steps (VCS stamping off, as headless/child builds an agent's code). The
// scenario step builds this command and runs
// `playtest -scenario walk120 -check-faults`, so it runs the changed code
// and checks that the bay-in-aisle mutation still fails it: playtest exits
// non-zero if the walk fails or its fault goes undetected.
//
// It runs with LOOP_BENCH=1: it needs the Go toolchain and the god3lint
// module the go.mod pins, and its timings mean something only on a quiet
// machine.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const loopGate = 10 * time.Second

func TestBuildLintScenarioLoop(t *testing.T) {
	if os.Getenv("LOOP_BENCH") == "" {
		t.Skip("set LOOP_BENCH=1 to time the build-lint-scenario loop")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("needs the go command")
	}
	src, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	copyTracked(t, src, root)
	tools := t.TempDir()
	lint := buildGod3lint(t, goBin, root, tools)

	gocmd := func(args ...string) *exec.Cmd {
		c := exec.Command(goBin, args...)
		c.Dir = root
		c.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly -buildvcs=false")
		return c
	}
	pt := filepath.Join(tools, "playtest")
	steps := []struct {
		name string
		cmds func() []*exec.Cmd
	}{
		{"go build ./cmd/headless", func() []*exec.Cmd {
			return []*exec.Cmd{gocmd("build", "-o", filepath.Join(tools, "headless"), "./cmd/headless")}
		}},
		{"go vet -vettool=god3lint ./game/...", func() []*exec.Cmd { return []*exec.Cmd{gocmd("vet", "-vettool="+lint, "./game/...")} }},
		{"walk120 (build playtest, run with -check-faults)", func() []*exec.Cmd {
			c := exec.Command(pt, "-scenario", "walk120", "-check-faults")
			c.Dir = root
			return []*exec.Cmd{gocmd("build", "-o", pt, "./cmd/playtest"), c}
		}},
	}
	run := func(cmds []*exec.Cmd) (time.Duration, []byte) {
		var out bytes.Buffer
		start := time.Now()
		for _, c := range cmds {
			out.Reset()
			c.Stdout, c.Stderr = &out, &out
			if err := c.Run(); err != nil {
				t.Fatalf("%v: %v\n%s", c.Args, err, out.Bytes())
			}
		}
		return time.Since(start), out.Bytes()
	}
	edit := func(n int) {
		body := fmt.Sprintf("package rooms\n\n// loopBenchEdit stands in for an agent's change to gameplay code.\nconst loopBenchEdit = %d\n", n)
		if err := os.WriteFile(filepath.Join(root, "game", "rooms", "zz_loop_bench.go"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	edit(0) // warm the cache with the file present
	for _, s := range steps {
		run(s.cmds())
	}
	const rounds = 5
	var totals []time.Duration
	for i := 1; i <= rounds; i++ {
		edit(i)
		var total time.Duration
		var parts []string
		for _, s := range steps {
			took, _ := run(s.cmds())
			total += took
			parts = append(parts, fmt.Sprintf("%s %.2fs", s.name, took.Seconds()))
		}
		totals = append(totals, total)
		t.Logf("round %d: %.2fs (%s)", i, total.Seconds(), strings.Join(parts, ", "))
	}
	slices.Sort(totals)
	median, worst := totals[rounds/2], totals[rounds-1]
	t.Logf("loop: median %.2fs, worst %.2fs over %d rounds, gate %s", median.Seconds(), worst.Seconds(), rounds, loopGate)
	if median >= loopGate {
		t.Fatalf("the build-lint-scenario loop takes %s, gate %s", median, loopGate)
	}
}

// copyTracked copies the module's tracked files (and untracked ones not
// ignored) to dst.
func copyTracked(t *testing.T, src, dst string) {
	t.Helper()
	c := exec.Command("git", "ls-files", "-z", "-co", "--exclude-standard")
	c.Dir = src
	out, err := c.Output()
	if err != nil {
		t.Skipf("needs a git checkout: %v", err)
	}
	for name := range strings.SplitSeq(strings.TrimRight(string(out), "\x00"), "\x00") {
		from := filepath.Join(src, name)
		info, err := os.Lstat(from)
		if err != nil || !info.Mode().IsRegular() {
			continue // deleted in the work tree, or a link
		}
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(dst, name)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, data, info.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
}

// buildGod3lint builds the analyzers from the trogon tools module at the
// version go.mod pins, as tools/check.sh does.
func buildGod3lint(t *testing.T, goBin, root, dir string) string {
	t.Helper()
	const module = "github.com/trogonengine/trogon"
	q := func(args ...string) string {
		c := exec.Command(goBin, args...)
		c.Dir = root
		c.Env = append(os.Environ(), "GOWORK=off")
		out, err := c.Output()
		if err != nil {
			t.Fatalf("go %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	if r := os.Getenv("TROGON_ROOT"); r != "" {
		return build(t, goBin, filepath.Join(r, "tools", "lint"), dir)
	}
	version := q("list", "-m", "-f", "{{.Version}}", module)
	q("mod", "download", module+"/tools/lint@"+version)
	return build(t, goBin, q("list", "-m", "-f", "{{.Dir}}", module+"/tools/lint@"+version), dir)
}

func build(t *testing.T, goBin, lintDir, dir string) string {
	t.Helper()
	c := exec.Command(goBin, "build", "-mod=readonly", "-o", dir+string(filepath.Separator), "./cmd/god3lint")
	c.Dir = lintDir
	c.Env = append(os.Environ(), "GOWORK=off")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("god3lint: %v\n%s", err, out)
	}
	return filepath.Join(dir, "god3lint")
}

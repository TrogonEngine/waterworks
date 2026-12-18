package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/trogonengine/waterworks/cmd/internal/buildinfo"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/rooms"
)

const backend = "headless simulation"

// failureReport is everything a second checkout needs to replay the first
// failed case: the game revision, the SDK pins, the input and the command.
type failureReport struct {
	Build   buildinfo.Report `json:"build"`
	Backend string           `json:"backend"`
	Fault   bool             `json:"deliberate_fault,omitempty"`
	Case    playtest.Case    `json:"case"`
	Command string           `json:"command"`
}

// reproduction compares a replay with a report.
type reproduction struct {
	Reproduced  bool          `json:"reproduced"`
	Differences []string      `json:"differences,omitempty"`
	Build       []string      `json:"build_differences,omitempty"`
	Case        playtest.Case `json:"case"`
}

// describeBuild keeps the pins that select engine code. A binary from go
// run carries no revision, so ask git for the checkout in root. Only
// tracked files count as modified: the report copied into a second
// checkout is itself untracked.
func describeBuild(root string) buildinfo.Report {
	b := buildinfo.Current()
	for path, version := range b.Modules {
		if !strings.Contains(path, "trogonengine/") && !strings.Contains(version, "trogonengine/") {
			delete(b.Modules, path)
		}
	}
	if b.Revision != "" {
		return b
	}
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
		return strings.TrimSpace(string(out)), err
	}
	if rev, err := git("rev-parse", "HEAD"); err == nil {
		b.Revision = rev
		status, err := git("status", "--porcelain", "--untracked-files=no")
		b.Modified = err != nil || status != ""
	}
	return b
}

func writeReport(root, path string, c playtest.Case, fault bool) error {
	r := failureReport{Build: describeBuild(root), Backend: backend, Fault: fault, Case: c,
		// The base name keeps home directories out of a shared report.
		Command: "GOWORK=auto CGO_ENABLED=0 go run -buildvcs=false ./cmd/playtest -reproduce " + filepath.Base(path)}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// reproduce replays the case in a report and compares every measured
// field. Build differences are listed without deciding the result.
func reproduce(ctx context.Context, root, path string, out io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return errors.New("cannot open report")
	}
	data, err := io.ReadAll(io.LimitReader(f, 1<<20))
	f.Close()
	var want failureReport
	if err != nil || json.Unmarshal(data, &want) != nil {
		return errors.New("invalid report")
	}
	if want.Case.Failure == "" {
		return errors.New("report records no failure")
	}
	if want.Backend != backend {
		return fmt.Errorf("report backend %q needs another command", want.Backend)
	}
	level, err := rooms.Sources()
	if err != nil {
		return err
	}
	got, err := playtest.Replay(ctx, root, level, want.Case.Name, &want.Case.Seed, want.Fault)
	if err != nil {
		return err
	}
	r := reproduction{Case: got}
	for _, d := range []struct{ field, want, got string }{
		{"scenario_hash", want.Case.ScenarioHash, got.ScenarioHash},
		{"step", fmt.Sprint(want.Case.Step), fmt.Sprint(got.Step)},
		{"tick", fmt.Sprint(want.Case.Tick), fmt.Sprint(got.Tick)},
		{"hash", want.Case.Hash, got.Hash},
		{"action", want.Case.Action, got.Action},
		{"predicate", want.Case.Predicate, got.Predicate},
		{"failure", want.Case.Failure, got.Failure},
	} {
		if d.want != d.got {
			r.Differences = append(r.Differences, fmt.Sprintf("%s: report %q, replay %q", d.field, d.want, d.got))
		}
	}
	r.Reproduced = len(r.Differences) == 0
	here := describeBuild(root)
	if here.Revision != want.Build.Revision || here.Modified != want.Build.Modified {
		r.Build = append(r.Build, fmt.Sprintf("revision: report %s, replay %s", want.Build.Label(), here.Label()))
	}
	for path, version := range want.Build.Modules {
		if here.Modules[path] != version {
			r.Build = append(r.Build, fmt.Sprintf("%s: report %s, replay %s", path, version, here.Modules[path]))
		}
	}
	slices.Sort(r.Build)
	if err := json.NewEncoder(out).Encode(r); err != nil {
		return err
	}
	if !r.Reproduced {
		return fmt.Errorf("replay differs from the report in %d fields", len(r.Differences))
	}
	return nil
}

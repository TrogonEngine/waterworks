package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing/fstest"

	runner "github.com/trogonengine/trogon/playtest"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
)

// project names Waterworks in its regression bundles.
const project = "waterworks"

// A bundle's inputs besides the scenario: the level document, the other
// level sources under their file names, and optionally the fault and
// the baseline.
const (
	levelInput    = "level"    // game/rooms/waterworks.scene, as [rooms.Level]
	faultInput    = "fault"    // the hook of the authored fault the run applied
	baselineInput = "baseline" // a passing capture of the route, as [baselineFile]
)

// levelDir holds the level sources, relative to the module root.
const levelDir = "game/rooms"

// levelFile is one level source as the run read it.
type levelFile struct {
	name string
	data []byte
}

// recorder keeps every file a level resolution reads.
type recorder struct {
	fs.FS
	read map[string][]byte
}

func (r *recorder) ReadFile(name string) ([]byte, error) {
	data, err := fs.ReadFile(r.FS, name)
	if err == nil {
		r.read[name] = data
	}
	return data, err
}

func (r *recorder) ReadDir(name string) ([]fs.DirEntry, error) { return fs.ReadDir(r.FS, name) }

// readLevel resolves the game's level as [rooms.Sources] does and returns
// the files it read, the level document first.
func readLevel() (*rooms.Bundle, []levelFile, error) {
	rec := &recorder{FS: rooms.SourceFiles(), read: map[string][]byte{}}
	level, err := rooms.Resolve(rooms.Level(), rec)
	if err != nil {
		return nil, nil, err
	}
	files := []levelFile{{levelInput, rooms.Level()}}
	for _, name := range slices.Sorted(maps.Keys(rec.read)) {
		files = append(files, levelFile{name, rec.read[name]})
	}
	return level, files, nil
}

// isLevelSource reports whether a bundle input is a level source file.
func isLevelSource(name string) bool {
	for _, ext := range []string{".scene", ".prefab", ".scene.meta", ".prefab.meta"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

// baselineFile is a passing capture as a bundle stores it: the state hash
// after every tick and the tick on which each step ended.
type baselineFile struct {
	Scenario     string   `json:"scenario"`
	ScenarioHash string   `json:"scenario_hash"`
	Hashes       []uint64 `json:"hashes"`
	Ends         []uint64 `json:"step_ends"`
	Actions      []string `json:"actions"`
	Cut          bool     `json:"cut,omitempty"`
}

func encodeBaseline(c runner.Case, t *playtest.Trace) ([]byte, error) {
	data, err := json.Marshal(baselineFile{c.Name, c.ScenarioHash, t.Hashes, t.Ends, t.Actions, t.Cut})
	return append(data, '\n'), err
}

func decodeBaseline(data []byte) (*playtest.Trace, error) {
	var b baselineFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&b) != nil || dec.More() || len(b.Ends) != len(b.Actions) || len(b.Hashes) == 0 {
		return nil, errors.New("bundle baseline is not a capture of a passing run")
	}
	return &playtest.Trace{Hashes: b.Hashes, Ends: b.Ends, Actions: b.Actions, Cut: b.Cut}, nil
}

// failedRun is what -report exports.
type failedRun struct {
	scenario     scenarioFile
	c            runner.Case
	level        []levelFile
	fault        bool
	baseline     *baselineRun
	suggestion   *runner.Suggestion
	conversation bool
}

// baselineRun is the passing run a failure was compared with.
type baselineRun struct {
	c     runner.Case
	trace *playtest.Trace
}

// writeReport exports the run as a regression bundle: the scenario, the
// level sources and the options the replay needs, the first mismatch,
// the build and the command that replays it. Free text is redacted.
func writeReport(root, path string, f failedRun) error {
	mod := moduleRoot(root)
	run := runner.Run{Project: project, Root: mod, Case: f.c,
		Scenario: f.scenario.data, Path: f.scenario.path, Suggestion: f.suggestion,
		// The base name keeps local directories out of the bundle.
		Replay: "GOWORK=off CGO_ENABLED=0 go run ./cmd/playtest -reproduce " + filepath.Base(path)}
	for _, l := range f.level {
		file := l.name
		if l.name == levelInput {
			file = "waterworks.scene"
		}
		run.Inputs = append(run.Inputs, runner.File{Name: l.name, Path: filepath.Join(mod, levelDir, file), Data: l.data})
	}
	if f.fault {
		sc, err := autopilot.Parse(bytes.NewReader(f.scenario.data))
		if err != nil || sc.Mutation == nil {
			return errors.New("-fault: the scenario has no authored fault to record")
		}
		run.Inputs = append(run.Inputs, runner.File{Name: faultInput, Data: []byte(sc.Mutation.Hook)})
	}
	if f.baseline != nil {
		data, err := encodeBaseline(f.baseline.c, f.baseline.trace)
		if err != nil {
			return err
		}
		run.Inputs = append(run.Inputs, runner.File{Name: baselineInput, Data: data})
	}
	data, err := runner.Export(run, runner.ExportOptions{Conversation: f.conversation})
	if err != nil {
		return err
	}
	// Keep the pins that select engine code: Trogon modules and the
	// forks that replace upstream ones.
	b, err := runner.OpenBundle(data, project)
	if err != nil {
		return err
	}
	maps.DeleteFunc(b.Build.Modules, func(path, version string) bool { return !engine(path + " " + version) })
	if data, err = b.Seal(); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// engine reports whether text names a Trogon module or fork.
func engine(text string) bool { return strings.Contains(text, "trogonengine/") }

// moduleRoot is the checkout bundle paths are relative to.
func moduleRoot(root string) string {
	if mod, err := runner.ModuleRoot(root); err == nil {
		return mod
	}
	if abs, err := filepath.Abs(root); err == nil {
		return abs
	}
	return root
}

// reproduce replays the bundle with the level, fault and baseline it
// carries, and compares the first mismatch field by field. Build
// differences are listed without deciding the result.
func reproduce(ctx context.Context, root, path string, out io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return errors.New("cannot open bundle")
	}
	data, err := io.ReadAll(io.LimitReader(f, runner.MaxBundleBytes+1))
	f.Close()
	if err != nil {
		return errors.New("cannot read bundle")
	}
	b, err := runner.OpenBundle(data, project)
	if err != nil {
		return err
	}
	level, opts, err := replayInputs(b)
	if err != nil {
		return err
	}
	mod := moduleRoot(root)
	r, err := runner.Replay(ctx, b, playtest.NewSuite(level, opts), mod)
	if err != nil {
		return err
	}
	r.Build = slices.DeleteFunc(r.Build, func(line string) bool {
		return !strings.HasPrefix(line, "revision: ") && !strings.HasPrefix(line, "go: ") && !engine(line)
	})
	if here, err := rooms.Sources(); err != nil || rooms.ContentHash(here) != rooms.ContentHash(level) {
		r.Build = append(r.Build, "level: the bundle's sources differ from this checkout's")
	}
	if err := json.NewEncoder(out).Encode(r); err != nil {
		return err
	}
	if !r.Reproduced {
		return fmt.Errorf("replay differs from the bundle in %d fields", len(r.Differences))
	}
	return nil
}

// replayInputs rebuilds the level from the bundle's sources and reads the
// fault and baseline the export recorded.
func replayInputs(b *runner.Bundle) (*rooms.Bundle, playtest.Options, error) {
	var opts playtest.Options
	doc, err := b.Input(levelInput)
	if err != nil {
		return nil, opts, err
	}
	sources := fstest.MapFS{}
	for _, in := range b.Inputs {
		switch {
		case in.Name == levelInput:
		case isLevelSource(in.Name):
			sources[in.Name] = &fstest.MapFile{Data: []byte(in.Data), Mode: 0o444}
		case in.Name == faultInput:
			sc, err := autopilot.Parse(strings.NewReader(b.Scenario.Data))
			if err != nil || sc.Mutation == nil || sc.Mutation.Hook != in.Data {
				return nil, opts, fmt.Errorf("bundle fault %q is not the scenario's authored fault", in.Data)
			}
			opts.Fault = true
		case in.Name == baselineInput:
			if opts.Baseline, err = decodeBaseline([]byte(in.Data)); err != nil {
				return nil, opts, err
			}
		default:
			return nil, opts, fmt.Errorf("bundle input %q is not one Waterworks reads", in.Name)
		}
	}
	level, err := rooms.Resolve(doc, sources)
	if err != nil {
		return nil, opts, fmt.Errorf("bundle level: %w", err)
	}
	return level, opts, nil
}

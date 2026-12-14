package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	runner "github.com/trogonengine/playtest"
)

// lab is the slice route edited to leave the fuse behind (LAB-02). Its
// pumps fail at tick 729; its first changed tick against slice is 529.
const lab = "../../testdata/lab/slice-without-fuse.json"

// fuseFailure is the start of the failure the lab route reports against
// the slice baseline.
const fuseFailure = "first changed tick 529, 200 ticks before the failure: step 23 ran Wait 1 tick where the baseline ran Interact"

// export runs args with -report into dir and returns the bundle.
func export(t *testing.T, root, dir string, args ...string) []byte {
	t.Helper()
	path := filepath.Join(dir, "failure.json")
	var out, diag bytes.Buffer
	err := run(t.Context(), root, append(args, "-report", path), &out, &diag)
	if err == nil || !strings.Contains(err.Error(), "failed scenarios: ") || !strings.Contains(diag.String(), "failure.json") {
		t.Fatalf("expected a failure, got %v, stderr %s", err, diag.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// reproduceIn replays a bundle in process against root and decodes the
// result.
func reproduceIn(t *testing.T, root string, bundle []byte) (runner.Reproduction, string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "failure.json")
	if err := os.WriteFile(path, bundle, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := run(t.Context(), root, []string{"-reproduce", path}, &out, io.Discard)
	var r runner.Reproduction
	if out.Len() > 0 && json.Unmarshal(out.Bytes(), &r) != nil {
		t.Fatalf("output %s", out.String())
	}
	return r, out.String(), err
}

func sha(data string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(data))) }

func openBundle(t *testing.T, data []byte) *runner.Bundle {
	t.Helper()
	b, err := runner.OpenBundle(data, project)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// copyCheckout copies the repository's tracked and new files to dst, as
// a second clone of the same commit would have them.
func copyCheckout(t *testing.T, dst string) {
	t.Helper()
	files, err := exec.Command("git", "-C", "../..", "ls-files", "-z", "-co", "--exclude-standard").Output()
	if err != nil {
		t.Skip("needs a git checkout:", err)
	}
	for name := range strings.SplitSeq(strings.TrimSuffix(string(files), "\x00"), "\x00") {
		data, err := os.ReadFile(filepath.Join("../..", name))
		if os.IsNotExist(err) {
			continue // deleted in the working tree
		}
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dst, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestBundleReplaysInSecondCheckout exports the fuse failure against the
// slice baseline, then runs the bundle's own replay command in a copy of
// the repository at another absolute path. The copy lacks the lab route
// and has edited level sources: the bundle carries both. It reproduces
// the same first mismatch, with the first changed tick 529 and the
// failure at 729, and lists the build differences.
func TestBundleReplaysInSecondCheckout(t *testing.T) {
	gocmd, err := exec.LookPath("go")
	if err != nil {
		t.Skip("needs the go command")
	}
	here, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	labPath, err := filepath.Abs(lab)
	if err != nil {
		t.Fatal(err)
	}
	data := export(t, "../..", t.TempDir(), "-scenario", labPath, "-baseline", "slice")
	if again := export(t, "../..", t.TempDir(), "-scenario", labPath, "-baseline", "slice"); !bytes.Equal(again, data) {
		t.Fatal("a second export of the same run differs")
	}
	b := openBundle(t, data)
	m := b.Mismatch
	if m.Name != "slice-without-fuse" || m.Step != 32 || m.Tick != 729 || m.Predicate != "pumps" || m.Action != "Check pumps" ||
		!strings.HasSuffix(m.Failure, fuseFailure) || b.Scenario.Path != "testdata/lab/slice-without-fuse.json" ||
		b.Replay != "GOWORK=off CGO_ENABLED=0 go run ./cmd/playtest -reproduce failure.json" {
		t.Fatalf("bundle %+v", b)
	}
	var level, sources int
	for _, in := range b.Inputs {
		switch {
		case in.Name == levelInput && in.Path == "game/rooms/waterworks.scene":
			level++
		case isLevelSource(in.Name) && in.Path == "game/rooms/"+in.Name:
			sources++
		case in.Name == baselineInput:
		default:
			t.Fatalf("input %s at %q", in.Name, in.Path)
		}
	}
	if level != 1 || sources < 8 || b.Build.Modules["github.com/trogonengine/core"] == "" || len(b.Build.Modules) == 0 {
		t.Fatalf("level %d, sources %d, modules %v", level, sources, b.Build.Modules)
	}
	for path, version := range b.Build.Modules {
		if !engine(path + " " + version) {
			t.Fatalf("pin %s %s is not an engine module", path, version)
		}
	}

	second := filepath.Join(t.TempDir(), "elsewhere", "waterworks")
	copyCheckout(t, second)
	if err := os.Remove(filepath.Join(second, filepath.FromSlash(b.Scenario.Path))); err != nil {
		t.Fatal(err)
	}
	pumps := filepath.Join(second, "game", "rooms", "pumps.scene")
	scene, err := os.ReadFile(pumps)
	if err != nil || os.WriteFile(pumps, append(scene, '\n'), 0o644) != nil {
		t.Fatal("cannot edit the copy's level", err)
	}
	if err := os.WriteFile(filepath.Join(second, "failure.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "sh", "-c", b.Replay)
	cmd.Dir = second
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(gocmd)+string(os.PathListSeparator)+os.Getenv("PATH"))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, stdout.String(), stderr.String())
	}
	var r runner.Reproduction
	if err := json.Unmarshal(stdout.Bytes(), &r); err != nil {
		t.Fatal(err, stdout.String())
	}
	if !r.Reproduced || r.Actual != r.Expected || r.Expected != b.Mismatch || r.Actual.Tick != 729 || !strings.Contains(r.Actual.Failure, fuseFailure) {
		t.Fatalf("reproduction %s", stdout.String())
	}
	// The copy has no git metadata and other level files: both are listed
	// without deciding the result.
	if !slices.ContainsFunc(r.Build, func(s string) bool { return strings.HasPrefix(s, "revision: bundle ") }) ||
		!slices.Contains(r.Build, "level: the bundle's sources differ from this checkout's") {
		t.Fatalf("build differences %q", r.Build)
	}
	for _, text := range []string{string(data), stdout.String()} {
		for _, dir := range []string{here, second} {
			if strings.Contains(text, dir) {
				t.Fatalf("names checkout %s", dir)
			}
		}
	}
}

// TestBundleRecordsFault exports the slice route's authored fault and
// replays it with the fault applied.
func TestBundleRecordsFault(t *testing.T) {
	data := export(t, "../..", t.TempDir(), "-scenario", "slice", "-fault")
	b := openBundle(t, data)
	if fault, err := b.Input(faultInput); err != nil || string(fault) != "skip-interaction" ||
		b.Mismatch.Name != "slice" || b.Mismatch.Predicate != "pumps" || b.Scenario.Path != "testdata/scenarios/refgame/slice.json" {
		t.Fatalf("bundle %+v", b)
	}
	if _, err := b.Input(baselineInput); err == nil {
		t.Fatal("baseline recorded without -baseline")
	}
	r, out, err := reproduceIn(t, "../..", data)
	if err != nil || !r.Reproduced || r.Actual != b.Mismatch || len(r.Build) != 0 {
		t.Fatalf("%v %s", err, out)
	}
}

// TestBundleFromCorpusRun exports the first failure of a whole-corpus
// run, as the nightly job does.
func TestBundleFromCorpusRun(t *testing.T) {
	root := t.TempDir()
	corpus := filepath.Join(root, "testdata", "scenarios", "refgame")
	input, err := os.ReadFile(lab)
	if err != nil || os.MkdirAll(corpus, 0o700) != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"a-broken": []byte("{"), "b-fuse": input} {
		if err := os.WriteFile(filepath.Join(corpus, name+".json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b := openBundle(t, export(t, root, t.TempDir()))
	// An invalid file has nothing to replay: the first route that ran is
	// exported.
	if b.Mismatch.Name != "b-fuse" || b.Mismatch.Tick != 729 || b.Scenario.Path != "testdata/scenarios/refgame/b-fuse.json" {
		t.Fatalf("bundle %+v", b)
	}
	if r, out, err := reproduceIn(t, root, export(t, root, t.TempDir())); err != nil || !r.Reproduced {
		t.Fatalf("%v %s", err, out)
	}
}

// TestBundleRedaction exports from a checkout in a home directory, with
// credentials in the environment and in the agent suggestion that wrote
// the scenario. The default bundle holds no prompt, reply, credential or
// home path; with -include-conversation it keeps both texts redacted.
// Both replay. A scenario holding a token is not exported.
func TestBundleRedaction(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home", "tester")
	checkout := filepath.Join(home, "src", "waterworks")
	for _, name := range []string{"go.mod", "testdata/scenarios/refgame/slice.json", "testdata/lab/slice-without-fuse.json"} {
		data, err := os.ReadFile(filepath.Join("../..", name))
		target := filepath.Join(checkout, filepath.FromSlash(name))
		if err != nil || os.MkdirAll(filepath.Dir(target), 0o700) != nil || os.WriteFile(target, data, 0o600) != nil {
			t.Fatal(err)
		}
	}
	const (
		apiKey = "sk-ant-api03-Zx9Qw8Er7Ty6Ui5Op4As3Df2Gh1Jk0LmNb"
		token  = "ghp_0123456789abcdefABCDEF0123456789abcd"
		bearer = "eyJhbGciOiJIUzI1NiJ9.payload.signature"
		inline = "s3cr3t-inline-value"
	)
	t.Setenv("HOME", home)
	t.Setenv("ANTHROPIC_API_KEY", apiKey)
	t.Setenv("GITHUB_TOKEN", token)
	prompt := "Use ANTHROPIC_API_KEY=" + apiKey + " and write a route under " + home + "/notes, see /home/someone/else"
	reply := `Authorization: Bearer ` + bearer + "\n{\"api_key\": \"" + inline + "\"} saved " + filepath.Join(checkout, "testdata/lab/slice-without-fuse.json")
	suggestion, err := json.Marshal(runner.Suggestion{Agent: "route-writer", Prompt: prompt, Reply: reply})
	if err != nil {
		t.Fatal(err)
	}
	suggestionPath := filepath.Join(home, "suggestion.json")
	if err := os.WriteFile(suggestionPath, suggestion, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-scenario", filepath.Join(checkout, "testdata/lab/slice-without-fuse.json"), "-baseline", "slice", "-suggestion", suggestionPath}
	secrets := []string{apiKey, token, bearer, inline, home, checkout, "/home/someone"}

	plain := export(t, checkout, t.TempDir(), args...)
	b := openBundle(t, plain)
	if b.Suggestion == nil || *b.Suggestion != (runner.Suggestion{Agent: "route-writer"}) || b.Scenario.Path != "testdata/lab/slice-without-fuse.json" {
		t.Fatalf("suggestion %+v, scenario path %q", b.Suggestion, b.Scenario.Path)
	}
	for _, s := range append(secrets, "write a route", "Bearer") {
		if bytes.Contains(plain, []byte(s)) {
			t.Fatalf("default bundle contains %q", s)
		}
	}

	full := export(t, checkout, t.TempDir(), append(args, "-include-conversation")...)
	b = openBundle(t, full)
	if s := b.Suggestion; s == nil || !strings.Contains(s.Prompt, "ANTHROPIC_API_KEY=[redacted]") || !strings.Contains(s.Prompt, "~/notes") ||
		!strings.Contains(s.Reply, "Authorization: [redacted]") || !strings.Contains(s.Reply, `"api_key": "[redacted]"`) || !strings.Contains(s.Reply, "saved testdata/lab/slice-without-fuse.json") {
		t.Fatalf("conversation %+v", b.Suggestion)
	}
	for _, s := range secrets {
		if bytes.Contains(full, []byte(s)) {
			t.Fatalf("bundle with conversation contains %q", s)
		}
	}
	for _, data := range [][]byte{plain, full} {
		if r, out, err := reproduceIn(t, checkout, data); err != nil || !r.Reproduced || !strings.Contains(r.Actual.Failure, fuseFailure) {
			t.Fatalf("%v %s", err, out)
		}
	}

	// Scenario data must replay byte for byte, so a token in it is refused.
	leaky := filepath.Join(checkout, "leaky.json")
	input, err := os.ReadFile(lab)
	if err != nil {
		t.Fatal(err)
	}
	input = bytes.Replace(input, []byte(`"refgame.slice"`), []byte(`"`+token+`"`), 1)
	if err := os.WriteFile(leaky, input, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "failure.json")
	err = run(t.Context(), checkout, []string{"-scenario", leaky, "-report", path}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "credential") {
		t.Fatalf("leaky scenario: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a bundle with a token was written")
	}
}

// TestTamperedBundle edits an exported bundle: edits without a fresh
// digest, inputs that no longer match their hashes, another project,
// playtest version or fault, and unknown inputs are rejected. A resealed
// bundle with a changed measurement or baseline replays and names the
// difference.
func TestTamperedBundle(t *testing.T) {
	labPath, err := filepath.Abs(lab)
	if err != nil {
		t.Fatal(err)
	}
	data := export(t, "../..", t.TempDir(), "-scenario", labPath, "-baseline", "slice")
	reseal := func(edit func(b *runner.Bundle)) []byte {
		b := openBundle(t, data)
		edit(b)
		out, err := b.Seal()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	input := func(b *runner.Bundle, name string) *runner.Input {
		for i := range b.Inputs {
			if b.Inputs[i].Name == name {
				return &b.Inputs[i]
			}
		}
		t.Fatalf("no input %s", name)
		return nil
	}
	setData := func(in *runner.Input, data string) { in.Data, in.SHA256 = data, sha(data) }
	for _, tt := range []struct {
		name, want string
		bundle     []byte
	}{
		{"edited without a digest", "digest does not match", bytes.Replace(data, []byte(`"tick": 729`), []byte(`"tick": 728`), 1)},
		{"truncated", "invalid bundle", data[:len(data)/2]},
		{"edited level source", "does not match its hash", reseal(func(b *runner.Bundle) {
			in := input(b, "pumps.scene")
			in.Data += " "
		})},
		{"other project", `bundle is for project "lamps"`, reseal(func(b *runner.Bundle) { b.Project = "lamps" })},
		{"other playtest", "check out revision", reseal(func(b *runner.Bundle) { b.Build.Playtest = "v0.0.1" })},
		{"other fault", "is not the scenario's authored fault", reseal(func(b *runner.Bundle) {
			b.Inputs = append(b.Inputs, runner.Input{Name: faultInput, Data: "seized-wheel", SHA256: sha("seized-wheel")})
		})},
		{"unknown input", "is not one Waterworks reads", reseal(func(b *runner.Bundle) {
			b.Inputs = append(b.Inputs, runner.Input{Name: "notes", Data: "x", SHA256: sha("x")})
		})},
		{"missing level", `no input "level"`, reseal(func(b *runner.Bundle) {
			b.Inputs = slices.DeleteFunc(b.Inputs, func(in runner.Input) bool { return in.Name == levelInput })
		})},
		{"broken baseline", "not a capture of a passing run", reseal(func(b *runner.Bundle) { setData(input(b, baselineInput), "{}") })},
	} {
		r, out, err := reproduceIn(t, "../..", tt.bundle)
		if err == nil || !strings.Contains(err.Error(), tt.want) || out != "" || r.Reproduced {
			t.Errorf("%s: %v, output %s", tt.name, err, out)
		}
	}

	// A resealed measurement replays and is named, never accepted.
	r, out, err := reproduceIn(t, "../..", reseal(func(b *runner.Bundle) { b.Mismatch.Tick = 728 }))
	if err == nil || r.Reproduced || !slices.Contains(r.Differences, `tick: bundle "728", replay "729"`) {
		t.Fatalf("changed tick: %v %s", err, out)
	}
	// So does a baseline that left the route earlier: the first changed
	// tick is part of the mismatch.
	r, out, err = reproduceIn(t, "../..", reseal(func(b *runner.Bundle) {
		in := input(b, baselineInput)
		var base baselineFile
		if err := json.Unmarshal([]byte(in.Data), &base); err != nil {
			t.Fatal(err)
		}
		base.Hashes[99]++
		encoded, err := json.Marshal(base)
		if err != nil {
			t.Fatal(err)
		}
		setData(in, string(encoded))
	}))
	if err == nil || r.Reproduced || len(r.Differences) != 1 || !strings.HasPrefix(r.Differences[0], "failure: ") ||
		!strings.Contains(r.Actual.Failure, "first changed tick 100, 629 ticks before the failure") {
		t.Fatalf("changed baseline: %v %s", err, out)
	}
}

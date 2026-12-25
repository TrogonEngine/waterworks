//go:build agentapi

package main

// test.run and test.save through the shipped agent host (M5.4): the M3
// corpus gives the same cases and faults through the API as the Go
// runner, every mutation (input-only or simulation) is detected, an
// inline scenario runs in one call, and test.save refuses a scenario its
// mutation does not break.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/rooms"
)

type apiResult struct {
	Case   playtest.Case   `json:"case"`
	Fault  *playtest.Fault `json:"fault"`
	Passed bool            `json:"passed"`
}

func TestScenariosThroughAPI(t *testing.T) {
	agenthost.Available(t)
	if testing.Short() {
		t.Skip("builds the host and runs the corpus twice")
	}
	// A project root holding a copy of the corpus, so test.save writes
	// there and not into the repository.
	root := t.TempDir()
	corpus := filepath.Join(root, "testdata", "scenarios", "refgame")
	if err := os.MkdirAll(corpus, 0o700); err != nil {
		t.Fatal(err)
	}
	names, err := playtest.Files(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "scenarios", "refgame", n+".json"))
		if err == nil {
			err = os.WriteFile(filepath.Join(corpus, n+".json"), b, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}

	dir := agenthost.SocketDir(t)
	bin := filepath.Join(t.TempDir(), "headless")
	agenthost.Build(t, bin, ".", "agentapi")
	socket, tokens := filepath.Join(dir, "agent.sock"), filepath.Join(dir, "tokens.json")
	agenthost.WriteTokens(t, tokens, agenthost.TokenEntry{AgentID: "tester", Token: agenthost.Token,
		Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeFiles}})
	var out bytes.Buffer
	cmd := exec.Command(bin, "-backend", "null", "-agent-socket", socket, "-token-file", tokens, "-scenario-root", root)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
		}
	})
	agenthost.WaitSocket(t, socket, exited, &out, time.Minute)
	c := agenthost.Dial(t, socket)
	defer c.Close()
	c.Open("tester", agenthost.Token)

	// The Go runner over the same files.
	level, err := rooms.Sources()
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		c playtest.Case
		f *playtest.Fault
	}
	var want []outcome
	if err := playtest.RunSuite(context.Background(), root, level, names, true, func(c playtest.Case, f *playtest.Fault) {
		want = append(want, outcome{c, f})
	}); err != nil {
		t.Fatal(err)
	}
	var got struct{ Results []apiResult }
	c.OK(agent.MethodTestRun, map[string]any{"names": names, "check_fault": true}, &got)
	if len(got.Results) != len(want) {
		t.Fatalf("%d results, want %d", len(got.Results), len(want))
	}
	for i, r := range got.Results {
		w := want[i]
		if r.Case != w.c || (r.Fault == nil) != (w.f == nil) || r.Fault != nil && *r.Fault != *w.f {
			t.Errorf("%s: API %+v %+v, runner %+v %+v", names[i], r.Case, r.Fault, w.c, w.f)
		}
		if w.f == nil || w.f.Status != playtest.Detected {
			t.Errorf("%s: mutation not detected: %+v", names[i], w.f)
		}
	}

	// One call runs an inline scenario: the stairs scenario sent as JSON.
	// The request line carries it compacted, so its scenario hash is that
	// of the compact bytes; everything else matches the file's case.
	stairs := compactFile(t, filepath.Join(corpus, "stairs.json"))
	var inline struct{ Results []apiResult }
	c.OK(agent.MethodTestRun, map[string]any{"name": "stairs", "scenario": json.RawMessage(stairs)}, &inline)
	idx := indexOf(names, "stairs")
	if idx < 0 {
		t.Fatal("no stairs scenario")
	}
	wantInline := want[idx].c
	wantInline.ScenarioHash = fmt.Sprintf("%x", sha256.Sum256(stairs))
	if len(inline.Results) != 1 || inline.Results[0].Case != wantInline {
		t.Fatalf("inline %+v, want %+v", inline.Results, wantInline)
	}

	// test.save, with the fuse route (its skip-interaction mutation is
	// checked in process): the route refused when its mutation skips the
	// first lever, which fails "powered" before the "pumps" it claims to
	// break; saved with its own mutation, then run by name.
	fuse := compactFile(t, filepath.Join(corpus, "fuse.json"))
	weak := bytes.Replace(fuse, []byte(`"step":30,`), []byte(`"step":3,`), 1)
	if bytes.Equal(weak, fuse) {
		t.Fatal("fuse mutation changed")
	}
	resp := c.Call(agent.MethodTestSave, map[string]any{"name": "fuse-copy", "scenario": json.RawMessage(weak)})
	if agenthost.Code(resp) != "invalid" || !strings.Contains(resp.Error.Message, "must fail under its mutation") {
		t.Fatalf("weak scenario: %+v", resp)
	}
	t.Logf("weak scenario refused: %s", resp.Error.Message)
	if _, err := os.Stat(filepath.Join(corpus, "fuse-copy.json")); err == nil {
		t.Fatal("a refused scenario was written")
	}
	c.OK(agent.MethodTestSave, map[string]any{"name": "fuse-copy", "scenario": json.RawMessage(fuse)}, nil)
	saved, err := os.ReadFile(filepath.Join(corpus, "fuse-copy.json"))
	if err != nil || !bytes.Equal(saved, fuse) {
		t.Fatalf("saved %d bytes, %v", len(saved), err)
	}
	got.Results = nil
	c.OK(agent.MethodTestRun, map[string]any{"names": []string{"fuse-copy"}, "check_fault": true}, &got)
	fi := indexOf(names, "fuse")
	wantFuse := want[fi].c
	wantFuse.Name, wantFuse.ScenarioHash = "fuse-copy", fmt.Sprintf("%x", sha256.Sum256(fuse))
	if r := got.Results[0]; !r.Passed || r.Case != wantFuse || r.Fault == nil || *r.Fault != *want[fi].f {
		t.Fatalf("saved scenario %+v %+v, want %+v %+v", r.Case, r.Fault, wantFuse, want[fi].f)
	}

	// test.save with a simulation fault, applied by the runner in a fresh
	// session: a copy of stairs (risers-40 before its stairs-run) is saved
	// and run by name.
	c.OK(agent.MethodTestSave, map[string]any{"name": "stairs-copy", "scenario": json.RawMessage(stairs)}, nil)
	saved, err = os.ReadFile(filepath.Join(corpus, "stairs-copy.json"))
	if err != nil || !bytes.Equal(saved, stairs) {
		t.Fatalf("saved %d bytes, %v", len(saved), err)
	}
	got.Results = nil
	c.OK(agent.MethodTestRun, map[string]any{"names": []string{"stairs-copy"}, "check_fault": true}, &got)
	wantStairs := wantInline
	wantStairs.Name = "stairs-copy"
	if r := got.Results[0]; !r.Passed || r.Case != wantStairs || r.Fault == nil || *r.Fault != *want[idx].f || r.Fault.Status != playtest.Detected {
		t.Fatalf("saved stairs %+v %+v, want %+v %+v", r.Case, r.Fault, wantStairs, want[idx].f)
	}
	// Every valid stairs mutation precedes its stairs-run and breaks it, so
	// the weakened route is the finale: its seized wheel moved after the
	// hold has turned the wheel, where it cannot break "wheel". Refused.
	finale := compactFile(t, filepath.Join(corpus, "finale.json"))
	late := bytes.Replace(finale, []byte(`"step":2,`), []byte(`"step":3,`), 1)
	if bytes.Equal(late, finale) {
		t.Fatal("finale mutation changed")
	}
	resp = c.Call(agent.MethodTestSave, map[string]any{"name": "finale-late", "scenario": json.RawMessage(late)})
	if agenthost.Code(resp) != "invalid" || !strings.Contains(resp.Error.Message, "must fail under its mutation") || !strings.Contains(resp.Error.Message, "route still passed under the fault") {
		t.Fatalf("late fault: %+v", resp)
	}
	t.Logf("late fault refused: %s", resp.Error.Message)
	if _, err := os.Stat(filepath.Join(corpus, "finale-late.json")); err == nil {
		t.Fatal("a refused scenario was written")
	}
}

func compactFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := json.Compact(&out, b); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

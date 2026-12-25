//go:build agentapi

package main

// The M5 exit gate's agent loop for room 7 (blueprint §16.8), recorded end
// to end against the live editor: an agent with edit:depot.scene forks a
// workspace from the empty depot, reads the guide and the schema, builds
// the depot's shell, bays and lights in one cmd.batch, describes and
// captures it, runs refgame.r7.walk120 in its workspace, saves that check
// with test.save once it passes and its mutation fails, and merges the
// workspace as one attributed batch. The human then presses Ctrl+Z in the
// editor window, which takes back the human's own edit and leaves the
// agent's batch; history.undo with the batch's revision removes it.
//
// Each call is written to a transcript, compared with
// testdata/agent_loop_room7.jsonl; -update-agent-loop rewrites it. With
// AGENT_LOOP_OUT set, the transcript and the capture are also written
// there. The human's keys go through the X server (XTEST), as a person's
// would, so the test needs Xvfb, python3 and libXtst.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
)

var updateAgentLoop = flag.Bool("update-agent-loop", false, "rewrite testdata/agent_loop_room7.jsonl from this run")

const loopToken = "depot-token-0123456789abcdef"

// loopStep is one call of the loop as the transcript records it: the
// method, its world, the outcome code and the facts the gate rests on.
// Nothing that differs between runs (times, hashes of random IDs) is
// recorded.
type loopStep struct {
	Step   string         `json:"step"`
	Method string         `json:"method"`
	World  string         `json:"world,omitempty"`
	Code   string         `json:"code"`
	Facts  map[string]any `json:"facts,omitempty"`
}

type loopRecorder struct {
	t     *testing.T
	c     *agenthost.Conn
	steps []loopStep
}

// call makes one call, decodes its result into out and records it.
func (r *loopRecorder) call(step, method string, params any, out any, facts func() map[string]any) agent.Response {
	r.t.Helper()
	resp := r.c.Call(method, params)
	code := "ok"
	if resp.Error != nil {
		code = agenthost.Code(resp)
	} else if out != nil {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			r.t.Fatalf("%s: %v", step, err)
		}
	}
	s := loopStep{Step: step, Method: method, Code: code}
	if b, err := json.Marshal(params); err == nil {
		var p struct{ World string }
		_ = json.Unmarshal(b, &p)
		s.World = p.World
	}
	if facts != nil && resp.Error == nil {
		s.Facts = facts()
	}
	r.steps = append(r.steps, s)
	r.t.Logf("%-28s %-18s %-14s %s %v", step, method, s.World, code, s.Facts)
	return resp
}

// must is call for a call that has to succeed.
func (r *loopRecorder) must(step, method string, params any, out any, facts func() map[string]any) {
	r.t.Helper()
	if resp := r.call(step, method, params, out, facts); resp.Error != nil {
		r.t.Fatalf("%s: %s: %+v", step, method, resp.Error)
	}
}

// human records a step the human takes in the editor window.
func (r *loopRecorder) human(step, keys string, facts map[string]any) {
	r.steps = append(r.steps, loopStep{Step: step, Method: "keys " + keys, Code: "ok", Facts: facts})
	r.t.Logf("%-28s keys %s %v", step, keys, facts)
}

// loopEditor is a live editor on its own Xvfb display.
type loopEditor struct {
	root, socket, display string
	out                   bytes.Buffer
}

// startLoopEditor runs the agentapi editor on a copy of the project whose
// depot is empty, with the scenario corpus minus walk120, which the agent
// is to save.
func startLoopEditor(t *testing.T) *loopEditor {
	t.Helper()
	agenthost.Available(t)
	if testing.Short() {
		t.Skip("builds and runs the editor; -short skips it")
	}
	xvfb, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("needs Xvfb for an isolated display")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("needs python3 to press the human's keys through XTEST")
	}
	if out, err := exec.Command("python3", "-I", "-c", "import ctypes; ctypes.CDLL('libXtst.so.6'); ctypes.CDLL('libX11.so.6')").CombinedOutput(); err != nil {
		t.Skipf("needs libX11 and libXtst: %s", out)
	}
	e := &loopEditor{root: t.TempDir()}
	copyWindowProject(t, e.root)
	if err := os.WriteFile(filepath.Join(e.root, "depot.scene"), []byte("{\"schema_version\":1,\"entities\":[]}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The rooms' block mesh and materials, so captures draw the depot.
	if err := os.CopyFS(filepath.Join(e.root, "assets", "rooms"), os.DirFS(filepath.Join("..", "..", "assets", "rooms"))); err != nil {
		t.Fatal(err)
	}
	corpus := filepath.Join(e.root, "testdata", "scenarios", "refgame")
	if err := os.MkdirAll(corpus, 0o755); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "scenarios", "refgame", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("scenario corpus: %v", err)
	}
	for _, f := range files {
		if filepath.Base(f) == "walk120.json" {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(corpus, filepath.Base(f)), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Xvfb picks a free display and writes its number on fd 3.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	x := exec.Command(xvfb, "-displayfd", "3", "-screen", "0", "1440x900x24", "-nolisten", "tcp")
	x.ExtraFiles = []*os.File{w}
	x.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := x.Start(); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	t.Cleanup(func() { _ = syscall.Kill(-x.Process.Pid, syscall.SIGKILL); _ = x.Wait() })
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		t.Fatalf("Xvfb display: %v", err)
	}
	e.display = ":" + strings.TrimSpace(line)

	bin := filepath.Join(t.TempDir(), "editor")
	agenthost.Build(t, bin, ".", "agentapi")
	dir := agenthost.SocketDir(t)
	e.socket = filepath.Join(dir, "agent.sock")
	tokens := filepath.Join(dir, "tokens.json")
	agenthost.WriteTokens(t, tokens, agenthost.TokenEntry{AgentID: "depot-agent", Token: loopToken,
		Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.ScopeCapture, agent.ScopeFiles, agent.EditScope("depot.scene")}})
	cmd := exec.Command(bin, "-project", e.root, "-scene", "waterworks.scene",
		"-agent-socket", e.socket, "-token-file", tokens, "-agent-audit", filepath.Join(dir, "audit.log"))
	cmd.Env = append(os.Environ(), "DISPLAY="+e.display, "WAYLAND_DISPLAY=")
	cmd.Stdout, cmd.Stderr = &e.out, &e.out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-exited:
		case <-time.After(30 * time.Second):
			t.Errorf("the editor did not exit\n%s", e.out.String())
		}
	})
	agenthost.WaitSocket(t, e.socket, exited, &e.out, 2*time.Minute)
	return e
}

// press sends key chords ("Right", "Control_L+z") to the editor's window
// through XTEST, with the pointer over the viewport.
func (e *loopEditor) press(t *testing.T, chords ...string) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("testdata", "xtest_keys.py"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", append([]string{"-I", script}, chords...)...)
	cmd.Env = append(os.Environ(), "DISPLAY="+e.display)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("keys %v: %v\n%s", chords, err, out)
	}
	time.Sleep(300 * time.Millisecond) // a few editor frames
}

// depotBatch is the agent's batch: room 7's shell and bays as the
// project builds them (game/rooms/room7.batch.json), each spawn with a
// UUID the agent names, plus the depot's desk spots and ceiling lights.
func depotBatch(t *testing.T) []agent.BatchCommand {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "game", "rooms", "room7.batch.json"))
	if err != nil {
		t.Fatal(err)
	}
	var b agent.BatchParams
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	for i := range b.Commands {
		b.Commands[i].Entity = uuid.MustParse(fmt.Sprintf("00000007-0000-7000-8000-%012x", i+1))
	}
	light := func(n int, name string, pos [3]float32, rot [4]float32, values string) agent.BatchCommand {
		return agent.BatchCommand{Op: agent.OpSpawn, Entity: uuid.MustParse(fmt.Sprintf("00000007-0000-7000-8001-%012x", n)), Name: name,
			Components: map[string]map[string]json.RawMessage{
				"world.transform": {"position": raw(t, pos), "rotation": raw(t, rot), "scale": raw(t, [3]float32{1, 1, 1})},
				"gfx.light":       fields(t, values),
			}}
	}
	down := [4]float32{-0.70710677, 0, 0, 0.70710677} // -Z forward turned to -Y
	b.Commands = append(b.Commands,
		light(1, "desk spot west", [3]float32{8.5, 1.2, -64.5}, down, `{"type":1,"color":[1,0.86,0.66],"intensity":60,"range":9,"inner":0.35,"outer":0.6,"shadows":true}`),
		light(2, "desk spot east", [3]float32{11.5, 1.2, -64.5}, down, `{"type":1,"color":[1,0.86,0.66],"intensity":60,"range":9,"inner":0.35,"outer":0.6,"shadows":true}`))
	for i := range 8 {
		x, z := float32(2+16*(i%2)), float32(-50-4*(i/2))
		b.Commands = append(b.Commands, light(3+i, fmt.Sprintf("ceiling light %d", i), [3]float32{x, 1.2, z}, [4]float32{0, 0, 0, 1},
			`{"type":0,"color":[0.85,0.9,1],"intensity":18,"range":8}`))
	}
	return b.Commands
}

func raw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fields(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// TestEditorAgentLoopRoom7 runs and records the §16.8 agent loop for room
// 7 in the live editor.
func TestEditorAgentLoopRoom7(t *testing.T) {
	e := startLoopEditor(t)
	c := agenthost.Dial(t, e.socket)
	r := &loopRecorder{t: t, c: c}
	const level, depot, ws = "edit:waterworks.scene", "edit:depot.scene", "ws:depot"

	var open agent.OpenResult
	r.must("open a session", agent.MethodSessionOpen, agent.OpenParams{AgentID: "depot-agent", Token: loopToken, APIVersion: agent.APIVersion}, &open,
		func() map[string]any { return map[string]any{"scopes": open.Scopes} })
	var guide agent.GuideResult
	r.must("read the guide", agent.MethodHelpGuide, map[string]any{}, &guide, func() map[string]any {
		return map[string]any{"workspace_tests": strings.Contains(guide.Text, `test.run with world "ws:<id>"`)}
	})
	var schema agent.SchemaResult
	r.must("read the components", agent.MethodSchemaComponents, map[string]any{}, &schema, func() map[string]any {
		s := string(schema.Schema)
		return map[string]any{"gfx.light": strings.Contains(s, `"gfx.light"`), "gfx.mesh_instance": strings.Contains(s, `"gfx.mesh_instance"`)}
	})
	var worlds agent.WorldListResult
	r.must("find the depot document", agent.MethodWorldList, map[string]any{}, &worlds, func() map[string]any {
		var names []string
		for _, w := range worlds.Worlds {
			if strings.HasPrefix(w.World, "edit:") {
				names = append(names, w.World)
			}
		}
		slices.Sort(names)
		return map[string]any{"documents": names}
	})
	var levelBefore agent.WorldInfo
	for _, w := range worlds.Worlds {
		if w.World == level {
			levelBefore = w
		}
	}
	var fork agent.WorldResult
	r.must("fork a workspace", agent.MethodWorkspaceFork, agent.ForkParams{World: depot, Workspace: ws}, &fork,
		func() map[string]any { return map[string]any{"entities": fork.World.Entities} })

	// The empty workspace from the door: only the clear colour.
	cam := &agent.Camera{Eye: [3]float32{6, -2.6, -47.6}, Target: [3]float32{10, -3.4, -64}, FovY: 1.1}
	params := agent.ViewportParams{World: ws, Camera: cam, Width: 320, Height: 180, Settle: true, WithIDs: true}
	first := settledCapture(t, c, params)
	img, err := png.Decode(bytes.NewReader(first.PNG))
	if err != nil {
		t.Fatal(err)
	}
	empty := img.At(160, 90)

	commands := depotBatch(t)
	var batch agent.BatchResult
	r.must("build the depot", agent.MethodCmdBatch, agent.BatchParams{World: ws, Label: "build room 7: the tender depot",
		IdempotencyKey: "room7-loop-1", Commands: commands}, &batch,
		func() map[string]any { return map[string]any{"applied": batch.Applied, "spawned": batch.Spawned} })

	var desc agent.DescribeResult
	r.must("describe the view", agent.MethodViewportDescribe, agent.ViewportParams{World: ws, Camera: cam, Width: 320, Height: 180}, &desc,
		func() map[string]any { return map[string]any{"boxes": len(desc.Visible) > 20} })
	var capture agent.CaptureResult
	capture = settledCapture(t, c, params)
	r.must("capture with probes", agent.MethodViewportCapture, params, &capture,
		func() map[string]any {
			img, err := png.Decode(bytes.NewReader(capture.PNG))
			if err != nil {
				t.Fatal(err)
			}
			if dir := os.Getenv("AGENT_LOOP_OUT"); dir != "" {
				if err := os.WriteFile(filepath.Join(dir, "room7-workspace.png"), capture.PNG, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			return map[string]any{"settled": capture.Settled, "pending_loads": capture.PendingLoads,
				"probes": depotProbes(img, empty), "boxes": len(capture.Boxes) > 20}
		})

	walk, err := os.ReadFile(filepath.Join("..", "..", "testdata", "scenarios", "refgame", "walk120.json"))
	if err != nil {
		t.Fatal(err)
	}
	type runOut struct {
		World   string
		Results []struct {
			Case struct {
				Failure string
				Tick    uint64
			}
			Fault  *struct{ Status string }
			Passed bool
		}
	}
	runFacts := func(out *runOut) func() map[string]any {
		return func() map[string]any {
			res := out.Results[0]
			f := map[string]any{"passed": res.Passed, "failed": res.Case.Failure != ""}
			if res.Fault != nil {
				f["mutation"] = res.Fault.Status
			}
			return f
		}
	}
	var before runOut
	r.must("walk120 on the saved depot", agent.MethodTestRun, map[string]any{"scenario": json.RawMessage(walk), "name": "refgame.r7.walk120"}, &before, runFacts(&before))
	var inWS runOut
	r.must("walk120 in the workspace", agent.MethodTestRun, map[string]any{"scenario": json.RawMessage(walk), "name": "refgame.r7.walk120",
		"world": ws, "check_fault": true}, &inWS, runFacts(&inWS))
	if before.Results[0].Passed || !inWS.Results[0].Passed {
		t.Fatalf("walk120: %+v on the empty depot, %+v in the workspace", before.Results, inWS.Results)
	}
	var saved struct{ Saved string }
	r.must("save walk120", agent.MethodTestSave, map[string]any{"name": "walk120", "scenario": json.RawMessage(walk), "world": ws}, &saved,
		func() map[string]any {
			// The request carries the scenario compacted; the saved file
			// holds the same JSON as the repository's walk120.json.
			got, err := os.ReadFile(filepath.Join(e.root, "testdata", "scenarios", "refgame", saved.Saved))
			var a, b bytes.Buffer
			same := err == nil && json.Compact(&a, got) == nil && json.Compact(&b, walk) == nil && bytes.Equal(a.Bytes(), b.Bytes())
			return map[string]any{"saved": saved.Saved, "same_as_repository": same}
		})

	// The human nudges the selected entity of the level, then the agent
	// merges.
	e.press(t, "Right")
	var nudged agent.WorldResult
	r.must("the human's edit is in", agent.MethodWorldList, map[string]any{}, &worlds, func() map[string]any {
		for _, w := range worlds.Worlds {
			if w.World == level {
				nudged.World = w
			}
		}
		return map[string]any{"level_changed": nudged.World.Revision > levelBefore.Revision}
	})
	r.human("the human nudges", "Right", map[string]any{"level_revision_up": nudged.World.Revision > levelBefore.Revision})

	var merge agent.MergeResult
	r.must("merge the workspace", agent.MethodWorkspaceMerge, agent.MergeParams{World: ws, Label: "room 7: the tender depot", IdempotencyKey: "room7-loop-merge"}, &merge,
		func() map[string]any {
			return map[string]any{"applied": merge.Applied, "conflicts": len(merge.Conflicts)}
		})
	count := func(step string) int {
		var tree agent.TreeResult
		r.must(step, agent.MethodWorldTree, agent.TreeParams{World: depot, Limit: 1}, &tree,
			func() map[string]any { return map[string]any{"entities": tree.Total} })
		return tree.Total
	}
	merged := count("the depot after the merge")
	if merged != len(commands) {
		t.Fatalf("merged %d entities, sent %d", merged, len(commands))
	}

	// Ctrl+Z in the editor takes back the human's nudge, not the agent's
	// batch.
	e.press(t, "Control_L+z")
	r.human("the human presses Ctrl+Z", "Control_L+z", nil)
	afterUndo := count("the depot after Ctrl+Z")
	var levelNow agent.WorldListResult
	r.must("the level after Ctrl+Z", agent.MethodWorldList, map[string]any{}, &levelNow, func() map[string]any {
		var rev uint64
		for _, w := range levelNow.Worlds {
			if w.World == level {
				rev = w.Revision
			}
		}
		return map[string]any{"level_changed_again": rev > nudged.World.Revision}
	})
	if afterUndo != merged {
		t.Fatalf("Ctrl+Z took back the agent's batch: %d entities, was %d\n%s", afterUndo, merged, e.out.String())
	}

	var undo agent.HistoryResult
	r.must("history.undo the merge", agent.MethodHistoryUndo, agent.HistoryUndoParams{World: depot, Revision: merge.Revision}, &undo,
		func() map[string]any {
			return map[string]any{"reverted": undo.Reverted, "conflicts": len(undo.Conflicts)}
		})
	if n := count("the depot after history.undo"); n != 0 {
		t.Fatalf("history.undo left %d entities", n)
	}
	if os.Getenv("AGENT_LOOP_DEBUG") != "" {
		t.Logf("editor output:\n%s", e.out.String())
	}
	r.compare(t)
}

// depotProbes reads the 320 x 180 capture from the door: the floor in
// front of the Keeper, the end of the aisle and the ceiling must each show
// lit geometry, not the empty workspace's clear colour or black, and the
// frame must hold more than a flat fill.
func depotProbes(img image.Image, clear color.Color) map[string]bool {
	cr, cg, cb, _ := clear.RGBA()
	geometry := func(x, y int) bool {
		r, g, b, _ := img.At(x, y).RGBA()
		return r+g+b > 3*0x0800 && (r != cr || g != cg || b != cb)
	}
	colours := map[color.Color]bool{}
	for y := 0; y < 180; y += 3 {
		for x := 0; x < 320; x += 3 {
			colours[img.At(x, y)] = true
		}
	}
	return map[string]bool{"floor": geometry(160, 170), "aisle_end": geometry(175, 95), "ceiling": geometry(160, 8),
		"detailed": len(colours) > 200}
}

// settledCapture captures until the view has settled and every mesh has
// loaded, as an agent polls.
func settledCapture(t *testing.T, c *agenthost.Conn, params agent.ViewportParams) agent.CaptureResult {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Minute); ; {
		var res agent.CaptureResult
		if resp := c.Call(agent.MethodViewportCapture, params); resp.Error == nil {
			if err := json.Unmarshal(resp.Result, &res); err != nil {
				t.Fatal(err)
			}
			if res.Settled && res.PendingLoads == 0 {
				return res
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the capture never settled: %d loads pending", res.PendingLoads)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// compare checks the transcript against testdata/agent_loop_room7.jsonl,
// or rewrites it.
func (r *loopRecorder) compare(t *testing.T) {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, s := range r.steps {
		if err := enc.Encode(s); err != nil {
			t.Fatal(err)
		}
	}
	if dir := os.Getenv("AGENT_LOOP_OUT"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "agent_loop_room7.jsonl"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join("testdata", "agent_loop_room7.jsonl")
	if *updateAgentLoop {
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update-agent-loop to record it)", err)
	}
	if !bytes.Equal(want, buf.Bytes()) {
		t.Fatalf("the loop differs from %s:\n%s", path, buf.String())
	}
}

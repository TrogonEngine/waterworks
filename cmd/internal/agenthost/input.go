//go:build agentapi

package agenthost

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/agent"
)

// InputRun drives one workspace through batches, injected input and
// steps on its own builder session, and returns the state hash after
// every step. pause runs after each injection, before the step meant to
// apply it: on a host whose clock runs free (the editor) the App ticks
// meanwhile, and the input must still land on the workspace's own step.
// It also checks that a restore replays the same hashes, input included.
func InputRun(t testing.TB, socket string, pause time.Duration) []string {
	t.Helper()
	c := Dial(t, socket)
	defer c.Close()
	c.Open("builder", Token)
	const w = "ws:input"
	c.OK(agent.MethodWorldCreate, agent.CreateWorldParams{World: w, Seed: 11}, nil)
	var cmds []agent.BatchCommand
	for _, m := range Room() {
		b, _ := json.Marshal(m)
		var bc agent.BatchCommand
		if err := json.Unmarshal(b, &bc); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, bc)
	}
	c.OK(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: cmds}, nil)
	var hashes []string
	step := func(n int) agent.SimResult {
		var r agent.SimResult
		c.OK(agent.MethodSimStep, agent.StepParams{World: w, Ticks: n}, &r)
		hashes = append(hashes, r.StateHash)
		return r
	}
	inject := func(evs ...agent.InputEvent) {
		c.OK(agent.MethodSimInjectInput, agent.InjectParams{World: w, Events: evs}, nil)
		time.Sleep(pause)
	}
	keys := []uint16{0x04, 0x1A, 0x16, 0x07}
	press := func(i int) {
		inject(agent.InputEvent{Kind: "press", Device: "keyboard", Code: keys[i]},
			agent.InputEvent{Kind: "motion", Device: "mouse", X: float32(i) + 0.5})
		step(1)
		inject(agent.InputEvent{Kind: "release", Device: "keyboard", Code: keys[i]},
			agent.InputEvent{Kind: "press", Device: "keyboard", Code: 0x2C}) // held through the next step
		step(7)
	}
	step(3)
	press(0)
	press(1)
	var snap agent.SimResult
	c.OK(agent.MethodSimSnapshot, agent.SnapshotParams{World: w}, &snap)
	mark := len(hashes)
	press(2)
	press(3)
	end := hashes[mark:]
	var back agent.SimResult
	c.OK(agent.MethodSimRestore, agent.RestoreParams{World: w, Snapshot: snap.Snapshot}, &back)
	if back.StateHash != snap.StateHash || back.Tick != snap.Tick {
		t.Errorf("restore gave tick %d hash %s, the snapshot %d %s", back.Tick, back.StateHash, snap.Tick, snap.StateHash)
	}
	hashes = hashes[:mark]
	press(2)
	press(3)
	for i := range end {
		if hashes[mark+i] != end[i] {
			t.Errorf("after the restore, step %d hashed %s, before it %s", mark+i, hashes[mark+i], end[i])
		}
	}
	// The same run without the input: the same hash until the first
	// injected step, a different one from there, so the input counts.
	c.OK(agent.MethodWorldDestroy, agent.WorldParams{World: w}, nil)
	const q = "ws:quiet"
	c.OK(agent.MethodWorldCreate, agent.CreateWorldParams{World: q, Seed: 11}, nil)
	c.OK(agent.MethodCmdBatch, agent.BatchParams{World: q, Commands: cmds}, nil)
	var r0, r1 agent.SimResult
	c.OK(agent.MethodSimStep, agent.StepParams{World: q, Ticks: 3}, &r0)
	c.OK(agent.MethodSimStep, agent.StepParams{World: q, Ticks: 1}, &r1)
	c.OK(agent.MethodWorldDestroy, agent.WorldParams{World: q}, nil)
	if r0.StateHash != hashes[0] || r1.StateHash == hashes[1] {
		t.Errorf("without input: %s then %s; with it %s then %s", r0.StateHash, r1.StateHash, hashes[0], hashes[1])
	}
	for i := 1; i < len(hashes); i++ {
		if hashes[i] == hashes[i-1] {
			t.Errorf("steps %d and %d hash alike: the hash does not see the run", i-1, i)
		}
	}
	return hashes
}

// Headless is a running cmd/headless agent host on the null backend.
type Headless struct {
	Socket string
	out    bytes.Buffer
}

// StartHeadless builds cmd/headless with the agentapi tag from dir (the
// waterworks module root, relative to the test) and starts it, serving
// the builder token.
func StartHeadless(t testing.TB, moduleRoot string) *Headless {
	t.Helper()
	dir := SocketDir(t)
	bin := filepath.Join(dir, "headless")
	Build(t, bin, "./"+filepath.ToSlash(filepath.Join(moduleRoot, "cmd", "headless")), "agentapi")
	h := &Headless{Socket: filepath.Join(dir, "agent.sock")}
	tokens := filepath.Join(dir, "tokens.json")
	WriteTokens(t, tokens, TokenEntry{AgentID: "builder", Token: Token, Scopes: BuilderScopes})
	cmd := exec.Command(bin, "-backend", "null", "-agent-socket", h.Socket, "-token-file", tokens)
	cmd.Stdout, cmd.Stderr = &h.out, &h.out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	tasks := core.NewTaskGroup(t.Context(), "agenthost", nil)
	if err := tasks.Go("wait", func(context.Context) error {
		defer close(exited)
		exited <- cmd.Wait()
		return nil
	}); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = tasks.Shutdown(0)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
			<-exited
			t.Errorf("headless did not exit on SIGTERM\n%s", h.out.String())
		}
		if err := tasks.Shutdown(0); err != nil {
			t.Error(err)
		}
	})
	WaitSocket(t, h.Socket, exited, &h.out, time.Minute)
	return h
}

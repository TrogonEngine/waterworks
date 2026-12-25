//go:build agentapi

package main

// sim.farm through the shipped agent host (M5.5): the headless binary
// runs one scenario over many seeds in worker processes that are itself
// again (-farm-worker), and each seed's case is the one the Go runner
// reports in process for that seed.

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/rooms"
)

func TestFarmThroughAPI(t *testing.T) {
	agenthost.Available(t)
	if testing.Short() {
		t.Skip("builds the host and runs a farm")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := agenthost.SocketDir(t)
	bin := filepath.Join(t.TempDir(), "headless")
	agenthost.Build(t, bin, ".", "agentapi")
	socket, tokens := filepath.Join(dir, "agent.sock"), filepath.Join(dir, "tokens.json")
	agenthost.WriteTokens(t, tokens, agenthost.TokenEntry{AgentID: "tester", Token: agenthost.Token, Scopes: []agent.Scope{agent.ScopeRead}})
	var out bytes.Buffer
	cmd := exec.Command(bin, "-backend", "null", "-agent-socket", socket, "-token-file", tokens, "-scenario-root", root, "-farm", "4")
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
	if open := c.Open("tester", agenthost.Token); open.Limits.MaxFarmSeeds != 1024 {
		t.Fatalf("advertised max_farm_seeds %d", open.Limits.MaxFarmSeeds)
	}

	type result struct {
		Results []struct {
			Seed    uint64        `json:"seed"`
			Case    playtest.Case `json:"case"`
			Passed  bool          `json:"passed"`
			Crashed bool          `json:"crashed"`
		} `json:"results"`
		ElapsedMS int64 `json:"elapsed_ms"`
		Workers   int   `json:"workers"`
		Started   int   `json:"started"`
		Truncated bool  `json:"truncated"`
	}
	seeds := []uint64{1, 2, 3, 42, 5, 6, 7, 8, 1 << 33, 10}
	var got result
	c.OK(agent.MethodSimFarm, map[string]any{"name": "slice", "seeds": seeds}, &got)
	if got.Workers != 4 || got.Started != 4 || got.Truncated || len(got.Results) != len(seeds) {
		t.Fatalf("farm %d workers, truncated %v, %d results", got.Workers, got.Truncated, len(got.Results))
	}
	data, err := os.ReadFile(filepath.Join(root, "testdata", "scenarios", "refgame", "slice.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := playtest.NewHost(root, rooms.Sources)
	for i, r := range got.Results {
		want, err := h.RunSeed(context.Background(), "slice", data, seeds[i])
		if err != nil {
			t.Fatal(err)
		}
		if r.Seed != seeds[i] || r.Case != want || !r.Passed || r.Crashed {
			t.Errorf("seed %d: API %+v, in process %+v", seeds[i], r, want)
		}
	}
	t.Logf("%d seeds on %d workers in %d ms", len(seeds), got.Workers, got.ElapsedMS)

	// Inline, on fewer workers: one kept from the first call.
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil {
		t.Fatal(err)
	}
	got = result{}
	c.OK(agent.MethodSimFarm, map[string]any{"name": "slice", "scenario": json.RawMessage(compact.Bytes()), "seeds": seeds[:2], "workers": 1}, &got)
	if got.Workers != 1 || got.Started != 0 || len(got.Results) != 2 || !got.Results[1].Passed {
		t.Fatalf("inline farm %+v", got)
	}
	t.Logf("second call: %d seeds on a kept worker in %d ms", len(got.Results), got.ElapsedMS)
	// Each seed is charged the scenario's ticks (729 for the slice): 600
	// seeds are past the session's burst of simulation ticks, refused
	// before any worker starts.
	if resp := c.Call(agent.MethodSimFarm, map[string]any{"name": "slice", "seeds": make([]uint64, 600)}); agenthost.Code(resp) != "quota" {
		t.Fatalf("600 seeds: %+v", resp)
	} else {
		t.Logf("600 seeds: %s", resp.Error.Message)
	}
	// Past the advertised cap.
	if resp := c.Call(agent.MethodSimFarm, map[string]any{"name": "slice", "seeds": make([]uint64, 1025)}); agenthost.Code(resp) != "quota" {
		t.Fatalf("1025 seeds: %+v", resp)
	}
}

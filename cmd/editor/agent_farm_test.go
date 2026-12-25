//go:build agentapi

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
)

// TestEditorFarm runs one scenario over several seeds through the live
// editor, within the call and as a job. Each seed's case is the one the
// project gives in this process.
func TestEditorFarm(t *testing.T) {
	h := startEditorHost(t)
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "scenarios", "refgame", "slice.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.root, "testdata", "scenarios", "refgame", "slice.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	c := agenthost.Dial(t, h.socket)
	c.Open("builder", agenthost.Token)
	type report struct {
		Results []struct {
			Seed   uint64        `json:"seed"`
			Case   playtest.Case `json:"case"`
			Passed bool          `json:"passed"`
		} `json:"results"`
		Workers, Started int
	}
	var direct report
	c.OK(agent.MethodSimFarm, map[string]any{"name": "slice", "seeds": []uint64{1, 42}, "workers": 2}, &direct)
	if len(direct.Results) != 2 || direct.Workers != 2 {
		t.Fatalf("sim.farm: %+v", direct)
	}
	p := playtest.NewProject(h.root, "waterworks.scene")
	want, _, err := p.Run(t.Context(), "slice", data, false)
	if err != nil || direct.Results[1].Case != want {
		t.Errorf("seed 42: %+v, want %+v (%v)", direct.Results[1], want, err)
	}
	for _, r := range direct.Results {
		if !r.Passed {
			t.Errorf("seed %d: %s", r.Seed, r.Case.Failure)
		}
	}

	var job agent.JobResult
	c.OK(agent.MethodSimFarm, map[string]any{"name": "slice", "seeds": []uint64{1, 42}, "workers": 2, "job": true}, &job)
	for end := time.Now().Add(time.Minute); (job.Job.State == "" || job.Job.State == agent.JobRunning) && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		c.OK(agent.MethodJobStatus, map[string]any{"job": job.Job.ID}, &job)
	}
	var later report
	if err := json.Unmarshal(job.Result, &later); err != nil {
		t.Fatalf("%v: %+v", err, job)
	}
	if later.Started != 0 || len(later.Results) != 2 || later.Results[1].Case != want {
		t.Errorf("as a job: %+v", later)
	}
}

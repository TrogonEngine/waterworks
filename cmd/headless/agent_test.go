//go:build agentapi

package main

// The agent API host end to end, as shipped: headless built with -tags
// agentapi runs as its own process serving the API on a Unix socket, and
// cmd/mcp-bridge, built and run as a second process, speaks MCP to the
// test over its stdio. A raw socket client opens a session directly; the
// bridge builds a room with one cmd.batch, captures it, and simulates a
// workspace.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
)

const hostToken = agenthost.Token

// hostProcs are the two processes of one end-to-end run.
type hostProcs struct {
	dir, socket, tokens string
	headless            *exec.Cmd
	out                 bytes.Buffer
}

// buildHostBinaries builds headless with the agentapi tag and the bridge.
func buildHostBinaries(t *testing.T, dir string) (headless, bridge string) {
	t.Helper()
	headless = filepath.Join(dir, "headless")
	agenthost.Build(t, headless, ".", "agentapi")
	return headless, agenthost.BuildBridge(t, dir)
}

// startHost runs the headless binary as an agent API host on backend.
func startHost(t *testing.T, bin, backend string, flags ...string) *hostProcs {
	t.Helper()
	dir := agenthost.SocketDir(t)
	h := &hostProcs{dir: dir, socket: filepath.Join(dir, "agent.sock"), tokens: filepath.Join(dir, "tokens.json")}
	agenthost.WriteTokens(t, h.tokens, agenthost.TokenEntry{AgentID: "builder", Token: hostToken, Scopes: agenthost.BuilderScopes})
	h.headless = exec.Command(bin, "-backend", backend, "-agent-socket", h.socket, "-token-file", h.tokens,
		"-agent-audit", filepath.Join(dir, "audit.log"))
	h.headless.Args = append(h.headless.Args, flags...)
	h.headless.Stdout, h.headless.Stderr = &h.out, &h.out
	if err := h.headless.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- h.headless.Wait() }()
	startupFailed := false
	t.Cleanup(func() {
		if startupFailed {
			return // The startup check already waited for this process.
		}
		_ = h.headless.Process.Signal(syscall.SIGTERM)
		select {
		case err := <-exited:
			if err != nil {
				t.Errorf("headless exit: %v\n%s", err, h.out.String())
			}
		case <-time.After(30 * time.Second):
			_ = h.headless.Process.Kill()
			t.Errorf("headless did not exit on SIGTERM\n%s", h.out.String())
		}
	})
	defer func() {
		if t.Failed() { // WaitSocket gave up; the cleanup has nothing to wait for
			startupFailed = true
			_ = h.headless.Process.Kill()
		}
	}()
	agenthost.WaitSocket(t, h.socket, exited, &h.out, time.Minute)
	return h
}

func checkHostAvailable(t *testing.T) { agenthost.Available(t) }

// TestAgentHostEndToEnd runs the host on the null backend: the capture is
// blank, but every step runs through the real processes.
func TestAgentHostEndToEnd(t *testing.T) {
	checkHostAvailable(t)
	headless, bridge := buildHostBinaries(t, t.TempDir())
	h := startHost(t, headless, "null")
	open := agenthost.OpenSessionRaw(t, h.socket)
	if open.APIVersion != agent.APIVersion || open.Session == 0 || !strings.Contains(fmt.Sprint(open.Scopes), "edit:room1") {
		t.Errorf("session.open: %+v", open)
	}
	m := agenthost.StartBridge(t, bridge, h.socket, "builder", h.tokens)
	agenthost.Session(t, m)

	// The host's records reach logs.tail; a session.open refused with the
	// real token, logged at warn, never shows it (§15.9).
	if resp := agenthost.CallRaw(t, h.socket, agent.MethodSessionOpen, agent.OpenParams{AgentID: "intruder", Token: hostToken}); resp.Error == nil {
		t.Fatal("session.open of an unknown agent succeeded")
	}
	tail := m.Call("logs", "tail", map[string]any{"level": "warn"}, nil)
	text := tail[len(tail)-1].Text
	var logs agent.LogsResult
	if err := json.Unmarshal([]byte(text), &logs); err != nil {
		t.Fatal(err)
	}
	refused := false
	for _, r := range logs.Records {
		refused = refused || r.Message.Text == "agentapi: call failed" && strings.Contains(r.Attrs.Text, "method=session.open")
	}
	if strings.Contains(text, hostToken) || !refused {
		t.Errorf("logs.tail: %s", text)
	}

	audit, err := os.ReadFile(filepath.Join(h.dir, "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{agent.MethodSessionOpen, agent.MethodCmdBatch, agent.MethodViewportCapture, agent.MethodSimStep} {
		if !bytes.Contains(audit, []byte(strconv.Quote(method))) {
			t.Errorf("the audit log has no %s call", method)
		}
	}
	if bytes.Contains(audit, []byte(hostToken)) {
		t.Error("the audit log holds the token")
	}
}

// TestAgentHostEndToEndSoftware runs the same session on the software
// renderer, where the capture shows the room the batch built.
func TestAgentHostEndToEndSoftware(t *testing.T) {
	checkHostAvailable(t)
	if testing.Short() || raceDetector {
		t.Skip("software rendering is slow; -short and -race skip it")
	}
	headless, bridge := buildHostBinaries(t, t.TempDir())
	h := startHost(t, headless, "software")
	m := agenthost.StartBridge(t, bridge, h.socket, "builder", h.tokens)
	before, after := agenthost.Session(t, m)
	changed := agenthost.Changed(before, after)
	if total := len(after.Pix) / 4; changed < total/10 {
		t.Errorf("the room changed %d of %d pixels; want at least 10%%", changed, total)
	}
	// The camera looks at (0, 1, 0), inside the ball: the centre is red.
	if p := after.NRGBAAt(80, 45); p.R < 40 || int(p.R)*10 < int(p.G)*13 || int(p.R)*10 < int(p.B)*13 {
		t.Errorf("the centre pixel is %v, not the red ball", p)
	}
	// Repeated settled captures of this static room should keep the same
	// lighting across the sphere, the floor and the wall.
	for i := range 2 {
		repeat := m.CaptureSettled("edit:room1", 160, 90)
		if changed := agenthost.Changed(after, repeat); changed != 0 {
			t.Errorf("static room capture %d changed %d pixels by more than 30 RGB levels", i+2, changed)
		}
	}

	// Repeat the same camera and room through the agent API with FXAA.
	// This bypasses the command's standalone PNG output path.
	filtered := startHost(t, headless, "software", "-aa=fxaa")
	m2 := agenthost.StartBridge(t, bridge, filtered.socket, "builder", filtered.tokens)
	_, aa := agenthost.Session(t, m2)
	diff := agenthost.Changed(after, aa)
	// Even the centre has a lighting gradient. Allow up to three levels
	// of subpixel colour variation there.
	center := after.PixOffset(80, 45)
	for i := center; i < center+3; i++ {
		delta := int(after.Pix[i]) - int(aa.Pix[i])
		if delta < -3 || delta > 3 {
			t.Fatalf("ball centre changed from %v to %v", after.NRGBAAt(80, 45), aa.NRGBAAt(80, 45))
		}
	}
	t.Logf("FXAA changed %d of %d pixels by more than 30 RGB levels", diff, len(aa.Pix)/4)
	if diff == 0 || diff >= len(aa.Pix)/4/10 {
		t.Error("expected localized edge filtering")
	}
}

// TestAgentHostInputDeterminism: the same workspace run with injected
// input gives the same hashes twice, however long the agent waits
// between an injection and its step.
func TestAgentHostInputDeterminism(t *testing.T) {
	checkHostAvailable(t)
	h := agenthost.StartHeadless(t, filepath.Join("..", ".."))
	first := agenthost.InputRun(t, h.Socket, 0)
	second := agenthost.InputRun(t, h.Socket, 30*time.Millisecond)
	if !slices.Equal(first, second) {
		t.Fatalf("state hashes differ:\n%v\n%v", first, second)
	}
}

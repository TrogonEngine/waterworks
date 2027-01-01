//go:build agentapi

package main

// The live agent API end to end (M5.1): the editor, built with -tags
// agentapi, runs as its own process on an isolated Xvfb display and
// serves the API on a Unix socket while its window runs. cmd/mcp-bridge
// runs the same M2 session as against cmd/headless
// (cmd/headless/agent_test.go), then two writers contend for one
// sub-scene.

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
)

// editorHost is a running editor serving the agent API.
type editorHost struct {
	dir, root, socket, tokens, audit string
	out                              bytes.Buffer
}

// startEditorHost builds the editor with the agentapi tag and runs it
// under xvfb-run on a copy of the project rooms, with waterworks.scene open.
func startEditorHost(t *testing.T) *editorHost { return startEditorOn(t, "waterworks.scene", nil) }

// startEditorOn is [startEditorHost] with another scene open, replaced by
// content unless that is nil.
func startEditorOn(t *testing.T, scene string, content []byte) *editorHost {
	t.Helper()
	agenthost.Available(t)
	xvfb, err := exec.LookPath("xvfb-run")
	if err != nil {
		t.Skip("needs xvfb-run for an isolated display")
	}
	if testing.Short() {
		t.Skip("builds and runs the editor; -short skips it")
	}
	bin := filepath.Join(t.TempDir(), "editor")
	agenthost.Build(t, bin, ".", "agentapi")
	h := &editorHost{dir: agenthost.SocketDir(t), root: t.TempDir()}
	h.socket, h.tokens, h.audit = filepath.Join(h.dir, "agent.sock"), filepath.Join(h.dir, "tokens.json"), filepath.Join(h.dir, "audit.log")
	agenthost.WriteTokens(t, h.tokens, append([]agenthost.TokenEntry{
		{AgentID: "builder", Token: agenthost.Token, Scopes: agenthost.BuilderScopes},
		{AgentID: "depot", Token: agenthost.Token + "-depot", Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.ScopeCapture, agent.ScopeFiles, agent.EditScope("depot.scene")}},
		{AgentID: "claude", Token: agenthost.Token + "-claude", Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeCapture, agent.EditScope("waterworks.scene")}},
	}, agenthost.Writers...)...)
	copyWindowProject(t, h.root)
	if err := os.CopyFS(filepath.Join(h.root, "assets", "rooms", "room1"), os.DirFS(filepath.Join("..", "..", "assets", "rooms", "room1"))); err != nil {
		t.Fatal(err)
	}
	if content != nil {
		if err := os.WriteFile(filepath.Join(h.root, scene), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(h.root, "testdata", "scenarios", "refgame"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(xvfb, "-a", "-s", "-screen 0 1440x900x24 -fbdir "+h.dir, bin, "-project", h.root, "-scene", scene,
		"-agent-socket", h.socket, "-token-file", h.tokens, "-agent-audit", h.audit)
	// The window prefers Wayland, which would be the desktop running the test.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "WAYLAND_DISPLAY=") })
	cmd.Stdout, cmd.Stderr = &h.out, &h.out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // xvfb-run, Xvfb and the editor
		select {
		case <-exited:
		case <-time.After(30 * time.Second):
			t.Errorf("the editor did not exit\n%s", h.out.String())
		}
	})
	agenthost.WaitSocket(t, h.socket, exited, &h.out, 2*time.Minute)
	return h
}

// TestEditorAgentHostEndToEnd runs the M2 bridge session against the live
// editor, then checks one agent writer per sub-scene and that the open
// document is an edit world agents can name.
func TestEditorAgentHostEndToEnd(t *testing.T) {
	h := startEditorHost(t)
	open := agenthost.OpenSessionRaw(t, h.socket)
	if open.APIVersion != agent.APIVersion || open.Session == 0 {
		t.Errorf("session.open: %+v", open)
	}
	bridge := agenthost.BuildBridge(t, t.TempDir())
	m := agenthost.StartBridge(t, bridge, h.socket, "builder", h.tokens)
	before, after := agenthost.Session(t, m)
	if before.Bounds() != after.Bounds() {
		t.Errorf("captures of %v and %v", before.Bounds(), after.Bounds())
	}

	agenthost.SecondWriterBusy(t, h.socket)

	c := agenthost.Dial(t, h.socket)
	c.Open("builder", agenthost.Token)
	captureScreen(t, c, h.root)
	var worlds agent.WorldListResult
	c.OK(agent.MethodWorldList, map[string]any{}, &worlds)
	names := make([]string, 0, len(worlds.Worlds))
	for _, w := range worlds.Worlds {
		names = append(names, w.World)
	}
	if !slices.Contains(names, "edit:waterworks.scene") {
		t.Errorf("world.list lacks the open document: %v", names)
	}
	// The builder's scopes do not reach the human's document.
	if r := c.Call(agent.MethodCmdBatch, map[string]any{"world": "edit:waterworks.scene", "commands": []any{}}); agenthost.Code(r) != "denied" {
		t.Errorf("unscoped write to the open document: %+v", r.Error)
	}

	audit, err := os.ReadFile(h.audit)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{agent.MethodSessionOpen, agent.MethodCmdBatch, agent.MethodViewportCapture, agent.MethodSimStep} {
		raw, _ := json.Marshal(method)
		if !bytes.Contains(audit, raw) {
			t.Errorf("the audit log has no %s call", method)
		}
	}
	if bytes.Contains(audit, []byte(agenthost.Token)) {
		t.Error("the audit log holds the token")
	}
}

// TestEditorInputMatchesHeadless: a workspace run with injected input
// gives the same state hashes in the live editor, whose clock runs free
// and ticks between each injection and its step, as in cmd/headless,
// whose clock moves only when stepped. Injected input lands on the
// workspace's own step, never on a free tick of the editor.
func TestEditorInputMatchesHeadless(t *testing.T) {
	h := startEditorHost(t)
	headless := agenthost.StartHeadless(t, filepath.Join("..", ".."))
	edited := agenthost.InputRun(t, h.socket, 50*time.Millisecond)
	stepped := agenthost.InputRun(t, headless.Socket, 0)
	if !slices.Equal(edited, stepped) {
		t.Fatalf("state hashes differ:\neditor   %v\nheadless %v", edited, stepped)
	}
	t.Logf("%d steps, last hash %s", len(edited), edited[len(edited)-1])
}

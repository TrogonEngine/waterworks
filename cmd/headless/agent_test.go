//go:build agentapi

package main

// The agent API host end to end, as shipped: headless built with -tags
// agentapi runs as its own process serving the API on a Unix socket, and
// cmd/mcp-bridge, built and run as a second process, speaks MCP to the
// test over its stdio. A raw socket client opens a session directly; the
// bridge builds a room with one cmd.batch, captures it, and simulates a
// workspace.

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/contracts/agent"
	"github.com/trogonengine/trogon/testscene"
)

const hostToken = "host-token-0123456789abcdef"

// hostProcs are the two processes of one end-to-end run.
type hostProcs struct {
	dir, socket, tokens string
	headless            *exec.Cmd
	out                 bytes.Buffer
}

// buildHostBinaries builds headless with the agentapi tag and the bridge.
func buildHostBinaries(t *testing.T, dir string) (headless, bridge string) {
	t.Helper()
	headless, bridge = filepath.Join(dir, "headless"), filepath.Join(dir, "mcp-bridge")
	for _, b := range []struct{ out, pkg, tags string }{
		{headless, ".", "agentapi"},
		{bridge, "github.com/trogonengine/trogon/cmd/mcp-bridge", ""},
	} {
		args := []string{"build", "-o", b.out}
		if b.tags != "" {
			args = append(args, "-tags", b.tags)
		}
		cmd := exec.Command("go", append(args, b.pkg)...)
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build %s: %v\n%s", b.pkg, err, out)
		}
	}
	return headless, bridge
}

// startHost runs the headless binary as an agent API host on backend.
func startHost(t *testing.T, bin, backend string) *hostProcs {
	t.Helper()
	dir, err := os.MkdirTemp("", "g3h") // short: socket paths are limited to ~100 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	h := &hostProcs{dir: dir, socket: filepath.Join(dir, "agent.sock"), tokens: filepath.Join(dir, "tokens.json")}
	tok, _ := json.Marshal(map[string]any{"tokens": []map[string]any{{"agent_id": "builder", "token": hostToken,
		"scopes": []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.ScopeCapture, agent.EditScope("room1")}}}})
	if err := os.WriteFile(h.tokens, tok, 0o600); err != nil {
		t.Fatal(err)
	}
	h.headless = exec.Command(bin, "-backend", backend, "-agent-socket", h.socket, "-token-file", h.tokens,
		"-agent-audit", filepath.Join(dir, "audit.log"))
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
	deadline := time.Now().Add(time.Minute)
	for {
		if c, err := net.Dial("unix", h.socket); err == nil {
			_ = c.Close()
			break
		}
		select {
		case err := <-exited:
			startupFailed = true
			t.Fatalf("headless exited before listening: %v\n%s", err, h.out.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("headless did not listen on %s\n%s", h.socket, h.out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	return h
}

// openSessionRaw opens a session on the socket directly, without the
// bridge, and returns its result.
func openSessionRaw(t *testing.T, socket string) agent.OpenResult {
	t.Helper()
	resp := callRaw(t, socket, agent.MethodSessionOpen, agent.OpenParams{AgentID: "builder", Token: hostToken, APIVersion: agent.APIVersion})
	if resp.Error != nil {
		t.Fatalf("session.open: %v", resp.Error)
	}
	var res agent.OpenResult
	if err := json.Unmarshal(resp.Result, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

// callRaw makes one call on a connection of its own, without a session.
func callRaw(t *testing.T, socket, method string, params any) agent.Response {
	t.Helper()
	c, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	raw, _ := json.Marshal(params)
	req, _ := json.Marshal(agent.Request{JSONRPC: agent.JSONRPCVersion, ID: json.RawMessage("1"), Method: method, Params: raw})
	if _, err := c.Write(append(req, '\n')); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var resp agent.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		t.Fatalf("response %s: %v", line, err)
	}
	return resp
}

// mcp drives the bridge process over its stdio.
type mcp struct {
	t      *testing.T
	in     io.WriteCloser
	out    *bufio.Reader
	stderr bytes.Buffer
	id     int
}

func startMCPBridge(t *testing.T, bin string, h *hostProcs) *mcp {
	t.Helper()
	m := &mcp{t: t}
	cmd := exec.Command(bin, "-socket", h.socket, "-agent", "builder", "-token-file", h.tokens)
	cmd.Stderr = &m.stderr
	var err error
	if m.in, err = cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	m.out = bufio.NewReaderSize(out, 1<<20)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = m.in.Close() // EOF on stdin ends the bridge
		if err := cmd.Wait(); err != nil {
			t.Errorf("bridge exit: %v\n%s", err, m.stderr.String())
		}
	})
	return m
}

func (m *mcp) send(method string, params any) json.RawMessage {
	m.t.Helper()
	m.id++
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.id, "method": method, "params": params})
	if _, err := m.in.Write(append(b, '\n')); err != nil {
		m.t.Fatalf("write: %v\n%s", err, m.stderr.String())
	}
	line, err := m.out.ReadBytes('\n')
	if err != nil {
		m.t.Fatalf("read: %v\n%s", err, m.stderr.String())
	}
	var resp struct {
		ID     int             `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil || resp.ID != m.id || resp.Error != nil {
		m.t.Fatalf("%s: bad response %s (%v)", method, line, err)
	}
	return resp.Result
}

type mcpContent struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

// call calls a tool that must succeed, decodes its last text content into
// out, and returns the contents.
func (m *mcp) call(tool, op string, args map[string]any, out any) []mcpContent {
	m.t.Helper()
	a := map[string]any{"op": op}
	for k, v := range args {
		a[k] = v
	}
	var r struct {
		Content []mcpContent `json:"content"`
		IsError bool         `json:"isError"`
	}
	if err := json.Unmarshal(m.send("tools/call", map[string]any{"name": tool, "arguments": a}), &r); err != nil {
		m.t.Fatal(err)
	}
	if r.IsError || len(r.Content) == 0 {
		m.t.Fatalf("%s.%s: %+v", tool, op, r.Content)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(r.Content[len(r.Content)-1].Text), out); err != nil {
			m.t.Fatalf("%s.%s: %v", tool, op, err)
		}
	}
	return r.Content
}

func hostUID(n int) string { return fmt.Sprintf("00000000-0000-7000-8000-%012x", n) }

// hostRoom is a small room of test-scene meshes, named by asset GUID.
func hostRoom() []map[string]any {
	obj := func(n int, name string, s testscene.Shape, pos, scale [3]float32, color [4]float32) map[string]any {
		return map[string]any{"op": "spawn", "entity": hostUID(n), "name": name, "components": map[string]any{
			"world.transform":   map[string]any{"position": pos, "scale": scale},
			"gfx.mesh_instance": map[string]any{"mesh": testscene.MeshGUID(s).String(), "color": color},
		}}
	}
	sun := map[string]any{"op": "spawn", "entity": hostUID(9), "name": "sun", "components": map[string]any{
		"world.transform": map[string]any{"rotation": [4]float32{-0.5, 0, 0, 0.8660254}},
		"gfx.sun":         map[string]any{"ambient": 0.3},
	}}
	return []map[string]any{
		obj(1, "floor", testscene.ShapeFloor, [3]float32{0, 0, 0}, [3]float32{4, 1, 3}, [4]float32{0.6, 0.6, 0.6, 1}),
		obj(2, "wall", testscene.ShapeCube, [3]float32{0, 1.5, -3}, [3]float32{4, 1.5, 0.1}, [4]float32{0.1, 0.8, 0.1, 1}),
		obj(3, "ball", testscene.ShapeSphere, [3]float32{0, 0.8, 0}, [3]float32{0.8, 0.8, 0.8}, [4]float32{0.9, 0.1, 0.1, 1}),
		sun,
	}
}

// captureSettled captures the world until its meshes have loaded and the
// renderer has settled, and returns the image.
func (m *mcp) captureSettled(world string, w, h int) *image.NRGBA {
	m.t.Helper()
	cam := map[string]any{"eye": [3]float32{5, 4, 7}, "target": [3]float32{0, 1, 0}}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		var res agent.CaptureResult
		c := m.call("viewport", "capture", map[string]any{"world": world, "camera": cam, "width": w, "height": h}, &res)
		if res.PendingLoads == 0 && res.Settled {
			if len(c) != 2 || c[0].Type != "image" || c[0].MimeType != "image/png" || res.Width != w || res.Height != h {
				m.t.Fatalf("capture: %d contents, %dx%d", len(c), res.Width, res.Height)
			}
			b, err := base64.StdEncoding.DecodeString(c[0].Data)
			if err != nil {
				m.t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(b))
			if err != nil {
				m.t.Fatal(err)
			}
			out := image.NewNRGBA(img.Bounds())
			for y := range h {
				for x := range w {
					out.Set(x, y, img.At(x, y))
				}
			}
			return out
		}
		if time.Now().After(deadline) {
			m.t.Fatalf("the capture never settled: %+v", res)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// hostSession is the agent's session through the bridge. It returns the
// captures of the empty and the built room.
func hostSession(t *testing.T, m *mcp) (before, after *image.NRGBA) {
	m.send("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test-agent", "version": "0"}})
	var list struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(m.send("tools/list", nil), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 9 || list.Tools[6].Name != "sim" || list.Tools[7].Name != "assets" || list.Tools[8].Name != "logs" {
		t.Fatalf("tools: %+v", list.Tools)
	}

	const room = "edit:room1"
	m.call("world", "create", map[string]any{"world": room}, nil)
	const w, h = 160, 90
	before = m.captureSettled(room, w, h)
	var br agent.BatchResult
	m.call("cmd", "batch", map[string]any{"world": room, "label": "room", "commands": hostRoom()}, &br)
	if !br.Applied || br.Spawned != 4 || br.Revision != 1 {
		t.Fatalf("batch: %+v", br)
	}
	var tree agent.TreeResult
	m.call("world", "tree", map[string]any{"world": room}, &tree)
	if tree.Total != 4 {
		t.Errorf("tree: %d entities, want 4", tree.Total)
	}
	after = m.captureSettled(room, w, h)

	// A workspace, simulated deterministically, with a checkpoint.
	m.call("world", "create", map[string]any{"world": "ws:play", "seed": 3}, nil)
	m.call("cmd", "batch", map[string]any{"world": "ws:play", "commands": hostRoom()}, nil)
	var step, hash agent.SimResult
	m.call("sim", "step", map[string]any{"world": "ws:play", "ticks": 30}, &step)
	m.call("sim", "state_hash", map[string]any{"world": "ws:play"}, &hash)
	if step.Tick != 30 || hash.StateHash != step.StateHash || len(step.StateHash) != 16 {
		t.Errorf("step %+v, hash %+v", step, hash)
	}
	var snap, back, again agent.SimResult
	m.call("sim", "snapshot", map[string]any{"world": "ws:play"}, &snap)
	m.call("sim", "step", map[string]any{"world": "ws:play", "ticks": 5}, &step)
	m.call("sim", "restore", map[string]any{"world": "ws:play", "snapshot": snap.Snapshot}, &back)
	m.call("sim", "step", map[string]any{"world": "ws:play", "ticks": 5}, &again)
	if back.Tick != 30 || back.StateHash != snap.StateHash || again.StateHash != step.StateHash {
		t.Errorf("snapshot %+v, step %+v, restore %+v, step again %+v", snap, step, back, again)
	}
	return before, after
}

func checkHostAvailable(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("needs Unix sockets and processes")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command to build the binaries")
	}
}

// TestAgentHostEndToEnd runs the host on the null backend: the capture is
// blank, but every step runs through the real processes.
func TestAgentHostEndToEnd(t *testing.T) {
	checkHostAvailable(t)
	headless, bridge := buildHostBinaries(t, t.TempDir())
	h := startHost(t, headless, "null")
	open := openSessionRaw(t, h.socket)
	if open.APIVersion != agent.APIVersion || open.Session == 0 || !strings.Contains(fmt.Sprint(open.Scopes), "edit:room1") {
		t.Errorf("session.open: %+v", open)
	}
	m := startMCPBridge(t, bridge, h)
	hostSession(t, m)

	// The host's records reach logs.tail; a session.open refused with the
	// real token, logged at warn, never shows it (§15.9).
	if resp := callRaw(t, h.socket, agent.MethodSessionOpen, agent.OpenParams{AgentID: "intruder", Token: hostToken}); resp.Error == nil {
		t.Fatal("session.open of an unknown agent succeeded")
	}
	tail := m.call("logs", "tail", map[string]any{"level": "warn"}, nil)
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
	m := startMCPBridge(t, bridge, h)
	before, after := hostSession(t, m)
	changed := 0
	for i := 0; i < len(after.Pix); i += 4 {
		d := 0
		for k := range 3 {
			d += max(int(after.Pix[i+k])-int(before.Pix[i+k]), int(before.Pix[i+k])-int(after.Pix[i+k]))
		}
		if d > 30 {
			changed++
		}
	}
	if total := len(after.Pix) / 4; changed < total/10 {
		t.Errorf("the room changed %d of %d pixels; want at least 10%%", changed, total)
	}
	// The camera looks at (0, 1, 0), inside the ball: the centre is red.
	if p := after.NRGBAAt(80, 45); p.R < 40 || int(p.R)*10 < int(p.G)*13 || int(p.R)*10 < int(p.B)*13 {
		t.Errorf("the centre pixel is %v, not the red ball", p)
	}
}

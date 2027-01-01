//go:build agentapi

// Package agenthost drives an agent API host end to end for tests: the
// M2 bridge session (blueprint §10) that cmd/headless and cmd/editor must
// both pass. cmd/mcp-bridge runs as a child process speaking MCP over its
// stdio to the test, and the host serves the API on a Unix socket. A raw
// socket client opens sessions directly.
package agenthost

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
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/render/testscene"
)

// Token is the builder agent's token in every host test.
const Token = "host-token-0123456789abcdef"

// BuilderScopes are the builder agent's scopes.
var BuilderScopes = []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.ScopeCapture, agent.EditScope("room1")}

// TokenEntry is one entry of a token file.
type TokenEntry struct {
	AgentID string        `json:"agent_id"`
	Token   string        `json:"token"`
	Scopes  []agent.Scope `json:"scopes"`
}

// WriteTokens writes a 0600 token file.
func WriteTokens(t testing.TB, path string, tokens ...TokenEntry) {
	t.Helper()
	b, err := json.Marshal(map[string]any{"tokens": tokens})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Available skips the test where hosts cannot run: no Unix sockets, no
// child processes or no go command.
func Available(t testing.TB) {
	t.Helper()
	if runtime.GOOS == "windows" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("needs Unix sockets and processes")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command to build the binaries")
	}
}

// Build builds pkg into out, with the build tags if any.
func Build(t testing.TB, out, pkg, tags string) {
	t.Helper()
	args := []string{"build", "-o", out}
	if tags != "" {
		args = append(args, "-tags", tags)
	}
	cmd := exec.Command("go", append(args, pkg)...)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %s: %v\n%s", pkg, err, out)
	}
}

// BuildBridge builds cmd/mcp-bridge into dir and returns its path.
func BuildBridge(t testing.TB, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "mcp-bridge")
	Build(t, bin, "github.com/trogonengine/trogon/agents/cmd/mcp-bridge", "")
	return bin
}

// SocketDir returns a short temporary directory: socket paths are limited
// to about 100 bytes.
func SocketDir(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "g3h")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// WaitSocket waits until socket accepts connections. exited, if not nil,
// reports the host process ending first; log is its output.
func WaitSocket(t testing.TB, socket string, exited <-chan error, log fmt.Stringer, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for {
		if c, err := net.Dial("unix", socket); err == nil {
			_ = c.Close()
			return
		}
		select {
		case err := <-exited:
			t.Fatalf("the host exited before listening: %v\n%s", err, log)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("the host did not listen on %s\n%s", socket, log)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Conn is a raw client connection holding one session.
type Conn struct {
	t  testing.TB
	c  net.Conn
	r  *bufio.Reader
	id int
}

// Dial connects to socket.
func Dial(t testing.TB, socket string) *Conn {
	t.Helper()
	c, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return &Conn{t: t, c: c, r: bufio.NewReader(c)}
}

// Close closes the connection, which ends its session.
func (c *Conn) Close() { _ = c.c.Close() }

// Call makes one call and returns the response.
func (c *Conn) Call(method string, params any) agent.Response {
	c.t.Helper()
	c.id++
	raw, _ := json.Marshal(params)
	req, _ := json.Marshal(agent.Request{JSONRPC: agent.JSONRPCVersion, ID: json.RawMessage(fmt.Sprint(c.id)), Method: method, Params: raw})
	_ = c.c.SetDeadline(time.Now().Add(60 * time.Second))
	if _, err := c.c.Write(append(req, '\n')); err != nil {
		c.t.Fatal(err)
	}
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		c.t.Fatal(err)
	}
	var resp agent.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		c.t.Fatalf("response %s: %v", line, err)
	}
	return resp
}

// OK makes a call that must succeed and decodes its result into out.
func (c *Conn) OK(method string, params, out any) {
	c.t.Helper()
	resp := c.Call(method, params)
	if resp.Error != nil {
		c.t.Fatalf("%s: %+v", method, resp.Error)
	}
	if out != nil {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			c.t.Fatal(err)
		}
	}
}

// Open opens a session for agentID with token.
func (c *Conn) Open(agentID, token string) agent.OpenResult {
	c.t.Helper()
	var res agent.OpenResult
	c.OK(agent.MethodSessionOpen, agent.OpenParams{AgentID: agentID, Token: token, APIVersion: agent.APIVersion}, &res)
	return res
}

// CallRaw makes one call on a connection of its own, without a session.
func CallRaw(t testing.TB, socket, method string, params any) agent.Response {
	t.Helper()
	c := Dial(t, socket)
	defer c.Close()
	return c.Call(method, params)
}

// OpenSessionRaw opens a builder session on a connection of its own.
func OpenSessionRaw(t testing.TB, socket string) agent.OpenResult {
	t.Helper()
	resp := CallRaw(t, socket, agent.MethodSessionOpen, agent.OpenParams{AgentID: "builder", Token: Token, APIVersion: agent.APIVersion})
	if resp.Error != nil {
		t.Fatalf("session.open: %v", resp.Error)
	}
	var res agent.OpenResult
	if err := json.Unmarshal(resp.Result, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

// MCP drives the bridge process over its stdio.
type MCP struct {
	t      testing.TB
	in     io.WriteCloser
	out    *bufio.Reader
	stderr bytes.Buffer
	id     int
}

// StartBridge runs the bridge as agentID against socket.
func StartBridge(t testing.TB, bin, socket, agentID, tokens string) *MCP {
	t.Helper()
	m := &MCP{t: t}
	cmd := exec.Command(bin, "-socket", socket, "-agent", agentID, "-token-file", tokens)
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

// Send sends one MCP request that must succeed and returns its result.
func (m *MCP) Send(method string, params any) json.RawMessage {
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

// Content is one MCP tool result content.
type Content struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

// Call calls a tool that must succeed, decodes its last text content into
// out, and returns the contents.
func (m *MCP) Call(tool, op string, args map[string]any, out any) []Content {
	m.t.Helper()
	a := map[string]any{"op": op}
	for k, v := range args {
		a[k] = v
	}
	var r struct {
		Content []Content `json:"content"`
		IsError bool      `json:"isError"`
	}
	if err := json.Unmarshal(m.Send("tools/call", map[string]any{"name": tool, "arguments": a}), &r); err != nil {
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

// UID is the n-th test entity's UUID.
func UID(n int) string { return fmt.Sprintf("00000000-0000-7000-8000-%012x", n) }

// Room is a small room of test-scene meshes, named by asset GUID.
func Room() []map[string]any {
	obj := func(n int, name string, s testscene.Shape, pos, scale [3]float32, color [4]float32) map[string]any {
		return map[string]any{"op": "spawn", "entity": UID(n), "name": name, "components": map[string]any{
			"world.transform":   map[string]any{"position": pos, "scale": scale},
			"gfx.mesh_instance": map[string]any{"mesh": testscene.MeshGUID(s).String(), "color": color},
		}}
	}
	sun := map[string]any{"op": "spawn", "entity": UID(9), "name": "sun", "components": map[string]any{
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

// CaptureSettled captures the world until its meshes have loaded and the
// renderer has settled, and returns the image.
func (m *MCP) CaptureSettled(world string, w, h int) *image.NRGBA {
	m.t.Helper()
	return m.CaptureFrom(world, [3]float32{5, 4, 7}, [3]float32{0, 1, 0}, w, h)
}

// CaptureFrom is [MCP.CaptureSettled] with a camera at eye that looks at
// target.
func (m *MCP) CaptureFrom(world string, eye, target [3]float32, w, h int) *image.NRGBA {
	m.t.Helper()
	cam := map[string]any{"eye": eye, "target": target}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		var res agent.CaptureResult
		c := m.Call("viewport", "capture", map[string]any{"world": world, "camera": cam, "width": w, "height": h}, &res)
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

// Session is the M2 bridge session: list the tools, build a room in
// edit:room1 with one cmd.batch, capture it before and after, then
// simulate a workspace deterministically with a checkpoint. It returns the
// captures of the empty and the built room.
func Session(t testing.TB, m *MCP) (before, after *image.NRGBA) {
	t.Helper()
	m.Send("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test-agent", "version": "0"}})
	var list struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(m.Send("tools/list", nil), &list); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
	}
	// The room builder has capture and editing access, but no files scope.
	if names["assets"] {
		t.Fatal("asset tools advertised to a builder without file access")
	}
	for _, want := range []string{"world", "cmd", "viewport", "sim", "logs"} {
		if !names[want] {
			t.Fatalf("tools lack %q: %+v", want, list.Tools)
		}
	}

	const room = "edit:room1"
	m.Call("world", "create", map[string]any{"world": room}, nil)
	const w, h = 160, 90
	before = m.CaptureSettled(room, w, h)
	var br agent.BatchResult
	m.Call("cmd", "batch", map[string]any{"world": room, "label": "room", "commands": Room()}, &br)
	if !br.Applied || br.Spawned != 4 || br.Revision != 1 {
		t.Fatalf("batch: %+v", br)
	}
	var tree agent.TreeResult
	m.Call("world", "tree", map[string]any{"world": room}, &tree)
	if tree.Total != 4 {
		t.Errorf("tree: %d entities, want 4", tree.Total)
	}
	after = m.CaptureSettled(room, w, h)

	// A workspace, simulated deterministically, with a checkpoint.
	m.Call("world", "create", map[string]any{"world": "ws:play", "seed": 3}, nil)
	m.Call("cmd", "batch", map[string]any{"world": "ws:play", "commands": Room()}, nil)
	var step, hash agent.SimResult
	m.Call("sim", "step", map[string]any{"world": "ws:play", "ticks": 30}, &step)
	m.Call("sim", "state_hash", map[string]any{"world": "ws:play"}, &hash)
	if hash.StateHash != step.StateHash || len(step.StateHash) != 16 {
		t.Errorf("step %+v, hash %+v", step, hash)
	}
	var snap, back, again agent.SimResult
	m.Call("sim", "snapshot", map[string]any{"world": "ws:play"}, &snap)
	m.Call("sim", "step", map[string]any{"world": "ws:play", "ticks": 5}, &step)
	m.Call("sim", "restore", map[string]any{"world": "ws:play", "snapshot": snap.Snapshot}, &back)
	m.Call("sim", "step", map[string]any{"world": "ws:play", "ticks": 5}, &again)
	if back.Tick != snap.Tick || back.StateHash != snap.StateHash || again.StateHash != step.StateHash {
		t.Errorf("snapshot %+v, step %+v, restore %+v, step again %+v", snap, step, back, again)
	}
	return before, after
}

// Changed counts the pixels that differ by more than 30 in RGB between
// two captures of the same size.
func Changed(before, after *image.NRGBA) int {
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
	return changed
}

// Writers are two agents that may both write edit:room7.
var Writers = []TokenEntry{
	{AgentID: "writer-a", Token: "writer-a-token-0123456789", Scopes: []agent.Scope{agent.ScopeRead, agent.EditScope("room7")}},
	{AgentID: "writer-b", Token: "writer-b-token-0123456789", Scopes: []agent.Scope{agent.ScopeRead, agent.EditScope("room7")}},
}

// Code returns a failed response's stable code, or "" for a success.
func Code(r agent.Response) string {
	if r.Error == nil || r.Error.Data == nil {
		return ""
	}
	return string(r.Error.Data.Code)
}

// SecondWriterBusy checks one agent writer per sub-scene (blueprint §10,
// coarse leases; M5.1): the first session to write edit:room7 holds it,
// a second session asking to write it gets busy with a retry time, and
// the lease passes on when the first session closes. The host's token
// file must hold [Writers].
func SecondWriterBusy(t testing.TB, socket string) {
	t.Helper()
	a, b := Dial(t, socket), Dial(t, socket)
	a.Open(Writers[0].AgentID, Writers[0].Token)
	b.Open(Writers[1].AgentID, Writers[1].Token)
	const room = "edit:room7"
	a.OK(agent.MethodWorldCreate, map[string]any{"world": room}, nil)
	spawn := func(n int) map[string]any {
		return map[string]any{"world": room, "commands": []map[string]any{{"op": "spawn", "entity": UID(700 + n), "name": fmt.Sprint("crate ", n),
			"components": map[string]any{"world.transform": map[string]any{"position": [3]float32{float32(n), 0, 0}}}}}}
	}
	a.OK(agent.MethodCmdBatch, spawn(1), nil)
	r := b.Call(agent.MethodCmdBatch, spawn(2))
	if Code(r) != "busy" || r.Error.Data.RetryAfterMS <= 0 {
		t.Fatalf("second writer: %+v", r.Error)
	}
	a.OK(agent.MethodCmdBatch, spawn(3), nil) // the holder keeps writing
	var list agent.SessionListResult
	b.OK(agent.MethodSessionList, map[string]any{}, &list)
	held := false
	for _, s := range list.Sessions {
		held = held || s.AgentID.Text == Writers[0].AgentID && len(s.Leases) == 1 && s.Leases[0] == room
	}
	if !held {
		t.Errorf("session.list does not show writer-a's lease: %+v", list.Sessions)
	}
	// Closing the session hands the lease on; a lost connection would
	// keep it for the resume grace period.
	a.OK(agent.MethodSessionClose, map[string]any{}, nil)
	deadline := time.Now().Add(10 * time.Second)
	for {
		r := b.Call(agent.MethodCmdBatch, spawn(2))
		if r.Error == nil {
			break
		}
		if Code(r) != "busy" || time.Now().After(deadline) {
			t.Fatalf("the lease did not pass on: %+v", r.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

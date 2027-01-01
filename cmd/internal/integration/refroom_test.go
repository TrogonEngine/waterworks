//go:build agentapi

package integration_test

// The M2 exit gates "an agent builds the first reference-game room through
// cmd.batch" and "the agent verifies that room with a capture", as an
// agent would meet them: the shipped binaries run as their own processes
// (cmd/headless built with -tags agentapi, serving the project's baked
// assets, and cmd/mcp-bridge), and the test talks MCP to the bridge's
// stdio only. It discovers the API (help.guide, the schemas), sends the
// room's checked-in cmd.batch request (game/rooms/room1.batch.json),
// checks the world it built with world queries, waits for the renderer to
// settle, and checks a capture with pixel probes.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"maps"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/gfx"

	"github.com/trogonengine/trogon/assets/bake"
)

const roomToken = "room1-builder-token-0123456789"

// TestAgentReferenceRoom builds and verifies room 1 of the reference game
// on the software backend, and on each backend listed in
// GOD3_GOLDEN_BACKENDS (vulkan through lavapipe in tools/check.sh -golden).
func TestAgentReferenceRoom(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("needs Unix sockets and processes")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command to build the binaries")
	}
	if raceDetector {
		t.Skip("software rendering is slow under -race")
	}
	bin := t.TempDir()
	headless, bridge := buildRoomBinaries(t, bin)
	assetDir := bakeProjectAssets(t)
	backends := []string{string(gfx.BackendSoftware)}
	for b := range strings.SplitSeq(os.Getenv("GOD3_GOLDEN_BACKENDS"), ",") {
		if b = strings.TrimSpace(b); b != "" && !slices.Contains(backends, b) {
			backends = append(backends, b)
		}
	}
	for _, b := range backends {
		t.Run(b, func(t *testing.T) {
			h := startRoomHost(t, headless, b, assetDir)
			buildAndVerifyRoom(t, startRoomBridge(t, bridge, h), b)
		})
	}
}

// bakeProjectAssets bakes the project's asset root (assets/) into a
// directory of <guid>.g3b files, the layout headless -agent-assets
// serves, with the bake library cmd/assetbake will wrap.
func bakeProjectAssets(t *testing.T) string {
	t.Helper()
	b, err := bake.Open(bake.Config{Root: "../../../assets", CacheDir: t.TempDir(), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if p := b.Problems(); len(p) > 0 {
		t.Fatalf("the asset root has problems: %v", p)
	}
	out := t.TempDir()
	if err := b.Export(context.Background(), out); err != nil {
		t.Fatal(err)
	}
	return out
}

func buildRoomBinaries(t *testing.T, dir string) (headless, bridge string) {
	t.Helper()
	headless, bridge = filepath.Join(dir, "headless"), filepath.Join(dir, "mcp-bridge")
	for _, b := range []struct{ out, pkg, tags string }{
		{headless, "../../headless", "agentapi"},
		{bridge, "github.com/trogonengine/trogon/agents/cmd/mcp-bridge", ""},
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

// roomHost is a running headless agent host.
type roomHost struct {
	socket, tokens string
}

// startRoomHost starts headless as an agent API host on backend, serving
// the baked assets. A backend other than software that cannot start
// skips the test unless GOD3_GOLDEN_REQUIRE=1.
func startRoomHost(t *testing.T, bin, backend, assetDir string) *roomHost {
	t.Helper()
	dir, err := os.MkdirTemp("", "g3r") // short: socket paths are limited to ~100 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	h := &roomHost{socket: filepath.Join(dir, "agent.sock"), tokens: filepath.Join(dir, "tokens.json")}
	tok, _ := json.Marshal(map[string]any{"tokens": []map[string]any{{"agent_id": "room-builder", "token": roomToken,
		"scopes": []agent.Scope{agent.ScopeRead, agent.ScopeCapture, agent.EditScope("room1")}}}})
	if err := os.WriteFile(h.tokens, tok, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-backend", backend, "-agent-socket", h.socket, "-token-file", h.tokens, "-agent-assets", assetDir)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case err := <-exited:
			if err != nil {
				t.Errorf("headless exit: %v\n%s", err, out.String())
			}
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
			t.Errorf("headless did not exit on SIGTERM\n%s", out.String())
		}
	})
	deadline := time.Now().Add(time.Minute)
	for {
		if c, err := net.Dial("unix", h.socket); err == nil {
			_ = c.Close()
			return h
		}
		select {
		case err := <-exited:
			exited <- err // for the cleanup
			if backend != string(gfx.BackendSoftware) && os.Getenv("GOD3_GOLDEN_REQUIRE") != "1" {
				t.Skipf("headless -backend %s did not start: %v\n%s", backend, err, out.String())
			}
			t.Fatalf("headless exited before listening: %v\n%s", err, out.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("headless did not listen on %s\n%s", h.socket, out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// roomAgent is the test playing the agent: an MCP client of the bridge.
type roomAgent struct {
	t      *testing.T
	in     io.WriteCloser
	out    *bufio.Reader
	stderr bytes.Buffer
	id     int
}

func startRoomBridge(t *testing.T, bin string, h *roomHost) *roomAgent {
	t.Helper()
	a := &roomAgent{t: t}
	cmd := exec.Command(bin, "-socket", h.socket, "-agent", "room-builder", "-token-file", h.tokens)
	cmd.Stderr = &a.stderr
	var err error
	if a.in, err = cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	a.out = bufio.NewReaderSize(out, 1<<20)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = a.in.Close() // EOF on stdin ends the bridge
		if err := cmd.Wait(); err != nil {
			t.Errorf("bridge exit: %v\n%s", err, a.stderr.String())
		}
	})
	return a
}

// send makes one MCP request and returns its result.
func (a *roomAgent) send(method string, params any) json.RawMessage {
	a.t.Helper()
	a.id++
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": a.id, "method": method, "params": params})
	if _, err := a.in.Write(append(b, '\n')); err != nil {
		a.t.Fatalf("write: %v\n%s", err, a.stderr.String())
	}
	line, err := a.out.ReadBytes('\n')
	if err != nil {
		a.t.Fatalf("read: %v\n%s", err, a.stderr.String())
	}
	var resp struct {
		ID     int             `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil || resp.ID != a.id || resp.Error != nil {
		a.t.Fatalf("%s: bad response %s (%v)", method, line, err)
	}
	return resp.Result
}

type roomContent struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

// call calls a tool op that must succeed and decodes its JSON text into
// out. args may be a map or raw JSON of the method's parameters.
func (a *roomAgent) call(tool, op string, args any, out any) []roomContent {
	a.t.Helper()
	m := map[string]any{}
	switch v := args.(type) {
	case nil:
	case json.RawMessage:
		if err := json.Unmarshal(v, &m); err != nil {
			a.t.Fatal(err)
		}
	case map[string]any:
		maps.Copy(m, v)
	default:
		a.t.Fatalf("args %T", args)
	}
	m["op"] = op
	var r struct {
		Content []roomContent `json:"content"`
		IsError bool          `json:"isError"`
	}
	if err := json.Unmarshal(a.send("tools/call", map[string]any{"name": tool, "arguments": m}), &r); err != nil {
		a.t.Fatal(err)
	}
	if r.IsError || len(r.Content) == 0 {
		a.t.Fatalf("%s.%s: %+v", tool, op, r.Content)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(r.Content[len(r.Content)-1].Text), out); err != nil {
			a.t.Fatalf("%s.%s: %v", tool, op, err)
		}
	}
	return r.Content
}

// roomSpawn is a spawn command of the fixture, as the test reads it back.
type roomSpawn struct {
	Op         string                                `json:"op"`
	Entity     uuid.UUID                             `json:"entity"`
	Parent     uuid.UUID                             `json:"parent"`
	Name       string                                `json:"name"`
	Components map[string]map[string]json.RawMessage `json:"components"`
}

// The room's camera for the verifying captures: south of the open side,
// above the floor, looking north and down.
var roomCam = agent.Camera{Eye: [3]float32{0, 6.5, 9.5}, Target: [3]float32{0, 0.8, -1}}

const roomW, roomH = 320, 180

func buildAndVerifyRoom(t *testing.T, a *roomAgent, backend string) {
	// Discovery, as an agent starts: the MCP handshake, the tool list,
	// the guide and the schemas.
	a.send("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "room-agent", "version": "0"}})
	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(a.send("tools/list", nil), &list); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"help", "schema", "world", "cmd", "viewport"} {
		if !slices.ContainsFunc(list.Tools, func(x struct {
			Name string `json:"name"`
		}) bool {
			return x.Name == want
		}) {
			t.Fatalf("no %q tool in %+v", want, list.Tools)
		}
	}
	var guide agent.GuideResult
	a.call("help", "guide", nil, &guide)
	if guide.APIVersion != agent.APIVersion || !strings.Contains(guide.Text, "cmd.batch") {
		t.Errorf("help.guide: version %q, text without cmd.batch", guide.APIVersion)
	}
	var comps, cmds agent.SchemaResult
	a.call("schema", "components", nil, &comps)
	a.call("schema", "commands", nil, &cmds)
	for _, name := range []string{"world.transform", "gfx.mesh_instance", "gfx.light", "gfx.sun"} {
		if !bytes.Contains(comps.Schema, []byte(`"`+name+`"`)) {
			t.Errorf("schema.components lacks %s", name)
		}
	}
	var schema struct {
		Properties struct {
			Commands struct {
				Items struct {
					OneOf []struct {
						Ref string `json:"$ref"`
					} `json:"oneOf"`
				} `json:"items"`
			} `json:"commands"`
		} `json:"properties"`
		Defs map[string]struct {
			Properties map[string]struct {
				Const string `json:"const"`
			} `json:"properties"`
			Required []string `json:"required"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(cmds.Schema, &schema); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{agent.OpSpawn, agent.OpInstance, agent.OpDespawn, agent.OpSet, agent.OpAdd, agent.OpRemove, agent.OpReparent} {
		count := 0
		for _, choice := range schema.Properties.Commands.Items.OneOf {
			if choice.Ref == "#/$defs/"+op {
				count++
			}
		}
		d := schema.Defs[op]
		if count != 1 || d.Properties["op"].Const != op || !slices.Contains(d.Required, "op") || !slices.Contains(d.Required, "entity") {
			t.Errorf("schema.commands op %s has %d references and definition %+v", op, count, d)
		}
	}
	var sessions agent.SessionListResult
	a.call("session", "list", nil, &sessions)
	if len(sessions.Sessions) != 1 || sessions.Sessions[0].AgentID.Text != "room-builder" {
		t.Errorf("session.list: %+v", sessions.Sessions)
	}

	// Build the room: one cmd.batch, the checked-in request.
	data, err := os.ReadFile("../../../game/rooms/room1.batch.json")
	if err != nil {
		t.Fatal(err)
	}
	fixture := json.RawMessage(data)
	var prm struct {
		World    string      `json:"world"`
		Commands []roomSpawn `json:"commands"`
	}
	if err := json.Unmarshal(fixture, &prm); err != nil {
		t.Fatal(err)
	}
	const world = "edit:room1"
	if prm.World != world {
		t.Fatalf("the fixture names world %q", prm.World)
	}
	a.call("world", "create", map[string]any{"world": world}, nil)
	var br agent.BatchResult
	a.call("cmd", "batch", fixture, &br)
	if !br.Applied || br.Spawned != len(prm.Commands) || br.Revision != 1 {
		t.Fatalf("cmd.batch: %+v", br)
	}
	// The same request again is answered from the idempotency key.
	var again agent.BatchResult
	a.call("cmd", "batch", fixture, &again)
	if !again.Replayed || again.Batch != br.Batch {
		t.Errorf("the repeated batch: %+v", again)
	}

	// Verify with world queries: every entity, its parent, name,
	// transform, mesh and material.
	verifyRoomTree(t, a, world, prm.Commands)

	// viewport.describe: what the camera sees, as text.
	var d agent.DescribeResult
	a.call("viewport", "describe", map[string]any{"world": world, "camera": roomCam, "width": roomW, "height": roomH}, &d)
	byID := map[uuid.UUID]agent.ScreenBox{}
	for _, b := range d.Visible {
		byID[b.Entity] = b
	}
	named := map[string]uuid.UUID{}
	for _, c := range prm.Commands {
		named[c.Name] = c.Entity
	}
	for _, name := range []string{"floor", "crate", "wall west", "wall east", "wall north, west of the door", "lintel over the door"} {
		if _, ok := byID[named[name]]; !ok {
			t.Errorf("viewport.describe does not list the %s: %+v", name, d.Visible)
		}
	}
	px := roomProjector(t)
	if cb, ok := byID[named["crate"]]; ok {
		x, y := px(mgl32.Vec3{-1.5, 0.5, 0.5})
		if x < cb.Box.X || x >= cb.Box.X+cb.Box.W || y < cb.Box.Y || y >= cb.Box.Y+cb.Box.H {
			t.Errorf("the crate's box %+v does not hold its centre (%d, %d)", cb.Box, x, y)
		}
	}

	// render.settled: capture until the meshes and materials have loaded
	// and the renderer has settled; then probe the pixels.
	img, res := captureRoom(t, a, world)
	var visible *agent.Rect
	for _, b := range res.Boxes {
		if b.Entity == named["crate"] {
			visible = b.Visible
		}
	}
	x, y := px(mgl32.Vec3{-1.5, 0.5, 0.5})
	if visible == nil || x < visible.X || y < visible.Y || x >= visible.X+visible.W || y >= visible.Y+visible.H {
		t.Errorf("crate centre (%d,%d) outside ID bounds %+v", x, y, visible)
	}
	t.Logf("crate ID bounds %+v", visible)
	t.Logf("capture: backend %s, revision %d, settled %v", res.Backend, res.Revision, res.Settled)
	if res.Backend != backend || res.Revision != br.Revision {
		t.Errorf("capture from %q at revision %d", res.Backend, res.Revision)
	}
	if dir := os.Getenv("GOD3_CAPTURE_DIR"); dir != "" {
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		_ = os.WriteFile(filepath.Join(dir, "room1-"+backend+".png"), buf.Bytes(), 0o644)
	}
	probeRoom(t, img, px)
}

// verifyRoomTree reads the world back with world.tree and compares it
// with the fixture's spawns.
func verifyRoomTree(t *testing.T, a *roomAgent, world string, spawns []roomSpawn) {
	t.Helper()
	var tree agent.TreeResult
	a.call("world", "tree", map[string]any{"world": world, "limit": 100,
		"components": []string{"world.transform", "gfx.mesh_instance", "gfx.light", "gfx.sun"}}, &tree)
	if tree.Total != len(spawns) || len(tree.Entities) != len(spawns) || tree.Truncated {
		t.Fatalf("world.tree: %d entities of %d, want %d", len(tree.Entities), tree.Total, len(spawns))
	}
	got := map[uuid.UUID]agent.Entity{}
	for _, e := range tree.Entities {
		got[e.ID] = e
	}
	meshes, lights, suns := 0, 0, 0
	for _, s := range spawns {
		e, ok := got[s.Entity]
		if !ok {
			t.Errorf("the %s (%s) is not in the world", s.Name, s.Entity)
			continue
		}
		if e.Parent != s.Parent || e.Name.Text != s.Name {
			t.Errorf("the %s: parent %s, name %q; want %s, %q", s.Name, e.Parent, e.Name.Text, s.Parent, s.Name)
		}
		for comp, fields := range s.Components {
			if !slices.Contains(e.Components, comp) {
				t.Errorf("the %s has no %s", s.Name, comp)
				continue
			}
			switch comp {
			case "gfx.mesh_instance":
				meshes++
			case "gfx.light":
				lights++
			case "gfx.sun":
				suns++
			}
			for f, want := range fields {
				if !sameJSONNumbers(want, e.Values[comp][f]) {
					t.Errorf("the %s: %s.%s = %s, want %s", s.Name, comp, f, e.Values[comp][f], want)
				}
			}
		}
		// Fields the fixture leaves out take their defaults: an unscaled,
		// unrotated transform.
		if tr, ok := s.Components["world.transform"]; ok {
			if _, set := tr["scale"]; !set && !sameJSONNumbers(json.RawMessage("[1,1,1]"), e.Values["world.transform"]["scale"]) {
				t.Errorf("the %s: default scale %s", s.Name, e.Values["world.transform"]["scale"])
			}
		}
	}
	if meshes != 7 || lights != 1 || suns != 1 {
		t.Errorf("%d mesh instances, %d lights, %d suns; want 7, 1, 1", meshes, lights, suns)
	}
}

// sameJSONNumbers compares two JSON values, numbers to within 1e-5.
func sameJSONNumbers(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	var eq func(x, y any) bool
	eq = func(x, y any) bool {
		switch xv := x.(type) {
		case float64:
			yv, ok := y.(float64)
			return ok && math.Abs(xv-yv) <= 1e-5
		case []any:
			yv, ok := y.([]any)
			if !ok || len(xv) != len(yv) {
				return false
			}
			for i := range xv {
				if !eq(xv[i], yv[i]) {
					return false
				}
			}
			return true
		}
		return fmt.Sprint(x) == fmt.Sprint(y)
	}
	return eq(x, y)
}

// captureRoom captures the room until it has loaded and settled.
func captureRoom(t *testing.T, a *roomAgent, world string) (*image.NRGBA, agent.CaptureResult) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for {
		var res agent.CaptureResult
		c := a.call("viewport", "capture", map[string]any{"with_ids": true, "world": world, "camera": roomCam, "width": roomW, "height": roomH}, &res)
		if res.PendingLoads == 0 && res.Settled {
			if len(c) != 2 || c[0].Type != "image" || c[0].MimeType != "image/png" || res.Width != roomW || res.Height != roomH {
				t.Fatalf("capture: %d contents, %dx%d", len(c), res.Width, res.Height)
			}
			b, err := base64.StdEncoding.DecodeString(c[0].Data)
			if err != nil {
				t.Fatal(err)
			}
			src, err := png.Decode(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			img := image.NewNRGBA(src.Bounds())
			for y := range roomH {
				for x := range roomW {
					img.Set(x, y, src.At(x, y))
				}
			}
			return img, res
		}
		if time.Now().After(deadline) {
			t.Fatalf("the capture never settled: %d loads pending, settled %v", res.PendingLoads, res.Settled)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// roomProjector returns where a world point lands in a capture from
// roomCam, with the API's camera defaults (fov_y 1 rad, near 0.1 m).
func roomProjector(t *testing.T) func(mgl32.Vec3) (int, int) {
	view := mgl32.LookAtV(roomCam.Eye, roomCam.Target, mgl32.Vec3{0, 1, 0})
	proj := gfx.PerspectiveReverseZ(1, float32(roomW)/roomH, 0.1)
	vp := proj.Mul4(view)
	return func(p mgl32.Vec3) (int, int) {
		t.Helper()
		c := vp.Mul4x1(p.Vec4(1))
		x, y := c[0]/c[3], c[1]/c[3]
		if c[3] <= 0 || x < -0.95 || x > 0.95 || y < -0.95 || y > 0.95 {
			t.Fatalf("%v projects outside the capture: (%v, %v)", p, x, y)
		}
		return int((x + 1) / 2 * roomW), int((1 - y) / 2 * roomH)
	}
}

// rgb is a pixel averaged over a 3x3 patch, 0 to 255.
type rgb struct{ r, g, b float64 }

func (c rgb) lum() float64   { return 0.2126*c.r + 0.7152*c.g + 0.0722*c.b }
func (c rgb) String() string { return fmt.Sprintf("(%.0f, %.0f, %.0f)", c.r, c.g, c.b) }

func patch(img *image.NRGBA, x, y int) rgb {
	var c rgb
	n := 0.0
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			p := img.NRGBAAt(x+dx, y+dy)
			c.r, c.g, c.b = c.r+float64(p.R), c.g+float64(p.G), c.b+float64(p.B)
			n++
		}
	}
	return rgb{c.r / n, c.g / n, c.b / n}
}

// probeRoom checks the capture against the room spec (package rooms).
func probeRoom(t *testing.T, img *image.NRGBA, px func(mgl32.Vec3) (int, int)) {
	t.Helper()
	at := func(what string, p mgl32.Vec3) rgb {
		x, y := px(p)
		c := patch(img, x, y)
		t.Logf("%-28s %v at (%d, %d): %v", what, p, x, y, c)
		return c
	}
	// The top left corner sees nothing: the capture's background.
	background := patch(img, 2, 2)
	t.Logf("%-28s at (2, 2): %v", "background", background)
	// Sunlit floor, away from the lamp and the shadows: bright and grey
	// (the floor material is neutral and the sun white).
	lit := at("sunlit floor", mgl32.Vec3{0.8, 0, 2.5})
	if lit.lum() < 90 || math.Abs(lit.r-lit.b) > 0.15*lit.lum() {
		t.Errorf("the sunlit floor is %v: want bright and grey", lit)
	}
	// The crate's shadow on the floor east of it.
	shadow := at("floor in the crate's shadow", mgl32.Vec3{-0.7, 0, 0.2})
	if shadow.lum() > 0.6*lit.lum() {
		t.Errorf("the floor in the crate's shadow is %v, the sunlit floor %v: want the shadow at most 60%% as bright", shadow, lit)
	}
	// And the crate itself, brown.
	crate := at("crate top", mgl32.Vec3{-1.5, 1, 0.5})
	if !(crate.r > crate.g*1.15 && crate.g > crate.b*1.15) {
		t.Errorf("the crate's top is %v: want brown (red over green over blue)", crate)
	}
	// The west wall's shadow on the floor, out of the lamp's reach: dark
	// and grey.
	wallShadow := at("floor in the west wall's shadow", mgl32.Vec3{-3.2, 0, -1.5})
	if wallShadow.lum() > 0.6*lit.lum() || math.Abs(wallShadow.r-wallShadow.b) > 0.15*wallShadow.lum() {
		t.Errorf("the floor in the west wall's shadow is %v, the sunlit floor %v: want it dark and grey", wallShadow, lit)
	}
	// The lamp stands in that shadow: its pool of light on the floor
	// beneath it is orange, and brighter than the shadow around it.
	pool := at("floor under the lamp", mgl32.Vec3{-3, 0, 2.5})
	if pool.r < 1.5*pool.b || pool.r < pool.g*1.15 || pool.lum() < 1.3*wallShadow.lum() {
		t.Errorf("the floor under the lamp is %v, the shadowed floor %v: want orange and brighter", pool, wallShadow)
	}
	// Walls: the grey-blue plaster, blue over red, on the sunlit east wall,
	// the north wall and the lintel.
	for _, w := range []struct {
		what string
		p    mgl32.Vec3
	}{
		{"east wall (inner face)", mgl32.Vec3{3.99, 1.5, 1.5}},
		{"north wall, west of the door", mgl32.Vec3{-2.6, 1.8, -3.99}},
		{"lintel", mgl32.Vec3{0, 2.6, -3.99}},
	} {
		c := at(w.what, w.p)
		if c.b < 1.15*c.r || c.lum() < 0.6*background.lum()+10 {
			t.Errorf("the %s is %v: want the grey-blue wall", w.what, c)
		}
	}
	// The west wall's inner face looks away from the sun: darker than the
	// east wall's.
	west, east := at("west wall (inner face)", mgl32.Vec3{-3.99, 1.5, -2}), at("east wall (inner face), north", mgl32.Vec3{3.99, 1.5, -2})
	if west.lum() >= east.lum() {
		t.Errorf("the west wall (%v) is not darker than the sunlit east wall (%v)", west, east)
	}
	// Through the doorway there is nothing: the capture's background.
	door := at("through the doorway", mgl32.Vec3{0, 1.2, -4.2})
	if math.Abs(door.lum()-background.lum()) > 12 {
		t.Errorf("through the doorway is %v: want the background %v", door, background)
	}
}

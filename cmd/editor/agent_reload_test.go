//go:build agentapi

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	loader "github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/editor/checkout"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
)

// doubled returns the glTF block twice as large.
func doubled(t *testing.T, src []byte) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(src, &doc); err != nil {
		t.Fatal(err)
	}
	position := doc["accessors"].([]any)[0].(map[string]any)
	for _, k := range []string{"min", "max"} {
		for i, v := range position[k].([]any) {
			position[k].([]any)[i] = v.(float64) * 2
		}
	}
	buffer := doc["buffers"].([]any)[0].(map[string]any)
	const prefix = "data:application/octet-stream;base64,"
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(buffer["uri"].(string), prefix))
	if err != nil {
		t.Fatal(err)
	}
	for v := range 24 {
		for k := range 3 {
			at := b[v*32+k*4:]
			binary.LittleEndian.PutUint32(at, math.Float32bits(math.Float32frombits(binary.LittleEndian.Uint32(at))*2))
		}
	}
	buffer["uri"] = prefix + base64.StdEncoding.EncodeToString(b)
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A model changed on disk is drawn and selected at its new size once an
// agent reloads it, and one that does not import changes nothing.
func TestAgentReloadAssets(t *testing.T) {
	e, root := newTestEditor(t)
	e.root = root
	src := loader.NewMemSource()
	e.meshes = &meshLibrary{root: root, source: src}
	if err := os.Mkdir(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	item, err := assetCommand(t.Context(), root, "../../assets/rooms/room1/block.gltf", "", "Block.gltf")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.dropMesh(item, 720, 450); err != nil {
		t.Fatal(err)
	}
	row := func() entry { return e.rows[e.selected] }
	if !row().imported || row().half != (vec{.5, .5, .5}) {
		t.Fatalf("dropped %+v", row())
	}
	path := filepath.Join(root, "assets", item.Path)
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	app := e.doc.World().App()
	reload := func(paths ...string) (int, error) {
		t.Helper()
		type answer struct {
			n   int
			err error
		}
		done := make(chan answer, 1)
		go func() {
			ids, err := e.reloadAssets(t.Context(), app, paths)
			done <- answer{len(ids), err}
		}()
		for {
			select {
			case a := <-done:
				return a.n, a.err
			default:
				if err := app.Frame(time.Millisecond); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if err := os.WriteFile(path, doubled(t, old), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := reload("other.gltf"); n != 0 || err != nil || row().half != (vec{.5, .5, .5}) {
		t.Fatalf("another path reloaded %d: %v", n, err)
	}
	if n, err := reload(item.Path); n == 0 || err != nil || row().half != (vec{1, 1, 1}) {
		t.Fatalf("reloaded %d: %v, %+v", n, err, row().half)
	}
	baked, err := src.Open(t.Context(), assets.GUID(meshID(item)))
	if err != nil {
		t.Fatal(err)
	}
	if _, m, err := assets.DecodeMesh(baked, assets.DefaultLimits()); err != nil || m.Bounds.Max != [3]float32{1, 1, 1} {
		t.Fatalf("the source still has the old mesh: %v %+v", err, m.Bounds)
	}

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reload(item.Path); err == nil {
		t.Fatal("a broken model reloaded")
	}
	if now, _ := src.Open(t.Context(), assets.GUID(meshID(item))); !bytes.Equal(now, baked) || row().half != (vec{1, 1, 1}) {
		t.Fatal("a broken model replaced the last good one")
	}
}

// A scene changed on disk reloads into the open document and its rows, but
// not while the human drags something.
func TestAgentReloadScene(t *testing.T) {
	e, _ := newTestEditor(t)
	path := e.doc.Source().Path
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	next := bytes.Replace(old, []byte("wall east"), []byte("wall by agent"), 1)
	if err := os.WriteFile(path, next, 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(next)
	e.drag = &drag{}
	if err := e.reloadScene(e.doc, digest); !errors.Is(err, checkout.ErrBusy) || e.doc.Source().Base == digest {
		t.Fatalf("reloaded during a drag: %v", err)
	}
	e.drag = nil
	if err := e.reloadScene(e.doc, digest); err != nil || e.doc.Source().Base != digest {
		t.Fatal(err)
	}
	for _, r := range e.rows {
		if r.name == "wall by agent" {
			return
		}
	}
	t.Fatal("the rows still show the old scene")
}

// TestAgentReloadLive finds an entity, edits the open scene's file and
// reloads it through the live editor's socket.
func TestAgentReloadLive(t *testing.T) {
	const scene = `{"schema_version": 1, "entities": [{"id": "00000000-0000-7000-8000-000000000001",
		"components": {"world.name": {"text": "NAME"}, "world.transform": {"position": [1, 2, 3]}}}]}`
	before := []byte(strings.Replace(scene, "NAME", "old crate", 1))
	after := []byte(strings.Replace(scene, "NAME", "new crate", 1))
	h := startEditorOn(t, "depot.scene", before)
	c := agenthost.Dial(t, h.socket)
	c.Open("depot", agenthost.Token+"-depot")
	const world = "edit:depot.scene"
	find := func(name string) int {
		t.Helper()
		var res agent.EntityFindResult
		c.OK(agent.MethodEntityFind, map[string]any{"world": world, "name": name,
			"bounds": map[string]any{"min": [3]float32{0, 0, 0}, "max": [3]float32{4, 4, 4}}}, &res)
		return len(res.Entities)
	}
	if find("old crate") != 1 || find("new crate") != 0 {
		t.Fatal("the scene is not the one on disk")
	}
	if err := os.WriteFile(filepath.Join(h.root, "depot.scene"), after, 0o600); err != nil {
		t.Fatal(err)
	}
	// The editor watches the file too, and may be the one that reloads it.
	var res agent.SceneReloadResult
	c.OK(agent.MethodSceneReload, map[string]any{"world": world}, &res)
	digest := sha256.Sum256(after)
	if res.Hash != hex.EncodeToString(digest[:]) || res.Entities != 1 || find("new crate") != 1 || find("old crate") != 0 {
		t.Fatalf("reload: %+v", res)
	}
	var loaded agent.AssetsReloadResult
	c.OK(agent.MethodAssetsReload, map[string]any{}, &loaded)
	if loaded.Sources == 0 {
		t.Errorf("assets.reload looked at nothing: %+v", loaded)
	}
	var perf agent.PerfStatsResult
	c.OK(agent.MethodPerfStats, map[string]any{"frames": 5}, &perf)
	if len(perf.Frames) == 0 || perf.Engine.Entities == 0 {
		t.Errorf("perf.stats: %+v", perf)
	}
}

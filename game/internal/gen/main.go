// Command gen compiles Waterworks spawn batches to canonical snapshots.
// Authored levels may add gameplay entities and links on top of a batch.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/world"
)

func main() {
	if err := generate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate() error {
	files, err := filepath.Glob("*.batch.json")
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no Waterworks batches")
	}
	if err = os.MkdirAll("generated", 0755); err != nil {
		return err
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		// A milestone delta is applied after its base batch. Keep the
		// original snapshot available for the previous reference probes.
		var inputs [][]byte
		if base, ok := strings.CutSuffix(file, ".m3.batch.json"); ok {
			src, err := os.ReadFile(base + ".batch.json")
			if err != nil {
				return err
			}
			inputs = append(inputs, src)
		}
		b, err := compile(append(inputs, data)...)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		name := filepath.Join("generated", strings.TrimSuffix(file, ".batch.json")+".scene")
		if file == "room3.batch.json" {
			src, err := hubSource(b)
			if err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			if err = writeChanged("hub_gen.go", src); err != nil {
				return err
			}
		}
		if err = writeChanged(name, b); err != nil {
			return err
		}
	}
	return nil
}

func writeChanged(name string, data []byte) error {
	if old, err := os.ReadFile(name); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return core.WriteFileAtomic(name, data)
}

// Explicit published IDs take precedence. For new named greybox entities
// derive a UUIDv8 from the room and name, independent of ordering or pose.
func namedID(room, name string) uuid.UUID {
	hash := sha256.Sum256([]byte("god3/rooms/" + room + "\x00" + name))
	id := uuid.UUID(hash[:16])
	id[6] = id[6]&15 | 0x80
	id[8] = id[8]&63 | 0x80
	return id
}

func compile(inputs ...[]byte) ([]byte, error) {
	var batch agent.BatchParams
	for i, data := range inputs {
		var part agent.BatchParams
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&part); err != nil {
			return nil, err
		}
		if dec.Decode(new(any)) != io.EOF || part.World == "" || len(part.Commands) == 0 {
			return nil, fmt.Errorf("invalid batch")
		}
		if i == 0 {
			batch = part
			continue
		}
		if part.World != batch.World {
			return nil, fmt.Errorf("batch targets %q, expected %q", part.World, batch.World)
		}
		batch.Commands = append(batch.Commands, part.Commands...)
	}
	if len(inputs) == 0 {
		return nil, fmt.Errorf("missing base batch")
	}
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		if err := types.Add(ct); err != nil {
			return nil, err
		}
	}
	type entity struct {
		ID         uuid.UUID      `json:"id"`
		Components map[string]any `json:"components"`
	}
	entities := make([]entity, 0, len(batch.Commands))
	seen := map[uuid.UUID]map[string]any{}
	for _, c := range batch.Commands {
		if c.Op == agent.OpAdd {
			fields := seen[c.Entity]
			if fields == nil {
				return nil, fmt.Errorf("missing target %s", c.Entity)
			}
			if c.Component == "" || c.Component == "world.name" || c.Component == "world.parent" {
				return nil, fmt.Errorf("invalid component %q", c.Component)
			}
			if _, ok := fields[c.Component]; ok {
				return nil, fmt.Errorf("duplicate component %s on %s", c.Component, c.Entity)
			}
			if c.Values == nil {
				c.Values = make(map[string]json.RawMessage)
			}
			fields[c.Component] = c.Values
			continue
		}
		if c.Op != agent.OpSpawn || c.Name == "" {
			return nil, fmt.Errorf("expected a named spawn, got %q", c.Op)
		}
		if c.Entity == uuid.Nil() {
			c.Entity = namedID(batch.World, c.Name)
		}
		if seen[c.Entity] != nil {
			return nil, fmt.Errorf("duplicate entity %s", c.Entity)
		}
		if c.Parent != uuid.Nil() && seen[c.Parent] == nil {
			return nil, fmt.Errorf("missing parent %s", c.Parent)
		}
		fields := map[string]any{"world.name": map[string]string{"text": c.Name}}
		if c.Parent != uuid.Nil() {
			fields["world.parent"] = map[string]uuid.UUID{"entity": c.Parent}
		}
		for k, v := range c.Components {
			if k == "world.name" || k == "world.parent" {
				return nil, fmt.Errorf("use batch name and parent for %s", c.Name)
			}
			fields[k] = v
		}
		seen[c.Entity] = fields
		entities = append(entities, entity{c.Entity, fields})
	}
	raw, err := json.Marshal(map[string]any{"schema_version": world.SceneVersion, "entities": entities})
	if err != nil {
		return nil, err
	}
	scene, err := world.ParseScene(raw, types, world.SceneMigrations())
	if err != nil {
		return nil, err
	}
	scene.Sort()
	return world.MarshalScene(scene, types)
}

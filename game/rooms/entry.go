package rooms

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// Entry fixtures are presentation data. Do not reapply the batch to the
// simulation, which already loads the door and starts its own mechanisms.
//
//go:embed room1.m3.batch.json
var entryDelta string

type EntryFixtures struct {
	Hum   mgl32.Vec3
	Probe gfx.ProbePlacement
}

// EntryLighting resolves the emitter against its lamp in the shipped scene.
// Read once at scene construction. The returned placement has no GPU handle.
func EntryLighting() (EntryFixtures, error) {
	type transform struct {
		Position, Scale mgl32.Vec3
	}
	type components struct {
		Transform *transform `json:"world.transform"`
	}
	var batch struct {
		Commands []struct {
			Entity, Parent string
			Components     components
		}
	}
	var scene struct {
		Entities []struct {
			ID         string
			Components components
		}
	}
	var out EntryFixtures
	if err := json.Unmarshal([]byte(entryDelta), &batch); err != nil {
		return out, err
	}
	if err := json.Unmarshal(Level(), &scene); err != nil {
		return out, err
	}
	var lamp string
	for _, c := range batch.Commands {
		tr := c.Components.Transform
		if tr == nil {
			continue
		}
		switch c.Entity {
		case "d70a8cd3-2518-4d2b-85ae-022a3698830a":
			lamp, out.Hum = c.Parent, tr.Position
		case "f1ee42ee-191d-4316-9745-07ffa0ae75e3":
			half := tr.Scale.Mul(.5)
			out.Probe = gfx.ProbePlacement{Position: tr.Position, BoxMin: tr.Position.Sub(half), BoxMax: tr.Position.Add(half)}
		}
	}
	if out.Probe.BoxMin == out.Probe.BoxMax {
		return out, fmt.Errorf("entry probe missing or empty")
	}
	for _, e := range scene.Entities {
		if e.ID == lamp && e.Components.Transform != nil {
			out.Hum = out.Hum.Add(e.Components.Transform.Position)
			return out, nil
		}
	}
	return out, fmt.Errorf("entry hum has no lamp")
}

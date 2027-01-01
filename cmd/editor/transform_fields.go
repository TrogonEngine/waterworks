package main

import (
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/inspector"
)

func (t tool) transformField() core.FieldSchema {
	schema := world.Transform{}.Schema()
	id := core.FieldID(1)
	switch t {
	case rotate:
		id = 2
	case scale:
		id = 3
	}
	raw, _ := schema.Field(id)
	f := *raw
	if f.Kind == core.KindQuat {
		// The schema bounds quaternion components, not angles.
		f.HasMin, f.HasMax, f.Unit = false, false, "deg"
	}
	return f
}

func (t tool) channels(tr *world.Transform) vec {
	switch t {
	case rotate:
		return inspector.Degrees(tr.Rotation)
	case scale:
		return tr.Scale
	}
	return tr.Position
}

func (t tool) editChannel(tr *world.Transform, axis int, value float32, relative bool) bool {
	v := t.channels(tr)
	if relative {
		value += v[axis]
	}
	if v[axis] == value {
		return false
	}
	v[axis] = value
	switch t {
	case rotate:
		tr.Rotation = inspector.Rotation(v)
	case scale:
		tr.Scale = v
	default:
		tr.Position = v
	}
	return true
}

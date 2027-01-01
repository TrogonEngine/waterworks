package main

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/material"
)

// The range, intensity and linear RGB channels share the numeric editor.
// Expose only the intersection of the selected entities' components.
func (e *editor) lightValues(p *ui.Editor) {
	if len(e.rows) == 0 {
		return
	}
	st, _ := world.StoreOf(e.doc.World())
	read := func(id uuid.UUID) *gfx.SceneLight {
		obj, ok := st.Lookup(id)
		if !ok {
			return nil
		}
		l, _ := st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight)
		return l
	}
	first := read(e.rows[e.selected].id)
	if first == nil {
		return
	}
	p.Light = lightChannels(first)
	for i, c := range first.Color {
		p.LightRGB[i] = material.SRGB(c)
	}
	p.LightSpot = gfx.LightType(first.Type) == gfx.LightSpot
	p.LightShadows = first.Shadows
	for id := range e.extra {
		l := read(id)
		if l == nil {
			return
		}
		p.LightTypeMixed = p.LightTypeMixed || first.Type != l.Type
		p.LightShadowsMixed = p.LightShadowsMixed || first.Shadows != l.Shadows
		for i, v := range lightChannels(l) {
			p.LightMixed[i] = p.LightMixed[i] || v != p.Light[i]
		}
	}
	p.HasLight = true
	p.InspectorFirst = min(e.inspectorFirst, p.InspectorLimit())
}

func lightChannels(l *gfx.SceneLight) [7]float32 {
	return [7]float32{l.Range, l.Intensity, l.Color[0], l.Color[1], l.Color[2], l.Inner, l.Outer}
}
func lightField(channel int) core.FieldID { return [...]core.FieldID{4, 3, 2, 2, 2, 5, 6}[channel-1] }

func (e *editor) editLight(channel int, value float32, relative bool) error {
	return e.changeLight(lightField(channel), func(l *gfx.SceneLight) (core.Value, error) {
		v := value
		if relative {
			v += lightChannels(l)[channel-1]
		}
		switch channel {
		case 3, 4, 5:
			col := l.Color
			col[channel-3] = v
			return core.Vec3Value(col), nil
		case 6:
			if v > l.Outer {
				return core.Value{}, fmt.Errorf("inner angle must be at most %g rad", l.Outer)
			}
		case 7:
			if v < l.Inner {
				return core.Value{}, fmt.Errorf("outer angle must be at least %g rad", l.Inner)
			}
		}
		return core.Float32Value(v), nil
	})
}

func (e *editor) setLightOption(field core.FieldID, value core.Value) {
	err := e.changeLight(field, func(*gfx.SceneLight) (core.Value, error) { return value, nil })
	e.status = "Updated light"
	if err != nil {
		e.status = err.Error()
	}
	e.refresh()
}

func (e *editor) changeLight(field core.FieldID, change func(*gfx.SceneLight) (core.Value, error)) error {
	st, _ := world.StoreOf(e.doc.World())
	var batch []core.Command
	for _, id := range e.selectedIDs() {
		obj, ok := st.Lookup(id)
		if !ok {
			return fmt.Errorf("missing entity")
		}
		if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
			return fmt.Errorf("selection contains a locked entity")
		}
		l, ok := st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight)
		if !ok {
			return fmt.Errorf("selection does not share a light")
		}
		out, err := change(l)
		if err != nil {
			return err
		}
		if old, _ := l.GetField(field); old == out {
			continue
		}
		batch = append(batch, core.SetField(id, gfx.SceneLightComponentID, field, out))
	}
	if len(batch) == 0 {
		return nil
	}
	return e.doc.Edit("Edit light", batch...)
}

// Share a mesh's proxy when an entity has both components. Light-only
// entities own a proxy for exactly as long as the light is visible.
func (e *editor) previewLight(v, st world.Store, r *entry, obj world.Entity, l *gfx.SceneLight) error {
	if l == nil || r.hidden {
		if !r.light {
			return nil
		}
		var err error
		if r.mesh {
			err = v.Remove(r.proxy, gfx.SceneLightComponentID)
		} else {
			err = v.Destroy(r.proxy)
		}
		if err == nil {
			r.light = false
		}
		return err
	}
	if !r.light {
		var err error
		if r.mesh {
			_, err = v.Add(r.proxy, gfx.SceneLightComponentID)
		} else {
			r.proxy, _, err = e.addProxy(r.id, gfx.SceneLightComponentID)
		}
		if err != nil {
			return err
		}
		r.light = true
	}
	*v.Get(r.proxy, gfx.SceneLightComponentID).(*gfx.SceneLight) = *l
	if !r.mesh {
		g := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
		tr := v.Get(r.proxy, world.TransformComponentID).(*world.Transform)
		tr.Position, tr.Rotation = g.Position, g.Rotation
	}
	return nil
}

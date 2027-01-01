package main

import (
	"fmt"
	"math"
	"strconv"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/editor/material"
)

// Keep a reversible scale for HDR radiance. Do not fold a light's independent
// intensity field into its colour or apply the RGB transfer curve to alpha.
func colourBytes(c [4]float32) ([4]byte, float32) {
	scale := max(1, c[0], c[1], c[2])
	var rgba [4]byte
	for i := range 3 {
		rgba[i] = material.SRGB(c[i] / scale)
	}
	rgba[3] = byte(math.Round(float64(min(1, max(0, c[3]))) * 255))
	return rgba, scale
}

func colourHex(c [4]float32) string {
	b, _ := colourBytes(c)
	return fmt.Sprintf("#%02X%02X%02X", b[0], b[1], b[2])
}

func colourValue(kind core.ValueKind, c [4]float32) core.Value {
	if kind == core.KindVec3 {
		return core.Vec3Value([3]float32(c[:3]))
	}
	return core.Vec4Value(c)
}

func linearRGBA(v core.Value) [4]float32 {
	if v.Kind() == core.KindVec3 {
		c := v.Vec3()
		return [4]float32{c[0], c[1], c[2], 1}
	}
	return v.Vec4()
}

func replaceColour(old core.Value, text string) (core.Value, error) {
	rgb, ok := material.ParseHex(text)
	if !ok {
		return old, fmt.Errorf("expected #RRGGBB in sRGB")
	}
	c := linearRGBA(old)
	b, scale := colourBytes(c)
	for i, v := range rgb {
		// A display byte can cover many linear floats. Keep untouched
		// channels bit-exact even when only one hex pair changed.
		if material.SRGB(v) != b[i] {
			c[i] = v * scale
		}
	}
	return colourValue(old.Kind(), c), nil
}

// The picker precedes the precise linear channels. A valid edit to any
// of these rows updates the swatch before the scene changes.
func (p *schemaPanel) previewColour(i int) [4]float32 {
	f := p.rows[i]
	old := colourValue(f.Schema.Kind, f.Linear)
	lane := p.rows[p.selected]
	switch {
	case p.selected == i && p.history != nil:
		v, err := replaceColour(old, p.history[p.cursor].text)
		if err == nil {
			return linearRGBA(v)
		}
	case lane.Schema.Colour && lane.Lane >= 0 && p.selected-i == lane.Lane+1:
		var v core.Value
		var err error
		switch {
		case p.history != nil:
			v, err = lane.Replace(old, p.history[p.cursor].text)
		case p.scrub != nil:
			v, err = lane.Offset(old, p.scrub.delta)
		default:
			return f.Linear
		}
		if err == nil {
			return linearRGBA(v)
		}
	}
	return f.Linear
}

func (p *schemaPanel) colourLine(i int, line *ui.FieldLine) {
	if p.rows[i].Mixed {
		return
	}
	c := p.previewColour(i)
	if i != p.selected {
		line.Value = colourHex(c)
	}
	b, scale := colourBytes(c)
	line.HasSwatch, line.Swatch = true, b
	if scale > 1 {
		line.Label += " ×" + strconv.FormatFloat(float64(scale), 'g', -1, 32)
	}
}

package main

import (
	"math"
	"strconv"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/editor/inspector"
)

type fieldScrub struct {
	first  int // Keep the label under the pointer when selecting a different row.
	origin float32
	moved  bool
	delta  float64
}

func scrubStep(f inspector.Field) float64 {
	if f.Lane == inspector.ColourLane || f.Schema.Enum != "" || f.Schema.Flags != "" {
		return 0
	}
	switch f.Schema.Kind {
	case core.KindInt, core.KindUint:
		return 1
	case core.KindQuat:
		return .5
	case core.KindFloat32, core.KindFloat64, core.KindVec2, core.KindVec3, core.KindVec4:
		return .01
	}
	return 0
}

// While dragging a label, show the relative change. Read the individual
// starting values only on release, once the document revision is checked.
func (e *editor) moveField(ev core.InputEvent, x float32) {
	p := e.fields
	d := p.scrub
	if ev.Kind != core.InputPointer && !(ev.Kind == core.InputRelease && ev.Code == 0) {
		return
	}
	dx := float64(x - d.origin)
	if math.IsNaN(dx) || math.IsInf(dx, 0) {
		p.scrub = nil
		e.layer = nil
		return
	}
	f := p.rows[p.selected]
	d.moved = d.moved || math.Abs(dx) >= 3
	if d.moved {
		d.delta = math.Round(dx) * scrubStep(f)
	}
	e.layer = nil
	if ev.Kind != core.InputRelease {
		return
	}
	p.scrub = nil
	if !d.moved {
		e.fieldKey(key(platform.KeyEnter))
		return
	}
	if d.delta == 0 || !e.currentFields(p) {
		return
	}
	e.applyField(p, f, func(old core.Value) (core.Value, error) {
		return f.Offset(old, d.delta)
	})
}

func (d *fieldScrub) preview(f inspector.Field) string {
	if f.Mixed {
		return "Mixed  " + strconv.FormatFloat(d.delta, 'f', 2, 64)
	}
	text, err := f.OffsetText(f.Value, d.delta)
	if err != nil {
		return f.Value
	}
	return text
}

//go:build dev

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

// Input recording, replay and probes for the shell checks (M4a.16): a live
// session records the editor's input, composition included, and probes
// the edited field after each text event; replaying the recording must
// produce the same probes.

// inputRecord is one recorded event: Tick counts fixed ticks from the
// first one the editor ran.
type inputRecord struct {
	Tick   int              `json:"tick"`
	Kind   core.InputKind   `json:"kind"`
	Device core.InputDevice `json:"device"`
	Code   uint16           `json:"code"`
	X, Y   float32
}

// fieldProbe is the edited field after an event.
type fieldProbe struct {
	Seq      int    `json:"seq"`
	Event    string `json:"event"`
	Label    string `json:"label"`
	Value    string `json:"value"`             // as displayed, preedit included
	Text     string `json:"text"`              // the field's own text
	Caret    int    `json:"caret"`             // displayed caret
	Anchor   int    `json:"anchor"`            // displayed anchor
	Preedit  [2]int `json:"preedit"`           // displayed composition
	NoCaret  bool   `json:"no_caret"`          //
	Steps    int    `json:"steps"`             // undo steps in the field
	Name     string `json:"name"`              // the selected entity's name
	Snapshot string `json:"snapshot,omitzero"` // PNG of the field panel
	Window   string `json:"window,omitzero"`   // scale, logical and framebuffer size
}

// inputLogFlags registers the flags at start-up, beside the editor's own.
var inputLogFlags = addInputLogFlags(flag.CommandLine)

func (e *editor) startInputLog(a *core.App) error { return inputLogFlags(e, a) }

func addInputLogFlags(fs *flag.FlagSet) func(*editor, *core.App) error {
	record := fs.String("record-input", "", "dev: write the editor's input events to this file")
	replay := fs.String("replay-input", "", "dev: play recorded input events alone, then quit")
	script := fs.String("input-script", "", "dev: play recorded input events alongside the devices")
	probe := fs.String("probe", "", "dev: write field probes to this file and panel PNGs beside it")
	return func(e *editor, a *core.App) error {
		if *record != "" && *replay != "" || *replay != "" && *script != "" {
			return errors.New("-replay-input cannot be combined with -record-input or -input-script")
		}
		alone := *replay != ""
		if *script != "" {
			replay = script
		}
		var tick int
		if err := a.AddSystem(core.FixedUpdate, core.System{Name: "editor.inputlog.tick", Before: []string{"editor.input"}, Run: func(*core.SystemCtx) { tick++ }}); err != nil {
			return err
		}
		if *record != "" {
			f, err := os.Create(*record)
			if err != nil {
				return err
			}
			w := json.NewEncoder(f)
			e.recordInput = func(ev core.InputEvent) {
				_ = w.Encode(inputRecord{tick, ev.Kind, ev.Device, ev.Code, ev.X, ev.Y})
			}
		}
		if *replay != "" {
			recs, err := readRecords(*replay)
			if err != nil {
				return err
			}
			in, next := a.Input(), 0
			first := -1
			if err := a.AddSystem(core.FixedUpdate, core.System{Name: "editor.inputlog.replay", After: []string{"editor.inputlog.tick"}, Run: func(*core.SystemCtx) {
				if first < 0 {
					first = tick
					if alone {
						in.SetAccepted(core.Sources(core.SourceReplay))
					}
				}
				for next < len(recs) && recs[next].Tick <= tick-first+1 {
					r := recs[next]
					in.Push(core.InputEvent{Kind: r.Kind, Device: r.Device, Source: core.SourceReplay, Code: r.Code, X: r.X, Y: r.Y})
					next++
				}
				if alone && next == len(recs) && tick-first > recs[len(recs)-1].Tick+30 {
					a.RequestQuit()
				}
			}}); err != nil {
				return err
			}
		}
		if *probe != "" {
			f, err := os.Create(*probe)
			if err != nil {
				return err
			}
			w := json.NewEncoder(f)
			dir, base := filepath.Dir(*probe), strings.TrimSuffix(filepath.Base(*probe), filepath.Ext(*probe))
			seq := 0
			e.probeInput = func(ev core.InputEvent) {
				if ev.Kind != core.InputText && ev.Kind != core.InputCompose && !(ev.Kind == core.InputPress && ev.Device == core.DeviceKeyboard) {
					return
				}
				seq++
				p := e.probe(seq, ev)
				if ev.Kind != core.InputPress || ev.Code == platform.KeyZ || ev.Code == platform.KeyY || ev.Code == platform.KeyEnter || ev.Code == platform.KeyEnd {
					if name, err := e.snapshotFields(dir, fmt.Sprintf("%s-%03d.png", base, seq)); err == nil {
						p.Snapshot = name
					}
				}
				_ = w.Encode(p)
			}
		}
		return nil
	}
}

func readRecords(path string) ([]inputRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var recs []inputRecord
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r inputRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		recs = append(recs, r)
	}
	if len(recs) == 0 {
		return nil, fmt.Errorf("%s: no events", path)
	}
	return recs, sc.Err()
}

func (e *editor) probe(seq int, ev core.InputEvent) fieldProbe {
	p := fieldProbe{Seq: seq, Event: fmt.Sprintf("%v %d %g %g", ev.Kind, ev.Code, ev.X, ev.Y)}
	if e.win != nil && os.Getenv("TROGON_PROBE_WINDOW") != "" {
		w, h := e.win.Size()
		fw, fh := e.win.FramebufferSize()
		p.Window = fmt.Sprintf("%g %dx%d %dx%d", e.win.ScaleFactor(), w, h, fw, fh)
	}
	if len(e.rows) > 0 && e.selected >= 0 && e.selected < len(e.rows) {
		p.Name = e.rows[e.selected].name
	}
	if e.fields == nil || e.fields.history == nil {
		return p
	}
	f := e.fields.packet(e.width, e.height)
	e.ime.fieldPreedit(f)
	if f.Selected >= 0 && f.Selected < len(f.Rows) {
		p.Value, p.Label = f.Rows[f.Selected].Value, f.Rows[f.Selected].Label
	}
	v := e.fields.history[e.fields.cursor]
	p.Text, p.Caret, p.Anchor, p.Preedit, p.NoCaret, p.Steps = v.text, f.Caret, f.Anchor, f.Preedit, f.NoCaret, e.fields.cursor
	return p
}

// snapshotFields writes the field panel as the overlay draws it.
func (e *editor) snapshotFields(dir, name string) (string, error) {
	pk := e.packet()
	if pk.Fields == nil {
		return "", errors.New("no field panel")
	}
	img := widgets.EditorOverlay(pk)
	crop := img.SubImage(pk.Fields.Bounds(e.width, e.height).Intersect(img.Bounds()))
	out := image.NewRGBA(crop.Bounds().Sub(crop.Bounds().Min))
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			out.Set(x, y, crop.At(crop.Bounds().Min.X+x, crop.Bounds().Min.Y+y))
		}
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	defer f.Close()
	return name, png.Encode(f, out)
}

package gamepad

import (
	"encoding/binary"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"
)

// A browser numbers the controls of a pad it knows as this package does
// (the W3C Standard Gamepad) and gives their state, not events. webPads
// turns the states into the kernel events the same pad would send on Linux,
// so that everything behind a [Source] works alike. source_js.go reads the
// states.

// The state of the pads as the page hands it over (class Pads in
// cmd/web/page/page.js): little-endian float32s, webStride for each slot of
// the browser's list. They are the slot's kind, then pressed and value of
// each button, then the axes.
const (
	webSlots  = 8
	webAxes   = 4
	webStride = 1 + 2*standardButtons + webAxes
	webBytes  = 4 * webStride * webSlots

	// The kinds of slot.
	webEmpty    = 0
	webOther    = 1 // a pad without the standard mapping
	webStandard = 2
)

// webState is the state of one slot.
type webState struct {
	connected, standard bool
	pressed             [standardButtons]bool
	value               [standardButtons]float32
	axes                [webAxes]float32
}

// decodeWeb reads what the page wrote. b has webBytes bytes.
func decodeWeb(b []byte, out *[webSlots]webState) {
	next := func() float32 {
		v := math.Float32frombits(binary.LittleEndian.Uint32(b))
		b = b[4:]
		return v
	}
	for i := range out {
		s := &out[i]
		kind := next()
		s.connected, s.standard = kind != webEmpty, kind == webStandard
		for j := range s.pressed {
			s.pressed[j] = next() != 0
			s.value[j] = next()
		}
		for j := range s.axes {
			s.axes[j] = next()
		}
	}
}

// webRange is the travel of a stick or a trigger as an event's value.
const webRange = math.MaxInt16

// webKeys are the buttons of a standard pad but the triggers, and webAbs
// its axes: the sticks, then the triggers.
var (
	webKeys = [...]int{btnSouth, btnEast, btnNorth, btnWest, btnTL, btnTR, btnSelect, btnStart, btnMode, btnThumbL, btnThumbR,
		btnDPadUp, btnDPadUp + 1, btnDPadUp + 2, btnDPadRight}
	webAbs = [webAxes + 2]uint16{absX, absY, absRX, absRY, absZ, absRZ}
)

// maxWebName bounds the part of a pad's name that is logged.
const maxWebName = 128

// webDevice describes a standard pad as the kernel would. Its bus is 0, so
// that no mapping of the database, which numbers a driver's buttons, fits
// it. id is the browser's: Chromium writes
// "name (STANDARD GAMEPAD Vendor: 045e Product: 028e)" and Firefox
// "045e-028e-name", without leading zeros on some systems. Either may know
// no IDs, as for an XInput pad.
func webDevice(id string) *Device {
	d := &Device{}
	d.Name, d.Vendor, d.Product = parseWebID(id)
	for _, c := range webKeys {
		d.Keys[c/64] |= 1 << (c % 64)
	}
	for _, c := range webAbs {
		d.Abs |= 1 << c
	}
	return d
}

func parseWebID(id string) (name string, vendor, product uint16) {
	name = id
	defer func() {
		if len(name) > maxWebName {
			name = strings.ToValidUTF8(name[:maxWebName], "")
		}
	}()
	ids := func(v, p string) bool {
		a, errA := strconv.ParseUint(v, 16, 16)
		b, errB := strconv.ParseUint(p, 16, 16)
		if errA != nil || errB != nil {
			return false
		}
		vendor, product = uint16(a), uint16(b)
		return true
	}
	if i := strings.LastIndex(id, " ("); i >= 0 && strings.HasSuffix(id, ")") {
		note := id[i+2 : len(id)-1]
		_, numbers, _ := strings.Cut(note, "Vendor: ")
		if v, p, ok := strings.Cut(numbers, " Product: "); ok && ids(v, p) || strings.HasSuffix(note, "STANDARD GAMEPAD") {
			name = id[:i]
			return
		}
	}
	if f := strings.SplitN(id, "-", 3); len(f) == 3 && ids(f[0], f[1]) {
		name = f[2]
	}
	return
}

// webPad is the pad in one slot.
type webPad struct {
	connected bool
	device    *Device // nil for a pad that is not standard
	read      bool    // its events are reported

	codes   [standardButtons]uint16 // key codes; 0 for the triggers
	pressed uint32                  // as last reported
	axes    [webAxes + 2]int32
}

// webPads follows the browser's pads. The zero value with its log and id
// set has seen none.
type webPads struct {
	log *slog.Logger
	id  func(slot int) string // the browser's id of the pad in a slot

	slots  [webSlots]webPad
	serial int // of the last pad that connected
	// away says that pads went unread or the page was left since the last
	// sample. What is held then must not count as just pressed.
	away bool
	gone [webSlots]bool // slots a pad left since the last sample
}

// left notes that the pad in a slot was unplugged, in case another one is
// there by the next sample.
func (w *webPads) left(slot int) {
	if slot >= 0 && slot < webSlots {
		w.gone[slot] = true
	}
}

// sample reports what changed since the last one.
func (w *webPads) sample(now *[webSlots]webState, emit func(Event)) {
	at := time.Now()
	changed := false
	for i := range w.slots {
		p, s := &w.slots[i], &now[i]
		if p.connected && (!s.connected || w.gone[i]) {
			if p.read {
				emit(Event{Kind: Disconnected, Pad: p.device.ID, At: at})
			}
			*p = webPad{}
			changed = true
		}
		if s.connected && !p.connected {
			w.connect(i, s.standard)
			changed = true
		}
	}
	if w.away {
		for i := range w.slots {
			if p := &w.slots[i]; p.read {
				emit(Event{Kind: Resumed, Pad: p.device.ID, Axes: p.hold(&now[i]), At: at})
			}
		}
	}
	for i := range w.slots {
		if p := &w.slots[i]; p.read {
			p.report(&now[i], emit, at)
		}
	}
	if changed {
		w.choose(now, emit, at)
	}
	w.away, w.gone = false, [webSlots]bool{}
}

func (w *webPads) connect(slot int, standard bool) {
	p := &w.slots[slot]
	p.connected = true
	d := webDevice(w.id(slot))
	if !standard {
		w.log.Info("gamepad: ignored a pad whose buttons the browser does not know", "name", d.Name, "vendor", d.Vendor, "product", d.Product)
		return
	}
	w.serial++
	d.ID, d.Node = fmt.Sprintf("web%d", w.serial), fmt.Sprintf("slot%d", slot)
	p.device = d
	// Ask the layout the events will be read with, which depends on the
	// family, instead of repeating it.
	for _, b := range defaultBindings(d) {
		if b.out.kind == outButton {
			p.codes[b.out.code] = b.code
		}
	}
}

// choose starts and stops reading pads, as Steam's virtual ones come and go.
func (w *webPads) choose(now *[webSlots]webState, emit func(Event), at time.Time) {
	var devs []Device
	for _, p := range w.slots {
		if p.device != nil {
			devs = append(devs, *p.device)
		}
	}
	want := map[string]bool{}
	for _, d := range Select(devs, func(*Device) bool { return false }) {
		want[d.ID] = true
	}
	for i := range w.slots {
		if p := &w.slots[i]; p.read && !want[p.device.ID] {
			p.read = false
			emit(Event{Kind: Hidden, Pad: p.device.ID, At: at})
		}
	}
	for i := range w.slots {
		if p := &w.slots[i]; p.device != nil && !p.read && want[p.device.ID] {
			p.read = true
			emit(Event{Kind: Connected, Pad: p.device.ID, Device: p.device, Axes: p.hold(&now[i]), At: at})
		}
	}
}

// hold takes s as reported and returns the axes. The buttons that are down
// go unreported until they are let go.
func (p *webPad) hold(s *webState) map[uint16]AxisRange {
	p.pressed, p.axes = s.controls()
	axes := make(map[uint16]AxisRange, len(p.axes))
	for i, v := range p.axes {
		r := AxisRange{Value: v, Min: -webRange, Max: webRange}
		if i >= webAxes {
			r.Min = 0
		}
		axes[webAbs[i]] = r
	}
	return axes
}

// report emits the controls that changed.
func (p *webPad) report(s *webState, emit func(Event), at time.Time) {
	pressed, axes := s.controls()
	for i, v := range axes {
		if v != p.axes[i] {
			emit(Event{Kind: Changed, Pad: p.device.ID, Type: evAbs, Code: webAbs[i], Value: v, At: at})
		}
	}
	for i, code := range p.codes {
		if bit := uint32(1) << i; code != 0 && (pressed^p.pressed)&bit != 0 {
			emit(Event{Kind: Changed, Pad: p.device.ID, Type: evKey, Code: code, Value: int32(pressed >> i & 1), At: at})
		}
	}
	p.pressed, p.axes = pressed, axes
}

// controls returns the buttons that are down, and the axes as event values
// in the order of webAbs.
func (s *webState) controls() (pressed uint32, axes [webAxes + 2]int32) {
	for i, down := range s.pressed {
		if down {
			pressed |= 1 << i
		}
	}
	for i, v := range s.axes {
		axes[i] = webValue(v, -1)
	}
	for i := range 2 {
		v := webValue(s.value[ButtonLT+i], 0)
		if v == 0 && s.pressed[ButtonLT+i] { // a trigger that is only a button
			v = webRange
		}
		axes[webAxes+i] = v
	}
	return pressed, axes
}

// webValue converts v, from low to 1, to an event's value. What is no
// number is at rest.
func webValue(v, low float32) int32 {
	if v != v {
		return 0
	}
	return int32(math.Round(float64(min(max(v, low), 1)) * webRange))
}

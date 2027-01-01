package gamepad

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core"
)

// The id strings browsers give, as their sources format them.
const (
	chromiumXbox      = "Xbox 360 Controller (STANDARD GAMEPAD Vendor: 045e Product: 028e)"
	chromiumDualSense = "Sony Interactive Entertainment DualSense Wireless Controller (STANDARD GAMEPAD Vendor: 054c Product: 0ce6)"
	chromiumSteam     = "Microsoft X-Box 360 pad 0 (STANDARD GAMEPAD Vendor: 28de Product: 11ff)"
	firefoxSwitch     = "057e-2009-Nintendo Switch Pro Controller"
)

func TestParseWebID(t *testing.T) {
	for _, tc := range []struct {
		id, name        string
		vendor, product uint16
		family          Family
	}{
		{chromiumXbox, "Xbox 360 Controller", 0x045e, 0x028e, Xbox},
		{chromiumDualSense, "Sony Interactive Entertainment DualSense Wireless Controller", 0x054c, 0x0ce6, PlayStation},
		{"Pro Controller (STANDARD GAMEPAD Vendor: 057e Product: 2009)", "Pro Controller", 0x057e, 0x2009, Switch},
		{"Wireless Controller (Vendor: 054c Product: 05c4)", "Wireless Controller", 0x054c, 0x05c4, PlayStation},
		{"Pad (Pro) (STANDARD GAMEPAD Vendor: 2dc8 Product: 3106)", "Pad (Pro)", 0x2dc8, 0x3106, Xbox},
		{"Xbox 360 Controller (XInput STANDARD GAMEPAD)", "Xbox 360 Controller", 0, 0, Xbox},
		{firefoxSwitch, "Nintendo Switch Pro Controller", 0x057e, 0x2009, Switch},
		{"54c-ce6-Wireless Controller", "Wireless Controller", 0x054c, 0x0ce6, PlayStation},
		{"045e-028e-Microsoft X-Box 360 pad", "Microsoft X-Box 360 pad", 0x045e, 0x028e, Xbox},
		{"xinput", "xinput", 0, 0, Xbox},
		{"", "", 0, 0, Xbox},
		{"A pad (Vendor: 99999 Product: 1)", "A pad (Vendor: 99999 Product: 1)", 0, 0, Xbox},
		{"12-x-y", "12-x-y", 0, 0, Xbox},
		{" (", " (", 0, 0, Xbox},
		{strings.Repeat("é", 100), strings.Repeat("é", 64), 0, 0, Xbox},
		{"a" + strings.Repeat("é", 100), "a" + strings.Repeat("é", 63), 0, 0, Xbox},
	} {
		d := webDevice(tc.id)
		if d.Name != tc.name || d.Vendor != tc.vendor || d.Product != tc.product || d.family() != tc.family {
			t.Errorf("%q: %q %04x:%04x %s", tc.id, d.Name, d.Vendor, d.Product, d.family())
		}
		// No mapping of the database may fit: they number other buttons.
		if c := Classify(d); c != Gamepad || BuiltinMappings().Find(d) != nil {
			t.Errorf("%q: class %s, or a mapping fits", tc.id, c)
		}
	}
}

// webRig is a plugin fed with a browser's states, through the page's buffer.
type webRig struct {
	*rig
	pads webPads
	ids  [webSlots]string
	now  [webSlots]webState
	log  bytes.Buffer
}

func (r *webRig) Run(ctx context.Context, _ func(Event)) error {
	<-ctx.Done()
	return nil
}

func (r *webRig) sample(emit func(Event)) {
	var b [webBytes]byte
	encodeWeb(&r.now, b[:0])
	var states [webSlots]webState
	decodeWeb(b[:], &states)
	r.pads.sample(&states, emit)
}

// encodeWeb writes the layout of class Pads in cmd/web/page/page.js.
func encodeWeb(states *[webSlots]webState, b []byte) {
	put := func(v float32) { b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v)) }
	flag := func(on bool, v float32) float32 {
		if on {
			return v
		}
		return 0
	}
	for i := range states {
		s := &states[i]
		put(max(flag(s.connected, webOther), flag(s.connected && s.standard, webStandard)))
		for j := range s.pressed {
			put(flag(s.pressed[j], 1))
			put(s.value[j])
		}
		for _, v := range s.axes {
			put(v)
		}
	}
}

func newWebRig(t *testing.T) *webRig {
	t.Helper()
	r := &webRig{}
	log := slog.New(slog.NewTextHandler(&r.log, nil))
	r.pads = webPads{log: log, id: func(i int) string { return r.ids[i] }}
	p := New(Config{Source: r, Logger: log})
	r.rig = &rig{t: t, p: p, app: core.NewApp(p)}
	if err := r.app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	return r
}

func (r *webRig) plug(slot int, id string) {
	r.ids[slot] = id
	r.now[slot] = webState{connected: true, standard: true}
}

func (r *webRig) unplug(slot int) { r.now[slot] = webState{} }

func (r *webRig) press(slot, button int, down bool) {
	r.now[slot].pressed[button] = down
	r.now[slot].value[button] = 0
	if down {
		r.now[slot].value[button] = 1
	}
}

// TestWebStandardLayout: every button and axis of the standard layout
// arrives under its own number, whatever the family's kernel layout.
func TestWebStandardLayout(t *testing.T) {
	for _, id := range []string{chromiumXbox, chromiumDualSense, firefoxSwitch, "xinput"} {
		r := newWebRig(t)
		r.plug(0, id)
		r.expect(id, nil, nil, [4]float32{})
		for b := range standardButtons {
			r.press(0, b, true)
			r.expect(fmt.Sprintf("%s: press %d", id, b), []uint16{uint16(b)}, []uint16{uint16(b)}, [4]float32{})
			r.press(0, b, false)
			r.expect(fmt.Sprintf("%s: release %d", id, b), nil, nil, [4]float32{})
		}
		for i := range webAxes {
			for _, v := range []float32{-1, 1} {
				r.now[0].axes[i] = v
				var want [4]float32
				want[i] = v
				s := r.tick()
				for j, w := range want {
					if s.Axis(j) != w {
						t.Errorf("%s: axis %d at %v gives axis %d %v", id, i, v, j, s.Axis(j))
					}
				}
			}
			r.now[0].axes[i] = 0
		}
	}
}

// TestWebThresholds: the dead zone and the triggers' hysteresis are those
// of a pad on Linux, whatever the browser says is pressed.
func TestWebThresholds(t *testing.T) {
	r := newWebRig(t)
	r.plug(0, chromiumXbox)
	r.tick()
	for _, step := range []struct {
		v    float32
		down bool
	}{{.12, false}, {.29, false}, {.31, true}, {.25, true}, {.21, true}, {.19, false}, {.29, false}, {1, true}, {0, false}} {
		r.now[0].value[ButtonRT], r.now[0].pressed[ButtonRT] = step.v, step.v > .1
		if s := r.tick(); s.Down(core.DeviceGamepad, ButtonRT) != step.down || s.Down(core.DeviceGamepad, ButtonLT) {
			t.Errorf("trigger at %v: down %v", step.v, !step.down)
		}
	}
	r.now[0].value[ButtonLT], r.now[0].pressed[ButtonLT] = 0, true
	r.expect("a trigger without a value", []uint16{ButtonLT}, []uint16{ButtonLT}, [4]float32{})
	r.now[0].pressed[ButtonLT] = false
	r.now[0].axes = [4]float32{.08, -.08, .2, 0}
	r.expect("dead zone", nil, nil, [4]float32{2: (.2 - .12) / .88})
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	r.now[0].axes = [4]float32{nan, nan, inf, 0}
	r.now[0].value[ButtonLT] = nan
	r.expect("not numbers", nil, nil, [4]float32{2: 1})
	r.now[0].axes = [4]float32{-7, 0, 0, 0}
	r.expect("out of range", []uint16{ButtonStickLeft}, []uint16{ButtonStickLeft}, [4]float32{-1})
}

// TestWebHeldAtConnect: a browser shows a pad at its first press. As on
// Linux, what is held then gives nothing until let go.
func TestWebHeldAtConnect(t *testing.T) {
	r := newWebRig(t)
	r.plug(2, chromiumXbox)
	r.press(2, ButtonSouth, true)
	r.press(2, ButtonRT, true)
	r.now[2].axes[1] = 1
	r.expect("held at connect", nil, nil, [4]float32{})
	r.now[2] = webState{connected: true, standard: true}
	r.expect("let go", nil, nil, [4]float32{})
	r.press(2, ButtonSouth, true)
	r.press(2, ButtonRT, true)
	r.now[2].axes[1] = 1
	down := []uint16{ButtonSouth, ButtonRT, ButtonStickDown}
	r.expect("pressed again", down, down, [4]float32{1: 1})
}

// TestWebAway: while the page is unfocused nothing arrives. After it, what
// was held or pressed meanwhile waits for neutral, even if no frame ran
// between leaving and coming back, as for a hidden tab.
func TestWebAway(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		t.Run(fmt.Sprintf("hidden=%v", hidden), func(t *testing.T) {
			r := newWebRig(t)
			r.plug(0, chromiumXbox)
			r.tick()
			r.press(0, ButtonEast, true)
			r.now[0].axes[0] = 1
			r.expect("before", []uint16{ButtonEast, ButtonStickRight}, []uint16{ButtonEast, ButtonStickRight}, [4]float32{1})
			if !hidden {
				if err := r.app.SetAppState(core.AppUnfocused); err != nil {
					t.Fatal(err)
				}
				r.expect("left", nil, nil, [4]float32{})
			}
			r.press(0, ButtonSouth, true)
			r.press(0, ButtonLT, true)
			r.now[0].axes = [4]float32{0, 1, 1, 0}
			r.pads.away = true
			if !hidden {
				r.expect("away", nil, nil, [4]float32{})
				if err := r.app.SetAppState(core.AppActive); err != nil {
					t.Fatal(err)
				}
			}
			r.expect("back", nil, nil, [4]float32{})
			r.expect("still held", nil, nil, [4]float32{})
			r.now[0] = webState{connected: true, standard: true}
			r.expect("neutral", nil, nil, [4]float32{})
			r.press(0, ButtonSouth, true)
			r.now[0].axes[0] = 1
			down := []uint16{ButtonSouth, ButtonStickRight}
			r.expect("after neutral", down, down, [4]float32{1})
			if r.p.TakeDisconnect() {
				t.Error("leaving the page counts as a disconnect")
			}
		})
	}
}

// TestWebDisconnect: unplugging the pad in use is reported once and
// releases its buttons, also if another pad took the slot between two
// frames. An idle pad goes unreported.
func TestWebDisconnect(t *testing.T) {
	r := newWebRig(t)
	r.plug(0, chromiumXbox)
	r.plug(1, chromiumDualSense)
	r.tick()
	r.press(1, ButtonSouth, true)
	r.tick()
	if r.p.Connected() != 2 || r.p.Family() != PlayStation {
		t.Fatalf("%d pads, family %s", r.p.Connected(), r.p.Family())
	}
	r.unplug(0)
	r.expect("idle gone", []uint16{ButtonSouth}, nil, [4]float32{})
	if r.p.TakeDisconnect() || r.p.Family() != PlayStation {
		t.Error("an idle pad's disconnect is reported")
	}
	r.pads.left(1)
	r.pads.left(-1)
	r.pads.left(webSlots)
	r.expect("replugged between frames", nil, nil, [4]float32{})
	if !r.p.TakeDisconnect() || r.p.Connected() != 1 {
		t.Error("the pad in use went away unreported")
	}
	r.tick()
	r.unplug(1)
	r.tick()
	if !r.p.TakeDisconnect() || r.p.TakeDisconnect() || r.p.Connected() != 0 {
		t.Error("want one disconnect and no pads")
	}
}

// TestWebSteam: as on Linux, the physical pads are ignored while Steam
// shows a virtual one.
func TestWebSteam(t *testing.T) {
	r := newWebRig(t)
	r.plug(0, chromiumDualSense)
	r.tick()
	r.plug(1, chromiumSteam)
	r.tick()
	r.press(0, ButtonSouth, true)
	r.expect("physical", nil, nil, [4]float32{})
	r.press(1, ButtonSouth, true)
	r.expect("virtual", []uint16{0}, []uint16{0}, [4]float32{})
	if r.p.TakeDisconnect() || r.p.Connected() != 1 {
		t.Error("a hidden pad counts as disconnected")
	}
	r.unplug(1)
	r.expect("Steam gone, the physical one held", nil, nil, [4]float32{})
	if r.p.Connected() != 1 {
		t.Error("the physical pad is not read again")
	}
}

// TestWebUnknownPad: a pad without the standard mapping is ignored with one
// line in the log.
func TestWebUnknownPad(t *testing.T) {
	r := newWebRig(t)
	r.ids[0] = "Flight Stick (Vendor: 044f Product: b10a)"
	r.now[0] = webState{connected: true}
	for range 3 {
		r.press(0, ButtonSouth, !r.now[0].pressed[ButtonSouth])
		r.expect("unknown pad", nil, nil, [4]float32{})
	}
	r.unplug(0)
	r.tick()
	if r.p.Connected() != 0 || r.p.TakeDisconnect() {
		t.Error("an unknown pad is used")
	}
	if n := strings.Count(r.log.String(), "\n"); n != 1 || !strings.Contains(r.log.String(), "Flight Stick") {
		t.Errorf("log:\n%s", r.log.String())
	}
}

// TestWebSampleAllocatesNothing while pads stay connected.
func TestWebSampleAllocatesNothing(t *testing.T) {
	w := webPads{log: slog.New(slog.DiscardHandler), id: func(int) string { return chromiumXbox }}
	var states [webSlots]webState
	states[0] = webState{connected: true, standard: true}
	events := make([]Event, 0, 64)
	emit := func(e Event) { events = append(events, e) }
	w.sample(&states, emit)
	var b [webBytes]byte
	if n := testing.AllocsPerRun(100, func() {
		events = events[:0]
		states[0].pressed[0] = !states[0].pressed[0]
		states[0].axes[1] = .5 - states[0].axes[1]
		encodeWeb(&states, b[:0])
		decodeWeb(b[:], &states)
		w.sample(&states, emit)
	}); n != 0 {
		t.Errorf("%v allocations a sample", n)
	}
	if !slices.ContainsFunc(events, func(e Event) bool { return e.Type == evKey && e.Code == btnSouth }) {
		t.Errorf("no press in %+v", events)
	}
}

func BenchmarkWebSample(b *testing.B) {
	w := webPads{log: slog.New(slog.DiscardHandler), id: func(int) string { return chromiumXbox }}
	var states [webSlots]webState
	states[0] = webState{connected: true, standard: true}
	var buf [webBytes]byte
	emit := func(Event) {}
	for b.Loop() {
		states[0].axes[0] = .5 - states[0].axes[0]
		encodeWeb(&states, buf[:0])
		decodeWeb(buf[:], &states)
		w.sample(&states, emit)
	}
}

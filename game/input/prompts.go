package input

import (
	"fmt"
	"strings"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
)

// Prompts tracks the most recently used input device for the HUD. Its zero
// value selects keyboard. This is presentation state, never replay input.
type Prompts struct {
	Device core.InputDevice
	// PadLabel names a gamepad button as it is printed on the player's
	// pad. Without it, or where it has no name, buttons carry Xbox letters.
	PadLabel func(code uint16) string
	blurred  bool
	held     [core.DeviceGamepad + 1][core.InputCodes / 64]uint64
	engaged  [core.GamepadAxes]bool
}

// Observe reads one tick in event order. A held button or stick cannot
// steal the prompt back from a different device on the next poll.
func (p *Prompts) Observe(in *core.InputSnapshot) {
	for _, e := range in.Events() {
		switch e.Kind {
		case core.InputFocus:
			p.blurred = e.X == 0
			if p.blurred {
				clear(p.held[core.DeviceKeyboard][:])
				clear(p.held[core.DeviceMouse][:])
			}
		case core.InputReset:
			clear(p.held[:])
			clear(p.engaged[:])
		case core.InputPress, core.InputRelease:
			word := &p.held[e.Device][e.Code/64]
			bit := uint64(1) << (e.Code % 64)
			if e.Kind == core.InputRelease {
				*word &^= bit
			} else {
				if *word&bit == 0 && !p.blurred {
					p.Device = e.Device
				}
				*word |= bit
			}
		case core.InputAxis:
			// Require a fresh intentional deflection. Smaller changes in the
			// neutral band arm the next gesture but never select the pad.
			if e.X >= -.15 && e.X <= .15 {
				p.engaged[e.Code] = false
			}
			if e.X >= .3 || e.X <= -.3 {
				if !p.blurred && !p.engaged[e.Code] {
					p.Device = core.DeviceGamepad
				}
				p.engaged[e.Code] = true
			}
		case core.InputMotion:
			// Ignore pointer warps and one-pixel noise. Only relative motion
			// from mouse look, not absolute cursor position, counts.
			if !p.blurred && e.X*e.X+e.Y*e.Y >= 9 {
				p.Device = core.DeviceMouse
			}
		case core.InputScroll:
			if !p.blurred && e.X*e.X+e.Y*e.Y >= .25 {
				p.Device = core.DeviceMouse
			}
		}
	}
}

// Label returns the play binding without surrounding punctuation. Prefer
// a real keyboard binding when the selected device has none (e.g. drop).
// An unbound action has no label.
func (p Prompts) Label(m *core.ActionMap, window platform.Window, action string) string {
	for _, device := range [...]core.InputDevice{p.Device, core.DeviceKeyboard, core.DeviceMouse, core.DeviceGamepad} {
		code, ok := m.FirstBinding("play", action, device)
		if !ok {
			continue
		}
		switch device {
		case core.DeviceKeyboard:
			// U19 is optional. Use the current label on each query and never
			// infer it from text events or change the physical action binding.
			if w, ok := window.(interface{ KeyLabel(platform.Key) string }); ok {
				if s := strings.TrimSpace(w.KeyLabel(code)); s != "" {
					return s
				}
			}
			return usKey(code)
		case core.DeviceMouse:
			if code < 5 {
				return [...]string{"M1", "M2", "M3", "M4", "M5"}[code]
			}
			return fmt.Sprintf("M%d", int(code)+1)
		case core.DeviceGamepad:
			if p.PadLabel != nil {
				if s := p.PadLabel(code); s != "" {
					return s
				}
			}
			if code < 4 {
				return [...]string{"A", "B", "X", "Y"}[code]
			}
			return fmt.Sprintf("Pad %d", int(code)+1)
		}
	}
	return ""
}

func usKey(k platform.Key) string {
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ1234567890"
	if k >= platform.KeyA && k <= platform.Key0 {
		i := k - platform.KeyA
		return letters[i : i+1]
	}
	switch k {
	case platform.KeyEnter:
		return "Enter"
	case platform.KeyEscape:
		return "Esc"
	case platform.KeySpace:
		return "Space"
	case platform.KeyTab:
		return "Tab"
	case platform.KeyBackspace:
		return "Backspace"
	case platform.KeyLeftShift, platform.KeyRightShift:
		return "Shift"
	case platform.KeyLeftControl, platform.KeyRightControl:
		return "Ctrl"
	case platform.KeyLeftAlt, platform.KeyRightAlt:
		return "Alt"
	}
	return fmt.Sprintf("HID %02X", k)
}

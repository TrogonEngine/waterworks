package input

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
)

// Remappable actions, in the order the Controls screens list them. The
// left stick always moves, so pads have no rows for the four directions.
const (
	ActionForward = iota
	ActionBack
	ActionLeft
	ActionRight
	ActionRun
	ActionInteract
	ActionDrop
	ActionCount
)

// ActionNames returns the action map names of the remappable actions.
func ActionNames() [ActionCount]string {
	return [...]string{"move.forward", "move.back", "move.left", "move.right", "run", "interact", "drop"}
}

// Buttons the player cannot bind. Escape and Start always pause.
const (
	PadStart = 9
	PadGuide = 16
	// The left stick pushed up, down, left or right, as buttons for menus.
	PadStickFirst, PadStickLast = 20, 23

	keyLeftGUI  = 227
	keyRightGUI = 231
)

// Button is a physical button. The zero value (HID usage 0, which no key
// sends) means unbound.
type Button struct {
	Device core.InputDevice
	Code   uint16
}

// Bound reports whether b names a button.
func (b Button) Bound() bool { return b != Button{} }

// Reserved reports whether a button cannot be bound: Escape and Start
// pause the game, the left stick walks, and the desktop or console owns the
// GUI and Guide keys.
func (b Button) Reserved() bool {
	switch b.Device {
	case core.DeviceKeyboard:
		return b.Code == platform.KeyEscape || b.Code == keyLeftGUI || b.Code == keyRightGUI
	case core.DeviceGamepad:
		return b.Code == PadStart || b.Code == PadGuide || b.Code >= PadStickFirst && b.Code <= PadStickLast
	}
	return false
}

// Cancels reports the two buttons that close the rebind prompt: Escape
// and Start, which also pause.
func (b Button) Cancels() bool {
	return b == Button{core.DeviceKeyboard, platform.KeyEscape} || b == Button{core.DeviceGamepad, PadStart}
}

// Bindings holds one keyboard or mouse button and one gamepad button per
// action. It is comparable, so a preferences value can be too.
type Bindings struct {
	Keys, Pads [ActionCount]Button
}

// DefaultBindings returns the bindings of actions.json.
func DefaultBindings() Bindings {
	var b Bindings
	for i, code := range [...]uint16{platform.KeyW, platform.KeyS, platform.KeyA, platform.KeyD, platform.KeyLeftShift, platform.KeyE, platform.KeyQ} {
		b.Keys[i] = Button{core.DeviceKeyboard, code}
	}
	b.Pads[ActionRun] = Button{core.DeviceGamepad, 10} // press the left stick
	b.Pads[ActionInteract] = Button{core.DeviceGamepad, 0}
	b.Pads[ActionDrop] = Button{core.DeviceGamepad, 2}
	return b
}

// PadActions lists the actions that take a gamepad button.
func PadActions() [3]int { return [...]int{ActionRun, ActionInteract, ActionDrop} }

func (b *Bindings) column(d core.InputDevice) *[ActionCount]Button {
	if d == core.DeviceGamepad {
		return &b.Pads
	}
	return &b.Keys
}

// Conflict returns the other action that uses button.
func (b *Bindings) Conflict(action int, button Button) (int, bool) {
	i := slices.Index(b.column(button.Device)[:], button)
	return i, i >= 0 && i != action && button.Bound()
}

// Bind gives button to action. An action that had it takes the button that
// action had before, so a swap never leaves one of them unbound.
func (b *Bindings) Bind(action int, button Button) error {
	if action < 0 || action >= ActionCount || !button.Bound() {
		return fmt.Errorf("input: invalid binding")
	}
	if button.Reserved() {
		return fmt.Errorf("input: %s button %d is reserved", button.Device, button.Code)
	}
	column := b.column(button.Device)
	if other, ok := b.Conflict(action, button); ok {
		column[other] = column[action]
	}
	column[action] = button
	return nil
}

type buttonJSON struct {
	Device string  `json:"device"`
	Code   *uint16 `json:"code"`
}

type actionJSON struct {
	Key *buttonJSON `json:"key,omitempty"`
	Pad *buttonJSON `json:"pad,omitempty"`
}

func encodeButton(b Button) *buttonJSON {
	if !b.Bound() {
		return &buttonJSON{} // unbound on purpose, not missing
	}
	return &buttonJSON{Device: b.Device.String(), Code: &b.Code}
}

// MarshalJSON writes the bindings by action name.
func (b Bindings) MarshalJSON() ([]byte, error) {
	out := make(map[string]actionJSON, ActionCount)
	wanted := DefaultBindings()
	for i, name := range ActionNames() {
		a := actionJSON{Key: encodeButton(b.Keys[i])}
		if wanted.Pads[i].Bound() {
			a.Pad = encodeButton(b.Pads[i])
		}
		out[name] = a
	}
	return json.Marshal(out)
}

// UnmarshalJSON reads each action on its own. An action the file does not
// name, or names badly, takes its default button unless the file gave that
// button to another action. It then stays unbound.
func (b *Bindings) UnmarshalJSON(data []byte) error {
	var in map[string]json.RawMessage
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	*b = Bindings{}
	defaults := DefaultBindings()
	for _, pad := range []bool{false, true} {
		column, wanted := &b.Keys, &defaults.Keys
		if pad {
			column, wanted = &b.Pads, &defaults.Pads
		}
		var missing []int
		for i, name := range ActionNames() {
			if pad && !wanted[i].Bound() {
				continue
			}
			var a actionJSON
			raw := in[name]
			var j *buttonJSON
			if raw != nil && json.Unmarshal(raw, &a) == nil {
				if j = a.Key; pad {
					j = a.Pad
				}
			}
			button, ok := decodeButton(j, pad)
			if !ok || button.Bound() && slices.Contains(column[:], button) {
				missing = append(missing, i)
				continue
			}
			column[i] = button
		}
		for _, i := range missing {
			if !slices.Contains(column[:], wanted[i]) {
				column[i] = wanted[i]
			}
		}
	}
	return nil
}

func decodeButton(j *buttonJSON, pad bool) (Button, bool) {
	if j == nil {
		return Button{}, false
	}
	if j.Device == "" && j.Code == nil {
		return Button{}, true
	}
	if j.Code == nil || *j.Code >= core.InputCodes {
		return Button{}, false
	}
	b := Button{Code: *j.Code}
	switch {
	case pad && j.Device == "gamepad":
		b.Device = core.DeviceGamepad
	case !pad && j.Device == "keyboard" && b.Code != 0:
		b.Device = core.DeviceKeyboard
	case !pad && j.Device == "mouse":
		b.Device = core.DeviceMouse
	default:
		return Button{}, false
	}
	return b, !b.Reserved()
}

type bindingJSON struct {
	Device string `json:"device"`
	Code   uint16 `json:"code"`
	Action string `json:"action"`
}

type contextJSON struct {
	Name     string        `json:"name"`
	Modal    bool          `json:"modal"`
	Enabled  bool          `json:"enabled"`
	Bindings []bindingJSON `json:"bindings"`
}

// Compile builds the action map for b. Menu bindings never change, so
// every screen stays reachable whatever the player binds. Pause keeps
// Escape and Start, and the left mouse button interacts unless it has
// another action.
func (b Bindings) Compile() (*core.ActionMap, error) {
	var cfg struct {
		MoveAxes []int         `json:"move_axes"`
		Contexts []contextJSON `json:"contexts"`
	}
	if err := json.Unmarshal([]byte(defaults), &cfg); err != nil {
		return nil, err
	}
	for i := range cfg.Contexts {
		ctx := &cfg.Contexts[i]
		if ctx.Name != "play" {
			continue
		}
		var fixed []bindingJSON
		for _, f := range ctx.Bindings {
			if f.Action == "pause" {
				fixed = append(fixed, f)
			}
		}
		ctx.Bindings = nil
		add := func(button Button, action string) {
			if button.Bound() {
				ctx.Bindings = append(ctx.Bindings, bindingJSON{button.Device.String(), button.Code, action})
			}
		}
		click := Button{Device: core.DeviceMouse}
		for j, name := range ActionNames() {
			add(b.Keys[j], name)
			if name == "interact" && !slices.Contains(b.Keys[:], click) {
				add(click, name)
			}
			add(b.Pads[j], name)
		}
		ctx.Bindings = append(ctx.Bindings, fixed...)
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	return core.ParseActionMap(data)
}

// Apply replaces the bindings of the installed action map. Call it from a
// menu, with the tick's snapshot: buttons pressed this tick count as held,
// so the one just bound does nothing in play until it is released.
func Apply(m *core.ActionMap, b Bindings, in *core.InputSnapshot) error {
	next, err := b.Compile()
	if err != nil {
		return err
	}
	if in != nil {
		next.Step(in, core.InputCapture{Keyboard: true, Mouse: true, Gamepad: true})
	}
	*m = *next
	return nil
}

package input_test

import (
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/settings"
	"github.com/trogonengine/waterworks/game/ui"
)

type menuHost struct {
	app      *core.App
	bindings *core.ActionMap
	ui       core.ActionSnapshot
	modal    bool
	captured core.InputCapture
}

func menuApp(t *testing.T) *menuHost {
	t.Helper()
	h := &menuHost{app: core.NewApp(), modal: true}
	if err := input.Install(h.app); err != nil {
		t.Fatal(err)
	}
	if err := input.InstallMenu(h.app, func() bool { return h.modal }, &h.ui); err != nil {
		t.Fatal(err)
	}
	if err := h.app.AddSystem(core.FixedUpdate, core.System{Name: "test.capture", After: []string{"input.menu"}, Before: []string{input.SystemName}, ReadsRes: core.Types(core.T[*core.InputCapture]()), Run: func(c *core.SystemCtx) { h.captured = *c.MustResource[*core.InputCapture]() }}); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	h.bindings = h.app.MustResource[*core.ActionMap]()
	return h
}

func TestHUDDoesNotCapture(t *testing.T) {
	h := menuApp(t)
	click := core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse}
	game := tick(t, h.app, click, key(platform.KeyW))
	if !h.captured.Mouse || !h.captured.Keyboard || !h.captured.Gamepad || game.Pressed != 0 || h.ui.Pressed != h.bindings.Action("menu.click") {
		t.Fatal("modal input leaked", game, h.ui)
	}
	h.modal = false
	if game = tick(t, h.app); game.Down != 0 || h.captured != (core.InputCapture{}) {
		t.Fatal("hold transferred", game)
	}
	release := click
	release.Kind = core.InputRelease
	tick(t, h.app, release, up(platform.KeyW))
	game = tick(t, h.app, click, key(platform.KeyW), core.InputEvent{Kind: core.InputMotion, X: 3})
	if game.Pressed != h.bindings.Action("interact")|h.bindings.Action("move.forward") || game.LookX != 3 || h.ui.Pressed != 0 || h.captured != (core.InputCapture{}) {
		t.Fatal(game, h.ui)
	}
}

func TestHoverDoesNotStealPadFocus(t *testing.T) {
	h := menuApp(t)
	c, err := text.Load(loc.Files, "en", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	var menu ui.Menu
	p := settings.Defaults("en")
	tick(t, h.app, core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad, Code: 13})
	menu.Tick(h.ui, h.bindings, &p, false, -1)
	panel := menu.Panel(c, p)
	panel.Hover(3)
	if panel.Focus != 2 || !panel.Items[3].Hovered {
		t.Fatal(panel)
	}
	tick(t, h.app, core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad, Code: 0})
	r := menu.Tick(h.ui, h.bindings, &p, false, 3)
	if r.Quit || menu.Screen() != ui.Settings {
		t.Fatal("hover changed activation target")
	}
	for range 60 {
		tick(t, h.app)
		if r := menu.Tick(h.ui, h.bindings, &p, false, -1); r.Changed {
			t.Fatal("accept repeated")
		}
	}
}

func TestNavRepeat(t *testing.T) {
	c, err := text.Load(loc.Files, "en", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		down core.InputEvent
	}{
		{"keyboard", key(platform.KeyDown)},
		{"pad", core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad, Code: 13}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := menuApp(t)
			var menu ui.Menu
			menu.Saved = ui.GoodSave // every row can take the focus
			p := settings.Defaults("en")
			previous := menu.Panel(c, p).Focus
			moves := 0
			for i := range 60 {
				if i == 0 {
					tick(t, h.app, tc.down)
				} else {
					tick(t, h.app)
				}
				menu.Tick(h.ui, h.bindings, &p, false, -1)
				current := menu.Panel(c, p).Focus
				if current != previous {
					if current != (previous+1)%5 || (moves == 0 && i != 0) || (moves == 1 && i != 24) {
						t.Fatalf("tick %d: move %d from %d to %d", i, moves+1, previous, current)
					}
					moves++
					previous = current
				}
			}
			if moves != 8 {
				t.Fatalf("got %d focus moves in one second", moves)
			}
			release := tc.down
			release.Kind = core.InputRelease
			tick(t, h.app, release)
			menu.Tick(h.ui, h.bindings, &p, false, -1)
			if menu.Panel(c, p).Focus != previous {
				t.Fatal("release moved focus")
			}
		})
	}
}

func TestInteractHeldOnce(t *testing.T) {
	h := menuApp(t)
	h.modal = false
	interact := h.bindings.Action("interact")
	first := tick(t, h.app, core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse})
	if first.Pressed != interact {
		t.Fatal(first)
	}
	for range 59 {
		if game := tick(t, h.app); game.Pressed != 0 || game.Down&interact == 0 {
			t.Fatal(game)
		}
	}
}

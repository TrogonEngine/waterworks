package main

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall/js"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// hostPage is the object the host page (cmd/web/page) puts in front of the
// browser's promises: the pak, the saves, and the state of the tab.
var hostPage = js.Global().Get("waterworks")

// await waits for a promise. Never call it from a JavaScript callback:
// the promise cannot settle before the callback returns.
func await(promise js.Value) (js.Value, error) {
	type settled struct {
		value js.Value
		err   error
	}
	done := make(chan settled, 1)
	resolve := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- settled{value: args[0]}
		return nil
	})
	defer resolve.Release()
	reject := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- settled{err: errors.New(js.Global().Get("String").Invoke(args[0]).String())}
		return nil
	})
	defer reject.Release()
	promise.Call("then", resolve, reject)
	r := <-done
	return r.value, r.err
}

// pagePak reads the pak through the page, which fetches it by range and
// keeps what it fetched (§15.17).
type pagePak struct{ pak js.Value }

func (p pagePak) ReadAt(b []byte, off int64) (int, error) {
	v, err := await(p.pak.Call("read", off, len(b)))
	if err != nil {
		return 0, fmt.Errorf("pak at %d: %w", off, err)
	}
	if n := js.CopyBytesToGo(b, v); n != len(b) {
		return n, fmt.Errorf("pak at %d: %d bytes of %d", off, n, len(b))
	}
	return len(b), nil
}

// pageFiles is the saves' storage in the page's database.
type pageFiles struct{ files js.Value }

func (f pageFiles) Read(name string) ([]byte, error) {
	v, err := await(f.files.Call("read", name))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if v.IsUndefined() {
		return nil, fmt.Errorf("read %s: %w", name, fs.ErrNotExist)
	}
	b := make([]byte, v.Length())
	js.CopyBytesToGo(b, v)
	return b, nil
}

func (f pageFiles) Replace(name, keep string, data []byte) error {
	v := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(v, data)
	if _, err := await(f.files.Call("replace", name, keep, v)); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

// Settings are small and read before the first frame, so they use the
// page's synchronous storage.
func (c *client) savePrefs() error {
	b, err := c.prefs.Encode()
	if err != nil {
		return err
	}
	if !hostPage.Call("saveSettings", string(b)).Bool() && c.saves != nil {
		// Storage is full or turned off. The game goes on without it.
		c.saves.log.Warn("settings not saved")
	}
	return nil
}

func loadPrefs(defaults settings.Preferences) (settings.Preferences, error) {
	v := hostPage.Call("loadSettings")
	if v.Type() != js.TypeString {
		return defaults, nil
	}
	p, err := settings.Decode([]byte(v.String()), defaults)
	if errors.Is(err, settings.ErrCorrupt) {
		return defaults, nil
	}
	return p, err
}

// hostSilent holds the audio back before the first gesture and while the
// tab is hidden (§15.17).
func hostSilent() bool { return hostPage.Get("silent").Bool() }

// confine keeps the Keeper in rooms 1 to 3 and says so once a game.
func (c *client) confine(f session.Frame) session.Frame {
	yaw, _ := c.sim.Angles()
	f, stopped := within(firstRooms, c.sim.Position(), yaw, f)
	if stopped && !told[c.sim] {
		clear(told)
		told[c.sim] = true
		c.menu.Warn("rooms", "")
	}
	return f
}

var told = map[*session.Session]bool{}

// followPage connects the tab's events to the client. They arrive
// between frames: a hidden tab draws none.
func (c *client) followPage(app *core.App) error {
	away := false // pause at the next tick
	hostPage.Set("onchange", js.FuncOf(func(_ js.Value, args []js.Value) any {
		switch args[0].String() {
		case "silent":
			c.updateAudioState()
		case "gesture":
			if c.output != nil {
				if d, ok := c.output.Device.(*menuAudio); ok {
					d.Device.(*webDevice).resume()
				}
			}
		case "hidden":
			// The browser may end a hidden tab without another event.
			if c.inGame && c.saves != nil {
				c.saves.save()
			}
			away = true
		case "unlocked":
			away = true
		}
		return nil
	}))
	// Escape releases the pointer, and the browser keeps that key press to
	// itself. Pause as the key would have, and for a tab that was hidden.
	return app.AddSystem(core.FixedUpdate, core.System{
		Name: "client.page_pause", After: []string{"client.device_pause"}, Before: []string{"client.controls"},
		ReadsRes:  core.Types(core.T[*core.ActionMap]()),
		WritesRes: core.Types(core.T[*core.ActionSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			if away && c.menu.Screen() == menu.Play {
				ctx.MustResource[*core.ActionSnapshot]().Pressed |= ctx.MustResource[*core.ActionMap]().Action("pause")
			}
			away = false
		},
	})
}

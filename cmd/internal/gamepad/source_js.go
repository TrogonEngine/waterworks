package gamepad

import (
	"context"
	"log/slog"
	"syscall/js"
)

// webSource reads the browser's pads through the page, which puts the state
// of all of them in one buffer: each object read from Go leaves garbage in
// both heaps, and the browser makes new ones for every read.
type webSource struct {
	log    *slog.Logger
	page   js.Value // class Pads in cmd/web/page/page.js
	pads   webPads
	buf    [webBytes]byte
	states [webSlots]webState
	told   bool // that there can be no pads
}

func newSystemSource(log *slog.Logger, _ func(*Device) bool) Source {
	s := &webSource{log: log}
	if host := js.Global().Get("waterworks"); host.Type() == js.TypeObject {
		s.page = host.Get("pads")
	}
	s.pads = webPads{log: log, id: func(slot int) string { return s.page.Call("id", slot).String() }}
	return s
}

// Run implements [Source]. It emits nothing: it follows what happens between
// two samples.
func (s *webSource) Run(ctx context.Context, _ func(Event)) error {
	// No frame runs while the tab is hidden, and none may have run between
	// leaving the page and coming back.
	away := js.FuncOf(func(js.Value, []js.Value) any {
		s.pads.away = true
		return nil
	})
	defer away.Release()
	gone := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if pad := args[0].Get("gamepad"); pad.Type() == js.TypeObject {
			s.pads.left(pad.Get("index").Int())
		}
		return nil
	})
	defer gone.Release()
	window := js.Global()
	document := window.Get("document")
	for _, l := range []struct {
		target js.Value
		event  string
		f      js.Func
	}{{window, "blur", away}, {window, "focus", away}, {document, "visibilitychange", away}, {window, "gamepaddisconnected", gone}} {
		l.target.Call("addEventListener", l.event, l.f)
		defer l.target.Call("removeEventListener", l.event, l.f)
	}
	<-ctx.Done()
	return nil
}

// sample implements [sampler].
func (s *webSource) sample(emit func(Event)) {
	if s.page.Type() == js.TypeObject && s.page.Call("read").Bool() && js.CopyBytesToGo(s.buf[:], s.page.Get("bytes")) == webBytes {
		decodeWeb(s.buf[:], &s.states)
	} else {
		s.states = [webSlots]webState{}
		if !s.told {
			s.told = true
			s.log.Info("gamepad: the browser offers no pads to this page")
		}
	}
	s.pads.sample(&s.states, emit)
}

package main

import (
	"errors"
	"math"
	"sync/atomic"

	"github.com/trogonengine/trogon/core/contracts/audio"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// The world mixer freezes all voices during pause. Keep the settings
// reference tone on the same device, downstream of that pause. Muting
// silences both paths without stopping any running decoder or mixer clock.
type menuAudio struct {
	audio.Device
	render  func([]float32)
	muted   atomic.Bool
	pending atomic.Uint32 // float bits: positive gain, zero idle, negative cancel
}

func withMenuAudio(d audio.Device) audio.Device {
	if d == nil {
		return nil
	}
	return &menuAudio{Device: d}
}

func (c *client) updateMenuAudio(focused bool, before menu.Screen, r menu.Result) {
	if c.output == nil {
		return
	}
	d, ok := c.output.Device.(*menuAudio)
	if !ok {
		return
	}
	d.muted.Store(c.prefs.MuteUnfocused && !focused)
	if before != menu.Audio {
		return
	}
	switch {
	case !focused || c.menu.Screen() != menu.Audio || r.Preview && r.PreviewGain == 0:
		d.pending.Store(math.Float32bits(-1))
	case r.Preview:
		d.pending.Store(math.Float32bits(r.PreviewGain))
	}
}

func (d *menuAudio) Start(f audio.Format, render func([]float32)) error {
	if f.Channels < 1 || f.Rate < 8000 || f.Rate > 384000 || render == nil {
		return errors.New("invalid game audio format or callback")
	}
	// A short, windowed mono reference at the device rate. UI is front
	// stereo even in surround. No allocations or locks in the callback.
	tone := make([]float32, f.Rate*80/1000)
	for i := range tone {
		t := float64(i) / float64(f.Rate)
		window := math.Sin(math.Pi * float64(i) / float64(len(tone)-1))
		tone[i] = float32(.15 * window * window * math.Sin(2*math.Pi*550*t))
	}
	cursor := len(tone)
	var gain float32
	d.pending.Store(0) // do not replay a stale request on device recovery
	err := d.Device.Start(f, func(buf []float32) {
		render(buf)
		if d.muted.Load() {
			clear(buf)
			cursor = len(tone)
			return
		}
		if v := math.Float32frombits(d.pending.Swap(0)); v != 0 {
			cursor = len(tone)
			if v > 0 {
				cursor, gain = 0, v
			}
		}
		for cursor < len(tone) && len(buf) >= f.Channels {
			for ch := range min(2, f.Channels) {
				buf[ch] = min(1, max(-1, buf[ch]+gain*tone[cursor]))
			}
			cursor++
			buf = buf[f.Channels:]
		}
	})
	if err == nil {
		d.render = render
	}
	return err
}

func (d *menuAudio) Reconfigure(f audio.Format) error {
	if d.render == nil {
		return errors.New("game audio is not running")
	}
	render := d.render
	if err := d.Close(); err != nil {
		return err
	}
	return d.Start(f, render)
}

func (d *menuAudio) Close() error {
	d.render = nil
	return d.Device.Close()
}

func (d *menuAudio) Underruns() (uint64, bool) {
	if c, ok := d.Device.(interface{ Underruns() (uint64, bool) }); ok {
		return c.Underruns()
	}
	return 0, false
}

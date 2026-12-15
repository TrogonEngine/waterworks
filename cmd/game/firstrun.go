package main

import (
	"time"

	"github.com/trogonengine/core/contracts/gfx"
)

// firstPreset picks the video preset of a first launch. A software
// adapter, or one below the engine's baseline limits, starts on Low.
func firstPreset(caps gfx.Caps) string {
	if caps.DeviceType == gfx.DeviceCPU || len(caps.BelowBaseline()) > 0 {
		return "Low"
	}
	return "Default"
}

// slowWatch finds sustained slow motion: more than a tenth of the time
// dropped over ten seconds of play. It reports once a launch.
type slowWatch struct {
	total, lost, dropped time.Duration
	done                 bool
}

// observe takes the frame's clamped delta and the clock's running count
// of dropped time.
func (w *slowWatch) observe(delta, dropped time.Duration, playing bool) bool {
	lost := dropped - w.dropped
	w.dropped = dropped
	if w.done || !playing {
		w.total, w.lost = 0, 0
		return false
	}
	// One long stop is a suspend, a debugger or a moved window, not a
	// machine that cannot keep up.
	if lost > time.Second {
		return false
	}
	w.total += delta + lost
	w.lost += lost
	if w.total < 10*time.Second {
		return false
	}
	w.done = w.lost*10 > w.total
	w.total, w.lost = 0, 0
	return w.done
}

package main

import (
	"errors"

	webaudio "github.com/trogonengine/audio"
	"github.com/trogonengine/trogon/core/contracts/audio"
)

func playbackDevice() audio.Device { return &webDevice{} }

// webDevice plays the mixer through Web Audio. [audio.Output] opens it
// after the player's first gesture, which is when a browser lets a page
// make sound.
type webDevice struct {
	driver *webaudio.WebAudioDriver
	render pcm
	prior  uint64 // underruns of closed drivers
}

type pcm func([]float32)

func (p pcm) ReadFloat32s(buf []float32) (int, error) {
	p(buf)
	return len(buf), nil
}

func (d *webDevice) Start(f audio.Format, render func([]float32)) error {
	if d.driver != nil || render == nil {
		return errors.New("audio: device already started, or no mixer callback")
	}
	p := webaudio.NewWebAudioDriver()
	// A frame on a slow machine holds the only thread for longer than a
	// desktop's 100 ms buffer.
	if err := p.Open(f.Rate, f.Channels, 250); err != nil {
		return errors.Join(err, p.Close())
	}
	p.SetSource(pcm(render))
	if err := p.Start(); err != nil {
		return errors.Join(err, p.Close())
	}
	d.driver, d.render = p, render
	return nil
}

func (d *webDevice) Reconfigure(f audio.Format) error {
	if d.driver == nil {
		return errors.New("audio: device not running")
	}
	if err := d.Close(); err != nil {
		return err
	}
	return d.Start(f, d.render)
}

func (d *webDevice) Lost() bool { return d.driver == nil || d.driver.Err() != nil }

func (d *webDevice) Close() error {
	if d.driver == nil {
		return nil
	}
	err := d.driver.Close()
	d.prior += d.driver.Underruns()
	d.driver = nil
	return err
}

func (d *webDevice) Underruns() (uint64, bool) {
	if d.driver != nil {
		return d.prior + d.driver.Underruns(), true
	}
	return d.prior, true
}

// resume asks again for a stream the browser suspended by itself, which
// it grants in a gesture only.
func (d *webDevice) resume() {
	if d.driver != nil && d.driver.Suspended() {
		_ = d.driver.Start() // a failure shows as a lost device
	}
}

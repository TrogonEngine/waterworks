package main

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/core"
	a "github.com/trogonengine/trogon/core/contracts/audio"
	audio "github.com/trogonengine/trogon/mixer"
)

type suspendDevice struct {
	starts, closes int
	render         func([]float32)
}

func (d *suspendDevice) Start(_ a.Format, f func([]float32)) error {
	d.starts++
	d.render = f
	return nil
}
func (d *suspendDevice) Close() error             { d.closes++; d.render = nil; return nil }
func (*suspendDevice) Lost() bool                 { return false }
func (*suspendDevice) Reconfigure(a.Format) error { return nil }

func TestAudioResumeAfterSuspended(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		app := core.NewApp()
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := app.Shutdown(); err != nil {
				t.Error(err)
			}
		}()
		f := a.Format{Rate: 48000, Channels: 1}
		m := audio.New(f, 2)
		d := &suspendDevice{}
		c := client{app: app, output: &audio.Output{Mixer: m, Device: d}}
		clip := &a.Clip{Format: f, PCM: []float32{.25, .25}, LoopEnd: 2}
		if !m.Submit(a.Command{Kind: a.Play, ID: 1, Sound: a.Sound{Clip: clip, Gain: 1, Bus: a.Music}}) {
			t.Fatal("play refused")
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- c.output.Run(ctx) }()
		synctest.Wait()
		advance := func(dt time.Duration) { time.Sleep(dt); synctest.Wait() }
		state := func(s core.AppState) {
			if err := app.SetAppState(s); err != nil {
				t.Fatal(err)
			}
			c.updateAudioState()
		}
		advance(20 * time.Millisecond)
		if d.starts != 1 {
			t.Fatal("initial start")
		}
		state(core.AppSuspended)
		advance(2 * time.Second)
		if d.closes != 1 || d.starts != 1 || d.render != nil {
			t.Fatal("stream kept running")
		}
		begin := time.Now()
		state(core.AppActive)
		advance(20 * time.Millisecond)
		if d.starts != 2 || d.render == nil {
			t.Fatal("no reopen")
		}
		buf := make([]float32, 480)
		d.render(buf)
		if buf[479] == 0 || time.Since(begin) >= time.Second {
			t.Fatal("silent or late")
		}
		state(core.AppSuspended)
		state(core.AppActive)
		advance(20 * time.Millisecond)
		if d.starts != 3 || d.closes != 2 {
			t.Fatal("missed rapid transition")
		}
		cancel()
		if err := <-done; err != nil || d.closes != 3 {
			t.Fatal(err, d.closes)
		}
	})
}

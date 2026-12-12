//go:build linux && !android && (amd64 || arm64)

package main

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	a "github.com/trogonengine/trogon/contracts/audio"
	"github.com/trogonengine/trogon/plugins/audio"
)

// Re-exec before loading libpulse. With cgo disabled the native library
// cannot rely on seeing environment changes made after process startup.
func TestPulseServerRestart(t *testing.T) {
	if os.Getenv("GOD3_TEST_PIPEWIRE") != "1" {
		t.Skip("set GOD3_TEST_PIPEWIRE=1 to run a private PipeWire server")
	}
	dir := t.TempDir()
	music, err := os.ReadFile("testdata/music.ogg")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "music.ogg"), music, 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestPrivatePlayback$", "-test.v")
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "HOME=" + dir, "XDG_RUNTIME_DIR=" + dir,
		"PIPEWIRE_RUNTIME_DIR=" + dir, "PULSE_RUNTIME_PATH=" + dir + "/pulse",
		"PULSE_SERVER=unix:" + dir + "/pulse/native", "PULSE_SINK=god3test",
		"GOD3_AUDIO_TEST_ROOT=" + dir,
	}
	log, err := cmd.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatal(err)
	}
}

func TestPrivatePlayback(t *testing.T) {
	dir := os.Getenv("GOD3_AUDIO_TEST_ROOT")
	if dir == "" {
		t.Skip("child of TestPulseServerRestart")
	}
	if !filepath.IsAbs(dir) || os.Getenv("HOME") != dir || os.Getenv("XDG_RUNTIME_DIR") != dir ||
		os.Getenv("PIPEWIRE_RUNTIME_DIR") != dir || os.Getenv("PULSE_SERVER") != "unix:"+dir+"/pulse/native" ||
		os.Getenv("PULSE_SINK") != "god3test" {
		t.Fatal("expected an isolated audio server")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	start := func(name string, args ...string) func() {
		t.Helper()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return func() {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			_ = cmd.Wait()
		}
	}
	wait := func(ok func() bool) {
		t.Helper()
		for !ok() {
			select {
			case <-ctx.Done():
				t.Fatal("private server timeout")
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	defer start("pipewire")()
	wait(func() bool { _, err := os.Stat("pipewire-0"); return err == nil })
	defer start("wireplumber", "-p", "policy")()
	serve := func() func() {
		stop := start("pipewire-pulse")
		wait(func() bool { return exec.CommandContext(ctx, "pactl", "info").Run() == nil })
		if out, err := exec.CommandContext(ctx, "pactl", "load-module", "module-null-sink", "sink_name=god3test").CombinedOutput(); err != nil {
			t.Fatalf("create virtual sink: %v %s", err, out)
		}
		return stop
	}
	stop := serve()
	defer func() { stop() }()
	d := playbackDevice()
	m := audio.New(a.Format{Rate: 48000, Channels: 2}, 32)
	// Use a real compressed music stream with different tones per channel.
	data, err := os.ReadFile(filepath.Join(dir, "music.ogg"))
	if err != nil {
		t.Fatal(err)
	}
	blob, err := a.EncodeVorbis(data, 0, 12000)
	if err != nil {
		t.Fatal(err)
	}
	stream, produce, err := audio.OpenVorbis(ctx, blob)
	if err != nil {
		t.Fatal(err)
	}
	worker, cancelWorker := context.WithCancel(ctx)
	finished := make(chan error, 1)
	go func() { finished <- produce(worker) }()
	defer func() {
		cancelWorker()
		if err := <-finished; err != nil {
			t.Error("music producer", err)
		}
	}()
	select {
	case <-stream.Ready():
	case <-ctx.Done():
		t.Fatal("music did not prebuffer")
	}
	clip := &a.Clip{Stream: stream}
	if !m.Submit(a.Command{Kind: a.Play, ID: 1, Sound: a.Sound{Clip: clip, Bus: a.Music, Gain: 1}}) {
		t.Fatal("play")
	}
	o := &audio.Output{Mixer: m, Device: d}
	play, end := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- o.Run(play) }()
	defer func() {
		end()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	signal := func() {
		t.Helper()
		rec, finish := context.WithTimeout(ctx, 3*time.Second)
		defer finish()
		cmd := exec.CommandContext(rec, "parec", "--device=god3test.monitor", "--rate=48000", "--channels=2", "--format=s16le", "--latency-msec=20")
		r, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { finish(); _ = cmd.Wait() }()
		// 50 ms contains whole periods of both tones. A swapped channel,
		// a mono duplicate or unrelated sound must not count as recovery.
		var block [2400][2]int16
		level := func(ch, hz int) float64 {
			var x, y float64
			for i, frame := range block {
				s, c := math.Sincos(2 * math.Pi * float64(i*hz) / 48000)
				x += float64(frame[ch]) * c
				y += float64(frame[ch]) * s
			}
			return 2 * math.Hypot(x, y) / (32768 * float64(len(block)))
		}
		for {
			if err := binary.Read(r, binary.LittleEndian, &block); err != nil {
				t.Fatal("monitor failed to capture stereo sound", err, o.Stats())
			}
			l, r := level(0, 440), level(1, 660)
			if l > .06 && r > .06 && level(1, 440) < .02 && level(0, 660) < .02 {
				t.Logf("Vorbis monitor 440 Hz left %.4f and 660 Hz right %.4f", l, r)
				return
			}
		}
	}
	signal()
	loss := time.Now()
	stop()
	wait(func() bool { return o.Stats().Losses == 1 && o.Stats().SilentFrames > 0 })
	stop = serve()
	signal()
	elapsed := time.Since(loss)
	stats := o.Stats()
	t.Logf("stereo signal resumed after %v, %+v, stream starvations %d", elapsed, stats, m.Starvations())
	if elapsed > 2*time.Second || stats.Starts != 2 || stats.Losses != 1 || m.Dropped() != 0 || m.Starvations() != 0 {
		t.Fatal("recovery failed")
	}
}

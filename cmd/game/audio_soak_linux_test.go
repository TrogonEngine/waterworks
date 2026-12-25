//go:build linux && !android && (amd64 || arm64)

package main

import (
	"context"
	"log/slog"
	"math"
	"os"
	"testing"
	"time"

	audio "github.com/trogonengine/trogon/mixer"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	"github.com/trogonengine/waterworks/game/sound"
)

const audioSoakDuration = 10 * time.Minute

func TestAudioSoak(t *testing.T) {
	if os.Getenv("GOD3_TEST_AUDIO_SOAK") != "1" {
		t.Skip("set GOD3_TEST_AUDIO_SOAK=1 and -timeout=12m to run ten minutes on private PipeWire")
	}
	runPrivatePlayback(t, true)
}

// Exercise the same scene update, spatial voices, Vorbis stream and output
// as the game without opening a GPU window or using the desktop audio server.
func runAudioSoak(t *testing.T, ctx context.Context, out *audio.Output, music *audio.Stream) {
	f, err := os.Open("slice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	p := settings.Defaults("en")
	sim, err := session.New(sc.Seed, p)
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	scene := sound.New(out.Mixer)
	start := time.Now()
	deviceStart, musicStart := out.Stats().DeviceFrames, music.ConsumedFrames()
	const ticks = uint64(audioSoakDuration * 60 / time.Second)
	pilot := autopilot.Pilot{Session: sim, Step: func(frame session.Frame) error {
		// Absolute deadlines avoid accumulating sixty timer delays per second.
		time.Sleep(time.Until(start.Add(time.Duration(frame.Tick) * time.Second / 60)))
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := sim.Step(frame); err != nil {
			return err
		}
		scene.Update(sim, p)
		return nil
	}}
	if err := pilot.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	if !sim.Hall().Pumps {
		t.Fatal("route did not start the pumps")
	}
	// Turn the listener in the pump room rather than replaying a static loop.
	for sim.Tick() < ticks {
		if err := pilot.Face(float32(math.Sin(float64(sim.Tick())/120) * math.Pi)); err != nil {
			t.Fatal(err)
		}
	}
	elapsed := time.Since(start)
	device, consumed := out.Stats().DeviceFrames-deviceStart, music.ConsumedFrames()-musicStart
	t.Logf("ticks=%d elapsed=%v device_frames=%d music_frames=%d", sim.Tick(), elapsed, device, consumed)
	if !audioProgressOK(elapsed, device, consumed) {
		t.Error("audio failed to progress in real time")
	}
}

func audioProgressOK(elapsed time.Duration, device, consumed uint64) bool {
	// Both the device and the looping fixture are 48 kHz. Allow up to
	// one percent clock skew and buffering, but never a stopped output.
	if elapsed < audioSoakDuration || elapsed > audioSoakDuration+time.Second {
		return false
	}
	expected := uint64(elapsed * 48000 / time.Second)
	return device >= expected*99/100 && device <= expected*101/100 &&
		consumed >= expected*99/100 && consumed <= expected*101/100
}

func checkAudioSoak(t *testing.T, out *audio.Output) {
	logAudioStats(slog.New(slog.NewJSONHandler(os.Stdout, nil)), "stereo", out)
	stats := out.Stats()
	n, measured := audioUnderruns(out)
	if !measured || n != 0 || stats.Starts != 1 || stats.StartFailures != 0 || stats.Losses != 0 ||
		stats.SilentFrames != 0 || out.Mixer.Starvations() != 0 || out.Mixer.Dropped() != 0 {
		t.Fatalf("audio discontinuity or missing counter, underruns=%d measured=%v", n, measured)
	}
}

func TestAudioSoakProgress(t *testing.T) {
	const span = audioSoakDuration
	const frames = uint64(span * 48000 / time.Second)
	for _, tc := range []struct {
		elapsed       time.Duration
		device, music uint64
		ok            bool
	}{
		{span, frames, frames, true},
		{span, frames - 1024, frames + 1024, true},
		{span - time.Second, frames, frames, false},
		{span + 2*time.Second, frames, frames, false},
		{span, 0, frames, false},
		{span, frames, 0, false},
		{span, 2 * frames, frames, false},
		{span, frames, 2 * frames, false},
	} {
		if audioProgressOK(tc.elapsed, tc.device, tc.music) != tc.ok {
			t.Errorf("unexpected real-time progress result for %+v", tc)
		}
	}
}

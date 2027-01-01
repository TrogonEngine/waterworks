package main

import (
	"log/slog"

	audio "github.com/trogonengine/trogon/mixer"
)

// Call after the device has closed so final callbacks are included.
func logAudioStats(log *slog.Logger, mode string, out *audio.Output) {
	if out != nil {
		a := out.Stats()
		log.Info("perf.stats", "audio_mode", mode, "audio_device_frames", a.DeviceFrames, "audio_silent_frames", a.SilentFrames,
			"audio_starts", a.Starts, "audio_start_failures", a.StartFailures, "audio_device_losses", a.Losses,
			"audio_dropped_commands", out.Mixer.Dropped(), "audio_voice_steals", out.Mixer.Steals(),
			"audio_stream_starvations", out.Mixer.Starvations())
		if count, measured := audioUnderruns(out); measured {
			log.Info("perf.stats", "audio_underruns", count)
		}
	}
}

func audioUnderruns(out *audio.Output) (uint64, bool) {
	if counter, ok := out.Device.(interface{ Underruns() (uint64, bool) }); ok {
		return counter.Underruns()
	}
	return 0, false
}

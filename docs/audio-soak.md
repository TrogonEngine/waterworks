# Ten-minute Linux audio check

Run this from the Waterworks checkout on Linux amd64 or arm64. Install
PipeWire, its PulseAudio server, WirePlumber with the policy profile,
libpulse, pactl and parec. The helper starts a private server and a virtual
stereo sink in a temporary directory. It leaves the desktop server alone.

```sh
GOWORK=off CGO_ENABLED=0 GOD3_TEST_AUDIO_SOAK=1 \
  go test -count=1 -v -timeout=12m ./cmd/game -run '^TestAudioSoak$'
```

[The test](../cmd/game/audio_soak_linux_test.go) plays the looping stereo
Vorbis fixture through the game mixer, menu audio wrapper and GoGPU device.
It runs [refgame.slice](../testdata/scenarios/refgame/slice.json) to start
the pumps, then rotates the listener among the spatial voices. Each of
36,000 ticks has a wall-clock deadline at 60 Hz. The device and the decoder
must both advance within 1% of real time at 48 kHz. The monitor checks for
440 Hz on the left and 660 Hz on the right before and after the timed span.

The game logs `perf.stats` after closing the output. These counters include
the two monitor checks. Passing requires one successful device start, a
measured server underrun count of zero, and no start failures, losses,
silent fallback frames, stream starvation or dropped mixer commands.
An unavailable counter fails the test.

Run the interruption test separately. It deliberately restarts the private
PulseAudio server while the music plays and measures stereo recovery.

```sh
GOWORK=off CGO_ENABLED=0 GOD3_TEST_PIPEWIRE=1 \
  go test -count=1 -v ./cmd/game -run '^TestPulseServerRestart$'
```

This checks real-time playback to a monitored virtual sink. Physical
unplugging, speaker output, audible quality and playback under GPU load
remain separate checks.

## 13 December 2026 run

Linux amd64, Core i7-12700, Go 1.27.1, PipeWire 1.6.12, WirePlumber 0.5.19,
Trogon Mixer v0.1.0-alpha.1 and Trogon Audio revision `7a941c2696e0`.

| Measurement | Result |
| --- | ---: |
| 36,000 simulation ticks | 600.00078337 s |
| Device frames during timed span | 28,800,000 |
| Music frames consumed during timed span | 28,800,000 |
| Device frames including monitor checks | 28,812,064 |
| Device starts | 1 |
| Server underruns | 0 |
| Silent frames, failed starts and device losses | 0 each |
| Dropped mixer commands, voice steals and stream starvations | 0 each |

The monitor detected both tones at each endpoint. In the separate restart
test the stereo signal returned after 594 ms with one device loss, two
successful starts and no stream starvation.

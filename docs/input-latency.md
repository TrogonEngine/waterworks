# Input to present in rooms 1–3

## Offline display checks

From the Waterworks checkout, use Go 1.27.1 and Python 3.11 or newer to pack the Linux amd64 development binary, its scripted route and the runner.

```sh
python3 -B -m unittest discover -s tools/latency
python3 tools/latency/latency.py build waterworks-latency-linux-amd64.zip
```

Compare the archive SHA-256 against the digest from the build machine before extraction. Use `unzip` to preserve the executable permission. The target needs Python 3.11 or newer, a Vulkan driver and a local desktop. No Go installation or network access is needed. Run commands from the extracted directory.

1. Close other copies of Waterworks. Use an idle desktop on a single monitor. Record the monitor and refresh rate with your results. Keep the window visible and focused. Each session takes about six minutes.
2. In a native Wayland login, run the first two commands below. Sign out and start a native X11 session with the same monitor and settings for the third command. The final command compares both captures offline.

```sh
python3 latency.py verify
python3 latency.py collect wayland results-wayland --physical
python3 latency.py collect x11 results-x11 --physical
python3 latency.py compare results-wayland results-x11 > comparison.json
```

Use `--physical` only after confirming that the measured window is on the monitor. The runner checks the login type, a local display, an enabled physical DRM connector and the reported GPU type. An active connector alone cannot prove where the window appeared. Omit `--physical` on virtual, remote, nested or uncertain displays. These runs are labeled diagnostic and cannot satisfy the physical comparison.

Use a new output directory for every capture. Each contains one JSON record and one stderr log per room, plus a summary when complete. The runner isolates game settings and saves in temporary XDG directories. Inspect logs for local paths before sharing. The comparison checks raw record digests, three complete samples per room, nonzero input counts, matching tick histograms, adapter, driver, preset, surface and internal resolution, scene samples and the exact bundle. Timing fields are medians of three per-run measurements in nanoseconds. Tick histograms sum image counts over all three runs.

## Direct runs from source

Run this on an isolated Linux display with Go 1.27.1. `-bench` opens a 1920 × 1080 window with VSync and the default settings, replays the [slice route](../testdata/scenarios/refgame/slice.json) up to the room and orbits the camera with scripted mouse motion. Room 1 stays at the spawn. Room 2 plays until the door opens and walks on to Z = -13. Room 3 plays the whole route, which ends with the pumps running. Each of the three 30-second samples has a 10-second warmup. The table shows the middle sample.

```sh
export GOWORK=off CGO_ENABLED=0
go build -tags dev -o /tmp/waterworks-dev ./cmd/game
for room in 1 2 3; do /tmp/waterworks-dev -platform wayland -bench $room; done
for room in 1 2 3; do env -u WAYLAND_DISPLAY /tmp/waterworks-dev -platform x11 -bench $room; done
```

Each run prints one JSON record. `input_upper_p99_ns` is an upper bound from the arrival of an input event to the return of the present call that showed it. The exact time an image reaches the screen is not measured. `period_*` describes the interval between presented images and `ticks_per_image` counts fixed 60 Hz ticks per image.

## Virtual display, 13 December 2026

NVIDIA GeForce RTX 3070 Ti, driver 620.85.02, Vulkan, Default preset, four scene samples, `performance` governor. The display was virtual KWin at 60 Hz with no other load: `kwin_wayland --virtual --width 1920 --height 1080 --xwayland`. KWin decorated the XWayland window, which left a 1920 × 1052 surface.

| Display | Room | Input to present p99 | Interval p99 | Interval max | Interval σ | Images with 0 / 1 / 2 ticks |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Wayland | 1 | 49.67 ms | 25.72 ms | 26.16 ms | 3.57 ms | 3.8 / 92.4 / 3.8 % |
| Wayland | 2 | 49.78 ms | 26.00 ms | 27.16 ms | 5.04 ms | 6.2 / 87.7 / 6.1 % |
| Wayland | 3 | 50.00 ms | 26.35 ms | 26.96 ms | 6.89 ms | 11.7 / 76.7 / 11.6 % |
| XWayland | 1 | 49.64 ms | 25.82 ms | 26.18 ms | 3.33 ms | 5.0 / 90.1 / 4.9 % |
| XWayland | 2 | 49.80 ms | 27.72 ms | 34.74 ms | 6.59 ms | 16.8 / 66.4 / 16.7 % |
| XWayland | 3 | 49.82 ms | 26.57 ms | 32.35 ms | 4.62 ms | 9.6 / 80.8 / 9.6 % |

Every sample held about 1,800 images in 30 seconds. The three samples of a room agreed within 0.4 ms on Wayland. On XWayland they ranged from 42.5 to 52.1 ms. One XWayland interval in room 2 exceeded 33.3 ms, and three images in 10,800 ran three or four ticks.

The input bound stays near three 60 Hz intervals in every room. Presentation alternates between short and long intervals around 16.7 ms, as in the [editor measurements](editor-motion.md) on the same virtual display. These numbers describe a virtual output. A physical monitor on native Wayland and on X11 has not been measured, and no measurement here covers scan-out or panel response.

# Budgets

How the rooms of the game measure up to the starting budgets. **Nobody has signed these off.** They were taken on 15 December 2026 on one machine and on a virtual display, so they describe the cost of a frame and not what a monitor shows.

- i7-12700, `performance` governor, Linux 7.3, no other load.
- NVIDIA GeForce RTX 3070 Ti, driver 620.85.02, and the processor's Intel UHD Graphics 770, Mesa 26.2.8. Both with Vulkan.
- 1920 × 1080 on virtual KWin at 60 Hz, native Wayland.
- A development build with the local engine branches. The renderer pinned in `go.mod` does not have that work yet.

Each room warms up for 10 seconds and takes three samples of 30 seconds while the camera turns. The tables show the middle value.

```sh
go build -tags dev -o /tmp/waterworks-dev ./cmd/game
/tmp/waterworks-dev -platform wayland -preset Default -bench 4
/tmp/waterworks-dev -platform wayland -preset Default -bench-uncapped -bench 4
VK_DRIVER_FILES=/usr/share/vulkan/icd.d/intel_icd.x86_64.json /tmp/waterworks-dev -platform wayland -preset Low -bench 4
```

## Summary

| Budget | Limit | Measured | Met |
| --- | --- | --- | --- |
| Frame time p99, Default, integrated GPU | 16.6 ms | 19 to 69 ms on the UHD 770 | No. The plan's target class, a Radeon 680M or Iris Xe, is larger and has not been measured |
| Fixed tick p99 | 4 ms | 0.55 ms at most | Yes |
| Draw calls | 2,000 | 169 at most | Yes |
| GC pause p99 | 1 ms | 0.23 ms at most | Yes |
| GPU memory | 1 GiB (proposal) | 367 MiB at most | Yes |
| Process memory, PSS | 2 GiB (proposal) | 317 MiB at most | Yes |
| Input to present p99, 60 Hz | 50 ms (proposal) | 43.0 to 50.3 ms, RTX | At the limit: 5 rooms are up to 0.25 ms over |
| Intervals within 2 ms of the refresh | 99% (proposal) | 0.1 to 84.8%, RTX | No, on this virtual display. See [input latency](input-latency.md) |
| Cold start to the main menu, release build | 1 s | 1.10 s from a warm disk cache, 1.20 s without one, RTX | No. About 0.8 s is spent in the NVIDIA driver. The CPU driver takes 0.62 and 0.70 s |
| Cold start, first run ever | 3 s (proposal) | 1.66 s | Yes |
| New Game to control | 3 s (proposal) | 0.06 s | Yes |

The soak, allocation and simulation-speed figures are in the tests of `cmd/internal/soak`, `cmd/headless` and `cmd/game`, which hold them to their caps.

## NVIDIA RTX 3070 Ti, Default preset

With VSync every room held 60 frames a second and no interval exceeded 33 ms. Without it:

| Room | Images a second | Interval p99 | Draws | GPU memory | PSS |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1. Entry hall | 537 | 11.6 ms | 61 | 221 MiB | 267 MiB |
| 2. Sluice stair | 425 | 12.3 ms | 57 | 221 MiB | 265 MiB |
| 3. Pump hall | 360 | 3.9 ms | 63 | 220 MiB | 264 MiB |
| 4. Switch gallery | 305 | 13.1 ms | 61 | 220 MiB | 260 MiB |
| 5. Sample store | 153 | 8.6 ms | 169 | 242 MiB | 281 MiB |
| 6. Map room | 336 | 12.7 ms | 65 | 367 MiB | 276 MiB |
| 7. Tender depot | 352 | 3.7 ms | 72 | 367 MiB | 276 MiB |
| 8. Reservoir yard | 577 | 11.6 ms | 67 | 221 MiB | 267 MiB |

## Intel UHD Graphics 770

With VSync. "Before" is the same bench earlier that day, before the renderer's lights were binned exactly and its shaders made cheaper.

| Room | Default, before | Default, now | Interval p99 | Low, now | Interval p99 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1. Entry hall | 43 fps | 55 fps | 21.4 ms | 60 fps | 22.0 ms |
| 2. Sluice stair | 27 fps | 40 fps | 30.9 ms | 60 fps | 20.1 ms |
| 3. Pump hall | 23 fps | 34 fps | 38.5 ms | 60 fps | 20.3 ms |
| 4. Switch gallery | 17 fps | 26 fps | 46.8 ms | 60 fps | 20.4 ms |
| 5. Sample store | 11 fps | 21 fps | 69.3 ms | 58 fps | 20.2 ms |
| 6. Map room | 20 fps | 30 fps | 42.9 ms | 60 fps | 17.1 ms |
| 7. Tender depot | 22 fps | 35 fps | 34.9 ms | 60 fps | 17.2 ms |
| 8. Reservoir yard | 51 fps | 59 fps | 19.0 ms | 60 fps | 17.2 ms |

Low draws at 75% resolution with FXAA, one sun cascade, four shadow slots and no ambient occlusion. A first launch picks it on Intel HD and UHD Graphics.

On Default, most of a frame is the opaque pass and ambient occlusion. In the switch gallery they take 22 and 7 of 36 ms, and 4x MSAA is about 8 ms of the opaque pass. `INTEL_MEASURE=rt,file=/tmp/passes.csv,batch_size=16384,buffer_size=65536` writes the GPU time of every pass.

## Open

- The target machine has to be named, and the limits marked as proposals confirmed.
- Every figure has to be repeated on a physical monitor.

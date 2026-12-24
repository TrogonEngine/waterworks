# Compatibility

What the Linux amd64 release was started on, and what nobody has tried. "Menu" means the program reached its main menu, drew it and quit cleanly on SIGTERM. Only rows that say *played* were played to the credits, by the autopilot and not by a person.

## Distributions

On 15 December 2026 the archive of commit `b5d40984c278` ran in clean containers with the distribution's own Mesa, under Xvfb, without a sound server. [Repeat it](#repeat-the-distribution-runs) with the script below. Containers share this machine's kernel (7.3), so the distributions' own kernels and desktops are untested.

| Distribution | C library | Driver | Result | Time to menu |
| --- | --- | --- | --- | ---: |
| Ubuntu 22.04.5 | glibc 2.35 | lavapipe, LLVM 15.0.7 | Menu | 6.8 s |
| Ubuntu 24.04.5 | glibc 2.39 | lavapipe, LLVM 20.1.2 | Menu | 4.3 s |
| Debian 13 | glibc 2.41 | lavapipe, LLVM 19.1.7 | Menu | 7.1 s |
| Fedora 43 | glibc 2.42 | lavapipe, LLVM 21.1.8 | Menu | 3.8 s |
| Arch Linux | glibc 2.44 | lavapipe, LLVM 23.1.5 | Menu | 3.6 s |
| openSUSE Tumbleweed | glibc 2.44 | lavapipe, LLVM 23.1.7 | Menu | 5.5 s |
| Alpine 3.25 | musl | — | Does not start: the program needs glibc's `/lib64/ld-linux-x86-64.so.2` | — |
| NixOS | glibc, no `/lib64` | — | **Untested.** Expected to need nix-ld | — |
| SteamOS, Steam Runtime | — | — | **Untested** | — |

The times are first runs on a software driver with other work on the machine. They are not a measure of the game's speed.

## Graphics cards

| Device | Driver | Result |
| --- | --- | --- |
| NVIDIA GeForce RTX 3070 Ti | 620.85.02 | Played at Default, drawing every tick without a window; menu and play in a window |
| lavapipe (no graphics card) | Mesa 26.2.8 | Menu and play in a window. The game warns that it will be slow |
| AMD, any | RADV | **Untested** |
| Intel, any | ANV | **Untested** |
| NVIDIA with nouveau or NVK | — | **Untested** |

## Desktops

| Window system | Compositor | Result |
| --- | --- | --- |
| Wayland | KWin 6, virtual outputs | Menu, play, fullscreen on either of two outputs, key labels |
| XWayland | KWin 6, virtual outputs | Menu, play |
| X11 | Xvfb, no window manager | Menu, play, key labels following `setxkbmap` |
| Wayland | GNOME Shell, headless | Menu |
| XWayland | Mutter 50.6, headless | Menu |
| Wayland | Sway, Hyprland, others on wlroots | **Untested** |
| Any | A physical monitor, HiDPI, VRR or HDR | **Untested** |

## Input, sound and power

| What | Result |
| --- | --- |
| Keyboard layouts | `us`, `fr` and `de` labels, on X11 and on KWin Wayland |
| Controllers | Recorded evdev descriptions of common pads only. No physical pad, and no Steam Input |
| PipeWire with its PulseAudio server | Ten minutes without an underrun, and recovery from a server restart, on a virtual sink |
| Plain PulseAudio, ALSA only, a physical device | **Untested** |
| Suspend, lid, battery | Against a simulated logind only |
| Overlays and capture (MangoHud, OBS, the Steam overlay) | **Untested** |

## Other systems

| System | Result |
| --- | --- |
| Windows amd64 | Packages exist. `-version` and `-print-paths` run under Wine 11.23. Never played on Windows |
| macOS | The code compiles. Never started; no packages exist |
| Linux arm64 | The code compiles. Never started |
| CPUs | Any amd64. The release is built for the first level (`GOAMD64=v1`) |

## Repeat the distribution runs

Build the archive with `go run ./cmd/release -out /tmp/rel`, unpack it, and run [distro.sh](distro.sh) in each image:

```sh
podman run --rm --security-opt label=disable \
  -v /tmp/rel/waterworks-COMMIT-linux-amd64:/rel:ro -v "$PWD/docs/release/distro.sh:/run.sh:ro" \
  docker.io/library/ubuntu:22.04 sh /run.sh apt
```

Pass `apt`, `dnf`, `pacman`, `zypper` or `apk`.

## Browser demo, rooms 1 to 3

On 15 December 2026. A script played the [demo](../getting-started.md#run-the-browser-demo); no person has.

| Browser | Adapter | Result |
| --- | --- | --- |
| Chromium (Playwright), headless | SwiftShader | Played from the hall to the pumps. Loads in 4.9 s at an emulated 25 Mbit/s, 0.7 s from its caches |
| Chromium (Playwright), X11 | NVIDIA GeForce RTX 3070 Ti | Played from the hall to the pumps. Loads in 6.2 s at an emulated 25 Mbit/s, 1.4 s from its caches |
| Firefox, Safari | — | **Untested** |
| Phones and touch | — | **Untested** |
| Chromium (Playwright), headless, with a fake controller | SwiftShader | On 16 December 2026: menus, walking, pause, and the pause when it goes away. No physical controller has been tried in any browser |

The game used up to 158 MB of WebAssembly memory, against a soft limit of 256 MiB.

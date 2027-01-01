# Release checklist

For each release, work down the list on the commit to be tagged. Write the date, the commit and the machine beside each line. **Nobody has signed a release yet.**

Tags publish Linux and Windows files. Windows builds have run under Wine only, so label them *experimental* until someone plays to the credits on a Windows machine. There are no macOS files.

## Automatic

- [ ] The tree is clean and `bash tools/check.sh` passes.
- [ ] `go test -count=1 -v ./cmd/release`: the archive is the same from two directories, starts with nothing but its own file, keeps its mode, carries no development flags, survives a forced crash and plays to the credits.
- [ ] `go test -count=1 ./cmd/game ./game/...` without `-short`: saves killed while writing, damaged saves, saves at 200 points of the game.
- [ ] `GOD3_GOLDEN_BACKENDS=vulkan go test -count=1 ./cmd/headless`: reference images, and no flashing over the whole game.
- [ ] On an isolated display with `GOD3_TEST_PLATFORM` set to `x11` and then `wayland`, `go test -count=1 -v ./cmd/game -run 'Swap|Crash|Video|Cold|Platform'`.
- [ ] `go run ./cmd/canary`: every scenario and recording gives the same state in the headless program, the editor and the game.
- [ ] `go run ./cmd/fuzz -time 10m`: no input file or message crashes a reader.
- [ ] `go run ./cmd/pgo -check 60`: the committed profile still fits the code.
- [ ] `go test -count=1 ./cmd/internal/soak`, then a development build with `-soak 10m` on an isolated display: nothing leaks and the sound never runs dry.
- [ ] `TestColdStartTimes` with `GOD3_BENCH=1` on the bench machine: the menu within 3 s and control within 5 s of a first run.
- [ ] The room benches of [budgets.md](../budgets.md) on the bench machine. Update its tables, also when a row gets worse.
- [ ] The distributions of [compatibility.md](compatibility.md) start the archive. Update its table, also when a row gets worse.
- [ ] In the engine checkout, `go run ./tools/sdkverify` passes against the previous engine release.

## By hand

These need a person, and most need a machine. Write down which.

- [ ] Download the archive from the release page, unpack it in a file manager and start it from there.
- [ ] Play to the credits with keyboard and mouse, and once with a controller, on a physical monitor. Someone who did not build the game should do it.
- [ ] Unplug the controller during play, and plug it in again.
- [ ] Close the laptop lid during the finale and open it again. Sound returns within a second.
- [ ] Two monitors, at 100% and 150%: fullscreen on the second, restart, then unplug it.
- [ ] Four hours in the window, with `-soak 4h`: memory and frame times at the end like those of the first hour.
- [ ] Run it under MangoHud, OBS and the Steam overlay.
- [ ] One AMD and one Intel card.
- [ ] Start it from a hard disk or a USB stick: the menu within 3 s.
- [ ] Listen to every room, with headphones and with speakers.

## Before publishing

- [ ] [Known issues](known-issues.md) is complete, with a workaround or "none" for each.
- [ ] The icon and the application ID are the final ones. Changing the ID later moves everybody's saves.
- [ ] The repository has a licence, and the credits list every third-party licence.
- [ ] Signed by: ____________  on: ____________

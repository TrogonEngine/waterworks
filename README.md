# The Waterworks

Play a 3D puzzle game, edit its scenes and replay failures with [Trogon](https://github.com/TrogonEngine/trogon). The [module file](go.mod) pins the engine and its forks.

## Play or edit

Use Go 1.27.1 and a desktop graphics driver. Run either program from the repository root.

```sh
export CGO_ENABLED=0
go run ./cmd/game
go run ./cmd/editor
```

Press Enter to start. Use WASD to move, Shift to run, the mouse to look and Escape to pause. Try `-preset=Low` for lighter graphics. Include the main menu revision in bug reports.

### Smooth 3D edges

In **Settings → Video**, select **Anti-aliasing**. Use the arrow keys, Enter
or a click to cycle modes. The game saves the selection. Auto uses MSAA 4×
on Default and High, and FXAA on Low or the software renderer. The editor
uses FXAA by default. The HUD and editor panels stay at output resolution.

Use `-aa=auto`, `-aa=off`, `-aa=fxaa` or `-aa=msaa4x` when launching the
game, editor or headless renderer. The software backend has no MSAA support.
The game falls back to Auto there and omits MSAA from the menu. Headless
captures keep filtering off unless requested. Compare the same camera with
each mode on Vulkan from the repository root.

```sh
for mode in off fxaa msaa4x; do
  CGO_ENABLED=0 go run ./cmd/headless -backend vulkan -aa="$mode" \
    -route testdata/captures/landing.json -width 1280 -height 720 \
    -out "/tmp/landing-$mode.png"
done
```

### Change the menus

The menus, the dialogue, the keeper’s log and the HUD are [screen files](cmd/game/screens). Run the game on the folder, and a saved change shows at once.

```sh
go run -tags dev ./cmd/game -screens cmd/game/screens
```

`uiscreen edit` of the UI module opens any of them in a visual editor.

### Change the code while you play

`uiscreen run` of the UI module builds the game again when its code, a shader or a text is saved, also in an engine module of your `go.work`:

```sh
GOFLAGS=-tags=dev go run github.com/trogonengine/ui/cmd/uiscreen run ./cmd/game -screens cmd/game/screens
```

The new game goes on at the place and in the menu where the old one is, after about three seconds. It replays what you did with the new rules, so after a change of them you can stand somewhere else. If the code does not build, or the new game ends before it shows, the old one goes on. It uses your own saved game, as each run does.

On Wayland the desktop gives the keyboard to each new window. Put `env -u WAYLAND_DISPLAY` before the command to keep it in your editor.

## Test a scene

In the editor, press Ctrl+G and choose **Run suite** to test a copy of the open level, including unsaved changes. Select a failure to inspect its action, tick, seed and hash. A route that passed earlier in the session opens on its first changed tick: leaving the fuse behind in [this copy of the slice route](testdata/lab/slice-without-fuse.json) changes tick 529, and the pumps fail at 729. Without an earlier pass the view names the last check that held and the nearest checkpoint. To share a failure, [export it as a regression bundle](cmd/playtest/README.md#report-and-reproduce-a-failure) that another checkout replays. **Sweep step height** checks whether movement changes open shortcuts.

Simulations run locally without an account. **Ask Codex** or **Ask Claude Code** sends the selected record to the signed-in CLI. **Propose** sends the prompt, entity name, transform and any attached result. Requests can use account quota. Inspect **Copy brief** before sending, compare the preview, then choose **Apply edit** or **Discard**.

## Build a release

On a clean checkout, `CGO_ENABLED=0 go run ./cmd/release -out /tmp` writes the Linux amd64 archive and prints its SHA-256. The archive holds the game, a desktop entry and an icon. The same commit gives the same bytes in any directory.

The game logs to `waterworks.log` and leaves a folder in `crashes` for each crash. `waterworks -print-paths` shows where. A crash folder hides your home path and user name, and the game sends it nowhere.

## Run the browser demo

`CGO_ENABLED=0 go run ./cmd/web` builds rooms 1 to 3 for the browser and serves them at http://127.0.0.1:8080/. It needs a browser with WebGPU. Saves stay in the browser. Controllers work if the browser knows their layout (the "standard" mapping). A browser plays sound only after a gesture on the page, and may not count a controller button as one: if the game is silent, click once or press a key. `-out DIR` writes the site for another server, which must use https and answer range requests.

`GOD3_TEST_BROWSER=1 go test ./cmd/web` plays the demo in Playwright's Chromium, with `NODE_PATH` set to the directory Playwright is in.

## Run checks

```sh
CGO_ENABLED=0 go run ./cmd/playtest -scenario slice
bash examples/pumps/demo.sh
bash tools/check.sh -short
```

- [Replay scenarios](cmd/playtest/) or [test step heights](cmd/traversal/) from the command line.
- [Replay a blocked fuse drop](docs/placement-replay.md) from a single seed.
- [Trace patrol paths, compare 64 animated characters and recover interrupted edits](docs/route-and-recovery.md).
- [Trace a missing fuse](examples/pumps/) to its first changed tick on Linux.
- Before an SDK upgrade, run `bash tools/compare-engine.sh ../trogon`.
- Before a release, work through the [release checklist](docs/release/). It links the [compatibility matrix](docs/release/compatibility.md) and the [known issues](docs/release/known-issues.md).
- See [display tests and limits](docs/m3-m4-validation.md).
- [Check editor scrolling and peak allocations](docs/editor-motion.md).
- [Verify localized HUD text and gamma](docs/text-rendering.md).
- [Measure ten minutes of spatial audio on private PipeWire](docs/audio-soak.md).
- [Compare the rooms with their budgets](docs/budgets.md).

This project has no project-wide license. Check the [dependency](tools/lint/licences.txt) and [asset](assets/LICENCES.json) inventories.

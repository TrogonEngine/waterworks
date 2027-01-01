# Play and test Waterworks

A 3D puzzle game in six rooms, and the reference project for [Trogon](https://github.com/TrogonEngine/trogon). Play it, edit its rooms in Studio and replay its failures. The [module file](../go.mod) pins the engine and its forks.

[Guide](https://trogonengine.github.io/docs/guide/) · [All modules](https://trogonengine.github.io/docs/modules/) · [Known issues](release/known-issues.md)

## Play or edit

Use Go 1.27.1 and a desktop graphics driver. No C compiler is needed.

```sh
git clone https://github.com/TrogonEngine/waterworks.git
cd waterworks
export CGO_ENABLED=0
go run ./cmd/game
go run ./cmd/editor
```

Press Enter to start. Use WASD to move, Shift to run, the mouse to look and Escape to pause. Try `-preset=Low` for lighter graphics. Include the main menu revision in bug reports.

### Resume a game

Choose **Continue** on the main menu to resume your last save. The desktop game saves at the sluice checkpoint and when you quit a game in progress. Run `go run ./cmd/game -print-paths` to find the save directory. Back up both `auto.sav` and `auto.prev.sav` while the game is closed. If the current file is damaged, the game tries the previous one.

### Continue a campaign

Run `go run ./cmd/game -campaign` to save campaign progress separately from the default session saves. Choose **Continue** to return to the entrance with your inventory and puzzle progress. Doors and moving parts settle, a dropped fuse returns to its shelf and temporary room loads and conversations start fresh. **New Game** keeps the previous campaign until you make progress. Scripted previews, recordings, benchmarks and replays leave the campaign alone.

Run `go run ./cmd/game -print-paths` to locate the saves directory. One writer alternates between `campaign-0.json` and `campaign-1.json`. It syncs each temporary file before replacing a slot. If a record is damaged, the game can resume from the last intact one. An unsupported format, two damaged files or an active writer in another process disable disk saves. Back up both files before moving or replacing them.

The save uses schema 1. Pre-1.0 migrations are inapplicable. Keep instance IDs in [stock_slots.json](../game/rooms/stock_slots.json) in the order of the tender's numeric codes when editing the store. Renaming a bottle or moving its transform preserves its identity.

### Try advanced graphics

Open **Settings → Advanced graphics**. Select **Keep changes** within 15 seconds to save a trial. All three options start off.

- **Hardware ray queries** requests Vulkan hardware traversal. Choose **Default** or **High** in **Video** and enable shadows and SSAO. Run `go run -tags trogon_rayquery ./cmd/game` on supported Vulkan hardware to use native queries. Other builds and devices use the compute fallback.
- **Geometry streaming** loads eligible large meshes progressively.
- **Virtual textures** loads tiles of large base color maps. On desktop, zoom in on the pump or valley plan in the map room to see detail arrive. Both keep the original normal maps. If the memory budget already reduced a plan below 2048 pixels, it stays a regular texture.

### Edit component fields

Select an object in the editor and press **Ctrl+I**. Drag a numeric label to preview a change, then release to apply it. To preview a colour, drag a channel or press **Enter** on the swatch and type a six-digit hex value. **Esc** cancels the preview. Leaving the window cancels an active edit when the window loses focus.

To assign an imported asset, open **Assets** before pressing **Ctrl+I**. Drag a visible card from the bottom dock to a matching reference row. A mesh field takes a glTF file and a material field takes a material. Release to assign it, or press **Esc** to keep the old reference. If the panel covers a card, press **Enter** on the row to choose a compatible asset from the list. **Edit → Undo** and **Ctrl+Z** each undo the entire gesture.

### Continue a campaign

Run `go run ./cmd/game -campaign` to save campaign progress separately from the default session saves. Choose **Continue** to return to the entrance with your inventory and puzzle progress. Doors and moving parts settle, a dropped fuse returns to its shelf and temporary room loads and conversations start fresh. **New Game** keeps the previous campaign until you make progress. Scripted previews, recordings, benchmarks and replays leave the campaign alone.

Run `go run ./cmd/game -print-paths` to locate the saves directory. One writer alternates between `campaign-0.json` and `campaign-1.json`. It syncs each temporary file before replacing a slot. If a record is damaged, the game can resume from the last intact one. An unsupported format, two damaged files or an active writer in another process disable disk saves. Back up both files before moving or replacing them.

The save uses schema 1. Pre-1.0 migrations are inapplicable. Keep instance IDs in [stock_slots.json](../game/rooms/stock_slots.json) in the order of the tender's numeric codes when editing the store. Renaming a bottle or moving its transform preserves its identity.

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

The menus, the dialogue, the keeper’s log and the HUD are [screen files](../cmd/game/screens). Run the game on the folder, and a saved change shows at once.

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

## Run an editor extension

Press **Ctrl+Shift+P** and type the command name. Studio lists commands registered by plugins under **Extensions**. They run on the active room and its current selection. Stop Play before running a command. If the command fails, read the status line for the reason.

## Reuse the interaction rules

Run `go run ./examples/keydoor` for a small corridor with a key and a door. It uses the same [rules](../game/objective/objective.go) as the fuse and pumps. The example steps away during a turn of the key and then restores a checkpoint midway through the action.

Assign one bit per unique item and one per switch, up to 64 of each. Supply all candidate rules for an actor in one `Resolve` call per tick, in priority order. The first eligible rule changes inventory, switches and stage together. For a held action, update its `Hold` counter every tick, including when the player moves out of reach. Capture the counters and the objective state alongside position for a mid-action checkpoint.

## Test a scene

In the editor, press Ctrl+G and choose **Run suite** to test a copy of the open level, including unsaved changes. Select a failure to inspect its action, tick, seed and hash. A route that passed earlier in the session opens on its first changed tick: leaving the fuse behind in [this copy of the slice route](../testdata/lab/slice-without-fuse.json) changes tick 529, and the pumps fail at 729. Without an earlier pass the view names the last check that held and the nearest checkpoint. To share a failure, [export it as a regression bundle](../cmd/playtest/README.md#report-and-reproduce-a-failure) that another checkout replays. **Sweep step height** checks whether movement changes open shortcuts.

Simulations run locally without an account. **Ask Codex** or **Ask Claude Code** sends the selected record to the signed-in CLI. **Propose** sends the prompt, entity name, transform and any attached result. Requests can use account quota. Inspect **Copy brief** before sending, compare the preview, then choose **Apply edit** or **Discard**.

## Work beside an agent

An editor built with `-tags agentapi` lets an MCP client edit the open scene while you work.

```sh
go run -tags agentapi ./cmd/editor -agent-socket /tmp/agent.sock -token-file tokens.json
```

Keep `tokens.json` at mode 0600: `{"tokens": [{"agent_id": "claude", "token": "…", "scopes": ["read", "capture", "edit:game/rooms/waterworks.scene"]}]}`, the last scope naming the open scene. Point the client at [`mcp-bridge`](https://github.com/TrogonEngine/trogon/tree/main/agents/cmd/mcp-bridge) with the same socket and token file.

What the agent selects gets a halo with its name, and a change glows for a moment. While it works the viewport's border lights up, a bar says what it last did, and the agent trace lists each change. **Pause** on the bar holds every agent in the scene until you press **Resume**. The agent also sees what you selected, so you can say "make this bigger". Moves, turns and resizes are saved with the scene. Ctrl+Z takes back only your own edits; ask the agent to undo its own.

### Capture, simulate and reload

| Task | Agent API |
| --- | --- |
| Include the HUD in an editor capture | Set `screen` to `cmd/game/screens/hud.screen` in `viewport.capture`. Paths are relative to the project root. |
| Run a scenario across seeds | Call `sim.farm` with `{"name":"slice","seeds":[1,42],"workers":2}`. Set `-agent-farm 2` when starting the editor to limit it to two worker processes. |
| Refresh a file changed on disk | Use `scene.reload` for an open scene or `assets.reload` for changed model sources. Save local edits before reloading a scene. |

The example token above permits captures and reads. Workspace edits need `sim`. Reloading a scene needs both `files` and permission to edit that scene. Saving a scenario or reloading assets also needs `files`.

### Check a room before merging

Use `test.run` with `world` set to the workspace ID (for example, `ws:depot`) to check a proposed room. Omit `world` to check the level saved on disk. The [depot transcript](../cmd/editor/testdata/agent_loop_room7.jsonl) shows the same walk on each, followed by a merge and two independent undo operations.

Open the level scene to test your project. If a linked room is missing, `test.run` and `sim.farm` report the error. Restore the room and run the check again without restarting the editor. When you open a standalone scene with no `waterworks.level` component, both commands use the level bundled with the editor.

On Linux with Xvfb, Python 3, libX11 and libXtst, run the sequence in a temporary project and keep the screenshot and transcript.

```sh
out=$(mktemp -d)
AGENT_LOOP_OUT="$out" CGO_ENABLED=0 go test -tags agentapi -count=1 -v -run '^TestEditorAgentLoopRoom7$' ./cmd/editor
ls "$out"
```

## Build a release

On a clean checkout, `CGO_ENABLED=0 go run ./cmd/release -out /tmp` writes the Linux amd64 archive and prints its SHA-256. The archive holds the game, a desktop entry and an icon. The same commit gives the same bytes in any directory.

To install the game for your Linux user, extract the archive and copy the following files from it.

| File | Destination |
| --- | --- |
| `waterworks` | A directory on your `PATH`, such as `~/.local/bin/` |
| `io.github.cssbruno.Waterworks.desktop` | `~/.local/share/applications/` |
| `io.github.cssbruno.Waterworks.svg` | `~/.local/share/icons/hicolor/scalable/apps/` |

Keep the file names intact so the desktop can match the game window to its launcher and icon.

The game logs to `waterworks.log` and leaves a folder in `crashes` for each crash. `waterworks -print-paths` shows where. A crash folder hides your home path and user name, and the game sends it nowhere.

### Release for Linux and Windows

Push a tag such as `v0.2.0` to publish Linux and Windows archives and installers on its GitHub release. To build the same files locally, commit your changes and run this from the repository, with the SDK checkout beside it.

```sh
python3 -B ../trogon/packaging/game.py build . ../waterworks-dist
```

The [release guide](https://github.com/TrogonEngine/trogon/blob/main/packaging/README.md) covers the settings in `release.json`.

## Run the browser demo

`CGO_ENABLED=0 go run ./cmd/web` builds rooms 1 to 3 and serves them at http://127.0.0.1:8080/. Open that address in a browser with WebGPU. Saves stay in the browser.

Controllers work when the browser reports the `standard` mapping. If the game is silent, click the page or press a key once. Some browsers require this gesture before playing audio.

Use `-out DIR` to build a copy for another server. It must serve the site over HTTPS and support range requests.

`GOD3_TEST_BROWSER=1 go test ./cmd/web` plays the demo in Playwright's Chromium, with `NODE_PATH` set to the directory Playwright is in.

## Run checks

```sh
CGO_ENABLED=0 go run ./cmd/playtest -scenario slice
bash examples/pumps/demo.sh
bash tools/check.sh -short
```

CI has no graphics card and draws one test picture only. Before a merge, compare the pictures on a card:

```sh
GOD3_TEST_SOFTWARE=0 GOD3_GOLDEN_BACKENDS=vulkan GOD3_GOLDEN_REQUIRE=1 go test -count=1 ./cmd/headless
```

`GOD3_TEST_SOFTWARE=0` leaves out the software renderer, which takes minutes. Without it, the tests draw in software too.

- [Replay scenarios](../cmd/playtest) or [test step heights](../cmd/traversal) from the command line.
- [Replay a blocked fuse drop](placement-replay.md) from a single seed.
- [Trace patrol paths, compare 64 animated characters and recover interrupted edits](route-and-recovery.md).
- [Trace a missing fuse](../examples/pumps) to its first changed tick on Linux.
- Before an SDK upgrade, run `bash tools/compare-engine.sh ../trogon`.
- Before a release, work through the [release checklist](release). It links the [compatibility matrix](release/compatibility.md) and the [known issues](release/known-issues.md).
- See [display tests and limits](m3-m4-validation.md).
- [Check editor scrolling and peak allocations](editor-motion.md).
- [Verify localized HUD text and gamma](text-rendering.md).
- [Measure ten minutes of spatial audio on private PipeWire](audio-soak.md).
- [Compare the rooms with their budgets](budgets.md).

## License

No license has been chosen for the project yet. Check the [dependency](../tools/lint/licences.txt) and [asset](../assets/LICENCES.json) inventories.

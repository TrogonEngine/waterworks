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

### Edit component fields

Select an object in the editor and press **Ctrl+I**. Drag a numeric label to preview a change, then release to apply it. To preview a colour, drag a channel or press **Enter** on the swatch and type a six-digit hex value. **Esc** cancels the preview. Leaving the window cancels an active edit when the window loses focus.

To assign an imported asset, open **Assets** before pressing **Ctrl+I**. Drag a visible card from the bottom dock to a matching reference row. A mesh field takes a glTF file and a material field takes a material. Release to assign it, or press **Esc** to keep the old reference. If the panel covers a card, press **Enter** on the row to choose a compatible asset from the list. **Edit → Undo** and **Ctrl+Z** each undo the entire gesture.

### Continue a campaign

Choose **Continue** to return to the entrance with your inventory and puzzle progress. Doors and moving parts settle, a dropped fuse returns to its shelf and temporary room loads and conversations start fresh. **New Game** keeps the previous campaign until you make progress. Scripted previews, recordings, benchmarks and replays leave the campaign alone.

Run `go run ./cmd/game -print-paths` to locate the saves directory. One writer alternates between `campaign-0.json` and `campaign-1.json`. It syncs each temporary file before replacing a slot. If a record is damaged, the game can resume from the last intact one. An unsupported format, two damaged files or an active writer in another process disable disk saves. Back up both files before moving or replacing them.

The save uses schema 1. Pre-1.0 migrations are inapplicable. Keep instance IDs in [stock_slots.json](game/rooms/stock_slots.json) in the order of the tender's numeric codes when editing the store. Renaming a bottle or moving its transform preserves its identity.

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

## Reuse the interaction rules

Run `go run ./examples/keydoor` for a small corridor with a key and a door. It uses the same [rules](game/objective/objective.go) as the fuse and pumps. The example steps away during a turn of the key and then restores a checkpoint midway through the action.

Assign one bit per unique item and one per switch, up to 64 of each. Supply all candidate rules for an actor in one `Resolve` call per tick, in priority order. The first eligible rule changes inventory, switches and stage together. For a held action, update its `Hold` counter every tick, including when the player moves out of reach. Capture the counters and the objective state alongside position for a mid-action checkpoint.

## Test a scene

In the editor, press Ctrl+G and choose **Run suite** to test a copy of the open level, including unsaved changes. Select a failure to inspect its action, tick, seed and hash. A route that passed earlier in the session opens on its first changed tick: leaving the fuse behind in [this copy of the slice route](testdata/lab/slice-without-fuse.json) changes tick 529, and the pumps fail at 729. Without an earlier pass the view names the last check that held and the nearest checkpoint. **Sweep step height** checks whether movement changes open shortcuts.

Simulations run locally without an account. **Ask Codex** or **Ask Claude Code** sends the selected record to the signed-in CLI. **Propose** sends the prompt, entity name, transform and any attached result. Requests can use account quota. Inspect **Copy brief** before sending, compare the preview, then choose **Apply edit** or **Discard**.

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
- Before an SDK upgrade, run `bash tools/compare-engine.sh ../trogon`. Keep the [fork replacements](https://github.com/TrogonEngine/trogon/blob/main/docs/modules.md) in sync with the SDK.
- See [display tests and limits](docs/m3-m4-validation.md).
- [Check editor scrolling and peak allocations](docs/editor-motion.md).
- [Verify localized HUD text and gamma](docs/text-rendering.md).
- [Measure ten minutes of spatial audio on private PipeWire](docs/audio-soak.md).

This project has no project-wide license. Check the [dependency](tools/lint/licences.txt) and [asset](assets/LICENCES.json) inventories.

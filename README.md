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

## Test a scene

In the editor, press Ctrl+G and choose **Run suite** to test a copy of the open level, including unsaved changes. Select a failure to inspect its action, tick, seed and hash. **Sweep step height** checks whether movement changes open shortcuts.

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

This project has no project-wide license. Check the [dependency](tools/lint/licences.txt) and [asset](assets/LICENCES.json) inventories.

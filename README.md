# The Waterworks

Waterworks is a playable 3D puzzle example for [Trogon](https://github.com/TrogonEngine/trogon). Use it to explore the engine, edit scenes and reproduce playtest failures from source. This repository contains the game, authored scenes, characters, localization, graphical editor, scenarios and visual regression tests. The engine is pinned in [go.mod](go.mod).

## Run a playtest and investigate a failure

Waterworks pins the [Trogon modules](https://github.com/TrogonEngine/trogon/blob/main/docs/modules.md) in `go.mod`. The [standalone editor](https://github.com/TrogonEngine/editor) opens generic scenes. This checkout adds the game-specific view, interactions and playtests. From Waterworks, run `CGO_ENABLED=0 go run ./cmd/editor`. The default workspace keeps the scene and inspector visible while you run local tests. Use **Ctrl+K** to focus the scene goal, **Ctrl+G** to open the full playtest lab, or launch with `-playtests` for that panel. Use **Hierarchy** or `-manual` for the manual editor.

Choose **Codex** or **Claude Code** in the left dock. The CLI indicator checks installation only. Verify sign-in with `codex login status` or `claude auth status`. If necessary, use `codex login` or `claude auth login` in a terminal. Selecting a provider sends nothing. **Propose** requests changes to one selected entity. **Attach result** includes one measured record. **Auto-compare** runs local tests on the first preview and original before review. Use **Changes** to inspect the actual differences. **Apply edit** and **Discard** are separate decisions. For more options, open the lab, where the provider button switches between CLIs.

- **Run suite** plays the [scenario folder](testdata/scenarios/refgame) on a copy of the open level, including unsaved rooms. Enter reruns the suite. The first failing row shows the step, action, tick, seed and state hash. Use the arrow keys to select a result and Page Up or Page Down to scroll the details.
- **Sweep step height** tests 36 heights twice on each of three routes. Select 38 and 39 cm to see which route changes. The overview strip is clickable when there is space.
- **Copy evidence** gives you the selected record. **Ask Codex** or **Ask Claude Code** sends that record to the signed-in CLI for analysis. The answer is a hypothesis you can test. No account is needed for simulations.
- **Scene edits** takes a one-line prompt for a selected entity. You can attach the highlighted playtest result. Use **Copy brief** to inspect what would be sent. Ask the selected provider for alternatives or use **Paste plan** with a JSON response. The model receives the prompt, entity name, transform and any explicitly attached result. A request can consume account quota.
- Select an alternative to preview it. Use **Compare suite** or **Compare heights** to test the original and proposed levels, depending on the last run. **Apply edit** makes one undoable change. Escape closes the panel and discards an unapproved preview. Ctrl+Z undoes an approved edit after closing.

### Reproduce the ledge experiment offline

Open the default level and select **Hierarchy**. Use **Ctrl+Tab** to reach `sluice.scene` and select `tall step`. Open the lab, run **Sweep step height**, and switch to **Scene edits**. Enter “Raise the step by ten centimetres” and paste this plan using **Paste plan**.

```json
{"alternatives":[{"title":"Raise the step","rationale":"Test whether the side approach stays blocked.","position":[-0.3,-4.175,-22.7]}]}
```

Choose **Compare heights**. With the current layout the original passes at 29–38 cm and the preview at 29–48 cm. Escape leaves the level untouched. Run the same comparison in an automated test with `CGO_ENABLED=0 go test ./cmd/editor -run TestLabSweepAndCompareUnsavedProposal -v`.

For scripts, run [the playtest CLI](cmd/playtest) or [the traversal check](cmd/traversal) from this directory. The CLI uses compiled levels. Rebuild after saving edits.

Run `CGO_ENABLED=0 go run ./cmd/playtest --check-faults` to replay the eleven routes and check whether skipping a required interaction breaks each applicable route. Seven routes support this fault. For the other four, the report explains the skip. Run `CGO_ENABLED=0 go test -count=1 ./game/session -run TestEveryScenarioMutationFails -v` to exercise the full set of scenario mutations.

## Identify a playtest build

Use the short commit on the main menu when reporting a problem. Run `CGO_ENABLED=0 go run ./cmd/game -version` to see the revision and linked modules. CI checks builds, scenarios and replays. It publishes no game packages.

## Play and edit

Run from this directory with Go 1.27.1 and a compatible desktop graphics driver.

```sh
export CGO_ENABLED=0
go run ./cmd/game
go run ./cmd/editor
```

Press Enter to start. Use WASD to walk, Shift to run, the mouse to look and Escape to pause. For a lighter graphics preset run `go run ./cmd/game -preset=Low`.

## Find the first changed tick

The pumps should start at tick 729. A broken fuse pickup changes the game 200 ticks earlier. [Run the missing fuse demo](examples/pumps) to see how the same recording catches the change.

```sh
bash examples/pumps/demo.sh
```

## Reproduce a playthrough

```sh
export CGO_ENABLED=0
out=$(mktemp -d)
go run -tags dev ./cmd/game -scenario=testdata/scenarios/refgame/slice.json -record="$out/slice.replay"
go run -tags dev ./cmd/editor -replay="$out/slice.replay"
go run -tags 'dev nullbackend' ./cmd/headless -replay="$out/slice.replay"
```

The slice ends after 729 ticks with hash `8b5898914496adee`. See [all scenarios](testdata/scenarios/refgame). Stable scene IDs and recording signatures retain the original God3 data format.

## Checks and engine development

`GOWORK=off CGO_ENABLED=0 go test -short ./...` tests the pinned module. Run `bash tools/check.sh -short` for the full local checks. This installs the custom analyzer and dependency checker in a temporary directory at the pinned engine revision. Set `TROGON_ROOT` to a local Trogon checkout to work on its analyzers. The optional `-golden` check needs the pinned Vulkan lavapipe driver.

Before upgrading, run `bash tools/compare-engine.sh ../trogon`. It builds both versions of the game, records each scenario twice and replays each recording through the other version of the game, editor and headless host. The command compares ticks and simulation hashes and leaves your workspace unchanged.

To test simultaneous changes, run `go work init ./trogon ./waterworks` from their common parent if you have no workspace yet. Use `go work use ./editor ./agents ./playtest` to include local copies of those modules when editing them. Use `GOWORK=off` to verify the published dependency again before submitting a change. Keep the six TrogonEngine fork replacements in sync with the SDK. Go ignores replacements declared only by dependencies.

On Linux, the game and editor use swapchain VSync without an additional Wayland frame callback by default. Set `GOGPU_WAYLAND_FRAME_CALLBACK=1` to request the callback explicitly. See the [M3 and M4 validation notes](docs/m3-m4-validation.md) for the display tests and current limits.

This project is under development. No project-wide license has been selected. See the [dependency inventory](tools/lint/licences.txt) for third-party modules and the [asset inventory](assets/LICENCES.json) for the original game files and third-party fonts.

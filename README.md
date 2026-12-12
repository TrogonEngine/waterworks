# The Waterworks

A six-room 3D puzzle game and reference project for [Trogon](https://github.com/TrogonEngine/trogon). This repository contains the game, authored scenes, characters, localization, graphical editor, scenarios and visual regression tests. The engine is pinned in [go.mod](go.mod).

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

To test simultaneous changes, run `go work init ./trogon ./waterworks` from their common parent. Use `GOWORK=off` to verify the published dependency again before submitting a change. Keep the GoGPU audio fork replacement in this module as well as the engine.

This project is under development. No project-wide license has been selected. See the [dependency inventory](tools/lint/licences.txt) for third-party modules.

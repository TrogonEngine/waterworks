# Reproduce the route and editor checks

Run these commands from Waterworks with the consumer workspace, `GOWORK=auto`, `GOFLAGS=-buildvcs=false` and `CGO_ENABLED=0`.
The [milestone list](https://github.com/TrogonEngine/trogon/blob/main/docs/roadmap.md)
tracks work across modules.

## Stream the gallery while a patrol path is pending

Run `go test -count=1 -v -run '^TestPatrol(Door.*|ResidentRoute)$' ./game/session`.
`PatrolRouteChange` records the gallery ID, residency, grid revision, invalidation and replacement ticks. The route uses the hub edge as its final waypoint until the gallery is loaded and the gate opens. Each door or residency update advances the revision even if the old state returns before the job finishes. Restoring the checkpoint repeats the pending job. The negative control skips the door update and must detect a crossing through a closed gate.

## Movement and rendering

- M3-02. [Input to present in rooms 1–3](input-latency.md). On virtual KWin the p99 upper bound was 49.6 to 50.0 ms in every room on Wayland and XWayland. A physical display remains open.
- M3-03. [Replay a blocked fuse drop](placement-replay.md). In the 1,000-seed run, all eight fallback placements matched fresh sessions.
- M3-06. [Trace the gallery gate](../cmd/playtest/README.md#trace-the-gallery-gate). The closing edge invalidated the route at tick 101. Its replacement arrived at 104. Restoring tick 100 reproduced the trip to tick 903, hash `69be7bd4a894bcd1`.
- M3-05. The [skinning test](../cmd/headless/skinning_limit_test.go) renders 64 walk phases on an 8×8 grid. It checks every tile, fills the remaining joint buffer and adds one more character. The renderer should report one overflow and leave the image unchanged. The frame limit counts joints, so a scene can fit more than 64 characters. Run both backends together for a direct comparison.

```sh
mkdir -p /tmp/skin-check
GOD3_GOLDEN_OUT=/tmp/skin-check GOD3_GOLDEN_REQUIRE=1 GOD3_GOLDEN_BACKENDS=vulkan \
  go test -count=1 -v ./cmd/headless -run '^TestSkinningLimit$'
```

The former 64-pose limit has been replaced by a shared budget of 65,536 joint matrices, with at most 128 per palette. Actors 63, 64 and 65 all fit. For the joint tests, the 65th visible pose follows extra identity palettes. It must render identically at 65,535 and 65,536 matrices. A palette ending at 65,537 is omitted as a whole, with one overflow and all 64 neighbouring actors unchanged. The test exports a PNG for each case. Compare the software and Vulkan results before approving any new reference.

## Failed checks

- M3-07. [Report and reproduce a failure](../cmd/playtest/README.md#report-and-reproduce-a-failure). The report is a regression bundle (LAB-05). It carries the scenario, the level sources, the fault and an optional baseline, and names the game revision, the Trogon pins, the first mismatch and the replay command. The nightly run keeps it when a route fails. A golden image is replaced only with `-update -reason "..." -reviewer "..."`, which records both hashes, the reason and the reviewer in [reviews.json](../testdata/golden/reviews.json). `TestGoldenReviews` fails on a reference whose bytes are not the approved ones.

```sh
go run ./cmd/playtest -scenario slice -fault -report failure.json
go run ./cmd/playtest -reproduce failure.json
go test -count=1 -v ./cmd/playtest -run '^Test(Bundle|TamperedBundle)'
```

The first command fails on purpose at step 32, tick 729, hash `01dc8e69f2ff9035`, with `expected pumps`. On 14 December 2026 `TestBundleReplaysInSecondCheckout` exported the edited slice route against its baseline and ran the bundle's `replay` command with `go run` in a copy of the repository at another path, without the route file and with an edited level. It reproduced step 32, tick 729, hash `b2567fa0fee6c4d6` and the first changed tick 529. Both checkouts were on one Linux amd64 machine. A run by another developer remains open.

## Editor recovery and input

```sh
go install ./cmd/scenefmt
git config merge.trogon-scene.name "Trogon structural scene merge"
git config merge.trogon-scene.driver "$(go env GOPATH)/bin/scenefmt -merge %O %A %B -path %P"
go test -count=1 -v ./cmd/scenefmt -run '^TestMergeRoomEdits$'
go test -count=1 -v ./cmd/editor -run '^Test(GitConflictView|ConflictViewRetry)$'
go test -count=1 -v ./cmd/editor -run '^Test(InterruptedRoomSession|WorkspaceCheckpointRetry|MaterialReload.*|SnappedPlayIsolation|CompositionShortcutIsolation)$'
go test -count=1 -v -tags dev ./cmd/editor -run '^TestKeyboardRoomRoutes$'
```

- M4-01. Scenes and prefabs merge by entity and field with the [scene merge driver](https://github.com/TrogonEngine/trogon/blob/main/docs/scene-merge.md). Define it once in each clone with the two commands below. The [room test](../cmd/scenefmt/main_test.go) renames two gallery entities on separate sides and gets the same bytes from either direction. Two names for one entity leave ours in the scene and theirs in `gallery.scene.conflict.json`, which the editor opens as a choice.
- M4-02. Use `go run ./cmd/editor -restore-session` after interruption. During ordinary dirty editing, the editor samples navigation every 250 ms and writes changed state separately from the edit journals. Multi-room saves also checkpoint before writing scenes. The [restart tests](../cmd/editor/workspace_test.go) terminate a subprocess with a bottle override and a map edit, including a partial save and a conflict requiring a choice. Changes after the last durable write can still be lost.
- M4-03. In the material inspector, press Ctrl+R to reload maps, Esc to cancel or Ctrl+R to retry. The old preview and texture list stay together until a successful result arrives. [Tests](../cmd/editor/material_sphere_test.go) include a missing sidecar during replacement. Reload reads project metadata and never creates a replacement GUID. Cancellation discards late results even if a decoder finishes after Esc.
- M4-04. The [isolation test](../cmd/editor/snapped_play_test.go) moves a picked crate by half a metre, substitutes a material in the Play world and stops normally or after a script panic. Both exits preserve the scene digest. One Ctrl+Z restores the original scene bytes.
- M4-05. The [room test](../cmd/editor/room_routes_dev_test.go) generates keyboard and mouse events using the default bindings. Play runs a disposable branch at each checkpoint and rewinds it. A parallel session records the same actions without rewinds. Replay verifies the stream independently. This exercises simulated input and in-memory restoration.
- M4-06. During composition, candidate keys stay with the input method. Esc leaves the field. After a commit, Ctrl+Z affects the field until focus returns to the viewport. The scripted Wayland input method passed `TestIMEWindow` on virtual KWin at scales 1 and 2 with a Brazilian ABNT2 layout configured. Physical keyboard and input method testing remains open.

| Route | Checkpoint restores | Tick | Final hash |
| --- | ---: | ---: | --- |
| Gallery | 7 | 1740 | `0f783dcfac600f18` |
| Store | 5 | 1731 | `f57c8fbdddb7e65c` |
| Maps | 9 | 3291 | `7078369aa901bce2` |

## Record the exact route endpoint

Build the game with `-tags dev`. A live traversal such as `-bench=refgame.r5.find` saves `session_ticks` and `hash` in the fixed update that consumes the last planned input. Compare this pair to the headless replay. The last presented frame can include further simulation ticks. The separate `shutdown_ticks` and `shutdown_hash` include those ticks and any requested `-bench-hold`. The benchmark still measures the full frames and retains its room activation and sample analysis checks.

Run `go test -tags dev -count=1 -v -run '^TestBench(Traversal|Hold)$' ./cmd/game` to exercise the endpoint with two extra simulation steps.

# Waterworks development checks, 12 December 2026

Waterworks used Trogon `397f5c8` with `GOWORK=off`. The Linux graphics runs used an RTX 3070 Ti, driver 620.85.02 and Vulkan on virtual KWin. Other tests ran concurrently. These are diagnostic samples. Human image approval, listening tests and controlled performance measurements remain open.

## M3 gameplay and audio

Run from the repository root with Go 1.27.1.

```sh
export GOWORK=off CGO_ENABLED=0
go run ./cmd/playtest --check-faults
go test -count=1 -v ./game/session -run '^Test(DropAnywhere|SluiceFallthrough|GalleryScriptStress|GalleryCheckpointMidChase|EveryScenarioMutationFails)$'
go test -count=1 -v ./cmd/game ./game/ui -run '^Test(AudioSliderPreview|AudioPreviewGain|MuteUnfocusedWithoutPause|MenuAudioDevice)$'
```

- The game, editor and headless host replayed the pump recording to tick 729 with hash `8b5898914496adee`. The local check script now runs fault injection after replay. All eleven baselines passed. Seven routes detected a missing interaction. Two complete runs produced byte-identical JSONL with SHA-256 `b4adecc3d754b643a901e159d755a7dfc23ad83dcff5eff33d092b2fe1c5f8d1`. The session tests also exercise route-specific mutations such as swapping waypoints and reducing the maximum slope.
- All 1,000 drops could be picked back up. Eight used fallback placement. Four 300,000-tick sluice runs recorded a maximum floor penetration of 0.010028 m.
- The five volume sliders preview gain on a simulated device. Focus loss can mute the preview independently of pausing. These tests do not measure physical speaker output or underruns.
- On Linux, `GOD3_TEST_PIPEWIRE=1 go test -v -count=1 ./cmd/game -run '^TestPulseServerRestart$'` ran a private PipeWire server. The monitor recovered the Vorbis stereo signal 595 ms after the interruption, with 440 Hz on the left and 660 Hz on the right. One device loss and one failed start occurred during the restart. Stream starvation count stayed at zero.
- The [asset inventory](../assets/LICENCES.json) lists game content relative to `assets/`. Font paths refer to the linked Trogon text module. The inventory test checks every non-Go asset, including sidecars, and verifies the embedded font digests. The engine carries the SIL Open Font License in `assets/fonts/OFL.txt`. The original asset list records provenance without selecting a project licence.

## M4 rooms and editor

```sh
GOD3_GOLDEN_BACKENDS=vulkan GOD3_GOLDEN_REQUIRE=1 go test -v -count=1 ./cmd/headless \
  -run '^TestGolden(Skinned|StoreDrawBudget|StoreMeshletCulling|StoreFocus|MapBudget)$'
```

The Keeper checks passed in software and Vulkan. The 5,000-script gallery test recorded 1.12 ms p99. The store rendered 273 steady draws per frame in aisle 6 and 258 in the vestibule. The map room used 226,691,988 bytes at a 1 GiB budget. At 256 MiB it dropped one mip and used 193,137,556 bytes. Neither run rejected an allocation. The two captured images matched pixel for pixel.

Use an isolated Linux display with a window manager. Set `platform` to `wayland` or `x11`. For the editor on XWayland, unset `WAYLAND_DISPLAY` in the child shell and keep `DISPLAY` set.

```sh
platform=wayland
GOD3_TEST_BOOK=$platform GOD3_TEST_PLATFORM=$platform go test -tags dev -v -count=1 ./cmd/game \
  -run '^Test(BookWindow|PlatformMenu)$'
GOD3_TEST_VIEWPORT=1 GOD3_TEST_PLAY_WINDOW=1 GOD3_TEST_SCROLL=1 GOD3_TEST_DRAG=1 \
  go test -v -count=1 ./cmd/editor -run '^Test(MissionViewportWindow|PlayStartWindow|EditorScrollWindow|EditorDragWindow)$'
GOD3_TEST_PLAY_WINDOW=1 GOD3_TEST_PLAY_BUTTON=1 go test -v -count=1 ./cmd/editor -run '^TestPlayStartWindow$'
```

On native Wayland the game stalled before the menu and before the first book interaction. The game now shares the editor's default for GoGPU's Wayland frame callback and keeps swapchain VSync. Both the menu and the three-page book test passed on Wayland and XWayland after the fix. An explicit callback setting remains untouched.

### Editor at 1440 × 900

F5 and the Play button were measured separately from input to the first running image with six documents open. The agent workspace selected an entity using the ID buffer and committed one gizmo drag. The hierarchy test expanded 9,280 rows to 10,100 in a temporary scene. The drag test moved 1,000 of 9,151 rows. Both motion tests used VSync and 600 samples after 60 warmup frames.

| Display | F5 | Play button | Scroll p99 | Drag p99 | Mean process bytes per scroll frame |
| --- | ---: | ---: | ---: | ---: | ---: |
| Wayland | 81.54 ms | 79.19 ms | 52.50 ms | 52.59 ms | 163,242 |
| XWayland | 77.66 ms | 80.54 ms | 17.12 ms | 17.61 ms | 155,741 |

Both scroll samples exceeded the 16.6 ms goal. The test checks that scrolling actually advances and reports timing separately. Average whole-process allocation does not bound peak allocation.

## Module split verification

After the [SDK split](https://github.com/TrogonEngine/trogon/blob/41a2f512ee004ce67111283ad7300fd86cc70edb/docs/modules.md), the previous Waterworks build (`c535a6c`) and the modular build each recorded all eleven scenarios. The game, editor and headless executables of the other build played each recording. All 66 replays matched. Both builds used their own pinned dependencies with `GOWORK=off`.

The modular playtest command produced the same SHA-256 for the fault report as the run above. The game supplies the scenario parser and simulation. The [shared runner](https://github.com/TrogonEngine/playtest) handles file selection, evidence and execution.

| Route | Ticks | Final state hash |
| --- | ---: | --- |
| decoys | 2677 | `91679fdcbe6ac48b` |
| drop | 669 | `b12d74fd2e994336` |
| fuse | 993 | `1bc408f394ade533` |
| gallery | 1723 | `c5d7ba936a4a6287` |
| limits | 1228 | `46326ae10731e431` |
| maps | 3284 | `fa7f7c38cd2a671f` |
| patrol | 6605 | `3791280f652504a8` |
| ramps | 896 | `0289ad4ba5890449` |
| slice | 729 | `8b5898914496adee` |
| stairs | 1359 | `14e1f7ada48e6348` |
| store | 1727 | `6482401fad515770` |

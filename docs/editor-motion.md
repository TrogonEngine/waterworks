# Editor hierarchy and presentation

Use an isolated desktop. The tests open the real Studio window and edit a disposable copy of the room files. The scrolling fixture expands the first five rooms to 10,100 rows using clipboard commands. The drag fixture selects 1,000 bottles, commits their transforms as one batch, then checks that undo restores the original scene bytes.

```sh
export GOWORK=off CGO_ENABLED=0
go test -count=1 -v ./cmd/editor -run '^Test(HierarchyScrollMatchesFullPaint|LevelHierarchyScrollBudget)$'
GOD3_TEST_SCROLL=1 GOD3_TEST_DRAG=1 go test -count=1 -v ./cmd/editor -run '^TestEditor(Scroll|Drag)Window$'
GOD3_TEST_SCROLL=1 GOD3_TEST_UNCAPPED=1 go test -count=1 -v ./cmd/editor -run '^TestEditorScrollWindow$'
GOD3_TEST_SCROLL=1 GOD3_TEST_FRAME_ALLOC=1 go test -count=1 -v ./cmd/editor -run '^TestEditorScrollWindow$'
```

The hierarchy reuses the visible rows and rebuilds the labels, icons, visibility and selection marks entering the window. A jump of at least a page repaints the overlay. [The regression test](../cmd/editor/hierarchy_test.go) compares the cached page with a new packet and every pixel with a full repaint after forward and reverse movement.

[Render #12](https://github.com/TrogonEngine/render/pull/12) packs narrow overlay updates before the GPU upload. For a 237 × 640 strip on a 1440 × 900 window, the staging pitch falls from 5,888 to 1,024 bytes. The GPU upload reserves 655,360 bytes instead of 3,768,320. The render thread reuses the packing buffer.

## Linux, 13 December 2026

NVIDIA GeForce RTX 3070 Ti, driver 620.85.02, Vulkan, virtual KWin Wayland at 60 Hz, 1440 × 900 window. Each timing run sampled 600 consecutive image intervals after 60 warmup frames. The scroll fixture started with 9,506 rows.

| Interaction | VSync | Median | p99 | Mean process allocation per frame |
| --- | --- | ---: | ---: | ---: |
| Scroll before changes, d87eabb | On | 16.93 ms | 27.01 ms | 66,683 B |
| Scroll after changes, first run | On | 17.04 ms | 27.17 ms | 64,698 B |
| Scroll after changes, repeat | On | 16.91 ms | 26.96 ms | 64,688 B |
| Scroll after changes | Off | 6.06 ms | 6.76 ms | 64,129 B |
| Drag after changes | On | 16.74 ms | 27.30 ms | 127,191 B |

A separate instrumented run peaked at 110,312 Go bytes in a scrolling interval, below the 1 MiB allocation target. It includes all goroutines. Reading memory statistics can perturb timing, so exclude that run from frame-time comparisons. GPU staging memory is measured separately.

The VSync measurements still exceed the 16.6 ms p99 goal. In the repeat the mean was 16.67 ms and the p99 between acquisitions was 26.74 ms. The uncapped result isolates part of the presentation cost. These measurements do not establish a frame-rate gain or physical display latency.

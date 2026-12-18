# Replay Waterworks scenarios

From the repository root, run the suite, select a [scenario](../../testdata/scenarios/refgame/) by filename stem or vary its inputs.

```sh
export CGO_ENABLED=0
go run ./cmd/playtest
go run ./cmd/playtest -scenario slice
go run ./cmd/playtest -scenario slice -seeds 1-8,42 -farm 4
go run ./cmd/playtest -scenario maps -check-faults
```

Rebuild after saving level changes. Use the editor to test unsaved scenes.

## Compare two versions of a route

From the Waterworks module in the consumer workspace, run the following command.

```sh
GOWORK=auto CGO_ENABLED=0 go run -buildvcs=false ./cmd/playtest -scenario slice -compare testdata/lab/slice-without-fuse.json
```

The baseline must pass. Both files must use the same scenario name and seed. The command reports a completed comparison even when the alternative misses its objective. Read `variant.failure` to determine the gameplay result. The report includes content and scenario digests, state hashes and up to seven input pairs around the first difference. Each trace is bounded at 65,536 ticks. An interrupted or truncated trace marks the evidence incomplete and omits the control.

For this example tick 529 changes `input.interact` and `hall.carrying` from true to false. The pump check fails 200 ticks later. The command returns to the last checkpoint before the first difference, checks every recorded tick against the variant and tries replacing just the changed tick's input. The control must recover the pump check and match the passing simulation through the end. In the editor, run the passing route first to make its observed fields available when reviewing a failure.

## Read the results

Each line of stdout is a JSON record. Match `scenario_hash` to compare identical inputs, then check `seed`, `tick` and the simulation `hash`. On failure, inspect `step`, `action`, `previous_actions` and `failure`. Step numbers start at one. Zero means the simulation never started.

- `-seeds` takes up to 1,024 seeds for one scenario. Results follow input order. `-farm` limits workers and defaults to one per CPU.
- Run `-check-faults` separately. After a passing baseline it replaces one interaction with a tick of waiting in memory. A `fault.status` of `detected` means the expected predicate failed first. Check `fault.predicate` against `fault.expected` for unexpected failures.
- A failed run or a fault check with no applicable cases exits nonzero. To include controller and patrol faults, run `CGO_ENABLED=0 go test -count=1 ./game/session -run '^TestEveryScenarioMutationFails$'`.

## Report and reproduce a failure

`-report` writes the first failed case to a file. `-fault` applies the scenario's authored fault to the run itself, which fails on purpose. Use it to rehearse the report.

```sh
go run ./cmd/playtest -scenario slice -fault -report failure.json
go run ./cmd/playtest -reproduce failure.json
```

The report holds the game revision, the Trogon module pins, the Go version, the backend, the case and the command to replay it. It holds no paths outside the repository. Check out `build.revision` in a second clone, copy the file there and run `command`.

`-reproduce` replays the same scenario, seed and fault. It prints `reproduced` and exits zero only if the input digest, step, tick, state hash, action, predicate and failure text all match. Each mismatch is listed in `differences`. A different revision or module pin is listed in `build_differences` and leaves the result to the comparison.

The nightly run prints this report to its log when a route fails.

## Trace the gallery gate

Run `CGO_ENABLED=0 go run ./cmd/playtest -patrol-door` on its own. This scripted
[regression](../../game/session/patrol_door_test.go) sends the tender through
the gallery, cuts pump power during the approach, then restores power after
600 ticks. It restores the open approach and repeats both legs, checking the
simulation hash at every tick and comparing the two route changes.

Read `close` and `reopen` in the JSON record. Each identifies the region,
residency, grid revision, affected cell on the shared half-metre grid,
when the door changed, when the old route was
discarded and when its replacement joined. A pending path job can delay
invalidation. The closed route must end on the hub side at X=0. The open
route must pass through X=-1 to the goal. `min_closed_x` is measured in
world metres while the gate is impassable. Crossing the threshold or
diverging on replay exits nonzero with the last tick and a failure message.

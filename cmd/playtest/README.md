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

## Read the results

Each line of stdout is a JSON record. Match `scenario_hash` to compare identical inputs, then check `seed`, `tick` and the simulation `hash`. On failure, inspect `step`, `action`, `previous_actions` and `failure`. Step numbers start at one. Zero means the simulation never started.

- `-seeds` takes up to 1,024 seeds for one scenario. Results follow input order. `-farm` limits workers and defaults to one per CPU.
- Run `-check-faults` separately. After a passing baseline it replaces one interaction with a tick of waiting in memory. A `fault.status` of `detected` means the expected predicate failed first. Check `fault.predicate` against `fault.expected` for unexpected failures.
- A failed run or a fault check with no applicable cases exits nonzero. To include controller and patrol faults, run `CGO_ENABLED=0 go test -count=1 ./game/session -run '^TestEveryScenarioMutationFails$'`.

## Trace the gallery gate

Run `CGO_ENABLED=0 go run ./cmd/playtest -patrol-door` on its own. This scripted
[regression](../../game/session/patrol_door_test.go) sends the tender through
the gallery, cuts pump power during the approach, then restores power after
600 ticks. It restores the open approach and repeats both legs, checking the
simulation hash at every tick and comparing the two route changes.

Read `close` and `reopen` in the JSON record. Each identifies the affected cell
on the shared half-metre grid, when the door changed, when the old route was
discarded and when its replacement joined. A pending path job can delay
invalidation. The closed route must end on the hub side at X=0. The open
route must pass through X=-1 to the goal. `min_closed_x` is measured in
world metres while the gate is impassable. Crossing the threshold or
diverging on replay exits nonzero with the last tick and a failure message.

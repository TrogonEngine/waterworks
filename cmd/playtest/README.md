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

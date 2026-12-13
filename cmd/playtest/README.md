# Replay Waterworks scenarios

Run these commands from the Waterworks module root.

```sh
CGO_ENABLED=0 go run ./cmd/playtest
CGO_ENABLED=0 go run ./cmd/playtest -scenario slice
```

The command reads `testdata/scenarios/refgame/*.json` and opens a fresh
simulation for each scenario. Use the filename without its extension to select
one. The CLI uses the levels compiled into the executable. Rebuild to include
saved level changes. The editor can also test unsaved changes.

Standard output contains one JSON object per line, in filename order.
A failed case still produces a record. When a simulation step fails,
`previous_actions` lists up to three preceding actions and their ending ticks.
The suite continues with the next case and exits unsuccessfully if any case failed. Diagnostics go to stderr.

- `scenario_hash` is the SHA-256 of the exact validated scenario bytes. It
  includes whitespace. To compare two edits, check that this field is present
  and equal for each matching `name`.
- `hash` is the simulation state hash at `tick`, using `seed`. A difference
  can be intentional. Review the relevant pass or failure condition.
- `step` counts from one. It identifies the last attempted `action`. A step
  of zero means the simulation never started.
- `failure` gives the reason a case failed. A failed gameplay condition also
  identifies its `predicate`. A malformed file or a blocked approach can
  fail before any predicate is checked.

The runner executes the recorded route, including checkpoint verification.
Each case checks a particular sequence of inputs. Passing the corpus does
not cover every possible route.

## Verify that a missed interaction breaks the route

```sh
CGO_ENABLED=0 go run ./cmd/playtest --check-faults
CGO_ENABLED=0 go run ./cmd/playtest --check-faults --scenario maps
```

The first run must pass. For a scenario with a `skip-interaction` mutation,
a second simulation starts from the same seed and level. It replaces the
selected interaction with one tick of waiting on a private copy of the
inputs. Both runs share the same parsed source and `scenario_hash`. The
command never writes the edited route back to the project.

The original result remains at the top level. The optional `fault` object
reports the outcome of the second run. Its step numbers count from one,
including `mutation_step`. In scenario source files, `mutation.step` counts
from zero.

| `fault.status` | Interpretation |
| --- | --- |
| `detected` | The first failure was the exact expected gameplay predicate after the missed interaction. |
| `failed` | The altered route passed, stopped for another reason, or failed a different predicate. |
| `skipped` | The baseline failed, the route has no fault, or its hook runs only in session tests. |

The command exits unsuccessfully for any baseline failure, any failed
fault check, or a selection with no applicable checks. The current suite
has seven input faults. Controller and patrol hooks on the other four
routes run in `go test -count=1 ./game/session -run '^TestEveryScenarioMutationFails$'`.

### Reading the reference routes

These measurements use the checked-in Waterworks scenes and seed 42. A
changed scene can move the failure to an earlier step. Compare `fault.expected`
with `fault.predicate` and inspect the actual `fault.tick` and `fault.hash`.

| Route | Last successful baseline tick | Missed interaction | First failed check | Failure tick |
| --- | ---: | ---: | --- | ---: |
| Gallery | 1723 | 58 | 62 · `gallery` | 1723 |
| Store | 1727 | 48 | 49 · `analysed` | 1727 |
| Maps | 3284 | 83 | 84 · `valves-solved` | 3032 |

For example, Maps normally reaches the depot. Omitting the interaction at
step 83 breaks the valve check before the walk to the depot begins.

## Run one scenario over many seeds

```sh
CGO_ENABLED=0 go run ./cmd/playtest -scenario slice -seeds 1-64
CGO_ENABLED=0 go run ./cmd/playtest -scenario slice -seeds 1-8,42 -farm 4
```

`-seeds` replays one `-scenario` once per seed, with the scenario's own
`seed` replaced. It takes seeds and inclusive ranges separated by commas,
at most 1024 in all. The runs are spread over worker processes, one world
each: `-farm N` caps them at N, and the default is one per CPU. Each
worker is this command started again with `-farm-worker`. That flag is
internal: the worker loads the level once, then reads jobs from stdin and
writes one result line per job to stdout.

Standard output has one record per seed, in the order given, with the
fields described above. A worker that dies fails only the seed it was
running: that record has `"crashed": true` and a `failure` with the exit
status. A new worker takes the remaining seeds. `-seeds` cannot be
combined with `-check-faults`, and the command exits unsuccessfully if
any seed failed.

The agent host serves the same farm as `sim.farm`. Run
`go run -tags agentapi ./cmd/headless -backend null -agent-socket … -token-file … -farm N`
to cap its worker processes at N; the default is one per CPU. The host
keeps its workers between calls and ends an idle one after 30 seconds.
Each seed is charged the scenario's ticks against the session's tick
quota, measured once by running the scenario in the host.

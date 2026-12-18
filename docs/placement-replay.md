# Replay a blocked fuse drop

Run the [Waterworks placement regression](../game/session/drop_test.go) from the repository root. Set `WATERWORKS_DROP_SEED` to the decimal seed in a failing sweep. The default is 38.

```sh
export GOWORK=auto GOFLAGS=-buildvcs=false CGO_ENABLED=0
WATERWORKS_DROP_SEED=38 go test -count=1 -v ./game/session -run '^TestReplayDropSeed$'
go test -count=1 -v ./game/session -run '^Test(DropAnywhere|DropTracePreservesReplay|DropOrder)$'
```

The first command walks the [slice scenario](../testdata/scenarios/refgame/slice.json) through pickup, saves a checkpoint in the pump hall, restores it and plays only the selected seed. The seed controls the destination and facing. It leaves the scenario seed unchanged.

For seed 38, the horizontal sweep hits `27ceab8c-8baf-5807-82f1-26d5d82d1e25` near `[-1.012, -3.534, -24.4]`. The requested spot fails at tick 696. The fuse lands at `[-1.5, -4.34, -24.9]` and can be picked up. An expected rejection followed by a safe recovery passes the test.

The second command checks seeds 0 through 999. Each fallback runs again in a fresh session. The comparison includes first contact, failure tick, fallback position, room and both state hashes. The short suite checks seeds 0 through 11 plus the blocked case. A separate test compares traced and ordinary input frames for seeds 0, 38 and 271.

[Drop tracing](../game/session/drop.go) records the initial support on success. Physics discards rejected hits, so the observer repeats the horizontal and downward sphere casts on rejection and reports the first contact it can observe. An empty contact stage means neither probe found a surface, as in seed 271. Only the original placement query and game rules choose the final spot.

`TestDropOrder` compares seed 38 alone, in a full ascending sweep, after seeds 37 and 39, and in a full descending sweep. Each order starts in a fresh session. The comparison includes the complete contact, placement and post-pickup hash.

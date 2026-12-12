# The missing fuse

The player picks up a fuse in the sluice room and carries it to the pumps. On a good run the pumps start at tick 729. Where would you look if they stayed silent?

From the root of The Waterworks, run this with Bash and Go 1.27.1 on Linux. The demo runs locally and needs no display or GPU.

```sh
bash examples/pumps/demo.sh
```

The game records the [route](../../testdata/scenarios/refgame/slice.json). The editor and a headless build each replay the same inputs and verify the simulation state after every tick. Both finish at tick 729.

The script then builds a copy with one change to the [pickup logic](../../game/session/hall.go). The fuse leaves the room, but the game never marks it as carried. The script uses a temporary build overlay and leaves the source files alone.

```text
headless: replay diverged at tick 529: got 5efc4892cef697a1, want ee299738b9d7b930
```

That error is the expected result. The demo succeeds only when both original replays pass and the changed build reports its first mismatch at tick 529.

## What the replay tells you

The first changed tick tells you where to start investigating. Here it points to the pickup, 200 simulation steps before the player uses the socket. The hashes alone cannot tell you which line of code changed.

[Trogon](https://github.com/TrogonEngine/trogon) checks whether the recording and the build are comparable. [The Waterworks](../../game/session/replay.go) records player actions and checks its own simulation state. Graphics and sound need separate checks.

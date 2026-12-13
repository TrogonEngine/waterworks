# The missing fuse

Find the first changed tick in a [recorded route](../../testdata/scenarios/refgame/slice.json). Run from the Waterworks root on Linux with Go 1.27.1. No display or GPU is required.

```sh
bash examples/pumps/demo.sh
```

The editor and headless replays must both reach the pumps at tick **729**. The script then breaks the [fuse pickup](../../game/session/hall.go) in a temporary build without editing source files.

The demo passes if that build first diverges at tick **529**, when the fuse disappears without entering the player’s inventory.

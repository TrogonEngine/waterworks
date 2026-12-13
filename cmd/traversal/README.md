# Check step heights

Find heights that let the player climb the stairs while blocking both approaches to the ledge. From the Waterworks root, run the full sweep or inspect the boundary.

```sh
CGO_ENABLED=0 go run ./cmd/traversal
CGO_ENABLED=0 go run ./cmd/traversal -min 38 -max 39 -details
```

The default sweep tests 20–55 cm twice in opposite orders. Use whole centimeters from 0 to 100 inclusive. Rebuild after saving scene changes.

Read `passing_ranges` in the JSON report. An empty list means no height met all three goals, even if the command succeeded. Errors or inconsistent repeats exit nonzero.

The reference scene passes at 29–38 cm. At 39 cm the player clears the ledge from the side. Use `-details` to compare observed rises, ticks and state hashes.

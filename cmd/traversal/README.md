# Check a movement change before accepting it

A request such as “Make the steps easier to climb” can also open a shortcut.
This headless check measures both effects with the real character controller
in The Waterworks. The test player approaches a 30 cm staircase and a 45 cm
ledge. One approach to the ledge grazes the neighboring stair.

## Run the check

Use the local workspace containing both Trogon and Waterworks. From the
Waterworks root, run any of the following commands.

```sh
# Check every whole centimeter from 20 through 55.
CGO_ENABLED=0 go run ./cmd/traversal

# Inspect the exact outcomes and terminal hashes near a boundary.
CGO_ENABLED=0 go run ./cmd/traversal -min 38 -max 39 -details

# Reproduce one proposed value.
CGO_ENABLED=0 go run ./cmd/traversal -min 39 -max 39 -details
```

The command takes integer centimeters in the inclusive interval 0 through 100.
It uses the levels compiled into the binary. To test saved edits, rebuild
against the edited files. For unsaved changes, the editor can pass its own
scene bundle to `traversal.RunLevel`.

## Reading the evidence

The command writes one JSON object to stdout. A successful exit means the
measurement completed. An empty `passing_ranges` array means **no tested value
met every goal**. Errors or inconsistent repeats produce a nonzero exit and
no completed report.

- `level_hash`, `seed`, `min_cm` and `max_cm` identify the tested content and inputs.
- `passing_ranges` lists inclusive intervals where every route met its goal.
- Each entry in `routes` names a goal and lists the intervals where it held.
  `stairs` must permit a climb. `ledge_front` and `ledge_side` must stop the player.
- With `-details`, each sample includes the value in centimeters, ticks,
  final state hash, observed action, peak rise and final Z coordinate in meters.
  Incomplete and inconclusive observations never satisfy a goal.

The reference layout currently passes at 29–38 cm. At 39 cm the side
approach clears the ledge while the straight approach still stops.
The check exercises three specific approaches with a fixed input policy.
It cannot rule out shortcuts on untested paths.

### Example agent task

> Evaluate a proposed step height of 39 cm. Run the check at 38 and 39 with
> details. Name the first route whose behavior changes and report its measured
> rise for each value. Recommend a tested value that keeps the stairs usable
> and both ledge routes closed. Leave the scene untouched.

Each route starts with regular movement inputs from a fresh level. A checkpoint
captures the state just before the obstacle. For every height the probe restores
that checkpoint, changes only the controller setting, then runs forward for
up to 300 ticks. A second pass runs the values in reverse order. The checker
compares every tick hash, the stopping tick and the terminal observation.
The report counts both passes. The default run measures 216 trials.

# Linux playtest builds

Use a clean Waterworks checkout, Git, Bash, GNU coreutils and the exact Go toolchain in `go.mod` on Linux amd64. Run from the repository root. Choose a trusted local directory outside the checkout.

```sh
store="$HOME/.local/share/waterworks-playtests"
id=$(bash deploy/playtest.sh stage "$store") || exit 1
echo "$id"
bash deploy/playtest.sh verify "$store" "$id"
bash deploy/playtest.sh use "$store" "$id"
"$store/current/waterworks" -version
"$store/current/waterworks"
```

Staging builds a clean clone of HEAD with the workspace disabled, read-only modules, trimmed paths, no cgo and no development tags. It checks the revision, runs the scenario suite with fault injection and tests the route-specific mutations. The directory contains the executable, `build.json`, `playtests.jsonl` and `SHA256SUMS`. Keep the printed package ID with your playtest notes.

## Which version did I run?

| Identifier | What it tells you |
| --- | --- |
| Menu | First 12 characters of the Waterworks commit. Development runs can show `dev`, `+dirty` or `+local`. |
| `build.json` or `-version` | Full game commit, toolchain, target, linked SDK and module versions. A replaced module names the actual fork and version. Local paths are omitted. |
| First line of `SHA256SUMS` | SHA-256 of the actual executable. |
| Package ID | SHA-256 of the checksum list, including the report and scenario results. |

Waterworks and the Trogon SDK advance independently. A merge to a component does not upgrade a game. Test the component, update the SDK pins, then update and test the game's pins including any fork replacements. Before 1.0 use commits and Go pseudo-versions. Leave scene and save formats under the project's existing pre-release policy. For the first stable release, tag each published module independently with SemVer and record the tested combination in the game release notes. A game content change alone needs no SDK release.

## Promote and roll back

`stage` leaves the selected package alone. `use` verifies the files before switching the `current` symlink atomically. Running processes keep their existing executable. To roll back, run `use` with a previously recorded ID and restart the client. This does not restore saves or preferences. Keep separate test profiles or back them up before testing incompatible changes.

The checksum detects corruption when the expected ID comes from a trusted source. It cannot authenticate a publisher. These are local playtests. Public distribution still needs licensing, signing and release approval. Promote the verified bytes and their original ID when a distribution channel is ready.

## Continuous checks

The public GitHub workflow uses a standard Linux runner with read-only repository access. Pushes to main and pull requests run the project checks and `bash deploy/test-playtest.sh`. The packaging test builds twice in distinct paths, stages a second revision, rolls back and rejects damage. Main, manual runs and the nightly job at 05:17 UTC run the full 1,000-seed drop and sluice tests. The nightly job runs only the simulation checks. Inspect the run log for the SHA, failing test, seed and tick where available. No package is published or retained by Actions.

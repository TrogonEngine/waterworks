#!/usr/bin/env bash
# Show the first tick that differs after a single gameplay change.
set -euo pipefail
cd "$(dirname "$0")/../.."
export CGO_ENABLED=0 GOWORK=off
# Keep the overlay path safe to interpolate in JSON, even in a checkout
# whose name contains quotes or spaces.
tmp=$(mktemp -d /tmp/trogon-pumps.XXXXXXXX)
trap 'rm -rf -- "$tmp"' EXIT

# Make a stale route fail the demo even if the two builds agree.
verify_route() {
  local output
  output=$("$@")
  printf '%s\n' "$output"
  if [[ "$output" != *" ticks=729 hash="* ]]; then
    echo "Expected a completed 729-tick route." >&2
    exit 1
  fi
}

echo "Record a route through The Waterworks. The pumps start at tick 729."
verify_route go run -mod=readonly -tags dev ./cmd/game \
  -scenario=testdata/scenarios/refgame/slice.json -record="$tmp/route.replay"

echo "Verify the recording in the editor."
verify_route go run -mod=readonly -tags dev ./cmd/editor -replay="$tmp/route.replay"
echo "Verify it again with graphics disabled."
verify_route go run -mod=readonly -tags 'dev nullbackend' ./cmd/headless -replay="$tmp/route.replay"

# Override only the pickup assignment for a separate build. Leave the
# working tree, the recording and the reference simulation untouched.
echo "Break the pickup. The fuse disappears but the player never gets it."
source_file=game/session/hall.go
if [[ $(grep -c '^[[:space:]]*h\.Carrying = true$' "$source_file") != 1 ]]; then
  echo "Expected exactly one fuse pickup assignment in $source_file" >&2
  exit 1
fi
sed 's/h\.Carrying = true$/h.Carrying = false/' "$source_file" > "$tmp/hall.go"
printf '{"Replace":{"%s":"%s/hall.go"}}\n' "$source_file" "$tmp" > "$tmp/overlay.json"
go build -mod=readonly -tags 'dev nullbackend' -overlay="$tmp/overlay.json" \
  -o "$tmp/regression" ./cmd/headless

if result=$("$tmp/regression" -replay="$tmp/route.replay" 2>&1); then
  echo "The broken build unexpectedly matched the recording." >&2
  exit 1
fi
echo "$result"
if [[ "$result" != *"replay diverged at tick 529:"* ]]; then
  echo "Expected the first mismatch at the fuse pickup on tick 529." >&2
  exit 1
fi
echo "First difference at pickup, 200 ticks before the pumps should start."

#!/usr/bin/env bash
# Compare the pinned engine with a local checkout before updating go.mod.
# Never change the developer's go.work or the engine checkout.
set -euo pipefail
engine=$(cd "${1:?usage: tools/compare-engine.sh PATH_TO_TROGON}" && pwd -P)
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export CGO_ENABLED=0 GOWORK=off
if [[ $(cd "$engine" && go list -m) != github.com/trogonengine/trogon ]]; then
	echo "expected a Trogon module in $engine" >&2
	exit 1
fi
(cd "$tmp" && go work init "$OLDPWD" "$engine")
for build in pinned local; do
	if [[ $build == local ]]; then
		export GOWORK="$tmp/go.work"
	fi
	go list -m -f "$build {{.Path}} {{.Version}} {{.Dir}}" github.com/trogonengine/trogon
	for host in game editor headless; do
		tags=dev
		if [[ $host == headless ]]; then tags="dev nullbackend"; fi
		go build -mod=readonly -tags "$tags" -o "$tmp/$build-$host" "./cmd/$host"
	done
done
shopt -s nullglob
scenarios=(testdata/scenarios/refgame/*.json)
if (( ${#scenarios[@]} == 0 )); then echo "missing scenarios" >&2; exit 1; fi
for file in "${scenarios[@]}"; do
	name=$(basename "$file" .json)
	expected=
	for producer in pinned local; do
		consumer=local
		if [[ $producer == local ]]; then consumer=pinned; fi
		record="$tmp/$producer-$name.replay"
		output=$("$tmp/$producer-game" -scenario="$file" -record="$record" | tail -1)
		if [[ ! $output =~ ^[^[:space:]]+[[:space:]](ticks=[0-9]+[[:space:]]hash=[0-9a-f]{16})$ ]]; then
			echo "$name ($producer) invalid recording result $output" >&2
			exit 1
		fi
		result=${BASH_REMATCH[1]}
		if [[ -n $expected && $result != "$expected" ]]; then
			echo "$name ($producer) $result differs from $expected" >&2
			exit 1
		fi
		expected=$result
		for host in game editor headless; do
			replay=$("$tmp/$consumer-$host" -replay="$record" | tail -1)
			if [[ $replay != "replay $expected" ]]; then
				echo "$name ($consumer-$host) $replay differs from $expected" >&2
				exit 1
			fi
		done
	done
	echo "$name $expected"
done
echo "${#scenarios[@]} scenarios and $((6 * ${#scenarios[@]})) cross-version replays passed"

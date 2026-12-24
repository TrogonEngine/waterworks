#!/usr/bin/env bash
# Local checks to run before pushing. No hosted CI is required.
#
# Usage: tools/check.sh [-race] [-short] [-golden] [-part lint|build|test]
#        [-targets "os/arch ..."]
#
#   -race   also run the race detector over every package
#   -short  pass -short to go test (skips the slowest GPU tests)
#   -golden also run the golden images on Vulkan through Mesa's lavapipe,
#           with validation, on the driver pinned in tools/lavapipe.version
#   -part   run one part only; CI runs the parts on separate machines
#   -targets  the targets to cross-build; without it, all seven
#
# It runs from any directory inside the repository and exits non-zero if
# any check fails. Every check runs even after one fails.
set -u
set -o pipefail
cd "$(dirname "$0")/.." || exit 2

race=0
golden=0
short=()
part=all
# The seven targets of the CGO-free cross-build matrix (§13 M0).
targets="linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 js/wasm"
usage() {
	echo 'usage: tools/check.sh [-race] [-short] [-golden] [-part lint|build|test] [-targets "os/arch ..."]' >&2
	exit 2
}
while [ $# -gt 0 ]; do
	case $1 in
	-race) race=1 ;;
	-short) short=(-short) ;;
	-golden) golden=1 ;;
	-part)
		case ${2:-} in lint | build | test) part=$2 ;; *) usage ;; esac
		shift
		;;
	-targets)
		[ -n "${2:-}" ] || usage
		targets=$2
		shift
		;;
	*) usage ;;
	esac
	shift
done

tmp=$(mktemp -d) || exit 2
trap 'rm -rf -- "$tmp"' EXIT
fail=0
step() { echo "== $*"; }
bad() { echo "FAILED: $*"; fail=1; }
want() { [ $part = all ] || [ $part = "$1" ]; }

# The analyzer is a nested module. Resolve the same revision as the engine
# even when the developer has an unrelated checkout next to Waterworks.
build_checks() {
	local version dir module=github.com/trogonengine/trogon
	if [ -n "${TROGON_ROOT:-}" ]; then
		(cd "$TROGON_ROOT/tools/lint" && GOWORK=off go build -o "$tmp/" ./cmd/god3lint ./cmd/depcheck)
		return
	fi
	version=$(GOWORK=off go list -m -f '{{.Version}}' "$module") || return 1
	[ -n "$version" ] || return 1
	# Resolve the nested module explicitly. Asking go install for a package
	# can select the parent before proxies have indexed the tools module.
	GOWORK=off go mod download "$module/tools/lint@$version" || return 1
	dir=$(GOWORK=off go list -m -f '{{.Dir}}' "$module/tools/lint@$version") || return 1
	[ -n "$dir" ] || return 1
	(cd "$dir" && GOWORK=off go build -mod=readonly -o "$tmp/" ./cmd/god3lint ./cmd/depcheck)
}

if want lint; then
	step gofmt
	out=$(git ls-files -z -co --exclude-standard '*.go' | xargs -0 -r gofmt -l) || bad gofmt
	[ -z "$out" ] || bad "gofmt: $out"
fi

# The agent API is behind the agentapi build tag (blueprint §10); the
# vet, lint and cross-build steps run with and without it, so tagged code
# is covered too. arch_agentapi_test.go checks a release build has none of
# it.
agentapi=(-tags agentapi)

if want lint; then
	step vet
	go vet ./... || bad vet
	go vet "${agentapi[@]}" ./... || bad "vet -tags agentapi"

	step god3lint
	lint="$tmp/god3lint"
	if build_checks; then
		go vet -vettool="$lint" ./... || bad god3lint
		go vet -vettool="$lint" "${agentapi[@]}" ./... || bad "god3lint -tags agentapi"
	else
		bad "god3lint or depcheck build"
	fi
fi

if want build; then
	step cross-build
	for t in $targets; do
		CGO_ENABLED=0 GOOS=${t%/*} GOARCH=${t#*/} go build ./... || bad "build $t"
		CGO_ENABLED=0 GOOS=${t%/*} GOARCH=${t#*/} go build "${agentapi[@]}" ./... || bad "build $t -tags agentapi"
	done
fi

if want lint; then
	# go generate must not change anything: compare the working tree before
	# and after, so uncommitted edits of your own do not count as drift.
	step generate-drift
	before=$(git diff --binary; git ls-files -zo --exclude-standard | xargs -0 -r sha256sum) || bad "generate snapshot"
	go generate ./... >/dev/null || bad "go generate"
	after=$(git diff --binary; git ls-files -zo --exclude-standard | xargs -0 -r sha256sum) || bad "generate snapshot"
	if [ "$before" != "$after" ]; then
		bad "go generate changed files: commit the regenerated code"
		git status --short
	fi

	# One dependency upgrade per change (§1): the working tree's go.mod files
	# against the remote main branch, when there is one.
	step dependencies
	if git rev-parse -q --verify origin/main >/dev/null; then
		# depcheck resolves the git repository from its working directory.
		"$tmp/depcheck" -base origin/main -head "" -modfile go.mod || bad "depcheck go.mod"
	fi

	# Scene and prefab files are canonical JSON and repeat no (scene GUID,
	# entity UUID) identity (rule W1, §15). Every one in the repository is
	# checked in one run, so the duplicate check spans them all; testdata/
	# holds deliberately bad fixtures and is left out.
	step scenefmt
	mapfile -d '' scenes < <(git ls-files -z -co --exclude-standard -- '*.scene' '*.prefab' ':(exclude,glob)**/testdata/**')
	if [ ${#scenes[@]} -gt 0 ]; then
		go run ./cmd/scenefmt -check "${scenes[@]}" || bad scenefmt
	else
		echo "no scene files"
	fi

	# The asset roots (assets/, §11), read only: every source has a .meta, no
	# GUID repeats, no orphaned .meta, no paths that differ only in case or are
	# not NFC; and no such path collisions anywhere in the repository (§15.15).
	step sky-check
	for pair in "16 sky_day_small" "64 sky_day"; do
		read -r size name <<<"$pair"
		go run github.com/trogonengine/trogon/cmd/assetbake sky -check -size "$size" -out "cmd/internal/roomgi/$name.ibl" cmd/internal/roomgi/testdata/sky_day.hdr || bad "sky $name"
	done

	step assetcheck
	go run github.com/trogonengine/trogon/tools/assetcheck -git assets || bad assetcheck
fi

if want test; then
	step test-dev
	CGO_ENABLED=0 go test -count=1 -tags dev "${short[@]}" ./game/... ./cmd/game ./cmd/editor ./cmd/internal/playback || bad "test -tags dev"
	CGO_ENABLED=0 go build -tags "dev nullbackend" -o "$tmp/headless" ./cmd/headless || bad "headless dev nullbackend"

	step waterworks-replay
	recording="$tmp/slice.replay"
	CGO_ENABLED=0 go run -tags dev ./cmd/game -scenario=testdata/scenarios/refgame/slice.json -record="$recording" || bad "record slice"
	for host in game editor; do
		CGO_ENABLED=0 go run -tags dev ./cmd/"$host" -replay="$recording" || bad "$host replay"
	done
	"$tmp/headless" -replay="$recording" || bad "headless replay"

	step playtest-faults
	CGO_ENABLED=0 go run ./cmd/playtest --check-faults >"$tmp/faults.jsonl" || {
		cat "$tmp/faults.jsonl"
		bad "playtest faults"
	}

	step test
	CGO_ENABLED=0 go test -count=1 "${short[@]}" ./... || bad test

	# First argument sets CGO_ENABLED. Pass the remaining flags to go test.
	agenttests() {
		local cgo=$1
		shift
		CGO_ENABLED=$cgo go test "$@" "${agentapi[@]}" -count=1 "${short[@]}" \
			-run '^Test(Agent|PanelMatchesWorldTree)' ./cmd/internal/integration ./cmd/headless ./cmd/editor
	}
	step test-agentapi
	agenttests 0 || bad "test -tags agentapi"

	if [ $race = 1 ]; then
		step race
		CGO_ENABLED=1 go test -race -count=1 "${short[@]}" ./... || bad race
		agenttests 1 -race || bad "race -tags agentapi"
	fi

	# Golden images on the reference Vulkan driver (§6, §13 M1): lavapipe,
	# pinned by version in place of a driver container.
	if [ $golden = 1 ]; then
		step golden-lavapipe
		icd=$(ls /usr/share/vulkan/icd.d/lvp_icd.*"$(uname -m)".json 2>/dev/null | head -1)
		want=$(grep -v '^#' tools/lavapipe.version)
		have=$(VK_DRIVER_FILES=$icd vulkaninfo --summary 2>/dev/null | sed -n 's/^[[:space:]]*driverInfo[[:space:]]*= //p' | head -1)
		if [ -z "$icd" ] || [ -z "$have" ]; then
			bad "golden: no lavapipe driver (mesa-vulkan-drivers and vulkaninfo are needed)"
		elif [ "$have" != "$want" ]; then
			bad "golden: lavapipe is \"$have\", tools/lavapipe.version pins \"$want\""
		else
			export VK_DRIVER_FILES=$icd GOD3_GOLDEN_BACKENDS=vulkan GOD3_GOLDEN_REQUIRE=1 GOD3_GOLDEN_DEBUG=1
			CGO_ENABLED=0 go test -count=1 ./cmd/headless -run Golden || bad "golden on lavapipe"
			CGO_ENABLED=0 go test -count=1 "${agentapi[@]}" -run '^TestAgentReferenceRoom$/^vulkan$' ./cmd/internal/integration ||
				bad "agent reference room on lavapipe"
		fi
	fi
fi

if [ $fail = 0 ]; then echo "all checks passed"; else echo "SOME CHECKS FAILED"; fi
exit $fail

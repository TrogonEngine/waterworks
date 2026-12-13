#!/usr/bin/env bash
# Exercise real builds in two paths and simulate a subsequent game commit.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
store="$tmp/playtest store"
stage() { bash deploy/playtest.sh stage "$1"; }
use() { bash deploy/playtest.sh use "$store" "$1"; }
reject() { if "$@" >/dev/null 2>&1; then echo "unexpected success: $*" >&2; exit 1; fi; }

first=$(stage "$store")
[[ $(stage "$tmp/second") == "$first" ]]
[[ ! -e $store/current ]]
use "$first"
"$store/current/waterworks" -version | cmp - "$store/$first/build.json"

git clone -q --local . "$tmp/next"
cd "$tmp/next"
echo test > playtest-change.txt
reject stage "$store"
git add playtest-change.txt
git -c user.name=Test -c user.email=test@example.invalid commit -qm 'Exercise a different build'
next=$(stage "$store")
[[ $first != "$next" && $(readlink "$store/current") == "$first" ]]
use "$next"
[[ $(readlink "$store/current") == "$next" ]]
use "$first"
echo damaged >> "$store/$next/waterworks"
reject use "$next"
reject use ../current
[[ $(readlink "$store/current") == "$first" ]]
echo "Verified reproducibility, activation, rollback and tamper rejection: $first"

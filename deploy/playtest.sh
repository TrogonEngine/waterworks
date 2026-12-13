#!/usr/bin/env bash
# Stage or select a Linux playtest on a trusted local filesystem.
set -euo pipefail
die() { echo "playtest: $*" >&2; exit 1; }
case "${1:-}:$#" in
  stage:2|verify:3|use:3) ;;
  *) die "usage: $0 stage STORE | {verify|use} STORE PACKAGE_ID" ;;
esac
[[ -n $2 ]] || die "missing store path"
if [[ $1 == stage ]]; then mkdir -p -- "$2"; fi
store=$(realpath -e -- "$2")
[[ -d $store ]] || die "invalid store"
tmp=$(mktemp -d -- "$store/.stage.XXXXXXXX")
trap 'rm -rf -- "$tmp"' EXIT

# Hash the same three names in the same order on both paths. Never take a
# filename from a downloaded checksum list or execute a file to verify it.
checksums() { (cd "$1" && sha256sum waterworks build.json playtests.jsonl); }
digest() { sha256sum < "$1" | cut -d' ' -f1; }
verify() {
  local dir="$store/$1"
  [[ $1 =~ ^[0-9a-f]{64}$ ]] || die "invalid package ID"
  [[ -d $dir && ! -L $dir && -x $dir/waterworks ]] || die "missing package or executable"
  for file in SHA256SUMS waterworks build.json playtests.jsonl; do
    [[ -f $dir/$file && ! -L $dir/$file ]] || die "invalid package file: $file"
  done
  [[ $(digest "$dir/SHA256SUMS") == "$1" ]] || die "wrong package ID"
  checksums "$dir" | cmp -s - "$dir/SHA256SUMS" || die "checksum mismatch"
}

if [[ $1 != stage ]]; then
  verify "$3"
  if [[ $1 == use ]]; then
    [[ -L $store/current || ! -e $store/current ]] || die "current is not a link"
    ln -s -- "$3" "$tmp/current"
    mv -Tf -- "$tmp/current" "$store/current"
  fi
  exit 0
fi

root=$(cd "$(dirname "$0")/.." && pwd -P)
[[ $store/ != "$root/"* ]] || die "choose a store outside the checkout"
cd "$root"
status=$(git status --porcelain --untracked-files=normal)
[[ -z $status ]] || die "commit changes or use a clean checkout"
rev=$(git rev-parse --verify HEAD)
# Exclude ignored files, sibling workspaces and developer build flags.
git clone -q --no-checkout --local . "$tmp/src"
git -C "$tmp/src" checkout -q --detach "$rev"
cd "$tmp/src"
export GOENV=off GOWORK=off GOFLAGS='' CGO_ENABLED=0 GOEXPERIMENT=''
export GOOS=linux GOARCH=amd64 GOAMD64=v1
[[ $(go env GOHOSTOS)/$(go env GOHOSTARCH) == linux/amd64 ]] || die "requires Linux amd64"
[[ $(go env GOVERSION) == "$(awk '$1=="toolchain" {print $2}' go.mod)" ]] || die "use the Go toolchain in go.mod"
out="$tmp/package"
mkdir "$out"
go build -mod=readonly -trimpath -buildvcs=true -o "$out/waterworks" ./cmd/game
"$out/waterworks" -version > "$out/build.json"
grep -Fq "\"revision\":\"$rev\"" "$out/build.json" || die "wrong source revision"
grep -Fq '"modified":false' "$out/build.json" || die "modified build"
if grep -Fq ':"local"' "$out/build.json"; then die "local module replacement"; fi
go run -mod=readonly ./cmd/playtest --check-faults > "$out/playtests.jsonl"
go test -mod=readonly -count=1 -run '^TestEveryScenarioMutationFails$' ./game/session >&2
checksums "$out" > "$out/SHA256SUMS"
id=$(digest "$out/SHA256SUMS")
# Never repair a damaged package in place. A concurrent staging operation
# can win the rename, in which case its output must verify too.
mv -Tn -- "$out" "$store/$id"
verify "$id"
echo "$id"

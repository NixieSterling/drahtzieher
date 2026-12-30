#!/usr/bin/env bash
# Compiles the Go core for Android and writes it to app/libs/core.aar.
# Usage: build-core.sh [arm64-v8a|x86_64], by default for both
set -euo pipefail

case "${1:-}" in
    "") target=android/arm64,android/amd64 ;;
    arm64-v8a) target=android/arm64 ;;
    x86_64) target=android/amd64 ;;
    *) echo "Unknown architecture: $1" >&2; exit 1 ;;
esac

root="$(cd "$(dirname "$0")/.." && pwd)"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Android/Sdk}"
export ANDROID_NDK_HOME="$ANDROID_HOME/ndk/28.2.13676358"

if [[ ! -d "$ANDROID_NDK_HOME" ]]; then
    echo "NDK not found: $ANDROID_NDK_HOME" >&2
    exit 1
fi

tools="$root/core/build/tools"
mkdir -p "$tools" "$root/app/libs"

# The same source must give the same file on every computer, so that others can check
# a release. gomobile writes the path of the source into the library, so it always has
# to be the same.
work=/tmp/drahtzieher-core
if ! mkdir "$work"; then
    echo "Another build is running, or an old one left $work behind" >&2
    exit 1
fi
trap 'rm -rf "$work"' EXIT
tar -C "$root/core" --exclude=./build -cf - . | tar -C "$work" -xf -
cd "$work"

# The gomobile version is pinned in core/go.mod.
go build -o "$tools/" golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
export PATH="$tools:$PATH"

export GOFLAGS="${GOFLAGS:-} -buildvcs=false"

# Newer devices use 16 KB memory pages, and the libraries must be aligned to them.
gomobile bind \
    -target="$target" \
    -androidapi 29 \
    -javapkg=io.github.nixiesterling.drahtzieher.core \
    -trimpath \
    -ldflags="-s -w -buildid= -extldflags=-Wl,-z,max-page-size=16384" \
    -o "$root/app/libs/core.aar" \
    ./mobile

echo "Done: app/libs/core.aar"

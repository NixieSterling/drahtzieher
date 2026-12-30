#!/usr/bin/env bash
# Builds and signs the APKs of a release and puts them into build/release.
#
# Needs DRAHTZIEHER_RELEASE_KEYSTORE (a PKCS12 file with the alias "release") and
# DRAHTZIEHER_RELEASE_PASSWORD_FILE. Commit first, because the APKs contain the
# working copy. Afterwards, tag that commit and attach the APKs to the release.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Android/Sdk}"
apksigner="$ANDROID_HOME/build-tools/36.0.0/apksigner"
: "${DRAHTZIEHER_RELEASE_KEYSTORE:?is not set}" "${DRAHTZIEHER_RELEASE_PASSWORD_FILE:?is not set}"

if [[ -n "$(git status --porcelain)" ]]; then
    echo "There are changes that are not committed" >&2
    exit 1
fi

version="$(sed -n 's/^ *versionName = "\(.*\)"$/\1/p' app/build.gradle.kts)"
out="build/release"
rm -rf "$out"
mkdir -p "$out"

for abi in arm64-v8a x86_64; do
    scripts/build-core.sh "$abi"
    ./gradlew -Pabi="$abi" lintRelease assembleRelease
    apk="$out/drahtzieher-$version-$abi.apk"
    # Without the option, the signed APK differs from what others build in more than
    # the signature.
    "$apksigner" sign --alignment-preserved true --v4-signing-enabled false \
        --ks "$DRAHTZIEHER_RELEASE_KEYSTORE" --ks-key-alias release \
        --ks-pass "file:$DRAHTZIEHER_RELEASE_PASSWORD_FILE" \
        --out "$apk" app/build/outputs/apk/release/app-release-unsigned.apk
    "$apksigner" verify --print-certs "$apk"
    scripts/check-alignment.sh "$apk"
done
(cd "$out" && sha256sum ./*.apk)
echo "Done: $out"

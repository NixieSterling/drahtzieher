#!/usr/bin/env bash
# Checks that all native libraries in an APK are aligned to 16 KB pages.
set -euo pipefail

apk="${1:?Usage: check-alignment.sh <apk>}"
dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT
unzip -q "$apk" 'lib/*' -d "$dir"

failed=0
while IFS= read -r lib; do
    # Smallest alignment across all LOAD segments
    min=0
    for align in $(readelf -lW "$lib" | awk '$1 == "LOAD" { print $NF }'); do
        value=$((align))
        if ((min == 0 || value < min)); then min=$value; fi
    done
    if ((min >= 16384)); then
        echo "ok      ${lib#"$dir/"}"
    else
        echo "FAILED  ${lib#"$dir/"} (alignment $min)"
        failed=1
    fi
done < <(find "$dir" -name '*.so' | sort)
exit "$failed"

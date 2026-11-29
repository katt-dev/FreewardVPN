#!/usr/bin/env bash
# Fetches the Xray core the Windows app runs (the same version as the
# Android app's), checks its SHA-256 against the release's own list, and
# unpacks it into windows/xray/, which the build copies next to the app.
set -euo pipefail
VERSION=v26.9.9
HERE=$(cd "$(dirname "$0")" && pwd)
OUT="$HERE/xray"
URL="https://github.com/XTLS/Xray-core/releases/download/$VERSION/Xray-windows-64.zip"
TMP=$(mktemp -d)
curl -fsSL -o "$TMP/xray.zip" "$URL"
curl -fsSL -o "$TMP/xray.zip.dgst" "$URL.dgst"
want=$(grep -i '^SHA2-256' "$TMP/xray.zip.dgst" | head -1 | awk '{print $NF}')
got=$(sha256sum "$TMP/xray.zip" | awk '{print $1}')
[ "$want" = "$got" ] || { echo "checksum mismatch: $got != $want" >&2; exit 1; }
rm -rf "$OUT" && mkdir -p "$OUT"
unzip -q -o "$TMP/xray.zip" xray.exe geoip.dat geosite.dat LICENSE -d "$OUT"
rm -rf "$TMP"
echo "Xray $VERSION in $OUT"

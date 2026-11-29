#!/usr/bin/env bash
# Makes a smaller copy of the release APK for modern phones only (arm64), to
# send in a chat (the full one carries the VPN core for three processors).
# It keeps the same release key, so it installs over the full one and back.
# Usage: bash tool/slim_apk.sh OUT.apk   (after flutter build apk --release)
set -euo pipefail
cd "$(dirname "$0")/.."
OUT=${1:?where to write the slim APK}
BT=$(ls -d "${ANDROID_HOME:?}"/build-tools/* | tail -1)
TMP=$(mktemp -d)
python - build/app/outputs/flutter-apk/app-release.apk "$TMP/slim.apk" <<'PY'
import sys, zipfile
src, dst = zipfile.ZipFile(sys.argv[1]), zipfile.ZipFile(sys.argv[2], 'w')
for i in src.infolist():
    name = i.filename
    if name.startswith(('lib/x86_64/', 'lib/armeabi-v7a/')):
        continue
    if name.startswith('META-INF/') and name.endswith(('.SF', '.RSA', '.EC', '.DSA', 'MANIFEST.MF')):
        continue  # the old signature; the copy is signed again below
    dst.writestr(i, src.read(name))
dst.close()
PY
prop() { grep "^$1=" android/key.properties | cut -d= -f2-; }
KS=$(prop storeFile); for d in android/app android; do [ -f "$d/$KS" ] && KS="$d/$KS" && break; done
"$BT/zipalign" -f -p 4 "$TMP/slim.apk" "$TMP/aligned.apk" 2>/dev/null || "$BT/zipalign.exe" -f -p 4 "$TMP/slim.apk" "$TMP/aligned.apk"
SIGN="$BT/apksigner"; [ -f "$SIGN" ] || SIGN="$BT/apksigner.bat"
"$SIGN" sign --ks "$KS" --ks-key-alias "$(prop keyAlias)" \
  --ks-pass "pass:$(prop storePassword)" --key-pass "pass:$(prop keyPassword)" \
  --out "$OUT" "$TMP/aligned.apk"
rm -rf "$TMP"
ls -la "$OUT"

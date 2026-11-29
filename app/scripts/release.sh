#!/bin/bash
# Build a signed release APK of the Kit app.
#
# Run from the Ubuntu guest (where fold7-secrets lives). First run creates the key:
#   bash ~/code/kit-app-spike/scripts/release.sh init    # once: random password into the vault + keystore
#   bash ~/code/kit-app-spike/scripts/release.sh         # build + sign + install
#
# The password goes guest -> Termux over stdin, never on a command line or in a file.
set -euo pipefail
KS=/data/data/com.termux/files/home/.android-keys/kit-release.jks
NAME=KIT_RELEASE_KEY_PASS

if [ "${1:-}" = init ]; then
  fold7-secrets has "$NAME" && { echo "$NAME already set; not overwriting"; } || {
    grep -q "^$NAME:" ~/fold7/secrets/catalog.yaml || cat >> ~/fold7/secrets/catalog.yaml <<EOF
$NAME:
  purpose: "Password for the Kit app's release signing key ($KS, alias kit). Losing it means users must uninstall to upgrade"
  used_by: [kit-app-spike]
EOF
    openssl rand -base64 30 | tr -d '\n=+/' | fold7-secrets set "$NAME"
  }
  fold7-secrets exec "$NAME" -- bash -c 'printf "%s\n" "$KIT_RELEASE_KEY_PASS"' | tx '
    read -r P; mkdir -p ~/.android-keys; chmod 700 ~/.android-keys
    [ -f '"$KS"' ] && { echo "keystore exists"; exit 0; }
    keytool -genkeypair -keystore '"$KS"' -alias kit -keyalg RSA -keysize 3072 -validity 10000 \
      -dname "CN=Kit, O=fold7" -storepass:env P -keypass:env P >/dev/null 2>&1 && chmod 600 '"$KS"' && echo "keystore created"'
  exit 0
fi

fold7-secrets exec "$NAME" -- bash -c 'printf "%s\n" "$KIT_RELEASE_KEY_PASS"' | tx '
  read -r P; export KIT_KEYSTORE='"$KS"' KIT_KEYSTORE_PASS="$P"
  cd ~/code/kit-app-spike && ./gradlew :app:assembleRelease --no-daemon -q && ls -l app/build/outputs/apk/release/*.apk
  S=$(adb devices | awk "\$2==\"device\"{print \$1; exit}")
  [ -n "$S" ] && adb -s "$S" install -r app/build/outputs/apk/release/app-release.apk'

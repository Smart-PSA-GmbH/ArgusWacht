#!/usr/bin/env bash
# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

# Package test builds locally. No provisioning, device deployment or uploads.
set -euo pipefail
cd "$(dirname "$0")/.."
export CI=true FLUTTER_SUPPRESS_ANALYTICS=true

fail() { printf '%s\n' "$*" >&2; exit 1; }
target=${1:-all}
sign=${2:-}
case "$target" in
  all|android|ios) ;;
  *) fail 'Usage: tool/build-candidate.sh [all|android|ios] [--sign-android]' ;;
esac
[[ $# -le 2 && ( -z "$sign" || ( "$sign" = --sign-android && "$target" != ios ) ) ]] || fail 'Invalid signing option'
if [[ -n "$sign" ]]; then
  [[ -f "${ARGUSWACHT_KEYSTORE:-}" && -n "${ARGUSWACHT_KEY_ALIAS:-}" &&
     -n "${ARGUSWACHT_STORE_PASSWORD:-}" && -n "${ARGUSWACHT_KEY_PASSWORD:-}" ]] || fail 'Provide the Android upload keystore, alias and passwords'
fi
# Only jarsigner needs the secrets. Keep them out of Gradle and build subprocesses.
export -n ARGUSWACHT_STORE_PASSWORD ARGUSWACHT_KEY_PASSWORD

version=$(<../VERSION)
[[ "$version" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-rc\.[1-9][0-9]*$ ]] || fail 'Expected vMAJOR.MINOR.PATCH-rc.N in VERSION'
name=${version#v}
ios_name=${name%-rc.*}
build=${ARGUSWACHT_BUILD_NUMBER:-$(sed -n 's/^version: .*+\([0-9][0-9]*\)$/\1/p' pubspec.yaml)}
[[ "$build" =~ ^[1-9][0-9]{0,9}$ && "$build" -le 2100000000 ]] || fail 'Invalid mobile build number'

base=${ARGUSWACHT_MOBILE_OUT:-"$(cd .. && pwd)/bin/mobile-rc"}
mkdir -p "$base"
base=$(cd "$base" && pwd)
out="$base/$version"
[[ ! -e "$out" ]] || fail "Output already exists. Choose another ARGUSWACHT_MOBILE_OUT directory: $out"
stage=$(mktemp -d "$base/.mobile-XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
prefix="$stage/arguswacht-$version"
if [[ "$target" != android ]]; then
  [[ "$(uname -s)" = Darwin ]] || fail 'iOS builds require macOS and Xcode. Use the android target for Android alone.'
  if grep -Eq 'Embed ArgusPush|CRITICAL_ALERTS' ios/Runner.xcodeproj/project.pbxproj; then
    fail 'Use an unmodified iOS project without optional Apple capabilities for this standard candidate.'
  fi
fi
if [[ "$target" != ios ]]; then
  jbr='/Applications/Android Studio.app/Contents/jbr/Contents/Home'
  if [[ -z "${JAVA_HOME:-}" && -x "$jbr/bin/java" ]]; then export JAVA_HOME="$jbr"; fi
  if [[ -n "${JAVA_HOME:-}" ]]; then export PATH="$JAVA_HOME/bin:$PATH"; fi
  sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-"$HOME/Library/Android/sdk"}}
  signer=$(find "$sdk/build-tools" -type f -name apksigner | sort -V | tail -n 1)
  [[ -x "$signer" ]] || fail 'Set ANDROID_HOME to an Android SDK containing apksigner.'
fi

flutter pub get --enforce-lockfile
flutter analyze --no-pub
flutter test --no-pub
cp ../LICENSE "$stage/"
printf 'ArgusWacht %s · Build %s\n\n' "$version" "$build" > "$stage/README.txt"

if [[ "$target" != ios ]]; then
  flutter build apk --debug --no-pub --build-name="$name" --build-number="$build"
  (cd android && ./gradlew --console=plain :app:testDebugUnitTest)
  apk="$prefix-android-debug.apk"
  cp build/app/outputs/flutter-apk/app-debug.apk "$apk"
  "$signer" verify "$apk"
  printf '%s\n' 'Android APK · Debug-Signatur, nur für interne Tests mit Testdaten.' >> "$stage/README.txt"

  flutter build appbundle --release --no-pub --build-name="$name" --build-number="$build"
  bundle=build/app/outputs/bundle/release/app-release.aab
  unzip -tq "$bundle"
  entries=$(unzip -Z1 "$bundle")
  if grep -Ei '^META-INF/[^/]+\.(SF|RSA|DSA|EC)$' <<< "$entries"; then
    fail 'Unexpected existing AAB signature. Check Gradle release signing before proceeding.'
  fi
  if [[ -n "$sign" ]]; then
    signed="$prefix-android-signed.aab"
    ARGUSWACHT_STORE_PASSWORD="$ARGUSWACHT_STORE_PASSWORD" ARGUSWACHT_KEY_PASSWORD="$ARGUSWACHT_KEY_PASSWORD" \
      jarsigner -keystore "$ARGUSWACHT_KEYSTORE" -storepass:env ARGUSWACHT_STORE_PASSWORD \
        -keypass:env ARGUSWACHT_KEY_PASSWORD -signedjar "$signed" "$bundle" "$ARGUSWACHT_KEY_ALIAS"
    jarsigner -verify "$signed"
    printf '%s\n' 'Android AAB · Release mit lokalem Upload-Schlüssel signiert.' >> "$stage/README.txt"
  else
    cp "$bundle" "$prefix-android-unsigned.aab"
    printf '%s\n' 'Android AAB · Release ohne Signatur. Vor Verteilung den Upload-Schlüssel verwenden.' >> "$stage/README.txt"
  fi
fi

if [[ "$target" != android ]]; then
  flutter build ios --release --no-codesign --no-pub --build-name="$ios_name" --build-number="$build"
  flutter build ios --simulator --debug --no-pub --build-name="$ios_name" --build-number="$build"
  for platform in iphoneos iphonesimulator; do
    app="build/ios/$platform/Runner.app"
    [[ -x "$app/Runner" && ! -e "$app/embedded.mobileprovision" ]] || fail "Unexpected iOS bundle: $app"
    plist="$app/Info.plist"
    [[ "$(plutil -extract CFBundleIdentifier raw "$plist")" = de.smartpsa.arguswacht &&
       "$(plutil -extract CFBundleShortVersionString raw "$plist")" = "$ios_name" &&
       "$(plutil -extract CFBundleVersion raw "$plist")" = "$build" ]] || fail 'Unexpected iOS bundle identity or version'
    kind=device-unsigned
    if [[ "$platform" = iphonesimulator ]]; then kind=simulator-debug; fi
    ditto -c -k --norsrc --keepParent "$app" "$prefix-ios-$kind.zip"
    unzip -tq "$prefix-ios-$kind.zip"
  done
  cat >> "$stage/README.txt" <<INFO
iOS $ios_name · Gerät als unsignierte Release-App zur Prüfung, separates Debug-Paket für den Simulator.
Keine installierbare IPA. Vor Verteilung in Xcode ein signiertes Archiv mit passenden Profilen erstellen.
Empfang auf iOS nur im Vordergrund. Local Push und Critical Alerts sind in diesen Builds deaktiviert.
INFO
fi

(
  cd "$stage"
  shasum -a 256 LICENSE README.txt arguswacht-* > SHA256SUMS
  shasum -a 256 -c SHA256SUMS
)
mv "$stage" "$out"
printf 'Mobile candidates: %s\n' "$out"

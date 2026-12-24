#!/bin/sh
# Builds PasskeyAutoFill.appex, the macOS AutoFill / Credential Provider
# extension of the passkeys feature. mygo.json embeds the bundle through
# macos.extensions; this script must run before `mygo build` on macOS.
#
# It only needs the Command Line Tools (swiftc, lipo, xcrun, codesign), not
# Xcode: the extension is compiled from the Swift package sources with an
# explicit NSExtensionMain entry point.
#
# Environment:
#   MACOS_SIGNING_IDENTITY  codesign identity; auto-detects "Vanguard Self-Signed"
#                           when present in the keychain, else ad hoc ("-").
#   MACOS_SIGNING_KEYCHAIN  optional keychain path passed to codesign/security.

set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
SRC="$ROOT/internal/passkey/autofill/macos"
OUT="$ROOT/build/PasskeyAutoFill.appex"
DEFAULT_IDENTITY="Vanguard Self-Signed"

if [ -n "${MACOS_SIGNING_IDENTITY:-}" ]; then
	IDENTITY=$MACOS_SIGNING_IDENTITY
elif [ -n "${MACOS_SIGNING_KEYCHAIN:-}" ] && security find-identity -v -p codesigning "$MACOS_SIGNING_KEYCHAIN" 2>/dev/null | grep -Fq "\"$DEFAULT_IDENTITY\""; then
	IDENTITY=$DEFAULT_IDENTITY
elif security find-identity -v -p codesigning 2>/dev/null | grep -Fq "\"$DEFAULT_IDENTITY\""; then
	IDENTITY=$DEFAULT_IDENTITY
else
	IDENTITY=-
fi

VERSION=$(sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$ROOT/mygo.json" | head -n 1)
: "${VERSION:?could not read version from mygo.json}"

SDK=$(xcrun --show-sdk-path)
if [ -z "$SDK" ]; then
	echo "build-autofill-extension: xcrun could not find the macOS SDK" >&2
	exit 1
fi

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# A universal binary: mygo build -platform darwin/arm64,darwin/amd64 embeds the
# same appex in both apps.
for arch in arm64 x86_64; do
	swiftc -O -whole-module-optimization \
		-module-name PasskeyAutoFill \
		-target "$arch-apple-macos14.0" \
		-sdk "$SDK" \
		"$SRC"/Sources/PasskeyAutoFill/*.swift \
		"$SRC"/Entry/main.swift \
		-o "$TMP/PasskeyAutoFill-$arch"
done
lipo -create "$TMP/PasskeyAutoFill-arm64" "$TMP/PasskeyAutoFill-x86_64" \
	-output "$TMP/PasskeyAutoFill"

rm -rf "$OUT"
mkdir -p "$OUT/Contents/MacOS" "$OUT/Contents/Resources"
cp "$TMP/PasskeyAutoFill" "$OUT/Contents/MacOS/PasskeyAutoFill"
sed "s/__VERSION__/$VERSION/g" "$SRC/Info.plist" > "$OUT/Contents/Info.plist"

set -- --force --sign "$IDENTITY" --entitlements "$SRC/PasskeyAutoFill.entitlements"
if [ -n "${MACOS_SIGNING_KEYCHAIN:-}" ] && [ "$IDENTITY" != "-" ]; then
	set -- "$@" --keychain "$MACOS_SIGNING_KEYCHAIN"
fi
case "$IDENTITY" in
-) ;;
"Developer ID Application:"*)
	set -- "$@" --options runtime --timestamp
	;;
*)
	set -- "$@" --timestamp=none
	;;
esac
codesign "$@" "$OUT"

echo "built $OUT ($(lipo -info "$OUT/Contents/MacOS/PasskeyAutoFill" | sed 's/.*: //'), $VERSION, signed $IDENTITY)"

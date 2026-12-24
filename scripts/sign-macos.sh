#!/bin/sh
# Signs a macOS vanguard.app bundle inside-out so nested dylibs and the
# PasskeyAutoFill.appex extension keep their own entitlements while sharing a
# stable signing identity across builds.
#
# Invoked automatically by `mygo build` via mygo.json (macos.signCommand).
#
# Environment:
#   MACOS_SIGNING_IDENTITY  codesign identity name or SHA-1 hash; if unset,
#                           auto-detects "Vanguard Self-Signed" when present in
#                           the keychain and otherwise falls back to ad-hoc "-".
#   MACOS_SIGNING_KEYCHAIN  optional keychain path passed to codesign/security.

set -eu

if [ "$(uname -s)" != "Darwin" ]; then
	exit 0
fi

APP=${1:?usage: sign-macos.sh /path/to/vanguard.app}
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
DEFAULT_IDENTITY="Vanguard Self-Signed"
APPEX_ENTITLEMENTS="$ROOT/internal/passkey/autofill/macos/PasskeyAutoFill.entitlements"

resolve_identity() {
	if [ -n "${MACOS_SIGNING_IDENTITY:-}" ]; then
		printf '%s' "$MACOS_SIGNING_IDENTITY"
		return
	fi
	if [ -n "${MACOS_SIGNING_KEYCHAIN:-}" ]; then
		if security find-identity -v -p codesigning "$MACOS_SIGNING_KEYCHAIN" 2>/dev/null | grep -Fq "\"$DEFAULT_IDENTITY\""; then
			printf '%s' "$DEFAULT_IDENTITY"
			return
		fi
	elif security find-identity -v -p codesigning 2>/dev/null | grep -Fq "\"$DEFAULT_IDENTITY\""; then
		printf '%s' "$DEFAULT_IDENTITY"
		return
	fi
	printf '%s' "-"
}

IDENTITY=$(resolve_identity)

if [ "$IDENTITY" = "-" ]; then
	echo "sign-macos: \"$DEFAULT_IDENTITY\" not found; falling back to ad-hoc signing (run scripts/create-macos-signing-cert.sh for stable TCC permissions)" >&2
fi

sign_target() {
	target=$1
	entitlements=${2:-}
	set -- --force --sign "$IDENTITY"
	if [ -n "${MACOS_SIGNING_KEYCHAIN:-}" ] && [ "$IDENTITY" != "-" ]; then
		set -- "$@" --keychain "$MACOS_SIGNING_KEYCHAIN"
	fi
	case "$IDENTITY" in
	-) ;;
	"Developer ID Application:"*)
		set -- "$@" --options runtime --timestamp
		;;
	*)
		# Self-signed and local certificates are rejected by Apple's TSA.
		set -- "$@" --timestamp=none
		;;
	esac
	if [ -n "$entitlements" ]; then
		set -- "$@" --entitlements "$entitlements"
	fi
	codesign "$@" "$target"
}

if [ -d "$APP/Contents/Frameworks" ]; then
	for lib in "$APP/Contents/Frameworks/"*.dylib; do
		if [ -e "$lib" ]; then
			sign_target "$lib"
		fi
	done
fi

if [ -d "$APP/Contents/PlugIns" ]; then
	for ext in "$APP/Contents/PlugIns/"*.appex; do
		if [ -d "$ext" ]; then
			ent=""
			if [ "$(basename "$ext")" = "PasskeyAutoFill.appex" ] && [ -f "$APPEX_ENTITLEMENTS" ]; then
				ent="$APPEX_ENTITLEMENTS"
			fi
			sign_target "$ext" "$ent"
		fi
	done
fi

sign_target "$APP"
codesign --verify --deep --strict "$APP"

DR=$(codesign -d -r - "$APP" 2>&1 | grep '^# designated =>' || true)
echo "signed $APP ($IDENTITY) $DR"

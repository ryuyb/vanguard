#!/bin/sh
# Creates a long-lived (30-year) self-signed macOS code-signing certificate,
# exports it as a password-protected .p12 backup outside this repository, and
# imports + trusts it in the login keychain for local builds.
#
# Signing every local build and CI release with the same certificate pins
# macOS's Designated Requirement to the certificate fingerprint instead of the
# per-build binary cdhash, so Accessibility and other TCC permissions survive
# rebuilds and upgrades.
#
# Usage:
#   sh scripts/create-macos-signing-cert.sh [--ci-only] [--force]
#
# Options:
#   --ci-only  Only generate the .p12 backup and print gh secret commands;
#              do not import or trust the certificate in the local keychain.
#   --force    Overwrite an existing .p12 backup.
#
# Environment:
#   CERT_NAME      Common Name for the certificate (default: "Vanguard Self-Signed")
#   CERT_DAYS      Validity in days (default: 10950, ~30 years)
#   CERT_OUT       Output .p12 path (default: "$HOME/.config/vanguard-signing/vanguard-self-signed.p12")
#   CERT_PASSWORD  Password for the .p12 archive (random strong password if unset)

set -eu

if [ "$(uname -s)" != "Darwin" ]; then
	echo "create-macos-signing-cert: macOS only" >&2
	exit 1
fi

FORCE=0
CI_ONLY=0
for arg in "$@"; do
	case "$arg" in
	--force) FORCE=1 ;;
	--ci-only) CI_ONLY=1 ;;
	-h | --help)
		sed -n '2,25p' "$0" | sed 's/^# \{0,1\}//'
		exit 0
		;;
	*)
		echo "create-macos-signing-cert: unknown argument: $arg" >&2
		exit 1
		;;
	esac
done

CERT_NAME=${CERT_NAME:-Vanguard Self-Signed}
CERT_DAYS=${CERT_DAYS:-10950}
CERT_OUT=${CERT_OUT:-$HOME/.config/vanguard-signing/vanguard-self-signed.p12}
OPENSSL=/usr/bin/openssl
LOGIN_KEYCHAIN="$HOME/Library/Keychains/login.keychain-db"

if [ ! -x "$OPENSSL" ]; then
	OPENSSL=openssl
fi

if [ -e "$CERT_OUT" ] && [ "$FORCE" -ne 1 ]; then
	echo "create-macos-signing-cert: $CERT_OUT already exists." >&2
	echo "Refusing to overwrite your signing identity (replacing it resets macOS permissions)." >&2
	echo "Pass --force if you really want to generate a brand-new certificate." >&2
	exit 1
fi

if [ "$CI_ONLY" -ne 1 ] && security find-identity -p codesigning "$LOGIN_KEYCHAIN" 2>/dev/null | grep -Fq "\"$CERT_NAME\""; then
	if [ "$FORCE" -ne 1 ]; then
		echo "create-macos-signing-cert: an identity named \"$CERT_NAME\" already exists in $LOGIN_KEYCHAIN." >&2
		echo "Pass --force to create another one, or export the existing identity from Keychain Access." >&2
		exit 1
	fi
fi

if [ -n "${CERT_PASSWORD:-}" ]; then
	P12_PASSWORD=$CERT_PASSWORD
else
	P12_PASSWORD=$("$OPENSSL" rand -base64 24 | tr -d '\r\n')
fi

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
chmod 700 "$TMP"

cat >"$TMP/codesign.cnf" <<EOF
[req]
distinguished_name = dn
x509_extensions = v3_codesign
prompt = no

[dn]
CN = $CERT_NAME

[v3_codesign]
basicConstraints = critical, CA:FALSE
keyUsage = critical, digitalSignature
extendedKeyUsage = critical, codeSigning
subjectKeyIdentifier = hash
EOF

"$OPENSSL" req -x509 -newkey rsa:3072 -nodes -days "$CERT_DAYS" -sha256 \
	-config "$TMP/codesign.cnf" \
	-keyout "$TMP/key.pem" \
	-out "$TMP/cert.pem" 2>/dev/null

"$OPENSSL" pkcs12 -export \
	-out "$TMP/cert.p12" \
	-inkey "$TMP/key.pem" \
	-in "$TMP/cert.pem" \
	-name "$CERT_NAME" \
	-passout "pass:$P12_PASSWORD"

OUT_DIR=$(dirname "$CERT_OUT")
mkdir -p "$OUT_DIR"
chmod 700 "$OUT_DIR"
install -m 600 "$TMP/cert.p12" "$CERT_OUT"

FINGERPRINT=$("$OPENSSL" x509 -in "$TMP/cert.pem" -noout -fingerprint -sha1 | sed 's/.*=//; s/://g')

if [ "$CI_ONLY" -ne 1 ]; then
	echo "Importing \"$CERT_NAME\" into $LOGIN_KEYCHAIN..."
	security import "$CERT_OUT" \
		-k "$LOGIN_KEYCHAIN" \
		-P "$P12_PASSWORD" \
		-T /usr/bin/codesign

	echo "Trusting \"$CERT_NAME\" for Code Signing (macOS will ask for Touch ID or your login password)..."
	security add-trusted-cert -r trustRoot -p codeSign -k "$LOGIN_KEYCHAIN" "$TMP/cert.pem"

	echo ""
	echo "Valid code-signing identities:"
	security find-identity -v -p codesigning "$LOGIN_KEYCHAIN" | grep -F "\"$CERT_NAME\"" || true
fi

cat <<EOF

Created 30-year self-signed code-signing certificate:
  Name:        $CERT_NAME
  SHA-1:       $FINGERPRINT
  Backup .p12: $CERT_OUT (mode 0600)
  Password:    $P12_PASSWORD

IMPORTANT:
  1. Back up $CERT_OUT and the password in your password manager (never commit them to git).
  2. Configure GitHub Actions secrets so CI releases use the exact same identity:

       base64 < "$CERT_OUT" | tr -d '\n' | gh secret set MACOS_CERTIFICATE
       printf '%s' '$P12_PASSWORD' | gh secret set MACOS_CERTIFICATE_PASSWORD
       printf '%s' '$CERT_NAME' | gh secret set MACOS_SIGNING_IDENTITY

  3. Build locally (auto-detects "$CERT_NAME"):

       sh scripts/build-autofill-extension.sh
       go tool mygo build -platform darwin/arm64

  4. Reset any stale ad-hoc Accessibility entry once before granting permission again:

       tccutil reset Accessibility com.ryuyb.vanguard
EOF

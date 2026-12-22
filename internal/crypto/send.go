package crypto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strings"

	"golang.org/x/crypto/hkdf"
	"golang.org/x/crypto/pbkdf2"
)

// SendKeyLength is the length in bytes of a Bitwarden Send's raw secret key
// (128 bits), carried in the share URL fragment and wrapped under the account
// user key on the server.
const SendKeyLength = 16

const (
	sendHKDFSalt       = "bitwarden-send"
	sendHKDFInfo       = "send"
	sendPasswordRounds = 100000
)

// NewSendKey generates a fresh random 16-byte secret key for a Bitwarden Send.
func NewSendKey() ([]byte, error) {
	key := make([]byte, SendKeyLength)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, nil
}

// StretchSendKey derives a Send's 32-byte AES-256 encryption key and 32-byte
// HMAC-SHA256 key from its 16-byte secret key using Bitwarden's HKDF-SHA256
// specification (salt="bitwarden-send", info="send", length=64).
func StretchSendKey(sendKey []byte) (encKey, macKey []byte, err error) {
	if len(sendKey) != SendKeyLength {
		return nil, nil, errors.New("send key must be 16 bytes")
	}
	r := hkdf.New(sha256.New, sendKey, []byte(sendHKDFSalt), []byte(sendHKDFInfo))
	out := make([]byte, 64)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, nil, err
	}
	return out[:32], out[32:], nil
}

// SendPasswordHash computes the base64-encoded PBKDF2-HMAC-SHA256 hash sent
// to the server to protect or unlock a Send:
//
//	base64(PBKDF2-SHA256(password, sendKey, 100000, 32))
func SendPasswordHash(password string, sendKey []byte) (string, error) {
	if len(sendKey) != SendKeyLength {
		return "", errors.New("send key must be 16 bytes")
	}
	sum := pbkdf2.Key([]byte(password), sendKey, sendPasswordRounds, 32, sha256.New)
	return base64.StdEncoding.EncodeToString(sum), nil
}

// EncodeSendURLKey encodes a 16-byte Send key as unpadded URL-safe base64,
// matching the fragment segment of Bitwarden Send links (#/send/<accessId>/<key>).
func EncodeSendURLKey(sendKey []byte) string {
	return base64.RawURLEncoding.EncodeToString(sendKey)
}

// DecodeSendURLKey decodes a Send URL key segment (padded or unpadded URL-safe
// base64) back into the 16-byte secret key.
func DecodeSendURLKey(raw string) ([]byte, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "=")
	b, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, err
	}
	if len(b) != SendKeyLength {
		return nil, errors.New("invalid send key length")
	}
	return b, nil
}

package crypto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	// PKCEMethodS256 is the only PKCE challenge method accepted by this client
	// (RFC 7636 §4.2, SHA-256). Plain PKCE is never used.
	PKCEMethodS256 = "S256"

	// pkceVerifierBytes is the entropy of a PKCE code_verifier (48 bytes ->
	// 64 base64url characters, matching Bitwarden desktop and RFC 7636's
	// 43..128 character range).
	pkceVerifierBytes = 48

	// DefaultOAuthTokenBytes is the entropy floor for OAuth state and OIDC
	// nonce parameters (32 bytes = 256 bits).
	DefaultOAuthTokenBytes = 32
)

// GeneratePKCE generates a fresh RFC 7636 S256 PKCE code_verifier and
// code_challenge pair using crypto/rand.
func GeneratePKCE() (verifier, challenge string, err error) {
	raw := make([]byte, pkceVerifierBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(raw)
	clear(raw)
	challenge = PKCEChallengeS256(verifier)
	return verifier, challenge, nil
}

// PKCEChallengeS256 computes BASE64URL-ENCODE(SHA256(ASCII(verifier))) per
// RFC 7636 §4.2.
func PKCEChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// RandomURLToken returns a cryptographically random base64url (unpadded) token
// of at least DefaultOAuthTokenBytes bytes of entropy, suitable for OAuth
// state and OIDC nonce parameters.
func RandomURLToken(numBytes int) (string, error) {
	if numBytes < DefaultOAuthTokenBytes {
		numBytes = DefaultOAuthTokenBytes
	}
	raw := make([]byte, numBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	tok := base64.RawURLEncoding.EncodeToString(raw)
	clear(raw)
	return tok, nil
}

// TokenClaims are the standard OIDC / Bitwarden JWT payload claims extracted
// from tokens returned directly by the server's token endpoint over TLS.
type TokenClaims struct {
	Subject  string
	Email    string
	Name     string
	Nonce    string
	Issuer   string
	Audience []string
	Expiry   int64
}

// ParseJWTClaims decodes the JSON payload segment of a JWT compact
// serialization without verifying a cryptographic signature. Callers must only
// pass tokens received directly over TLS from a trusted token endpoint and
// never use this alone to trust untrusted assertions.
func ParseJWTClaims(token string) (TokenClaims, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" {
		return TokenClaims{}, errors.New("malformed JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return TokenClaims{}, fmt.Errorf("invalid JWT payload encoding: %w", err)
	}
	var raw struct {
		Sub   string          `json:"sub"`
		Email string          `json:"email"`
		Name  string          `json:"name"`
		Nonce string          `json:"nonce"`
		Iss   string          `json:"iss"`
		Aud   json.RawMessage `json:"aud"`
		Exp   int64           `json:"exp"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return TokenClaims{}, fmt.Errorf("invalid JWT payload JSON: %w", err)
	}
	out := TokenClaims{
		Subject: strings.TrimSpace(raw.Sub),
		Email:   strings.TrimSpace(raw.Email),
		Name:    strings.TrimSpace(raw.Name),
		Nonce:   strings.TrimSpace(raw.Nonce),
		Issuer:  strings.TrimSpace(raw.Iss),
		Expiry:  raw.Exp,
	}
	if len(raw.Aud) > 0 {
		var single string
		if json.Unmarshal(raw.Aud, &single) == nil && single != "" {
			out.Audience = []string{single}
		} else {
			var multi []string
			if json.Unmarshal(raw.Aud, &multi) == nil {
				out.Audience = multi
			}
		}
	}
	return out, nil
}

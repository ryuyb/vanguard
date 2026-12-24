package bitwarden

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"vanguard/internal/vault"

	"vanguard/internal/webauthn"
)

// ErrPasskeyNotSupported reports a server that accepted a cipher write but
// did not return the passkeys that were sent, which means the server dropped
// login.fido2Credentials. Callers must not pretend the passkey was saved.
var ErrPasskeyNotSupported = errors.New("the server did not keep the passkey data")

// looksEncrypted reports whether s has the shape of a Bitwarden EncString
// ("2.<base64>"). Older local fixtures and the seeded vault carry legacy
// plaintext values, which are read as-is for compatibility; anything that
// looks encrypted must decrypt or the read fails rather than showing the
// ciphertext as a passkey field.
func looksEncrypted(s string) bool {
	return len(s) >= 2 && s[1] == '.' && s[0] >= '0' && s[0] <= '9'
}

func decPasskeyField(kp keyPair, s string) (string, error) {
	if s == "" {
		return "", nil
	}
	if !looksEncrypted(s) {
		return s, nil
	}
	return kp.dec(s)
}

func decPasskeyFieldRaw(kp keyPair, raw json.RawMessage) (string, bool, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		// Some legacy fixtures encode optional booleans/numbers directly.
		var n uint32
		if err2 := json.Unmarshal(raw, &n); err2 == nil {
			return strconv.FormatUint(uint64(n), 10), true, nil
		}
		var b bool
		if err2 := json.Unmarshal(raw, &b); err2 == nil {
			return strconv.FormatBool(b), true, nil
		}
		return "", false, err
	}
	v, err := decPasskeyField(kp, s)
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// decryptPasskeys turns the wire fido2Credentials array into vault passkeys.
// Every known field is an EncString under the cipher key, except creationDate
// which the server keeps in clear. Each credential's raw JSON is kept so
// fields this version does not know survive a later save.
func decryptPasskeys(kp keyPair, raw json.RawMessage) ([]vault.Passkey, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("passkey credentials: %w", err)
	}
	out := make([]vault.Passkey, 0, len(items))
	for i, item := range items {
		if item == nil {
			continue
		}
		get := func(key string) (string, bool, error) {
			return decPasskeyFieldRaw(kp, item[key])
		}
		var p vault.Passkey
		var err error
		if p.CredentialID, _, err = get("credentialId"); err != nil {
			return nil, fmt.Errorf("passkey %d credentialId: %w", i, err)
		}
		if p.KeyType, _, err = get("keyType"); err != nil {
			return nil, fmt.Errorf("passkey %d keyType: %w", i, err)
		}
		if p.KeyAlgorithm, _, err = get("keyAlgorithm"); err != nil {
			return nil, fmt.Errorf("passkey %d keyAlgorithm: %w", i, err)
		}
		if p.KeyCurve, _, err = get("keyCurve"); err != nil {
			return nil, fmt.Errorf("passkey %d keyCurve: %w", i, err)
		}
		if p.KeyValue, _, err = get("keyValue"); err != nil {
			return nil, fmt.Errorf("passkey %d keyValue: %w", i, err)
		}
		if p.RpID, _, err = get("rpId"); err != nil {
			return nil, fmt.Errorf("passkey %d rpId: %w", i, err)
		}
		if p.RpName, _, err = get("rpName"); err != nil {
			return nil, fmt.Errorf("passkey %d rpName: %w", i, err)
		}
		if p.UserHandle, _, err = get("userHandle"); err != nil {
			return nil, fmt.Errorf("passkey %d userHandle: %w", i, err)
		}
		if p.UserName, _, err = get("userName"); err != nil {
			return nil, fmt.Errorf("passkey %d userName: %w", i, err)
		}
		if p.UserDisplayName, _, err = get("userDisplayName"); err != nil {
			return nil, fmt.Errorf("passkey %d userDisplayName: %w", i, err)
		}
		counter, _, err := get("counter")
		if err != nil {
			return nil, fmt.Errorf("passkey %d counter: %w", i, err)
		}
		if counter != "" {
			n, err := strconv.ParseUint(strings.TrimSpace(counter), 10, 32)
			if err != nil {
				return nil, fmt.Errorf("passkey %d counter: %w", i, err)
			}
			p.Counter = uint32(n)
		}
		discoverable, _, err := get("discoverable")
		if err != nil {
			return nil, fmt.Errorf("passkey %d discoverable: %w", i, err)
		}
		if discoverable != "" {
			p.Discoverable, _ = strconv.ParseBool(strings.TrimSpace(discoverable))
		}
		created, _, err := get("creationDate")
		if err != nil {
			return nil, fmt.Errorf("passkey %d creationDate: %w", i, err)
		}
		p.CreatedAt = webauthn.ParseTime(created)
		if rawItem, err := json.Marshal(item); err == nil {
			p.Raw = rawItem
		}
		out = append(out, p)
	}
	return out, nil
}

// encryptPasskeys turns vault passkeys back into the encrypted
// fido2Credentials array. Unknown keys in each credential's raw object are
// kept; known fields are re-encrypted under the cipher key. When the login
// had passkeys and they were all deleted, an explicit empty array is written
// so the deletion reaches the server.
func encryptPasskeys(kp keyPair, passkeys []vault.Passkey, hadRaw bool) (json.RawMessage, error) {
	if len(passkeys) == 0 {
		if hadRaw {
			return json.RawMessage("[]"), nil
		}
		return nil, nil
	}
	items := make([]json.RawMessage, 0, len(passkeys))
	enc := func(key string, obj map[string]json.RawMessage, value string, omitEmpty bool) error {
		if value == "" && omitEmpty {
			delete(obj, key)
			return nil
		}
		e, err := kp.encStr(value)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}
		obj[key] = raw
		return nil
	}
	plain := func(obj map[string]json.RawMessage, key, value string) error {
		if value == "" {
			delete(obj, key)
			return nil
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		obj[key] = raw
		return nil
	}
	for i, p := range passkeys {
		obj := map[string]json.RawMessage{}
		if len(p.Raw) > 0 {
			if err := json.Unmarshal(p.Raw, &obj); err != nil {
				return nil, fmt.Errorf("passkey %d raw object: %w", i, err)
			}
		}
		keyType := p.KeyType
		if keyType == "" {
			keyType = "public-key"
		}
		keyAlgorithm := p.KeyAlgorithm
		if keyAlgorithm == "" {
			keyAlgorithm = "ECDSA"
		}
		keyCurve := p.KeyCurve
		if keyCurve == "" {
			keyCurve = "P-256"
		}
		if p.CredentialID == "" {
			return nil, fmt.Errorf("passkey %d has no credential ID", i)
		}
		if p.RpID == "" {
			return nil, fmt.Errorf("passkey %d has no relying party ID", i)
		}
		if p.KeyValue == "" {
			return nil, fmt.Errorf("passkey %d has no private key", i)
		}
		pairs := []struct {
			key   string
			value string
			omit  bool
		}{
			{"credentialId", p.CredentialID, false},
			{"keyType", keyType, false},
			{"keyAlgorithm", keyAlgorithm, false},
			{"keyCurve", keyCurve, false},
			{"keyValue", p.KeyValue, false},
			{"rpId", p.RpID, false},
			{"rpName", p.RpName, true},
			{"userHandle", p.UserHandle, true},
			{"userName", p.UserName, true},
			{"userDisplayName", p.UserDisplayName, true},
			{"counter", strconv.FormatUint(uint64(p.Counter), 10), false},
			{"discoverable", strconv.FormatBool(p.Discoverable), false},
		}
		for _, pair := range pairs {
			if err := enc(pair.key, obj, pair.value, pair.omit); err != nil {
				return nil, fmt.Errorf("passkey %d %s: %w", i, pair.key, err)
			}
		}
		created := ""
		if !p.CreatedAt.IsZero() {
			created = webauthn.TimeFormat(p.CreatedAt)
		} else if existing, ok := obj["creationDate"]; ok {
			var s string
			if json.Unmarshal(existing, &s) == nil {
				created = s
			}
		}
		if created == "" {
			created = webauthn.TimeFormat(p.CreatedAt)
		}
		if err := plain(obj, "creationDate", created); err != nil {
			return nil, err
		}
		item, err := json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func passkeysKept(sent, got []vault.Passkey) bool {
	if len(sent) == 0 {
		return true
	}
	if len(got) == 0 {
		return false
	}
	sentIDs := make(map[string]bool, len(sent))
	for _, p := range sent {
		sentIDs[p.CredentialID] = true
	}
	for _, p := range got {
		if sentIDs[p.CredentialID] {
			delete(sentIDs, p.CredentialID)
		}
	}
	return len(sentIDs) == 0
}

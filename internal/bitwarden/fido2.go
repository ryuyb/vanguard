package bitwarden

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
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
// ("2.<base64>"). Older local fixtures carry legacy plaintext metadata,
// which is read as-is for compatibility; anything that looks encrypted must
// decrypt or the credential is kept raw as unreadable rather than exposing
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

func decPasskeyFieldRaw(kp keyPair, raw json.RawMessage, requireEncrypted bool) (string, bool, error) {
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
	if requireEncrypted && s != "" && !looksEncrypted(s) {
		return "", false, errors.New("private key is not encrypted")
	}
	v, err := decPasskeyField(kp, s)
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// passkeyField finds a key in a passkey's JSON object. Vaultwarden 1.30.5
// upper-cases the first letter of every nested key ("RpId",
// "CredentialId"), while newer servers and Bitwarden use lower camel case,
// so lookups match case-insensitively.
func passkeyField(item map[string]json.RawMessage, key string) (json.RawMessage, bool) {
	if raw, ok := item[key]; ok {
		return raw, true
	}
	for k, raw := range item {
		if strings.EqualFold(k, key) {
			return raw, true
		}
	}
	return nil, false
}

func deleteFold(obj map[string]json.RawMessage, key string) {
	for k := range obj {
		if strings.EqualFold(k, key) {
			delete(obj, k)
		}
	}
}

// decryptPasskeys turns the wire fido2Credentials array into vault passkeys
// and raw entries that could not be decoded. Every known field is an
// EncString under the cipher key, except creationDate which the server keeps
// in clear. Each credential's raw JSON is kept so fields this version does
// not know survive a later save. A credential whose fields fail to decrypt
// is kept raw as unreadable instead of failing the whole cipher or sync.
func decryptPasskeys(kp keyPair, raw json.RawMessage) ([]vault.Passkey, []json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil, nil
	}
	var rawItems []json.RawMessage
	if err := json.Unmarshal(raw, &rawItems); err != nil {
		return nil, nil, fmt.Errorf("passkey credentials: %w", err)
	}
	var out []vault.Passkey
	var unreadable []json.RawMessage
	for _, rawItem := range rawItems {
		if len(rawItem) == 0 || string(rawItem) == "null" {
			continue
		}
		var item map[string]json.RawMessage
		if err := json.Unmarshal(rawItem, &item); err != nil || item == nil {
			unreadable = append(unreadable, append(json.RawMessage(nil), rawItem...))
			continue
		}
		p, err := decryptOnePasskey(kp, item)
		if err != nil {
			// One corrupt credential must not hide the item's other fields.
			unreadable = append(unreadable, append(json.RawMessage(nil), rawItem...))
			continue
		}
		if p.CredentialID == "" && p.KeyValue == "" && p.RpID == "" && p.UserName == "" && p.CreatedAt.IsZero() {
			// Nothing recognizable: preserve it as an unreadable credential.
			unreadable = append(unreadable, append(json.RawMessage(nil), rawItem...))
			continue
		}
		p.Raw = append(json.RawMessage(nil), rawItem...)
		out = append(out, p)
	}
	return out, unreadable, nil
}

func decryptOnePasskey(kp keyPair, item map[string]json.RawMessage) (vault.Passkey, error) {
	get := func(key string, encrypted bool) (string, error) {
		raw, _ := passkeyField(item, key)
		v, _, err := decPasskeyFieldRaw(kp, raw, encrypted)
		if err != nil {
			return "", fmt.Errorf("%s: %w", key, err)
		}
		return v, nil
	}
	var p vault.Passkey
	var err error
	if p.CredentialID, err = get("credentialId", false); err != nil {
		return vault.Passkey{}, err
	}
	if p.KeyType, err = get("keyType", false); err != nil {
		return vault.Passkey{}, err
	}
	if p.KeyAlgorithm, err = get("keyAlgorithm", false); err != nil {
		return vault.Passkey{}, err
	}
	if p.KeyCurve, err = get("keyCurve", false); err != nil {
		return vault.Passkey{}, err
	}
	if p.KeyValue, err = get("keyValue", true); err != nil {
		return vault.Passkey{}, err
	}
	if p.RpID, err = get("rpId", false); err != nil {
		return vault.Passkey{}, err
	}
	if p.RpName, err = get("rpName", false); err != nil {
		return vault.Passkey{}, err
	}
	if p.UserHandle, err = get("userHandle", false); err != nil {
		return vault.Passkey{}, err
	}
	if p.UserName, err = get("userName", false); err != nil {
		return vault.Passkey{}, err
	}
	if p.UserDisplayName, err = get("userDisplayName", false); err != nil {
		return vault.Passkey{}, err
	}
	counter, err := get("counter", false)
	if err != nil {
		return vault.Passkey{}, err
	}
	if counter != "" {
		n, err := strconv.ParseUint(strings.TrimSpace(counter), 10, 32)
		if err != nil {
			return vault.Passkey{}, fmt.Errorf("counter: %w", err)
		}
		p.Counter = uint32(n)
	}
	discoverable, err := get("discoverable", false)
	if err != nil {
		return vault.Passkey{}, err
	}
	if discoverable != "" {
		p.Discoverable, _ = strconv.ParseBool(strings.TrimSpace(discoverable))
	}
	created, err := get("creationDate", false)
	if err != nil {
		return vault.Passkey{}, err
	}
	p.CreatedAt = webauthn.ParseTime(created)
	return p, nil
}

// encryptPasskeys turns vault passkeys back into the encrypted
// fido2Credentials array. Unknown keys in each credential's raw object are
// kept; known fields are re-encrypted under the cipher key. Unreadable raw
// entries are passed through unchanged. When the login had passkeys and they
// were all deleted, an explicit empty array is written so the deletion
// reaches the server.
func encryptPasskeys(kp keyPair, passkeys []vault.Passkey, unreadable []json.RawMessage, hadRaw bool) (json.RawMessage, error) {
	if len(passkeys) == 0 && len(unreadable) == 0 {
		if hadRaw {
			return json.RawMessage("[]"), nil
		}
		return nil, nil
	}
	items := make([]json.RawMessage, 0, len(passkeys)+len(unreadable))
	setEnc := func(obj map[string]json.RawMessage, key, value string, omit bool) error {
		deleteFold(obj, key)
		if value == "" && omit {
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
	setPlain := func(obj map[string]json.RawMessage, key, value string, omit bool) error {
		deleteFold(obj, key)
		if value == "" && omit {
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
		// Legacy/partial credentials without a private key or ID are
		// preserved raw when the server gave us one, so upgrading does not
		// make the login unsaveable.
		if p.CredentialID == "" || p.KeyValue == "" {
			if len(p.Raw) > 0 {
				items = append(items, append(json.RawMessage(nil), p.Raw...))
				continue
			}
			obj := map[string]json.RawMessage{}
			meta := []struct {
				key, value string
				omit       bool
			}{
				{"rpId", p.RpID, true}, {"rpName", p.RpName, true},
				{"userName", p.UserName, true}, {"userDisplayName", p.UserDisplayName, true},
			}
			for _, pair := range meta {
				if err := setEnc(obj, pair.key, pair.value, pair.omit); err != nil {
					return nil, fmt.Errorf("legacy passkey %d %s: %w", i, pair.key, err)
				}
			}
			created := ""
			if !p.CreatedAt.IsZero() {
				created = webauthn.TimeFormat(p.CreatedAt)
			}
			if err := setPlain(obj, "creationDate", created, true); err != nil {
				return nil, err
			}
			item, err := json.Marshal(obj)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
			continue
		}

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
		if p.RpID == "" {
			return nil, fmt.Errorf("passkey %d has no relying party ID", i)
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
			if err := setEnc(obj, pair.key, pair.value, pair.omit); err != nil {
				return nil, fmt.Errorf("passkey %d %s: %w", i, pair.key, err)
			}
		}
		created := ""
		if !p.CreatedAt.IsZero() {
			created = webauthn.TimeFormat(p.CreatedAt)
		} else if existing, ok := passkeyField(obj, "creationDate"); ok {
			var s string
			if json.Unmarshal(existing, &s) == nil {
				created = s
			}
		}
		if err := setPlain(obj, "creationDate", created, false); err != nil {
			return nil, err
		}
		item, err := json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	for _, raw := range unreadable {
		if len(raw) == 0 {
			continue
		}
		items = append(items, append(json.RawMessage(nil), raw...))
	}
	out, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func jsonSemanticEqual(a, b json.RawMessage) bool {
	var va, vb any
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

// passkeysKept reports whether the server kept every passkey we sent: full
// credentials by ID and private-key value, legacy metadata credentials by
// fields, and unreadable raw entries by JSON content. Duplicates are matched
// one-to-one so the server cannot collapse two credentials into one.
func passkeysKept(sent, got []vault.Passkey, sentUnreadable, gotUnreadable []json.RawMessage) bool {
	remainingGot := append([]vault.Passkey(nil), got...)
	// Match full credentials by ID and private-key value.
	for _, s := range sent {
		if s.CredentialID == "" || s.KeyValue == "" {
			continue
		}
		found := false
		for i, g := range remainingGot {
			if g.CredentialID == s.CredentialID && g.KeyValue == s.KeyValue {
				remainingGot = append(remainingGot[:i], remainingGot[i+1:]...)
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	// Match legacy metadata credentials (no key material) one-to-one.
	for _, s := range sent {
		if s.CredentialID != "" && s.KeyValue != "" {
			continue
		}
		found := false
		for i, g := range remainingGot {
			if g.CredentialID == "" && g.KeyValue == "" && g.RpID == s.RpID && g.UserName == s.UserName &&
				g.CreatedAt.Equal(s.CreatedAt) {
				remainingGot = append(remainingGot[:i], remainingGot[i+1:]...)
				found = true
				break
			}
		}
		if !found && len(s.Raw) > 0 {
			for i, g := range remainingGot {
				if len(g.Raw) > 0 && jsonSemanticEqual(s.Raw, g.Raw) {
					remainingGot = append(remainingGot[:i], remainingGot[i+1:]...)
					found = true
					break
				}
			}
		}
		if !found {
			return false
		}
	}
	// Unreadable raw entries must survive semantically; extra credentials
	// written by another client are allowed and kept.
	avail := append([]json.RawMessage(nil), gotUnreadable...)
	for _, s := range sentUnreadable {
		found := false
		for i, g := range avail {
			if jsonSemanticEqual(s, g) {
				avail = append(avail[:i], avail[i+1:]...)
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"vanguard/internal/vault"
)

func nonNilStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	return append([]string(nil), in...)
}

// ErrShareWithAttachments is returned when trying to share a personal cipher
// that still has file attachments, matching Bitwarden's restriction.
var ErrShareWithAttachments = errors.New("items with attachments cannot be moved to an organization")

/* cipher, folder and collection requests: the server answers with the stored
   object, which the session decrypts back into the vault's shape */

func (s *Session) CreateCipher(ctx context.Context, c vault.Cipher) (vault.Cipher, error) {
	body, err := s.encryptCipher(c)
	if err != nil {
		return vault.Cipher{}, err
	}
	var w WireCipher
	if c.OrganizationID != "" {
		payload := map[string]any{
			"cipher":        body,
			"collectionIds": nonNilStrings(c.CollectionIDs),
		}
		if err := s.API.do(ctx, http.MethodPost, s.API.ep.API+"/ciphers/create", payload, nil, &w); err != nil {
			return vault.Cipher{}, err
		}
	} else {
		if err := s.API.do(ctx, http.MethodPost, s.API.ep.API+"/ciphers", body, nil, &w); err != nil {
			return vault.Cipher{}, err
		}
	}
	out, err := s.decryptCipher(w)
	if err != nil {
		return vault.Cipher{}, err
	}
	if err := ensurePasskeysKept(c, out); err != nil {
		return vault.Cipher{}, err
	}
	s.upsertWireCipher(w)
	return out, nil
}

func ensurePasskeysKept(sent, stored vault.Cipher) error {
	var sentPasskeys, storedPasskeys []vault.Passkey
	var sentUnreadable, storedUnreadable []json.RawMessage
	if sent.Login != nil {
		sentPasskeys = sent.Login.Passkeys
		sentUnreadable = sent.Login.UnreadablePasskeys
	}
	if stored.Login != nil {
		storedPasskeys = stored.Login.Passkeys
		storedUnreadable = stored.Login.UnreadablePasskeys
	}
	if !passkeysKept(sentPasskeys, storedPasskeys, sentUnreadable, storedUnreadable) {
		return ErrPasskeyNotSupported
	}
	return nil
}

// UpdateCipherCollections updates the collections an organization cipher is
// assigned to via PUT /api/ciphers/{id}/collections.
func (s *Session) UpdateCipherCollections(ctx context.Context, cipherID string, collectionIDs []string) (vault.Cipher, error) {
	cols := nonNilStrings(collectionIDs)
	body := map[string]any{"collectionIds": cols}
	var w WireCipher
	if err := s.API.do(ctx, http.MethodPut, s.API.ep.API+"/ciphers/"+cipherID+"/collections", body, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	if w.ID != "" {
		out, err := s.decryptCipher(w)
		if err != nil {
			return vault.Cipher{}, err
		}
		s.upsertWireCipher(w)
		return out, nil
	}
	s.setWireCipherCollections(cipherID, cols)
	if snapCipher, ok := s.wireCipherByID(cipherID); ok {
		return s.decryptCipher(snapCipher)
	}
	return vault.Cipher{ID: cipherID, CollectionIDs: cols}, nil
}

// ShareCipher moves a personal cipher to orgID and assigns collectionIDs via
// PUT /api/ciphers/{id}/share, re-encrypting every field under the org key.
func (s *Session) ShareCipher(ctx context.Context, c vault.Cipher, orgID string, collectionIDs []string) (vault.Cipher, error) {
	if len(c.Attachments) > 0 {
		return vault.Cipher{}, ErrShareWithAttachments
	}
	target := c
	target.OrganizationID = orgID
	target.CollectionIDs = nonNilStrings(collectionIDs)
	target.Key = ""
	target.Raw = nil
	target.BlobEncrypted = false
	body, err := s.encryptCipher(target)
	if err != nil {
		return vault.Cipher{}, err
	}
	payload := map[string]any{
		"cipher":        body,
		"collectionIds": target.CollectionIDs,
	}
	var w WireCipher
	if err := s.API.do(ctx, http.MethodPut, s.API.ep.API+"/ciphers/"+c.ID+"/share", payload, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	out, err := s.decryptCipher(w)
	if err != nil {
		return vault.Cipher{}, err
	}
	s.upsertWireCipher(w)
	return out, nil
}

// ShareCiphers moves multiple personal ciphers into orgID with collectionIDs
// in one request via PUT /api/ciphers/share.
func (s *Session) ShareCiphers(ctx context.Context, ciphers []vault.Cipher, orgID string, collectionIDs []string) error {
	if len(ciphers) == 0 {
		return nil
	}
	cols := nonNilStrings(collectionIDs)
	encoded := make([]map[string]any, 0, len(ciphers))
	for _, c := range ciphers {
		if len(c.Attachments) > 0 {
			return ErrShareWithAttachments
		}
		target := c
		target.OrganizationID = orgID
		target.CollectionIDs = cols
		target.Key = ""
		target.Raw = nil
		target.BlobEncrypted = false
		body, err := s.encryptCipher(target)
		if err != nil {
			return err
		}
		body["id"] = c.ID
		encoded = append(encoded, body)
	}
	payload := map[string]any{
		"ciphers":       encoded,
		"collectionIds": cols,
	}
	return s.API.do(ctx, http.MethodPut, s.API.ep.API+"/ciphers/share", payload, nil, nil)
}

// CreateCollection creates a new shared collection inside orgID.
func (s *Session) CreateCollection(ctx context.Context, orgID, name string) (vault.Collection, error) {
	kp, ok := s.orgKeyPair(orgID)
	if !ok {
		return vault.Collection{}, errors.New("organization key is not available")
	}
	encName, err := kp.encStr(name)
	if err != nil {
		return vault.Collection{}, err
	}
	payload := map[string]any{
		"name":       encName,
		"externalId": nil,
		"groups":     []any{},
		"users":      []any{},
	}
	var w WireCollection
	if err := s.API.do(ctx, http.MethodPost, s.API.ep.API+"/organizations/"+orgID+"/collections", payload, nil, &w); err != nil {
		return vault.Collection{}, err
	}
	if w.OrganizationID == "" {
		w.OrganizationID = orgID
	}
	if !w.ReadOnly && !w.Manage {
		w.Manage = true
	}
	decoded, err := kp.dec(w.Name)
	if err != nil {
		decoded = name
	}
	s.upsertWireCollection(w)
	return vault.Collection{
		ID:             w.ID,
		OrganizationID: w.OrganizationID,
		Name:           decoded,
		ExternalID:     derefString(w.ExternalID),
		ReadOnly:       w.ReadOnly,
		HidePasswords:  w.HidePasswords,
		Manage:         w.Manage,
	}, nil
}

// detailField reads key from a collection-details object, tolerating the
// PascalCase keys older Vaultwarden versions use (`ExternalId` for
// `externalId`).
func detailField(m map[string]any, key string) (any, bool) {
	if v, ok := m[key]; ok {
		return v, true
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

// UpdateCollection renames an existing collection while preserving its user
// and group access assignments fetched from the collection details endpoint.
func (s *Session) UpdateCollection(ctx context.Context, orgID, colID, name string) (vault.Collection, error) {
	kp, ok := s.orgKeyPair(orgID)
	if !ok {
		return vault.Collection{}, errors.New("organization key is not available")
	}
	encName, err := kp.encStr(name)
	if err != nil {
		return vault.Collection{}, err
	}
	payload := map[string]any{
		"name":       encName,
		"externalId": nil,
	}
	// Preserve existing user/group access grants when the server supports
	// fetching collection details. Older Vaultwarden (1.30.5) answers with
	// PascalCase keys (`Groups`, `Users`, `ExternalId`) and wants both
	// arrays back on the update, so look them up either way.
	var details map[string]any
	if err := s.API.do(ctx, http.MethodGet, s.API.ep.API+"/organizations/"+orgID+"/collections/"+colID+"/details", nil, nil, &details); err == nil && details != nil {
		if ext, exists := detailField(details, "externalId"); exists {
			payload["externalId"] = ext
		}
		if groups, exists := detailField(details, "groups"); exists && groups != nil {
			payload["groups"] = groups
		}
		if users, exists := detailField(details, "users"); exists && users != nil {
			payload["users"] = users
		} else {
			payload["users"] = []any{}
		}
		if _, exists := payload["groups"]; !exists {
			payload["groups"] = []any{}
		}
	}
	var w WireCollection
	if err := s.API.do(ctx, http.MethodPut, s.API.ep.API+"/organizations/"+orgID+"/collections/"+colID, payload, nil, &w); err != nil {
		return vault.Collection{}, err
	}
	if w.ID == "" {
		w.ID = colID
	}
	if w.OrganizationID == "" {
		w.OrganizationID = orgID
	}
	if prev, found := s.wireCollectionByID(colID); found {
		if !w.ReadOnly && !w.Manage && !w.HidePasswords {
			w.ReadOnly = prev.ReadOnly
			w.HidePasswords = prev.HidePasswords
			w.Manage = prev.Manage
		}
	}
	decoded, err := kp.dec(w.Name)
	if err != nil || decoded == "" {
		decoded = name
	}
	s.upsertWireCollection(w)
	return vault.Collection{
		ID:             w.ID,
		OrganizationID: w.OrganizationID,
		Name:           decoded,
		ExternalID:     derefString(w.ExternalID),
		ReadOnly:       w.ReadOnly,
		HidePasswords:  w.HidePasswords,
		Manage:         w.Manage,
	}, nil
}

// DeleteCollection removes a shared collection from orgID.
func (s *Session) DeleteCollection(ctx context.Context, orgID, colID string) error {
	if err := s.API.do(ctx, http.MethodDelete, s.API.ep.API+"/organizations/"+orgID+"/collections/"+colID, nil, nil, nil); err != nil {
		return err
	}
	s.removeWireCollection(colID)
	return nil
}

func (s *Session) UpdateCipher(ctx context.Context, c vault.Cipher) (vault.Cipher, error) {
	body, err := s.encryptCipher(c)
	if err != nil {
		return vault.Cipher{}, err
	}
	var w WireCipher
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/"+c.ID, body, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	out, err := s.decryptCipher(w)
	if err != nil {
		return vault.Cipher{}, err
	}
	if err := ensurePasskeysKept(c, out); err != nil {
		return vault.Cipher{}, err
	}
	s.upsertWireCipher(w)
	return out, nil
}

func (s *Session) PartialCipher(ctx context.Context, id, folderID string, favorite bool) (vault.Cipher, error) {
	body := map[string]any{"folderId": folderID, "favorite": favorite}
	if folderID == "" {
		body["folderId"] = nil
	}
	var w WireCipher
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/"+id+"/partial", body, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	out, err := s.decryptCipher(w)
	if err != nil {
		return vault.Cipher{}, err
	}
	s.upsertWireCipher(w)
	return out, nil
}

// SupportsArchive reports whether the session's server supports archiving
// ciphers.
func (s *Session) SupportsArchive() bool {
	return s.API == nil || s.API.SupportsArchive()
}

func (s *Session) ArchiveCipher(ctx context.Context, id string, archive bool) (vault.Cipher, error) {
	if s.API != nil {
		s.API.ensureAPIVersion(ctx)
		if !s.API.SupportsArchive() {
			return vault.Cipher{}, ErrServerUnsupportedArchive
		}
	}
	suffix := "/unarchive"
	if archive {
		suffix = "/archive"
	}
	var w WireCipher
	if err := s.API.do(ctx, http.MethodPut, s.API.ep.API+"/ciphers/"+id+suffix, nil, nil, &w); err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound && (s.API == nil || !s.API.isArchiveKnownSupported()) {
			if s.API != nil {
				s.API.markArchiveUnsupported()
			}
			return vault.Cipher{}, ErrServerUnsupportedArchive
		}
		return vault.Cipher{}, err
	}
	if w.ID != "" {
		out, err := s.decryptCipher(w)
		if err != nil {
			return vault.Cipher{}, err
		}
		s.upsertWireCipher(w)
		return out, nil
	}
	s.markWireCipherArchived(id, archive)
	if snapCipher, ok := s.wireCipherByID(id); ok {
		return s.decryptCipher(snapCipher)
	}
	return vault.Cipher{ID: id}, nil
}

// ArchiveCiphers archives (archive == true) or unarchives multiple ciphers in
// one request via PUT /api/ciphers/archive or /api/ciphers/unarchive.
func (s *Session) ArchiveCiphers(ctx context.Context, ids []string, archive bool) ([]vault.Cipher, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if s.API != nil {
		s.API.ensureAPIVersion(ctx)
		if !s.API.SupportsArchive() {
			return nil, ErrServerUnsupportedArchive
		}
	}
	path := "/ciphers/unarchive"
	if archive {
		path = "/ciphers/archive"
	}
	body := map[string]any{"ids": ids}
	var resp struct {
		Data []WireCipher `json:"data"`
	}
	if err := s.API.do(ctx, http.MethodPut, s.API.ep.API+path, body, nil, &resp); err != nil {
		var ae *APIError
		if errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusUnprocessableEntity) &&
			(s.API == nil || !s.API.isArchiveKnownSupported()) {
			if s.API != nil {
				s.API.markArchiveUnsupported()
			}
			return nil, ErrServerUnsupportedArchive
		}
		return nil, err
	}
	if len(resp.Data) > 0 {
		out := make([]vault.Cipher, 0, len(resp.Data))
		for _, w := range resp.Data {
			c, err := s.decryptCipher(w)
			if err != nil {
				return nil, err
			}
			s.upsertWireCipher(w)
			out = append(out, c)
		}
		return out, nil
	}
	s.markWireCiphersArchived(ids, archive)
	out := make([]vault.Cipher, 0, len(ids))
	for _, id := range ids {
		if snapCipher, ok := s.wireCipherByID(id); ok {
			c, err := s.decryptCipher(snapCipher)
			if err == nil {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

func (s *Session) TrashCipher(ctx context.Context, id string, to bool) error {
	if to {
		if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/"+id+"/delete", nil, nil, nil); err != nil {
			return err
		}
		s.markWireCipherTrashed(id, true)
		return nil
	}
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/"+id+"/restore", nil, nil, nil); err != nil {
		return err
	}
	s.markWireCipherTrashed(id, false)
	return nil
}

func (s *Session) DeleteCipher(ctx context.Context, id string) error {
	if err := s.API.do(ctx, "DELETE", s.API.ep.API+"/ciphers/"+id, nil, nil, nil); err != nil {
		return err
	}
	s.removeWireCipher(id)
	return nil
}

// MoveCiphers moves multiple ciphers into folderID (empty for no folder) via
// Bitwarden's bulk move endpoint.
func (s *Session) MoveCiphers(ctx context.Context, ids []string, folderID string) error {
	if len(ids) == 0 {
		return nil
	}
	var fid any
	if folderID != "" {
		fid = folderID
	}
	body := map[string]any{"ids": ids, "folderId": fid}
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/move", body, nil, nil); err != nil {
		return err
	}
	s.moveWireCiphers(ids, folderID)
	return nil
}

// TrashCiphers soft-deletes (to == true) or restores (to == false) multiple
// ciphers in one request.
func (s *Session) TrashCiphers(ctx context.Context, ids []string, to bool) error {
	if len(ids) == 0 {
		return nil
	}
	body := map[string]any{"ids": ids}
	if to {
		if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/delete", body, nil, nil); err != nil {
			return err
		}
		s.markWireCiphersTrashed(ids, true)
		return nil
	}
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/restore", body, nil, nil); err != nil {
		return err
	}
	s.markWireCiphersTrashed(ids, false)
	return nil
}

// DeleteCiphers permanently deletes multiple ciphers in one request.
func (s *Session) DeleteCiphers(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	body := map[string]any{"ids": ids}
	if err := s.API.do(ctx, "DELETE", s.API.ep.API+"/ciphers", body, nil, nil); err != nil {
		return err
	}
	s.removeWireCiphers(ids)
	return nil
}

func (s *Session) CreateFolder(ctx context.Context, name string) (vault.Folder, error) {
	enc, err := s.Enc(name)
	if err != nil {
		return vault.Folder{}, err
	}
	var w WireFolder
	if err := s.API.do(ctx, "POST", s.API.ep.API+"/folders", map[string]any{"name": enc}, nil, &w); err != nil {
		return vault.Folder{}, err
	}
	decoded, err := s.Dec(w.Name)
	if err != nil {
		return vault.Folder{}, err
	}
	s.upsertWireFolder(w)
	return vault.Folder{ID: w.ID, Name: decoded}, nil
}

func (s *Session) UpdateFolder(ctx context.Context, id, name string) (vault.Folder, error) {
	enc, err := s.Enc(name)
	if err != nil {
		return vault.Folder{}, err
	}
	var w WireFolder
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/folders/"+id, map[string]any{"name": enc}, nil, &w); err != nil {
		return vault.Folder{}, err
	}
	decoded, err := s.Dec(w.Name)
	if err != nil {
		return vault.Folder{}, err
	}
	s.upsertWireFolder(w)
	return vault.Folder{ID: w.ID, Name: decoded}, nil
}

func (s *Session) DeleteFolder(ctx context.Context, id string) error {
	if err := s.API.do(ctx, "DELETE", s.API.ep.API+"/folders/"+id, nil, nil, nil); err != nil {
		return err
	}
	s.removeWireFolder(id)
	return nil
}

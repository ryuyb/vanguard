package bitwarden

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// DefaultImportBatchSize is the maximum number of ciphers submitted in a
// single POST /api/ciphers/import request.
const DefaultImportBatchSize = 500

// ImportAttachmentEntry holds one decrypted file to upload after cipher creation.
type ImportAttachmentEntry struct {
	FileName string
	Data     []byte
}

// ImportItemEntry pairs a plaintext cipher with its resolved target folder path
// and optional attachments extracted from a ZIP or .1pux archive.
type ImportItemEntry struct {
	Cipher      vault.Cipher
	FolderPath  string
	Attachments []ImportAttachmentEntry
}

// ImportProgress reports batch upload progress during ImportVault.
type ImportProgress struct {
	Batch        int
	TotalBatches int
	Done         int
	Total        int
}

// VerifyMasterPassword checks password against the session's wrapped user key
// without mutating any keys or session state.
func (s *Session) VerifyMasterPassword(password string) error {
	if s == nil || s.EncryptedUserKey == "" || s.Email == "" {
		return errors.New("no active account session")
	}
	mk, err := crypto.DeriveMasterKey(password, s.Email, s.KDF)
	if err != nil {
		return err
	}
	defer clear(mk)
	enc, mac := crypto.StretchMasterKey(mk)
	defer clear(enc)
	defer clear(mac)
	uk, err := crypto.DecryptBytes(s.EncryptedUserKey, enc, mac)
	if err != nil || len(uk) != 64 {
		return errors.New("incorrect master password")
	}
	clear(uk)
	return nil
}

// Imports place ciphers in folders through folderRelationships, not through
// each cipher's folderId: Vaultwarden assigns a cipher's folder from the
// relationship and writes nil when there is none, so the cipher's own
// folderId is ignored. The folders those relationships point at are sent in
// the same request; a current server reuses one that carries an existing id,
// an older one (1.30.5) ignores the id and creates a duplicate per entry,
// which is why ImportVault only puts folder-bound ciphers through the import
// endpoint when the server reuses ids (see supportsImportFolderIDs).

// ImportCiphersBatch submits a single batch of already-folder-resolved ciphers
// to POST /api/ciphers/import. Folder names are taken from the session's
// snapshot (folder id -> encrypted name); a cipher whose folder is not in the
// snapshot is sent without a folder relation.
func (s *Session) ImportCiphersBatch(ctx context.Context, ciphers []vault.Cipher) error {
	if s.Locked() {
		return errors.New("session is locked")
	}
	if len(ciphers) == 0 {
		return nil
	}
	// On a server that does not reuse folder ids (1.30.5 and earlier) the
	// import request would create a duplicate folder for every cipher's
	// folder, so those ciphers are created one by one with CreateCipher,
	// which takes the folder id directly.
	if !s.API.supportsImportFolderIDs() {
		loose := make([]vault.Cipher, 0, len(ciphers))
		for _, c := range ciphers {
			if c.FolderID == "" {
				loose = append(loose, c)
				continue
			}
			if _, err := s.CreateCipher(ctx, c); err != nil {
				return fmt.Errorf("create cipher %q in folder: %w", c.Name, err)
			}
		}
		ciphers = loose
	}
	return s.importCiphersBatch(ctx, ciphers, s.wireFolderNames())
}

// importCiphersBatch is ImportCiphersBatch with the encrypted name of each
// folder known up front (folder id -> encrypted name), which ImportVault can
// supply for folders it creates itself without a sync in between.
func (s *Session) importCiphersBatch(ctx context.Context, ciphers []vault.Cipher, folderEnc map[string]string) error {
	if s.Locked() {
		return errors.New("session is locked")
	}
	if len(ciphers) == 0 {
		return nil
	}
	encrypted := make([]map[string]any, 0, len(ciphers))
	for _, c := range ciphers {
		body, err := s.encryptCipher(c)
		if err != nil {
			return fmt.Errorf("encrypt cipher %q: %w", c.Name, err)
		}
		encrypted = append(encrypted, body)
	}

	folderIDs := make([]string, 0)
	folderIndex := map[string]int{}
	relationships := make([]map[string]int, 0, len(ciphers))
	for i, c := range ciphers {
		if c.FolderID == "" {
			continue
		}
		idx, ok := folderIndex[c.FolderID]
		if !ok {
			if folderEnc[c.FolderID] == "" {
				continue
			}
			idx = len(folderIDs)
			folderIndex[c.FolderID] = idx
			folderIDs = append(folderIDs, c.FolderID)
		}
		relationships = append(relationships, map[string]int{"key": i, "value": idx})
	}
	folders := make([]map[string]any, 0, len(folderIDs))
	for _, id := range folderIDs {
		folders = append(folders, map[string]any{"id": id, "name": folderEnc[id]})
	}

	payload := map[string]any{
		"folders":             folders,
		"ciphers":             encrypted,
		"folderRelationships": relationships,
	}

	err := s.API.doWithTimeout(ctx, http.MethodPost, s.API.ep.API+"/ciphers/import", payload, 120*time.Second)
	if err != nil && IsAuthRejected(err) && s.HasRefreshToken() {
		if rerr := s.EnsureToken(ctx); rerr == nil {
			err = s.API.doWithTimeout(ctx, http.MethodPost, s.API.ep.API+"/ciphers/import", payload, 120*time.Second)
		}
	}
	return err
}

// wireFolderNames maps each folder in the session's snapshot to its
// encrypted name, as the import request expects. The map is a fresh copy.
func (s *Session) wireFolderNames() map[string]string {
	s.snapMu.Lock()
	defer s.snapMu.Unlock()
	out := make(map[string]string, len(s.snapshot.Folders))
	for _, f := range s.snapshot.Folders {
		out[f.ID] = f.Name
	}
	return out
}

// ImportVault creates missing folders once (parent paths first) and uploads
// items in batches via POST /api/ciphers/import.
func (s *Session) ImportVault(
	ctx context.Context,
	existingFolders []vault.Folder,
	newFolderPaths []string,
	items []ImportItemEntry,
	batchSize int,
	onProgress func(ImportProgress),
) (int, error) {
	if s.Locked() {
		return 0, errors.New("session is locked")
	}
	if batchSize <= 0 {
		batchSize = DefaultImportBatchSize
	}

	folderIDByPath := make(map[string]string, len(existingFolders)+len(newFolderPaths))
	folderEnc := make(map[string]string, len(existingFolders)+len(newFolderPaths))
	for _, f := range existingFolders {
		folderIDByPath[f.Name] = f.ID
		enc, err := s.Enc(f.Name)
		if err != nil {
			return 0, err
		}
		folderEnc[f.ID] = enc
	}

	for _, path := range newFolderPaths {
		if path == "" {
			continue
		}
		if _, exists := folderIDByPath[path]; exists {
			continue
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		f, err := s.CreateFolder(ctx, path)
		if err != nil && IsAuthRejected(err) && s.HasRefreshToken() {
			if rerr := s.EnsureToken(ctx); rerr == nil {
				f, err = s.CreateFolder(ctx, path)
			}
		}
		if err != nil {
			return 0, fmt.Errorf("create folder %q: %w", path, err)
		}
		folderIDByPath[f.Name] = f.ID
		if enc, encErr := s.Enc(f.Name); encErr == nil {
			folderEnc[f.ID] = enc
		}
	}

	if len(items) == 0 {
		return 0, nil
	}

	// A cipher with a folder can only ride the import endpoint when the
	// server reuses folder ids: otherwise the folder it is related to would
	// be created again as a duplicate (see supportsImportFolderIDs). Those
	// ciphers, like the ones with attachments, are created with CreateCipher,
	// which takes the folder id directly.
	importFolders := s.API.supportsImportFolderIDs()
	var batchCiphers []vault.Cipher
	var attItems []struct {
		cipher vault.Cipher
		atts   []ImportAttachmentEntry
	}
	for _, it := range items {
		c := it.Cipher
		c.ID = ""
		if it.FolderPath != "" {
			c.FolderID = folderIDByPath[it.FolderPath]
		} else {
			c.FolderID = ""
		}
		if len(it.Attachments) > 0 || (c.FolderID != "" && !importFolders) {
			attItems = append(attItems, struct {
				cipher vault.Cipher
				atts   []ImportAttachmentEntry
			}{cipher: c, atts: it.Attachments})
		} else {
			batchCiphers = append(batchCiphers, c)
		}
	}

	total := len(items)
	batchCount := (len(batchCiphers) + batchSize - 1) / batchSize
	totalBatches := batchCount
	if len(attItems) > 0 {
		totalBatches++
	}
	if totalBatches == 0 {
		totalBatches = 1
	}

	done := 0
	for b := range batchCount {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		start := b * batchSize
		end := min(start+batchSize, len(batchCiphers))
		if onProgress != nil {
			onProgress(ImportProgress{
				Batch:        b + 1,
				TotalBatches: totalBatches,
				Done:         done,
				Total:        total,
			})
		}
		if err := s.importCiphersBatch(ctx, batchCiphers[start:end], folderEnc); err != nil {
			return done, err
		}
		done += end - start
		if onProgress != nil {
			onProgress(ImportProgress{
				Batch:        b + 1,
				TotalBatches: totalBatches,
				Done:         done,
				Total:        total,
			})
		}
	}

	// Items with attachments are created via CreateCipher so we receive their
	// server-assigned cipher IDs and can immediately upload each attachment.
	for _, ai := range attItems {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		if onProgress != nil {
			onProgress(ImportProgress{
				Batch:        totalBatches,
				TotalBatches: totalBatches,
				Done:         done,
				Total:        total,
			})
		}
		created, err := s.CreateCipher(ctx, ai.cipher)
		if err != nil {
			return done, fmt.Errorf("create cipher %q: %w", ai.cipher.Name, err)
		}
		for _, att := range ai.atts {
			if _, err := s.UploadAttachment(ctx, created.ID, att.FileName, att.Data); err != nil {
				return done, fmt.Errorf("upload attachment %q for %q: %w", att.FileName, ai.cipher.Name, err)
			}
		}
		done++
		if onProgress != nil {
			onProgress(ImportProgress{
				Batch:        totalBatches,
				TotalBatches: totalBatches,
				Done:         done,
				Total:        total,
			})
		}
	}
	return done, nil
}

// doWithTimeout sends a JSON request with an explicit HTTP client timeout
// (used for bulk import requests that may take longer than standard 30s CRUD).
func (c *Client) doWithTimeout(ctx context.Context, method, rawURL string, body any, timeout time.Duration) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Bitwarden-Client-Version", clientVersion)
	req.Header.Set("Device-Type", fmt.Sprint(deviceType()))
	if tok := c.currentAccess(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	httpClient := *c.http
	if timeout > httpClient.Timeout {
		httpClient.Timeout = timeout
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach the server: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized && c.onUnauthorized != nil {
		c.onUnauthorized()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, data)
	}
	return nil
}

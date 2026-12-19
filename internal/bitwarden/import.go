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

// ImportCiphersBatch submits a single batch of already-folder-resolved ciphers
// to POST /api/ciphers/import.
func (s *Session) ImportCiphersBatch(ctx context.Context, ciphers []vault.Cipher) error {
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
	payload := map[string]any{
		"folders":             []any{},
		"ciphers":             encrypted,
		"folderRelationships": []any{},
	}

	err := s.API.doWithTimeout(ctx, http.MethodPost, s.API.ep.API+"/ciphers/import", payload, 120*time.Second)
	if err != nil && IsAuthRejected(err) && s.HasRefreshToken() {
		if rerr := s.EnsureToken(ctx); rerr == nil {
			err = s.API.doWithTimeout(ctx, http.MethodPost, s.API.ep.API+"/ciphers/import", payload, 120*time.Second)
		}
	}
	return err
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
	for _, f := range existingFolders {
		folderIDByPath[f.Name] = f.ID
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
	}

	if len(items) == 0 {
		return 0, nil
	}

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
		if len(it.Attachments) > 0 {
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
	for b := 0; b < batchCount; b++ {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		start := b * batchSize
		end := start + batchSize
		if end > len(batchCiphers) {
			end = len(batchCiphers)
		}
		if onProgress != nil {
			onProgress(ImportProgress{
				Batch:        b + 1,
				TotalBatches: totalBatches,
				Done:         done,
				Total:        total,
			})
		}
		if err := s.ImportCiphersBatch(ctx, batchCiphers[start:end]); err != nil {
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

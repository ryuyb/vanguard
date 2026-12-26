package bitwarden

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// MaxAttachmentBytes is the maximum encrypted attachment payload size (100 MiB).
const MaxAttachmentBytes = 100 << 20

// ErrAttachmentTooLarge is returned when an attachment exceeds MaxAttachmentBytes.
var ErrAttachmentTooLarge = errors.New("attachment exceeds maximum size")

const (
	fileUploadDirect = 0
	fileUploadAzure  = 1
)

type attachmentUploadResponse struct {
	AttachmentID   string      `json:"attachmentId"`
	URL            string      `json:"url"`
	FileUploadType int         `json:"fileUploadType"`
	CipherResponse *WireCipher `json:"cipherResponse"`
}

// UploadAttachment encrypts plain with a fresh per-attachment 64-byte symmetric
// key, registers metadata via POST /api/ciphers/{id}/attachment/v2, uploads the
// encrypted binary via Direct multipart (type 0) or Azure PUT (type 1), and
// returns the refreshed cipher.
func (s *Session) UploadAttachment(ctx context.Context, cipherID, fileName string, plain []byte) (vault.Cipher, error) {
	if s.Locked() {
		return vault.Cipher{}, errors.New("session is locked")
	}
	if cipherID == "" {
		return vault.Cipher{}, errors.New("missing cipher ID")
	}
	if strings.TrimSpace(fileName) == "" {
		return vault.Cipher{}, errors.New("attachment file name is empty")
	}
	if len(plain) > MaxAttachmentBytes {
		return vault.Cipher{}, fmt.Errorf("attachment exceeds maximum size (%d MB)", MaxAttachmentBytes>>20)
	}

	kp, err := s.cipherKeyPairForID(cipherID)
	if err != nil {
		return vault.Cipher{}, err
	}
	attKeyRaw, err := crypto.NewUserKey()
	if err != nil {
		return vault.Cipher{}, err
	}
	defer clear(attKeyRaw)
	attSym, err := crypto.ParseSymmetricKey(attKeyRaw)
	if err != nil {
		return vault.Cipher{}, err
	}
	defer attSym.Clear()

	encKeyStr, err := kp.wrapSymmetricKey(attSym)
	if err != nil {
		return vault.Cipher{}, err
	}
	encName, err := kp.encStr(fileName)
	if err != nil {
		return vault.Cipher{}, err
	}
	encData, err := attSym.EncryptFileBytes(plain)
	if err != nil {
		return vault.Cipher{}, err
	}

	reqBody := map[string]any{
		"fileName": encName,
		"fileSize": len(encData),
		"key":      encKeyStr,
	}
	var upResp attachmentUploadResponse
	endpoint := s.API.ep.API + "/ciphers/" + cipherID + "/attachment/v2"
	err = s.API.do(ctx, http.MethodPost, endpoint, reqBody, nil, &upResp)
	if err != nil && IsAuthRejected(err) && s.HasRefreshToken() {
		if rerr := s.EnsureToken(ctx); rerr == nil {
			err = s.API.do(ctx, http.MethodPost, endpoint, reqBody, nil, &upResp)
		}
	}
	if err != nil {
		return vault.Cipher{}, err
	}

	attID := upResp.AttachmentID
	if attID == "" {
		return vault.Cipher{}, errors.New("server did not return an attachmentId")
	}

	switch upResp.FileUploadType {
	case fileUploadDirect:
		uploadURL := s.resolveDirectUploadURL(upResp.URL, cipherID, attID)
		if err := s.uploadAttachmentDirect(ctx, uploadURL, encName, encData); err != nil {
			return vault.Cipher{}, err
		}
	case fileUploadAzure:
		uploadURL := s.resolveServerURL(upResp.URL)
		if uploadURL == "" {
			return vault.Cipher{}, errors.New("server did not return an Azure upload URL")
		}
		if err := s.uploadAttachmentAzure(ctx, uploadURL, encData); err != nil {
			return vault.Cipher{}, err
		}
	default:
		return vault.Cipher{}, fmt.Errorf("unsupported attachment upload type %d", upResp.FileUploadType)
	}

	// Prefer the cipherResponse returned by v2 if it already includes the new
	// attachment; otherwise fetch the latest cipher from the server.
	if upResp.CipherResponse != nil && upResp.CipherResponse.ID != "" {
		hasAtt := false
		for _, a := range upResp.CipherResponse.Attachments {
			if a.ID == attID {
				hasAtt = true
				break
			}
		}
		if hasAtt {
			out, err := s.decryptCipher(*upResp.CipherResponse)
			if err != nil {
				return vault.Cipher{}, err
			}
			s.upsertWireCipher(*upResp.CipherResponse)
			return out, nil
		}
	}
	return s.GetCipher(ctx, cipherID)
}

func (s *Session) uploadAttachmentDirect(ctx context.Context, rawURL, encName string, encData []byte) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("data", encName)
	if err != nil {
		return err
	}
	if _, err := part.Write(encData); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body.Bytes()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Bitwarden-Client-Version", clientVersion)
	req.Header.Set("Device-Type", fmt.Sprint(deviceType()))
	if tok := s.API.currentAccess(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	httpClient := *s.API.http
	if httpClient.Timeout < 120*time.Second {
		httpClient.Timeout = 120 * time.Second
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("could not upload attachment: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized && s.API.onUnauthorized != nil {
		s.API.onUnauthorized()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, data)
	}
	return nil
}

func (s *Session) uploadAttachmentAzure(ctx context.Context, rawURL string, encData []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, rawURL, bytes.NewReader(encData))
	if err != nil {
		return err
	}
	req.Header.Set("x-ms-blob-type", "BlockBlob")
	req.Header.Set("Content-Type", "application/octet-stream")

	httpClient := *s.API.http
	if httpClient.Timeout < 120*time.Second {
		httpClient.Timeout = 120 * time.Second
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("could not upload attachment to storage: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, data)
	}
	return nil
}

// GetCipher fetches a single cipher from GET /api/ciphers/{id} and refreshes
// the local snapshot.
func (s *Session) GetCipher(ctx context.Context, id string) (vault.Cipher, error) {
	if s.Locked() {
		return vault.Cipher{}, errors.New("session is locked")
	}
	var w WireCipher
	err := s.API.do(ctx, http.MethodGet, s.API.ep.API+"/ciphers/"+id, nil, nil, &w)
	if err != nil && IsAuthRejected(err) && s.HasRefreshToken() {
		if rerr := s.EnsureToken(ctx); rerr == nil {
			err = s.API.do(ctx, http.MethodGet, s.API.ep.API+"/ciphers/"+id, nil, nil, &w)
		}
	}
	if err != nil {
		return vault.Cipher{}, err
	}
	out, err := s.decryptCipher(w)
	if err != nil {
		return vault.Cipher{}, err
	}
	s.upsertWireCipher(w)
	return out, nil
}

// DownloadAttachment fetches the fresh signed URL for att via
// GET /api/ciphers/{cipherID}/attachment/{attID}, downloads the encrypted
// binary blob, and decrypts it locally.
func (s *Session) DownloadAttachment(ctx context.Context, cipherID string, att vault.Attachment) ([]byte, error) {
	if s.Locked() {
		return nil, errors.New("session is locked")
	}
	if cipherID == "" || att.ID == "" {
		return nil, errors.New("missing cipher or attachment ID")
	}

	var meta WireAttachment
	endpoint := s.API.ep.API + "/ciphers/" + cipherID + "/attachment/" + att.ID
	err := s.API.do(ctx, http.MethodGet, endpoint, nil, nil, &meta)
	if err != nil && IsAuthRejected(err) && s.HasRefreshToken() {
		if rerr := s.EnsureToken(ctx); rerr == nil {
			err = s.API.do(ctx, http.MethodGet, endpoint, nil, nil, &meta)
		}
	}
	if err != nil {
		return nil, err
	}

	downloadURL := s.resolveServerURL(meta.URL)
	if downloadURL == "" {
		downloadURL = s.resolveServerURL(att.URL)
	}
	if downloadURL == "" {
		return nil, errors.New("server did not return an attachment download URL")
	}

	blob, err := s.fetchAttachmentBlob(ctx, downloadURL)
	if err != nil {
		return nil, err
	}

	keyStr := derefString(meta.Key)
	if keyStr == "" {
		keyStr = att.Key
	}
	kp, err := s.cipherKeyPairForID(cipherID)
	if err != nil {
		return nil, err
	}
	var attSym *crypto.SymmetricKey
	if keyStr != "" {
		attSym, err = kp.unwrapSymmetricKey(keyStr)
		if err != nil {
			return nil, errors.New("could not decrypt attachment key")
		}
		defer attSym.Clear()
	} else {
		// Legacy Bitwarden attachments without a per-attachment key use the cipher's key.
		attSym, err = kp.symmetricKey()
		if err != nil {
			return nil, err
		}
	}

	return attSym.DecryptFileBytes(blob)
}

func (s *Session) fetchAttachmentBlob(ctx context.Context, rawURL string) ([]byte, error) {
	doFetch := func(withBearer bool) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		if withBearer {
			if tok := s.API.currentAccess(); tok != "" {
				req.Header.Set("Authorization", "Bearer "+tok)
			}
		}
		httpClient := *s.API.http
		if httpClient.Timeout < 120*time.Second {
			httpClient.Timeout = 120 * time.Second
		}
		return httpClient.Do(req)
	}

	resp, err := doFetch(false)
	if err != nil {
		return nil, fmt.Errorf("could not download attachment: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized && s.isSameHost(rawURL) {
		_ = resp.Body.Close()
		resp, err = doFetch(true)
		if err != nil {
			return nil, fmt.Errorf("could not download attachment: %w", err)
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return nil, parseAPIError(resp.StatusCode, errBody)
	}

	blob, err := io.ReadAll(io.LimitReader(resp.Body, MaxAttachmentBytes+1024))
	if err != nil {
		return nil, err
	}
	return blob, nil
}

// DeleteAttachment removes an attachment from cipherID on the server and
// updates the local snapshot.
func (s *Session) DeleteAttachment(ctx context.Context, cipherID, attachmentID string) error {
	if s.Locked() {
		return errors.New("session is locked")
	}
	endpoint := s.API.ep.API + "/ciphers/" + cipherID + "/attachment/" + attachmentID
	err := s.API.do(ctx, http.MethodDelete, endpoint, nil, nil, nil)
	if err != nil && IsAuthRejected(err) && s.HasRefreshToken() {
		if rerr := s.EnsureToken(ctx); rerr == nil {
			err = s.API.do(ctx, http.MethodDelete, endpoint, nil, nil, nil)
		}
	}
	if err != nil {
		return err
	}
	s.removeWireAttachment(cipherID, attachmentID)
	return nil
}

func (s *Session) removeWireAttachment(cipherID, attachmentID string) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		for i := range snap.Ciphers {
			if snap.Ciphers[i].ID != cipherID {
				continue
			}
			atts := snap.Ciphers[i].Attachments
			out := atts[:0]
			for _, a := range atts {
				if a.ID != attachmentID {
					out = append(out, a)
				}
			}
			snap.Ciphers[i].Attachments = out
			patchRaw(&snap.Ciphers[i], func(m map[string]any) {
				list, ok := m["attachments"].([]any)
				if !ok {
					return
				}
				kept := make([]any, 0, len(list))
				for _, raw := range list {
					if obj, ok := raw.(map[string]any); ok && obj["id"] == attachmentID {
						continue
					}
					kept = append(kept, raw)
				}
				m["attachments"] = kept
			})
			return
		}
	})
}

func (s *Session) resolveServerURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if u.IsAbs() {
		return raw
	}
	base, err := url.Parse(s.API.server)
	if err != nil {
		return raw
	}
	return base.ResolveReference(u).String()
}

// resolveDirectUploadURL is where the v2 upload response's `url` points for
// FileUploadType Direct. Vaultwarden answers "/ciphers/{id}/attachment/{attId}"
// (no "/api" prefix), a path relative to the API base, and the official
// clients post to `${apiUrl}/ciphers/...` themselves. A server that already
// gives an absolute or "/api"-prefixed URL is used as it is; an empty one
// falls back to the same API path the official clients build.
func (s *Session) resolveDirectUploadURL(raw, cipherID, attID string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return s.API.ep.API + "/ciphers/" + cipherID + "/attachment/" + attID
	}
	if !strings.Contains(raw, "://") && strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "/api/") {
		// A path the server meant relative to the API base, like
		// Vaultwarden's "/ciphers/...": resolve it under the API endpoint.
		return strings.TrimRight(s.API.ep.API, "/") + raw
	}
	return s.resolveServerURL(raw)
}

// cipherKeyPairForID resolves the encryption keys for cipherID from the
// latest snapshot (handling organization keys and per-cipher keys), falling
// back to the personal user key when the cipher is not cached yet.
func (s *Session) cipherKeyPairForID(cipherID string) (keyPair, error) {
	if w, ok := s.wireCipherByID(cipherID); ok {
		return s.cipherKeyPair(derefString(w.OrganizationID), derefString(w.Key))
	}
	return s.cipherKeyPair("", "")
}

func (s *Session) isSameHost(raw string) bool {
	u, err1 := url.Parse(raw)
	base, err2 := url.Parse(s.API.server)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(u.Host, base.Host)
}

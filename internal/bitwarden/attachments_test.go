package bitwarden

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

func TestAttachmentUploadDownloadDeleteDirectV2(t *testing.T) {
	sess := newTestUnlockedSession(t, "https://vault.example.test", "u@example.com", "pw")

	var (
		storedBlob    []byte
		storedMeta    WireAttachment
		deletedCalled bool
	)

	sess.API.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers/c-1/attachment/v2":
			var req struct {
				FileName string `json:"fileName"`
				FileSize int64  `json:"fileSize"`
				Key      string `json:"key"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader(err.Error()))}, nil
			}
			k := req.Key
			storedMeta = WireAttachment{
				ID:       "att-42",
				URL:      "/attachments/c-1/att-42?t=signed",
				FileName: req.FileName,
				Size:     FlexSize(req.FileSize),
				SizeName: "1.0 KB",
				Key:      &k,
			}
			encName, _ := sess.Enc("Test Item")
			resp := attachmentUploadResponse{
				AttachmentID:   "att-42",
				URL:            "/api/ciphers/c-1/attachment/att-42",
				FileUploadType: fileUploadDirect,
				CipherResponse: &WireCipher{
					ID:          "c-1",
					Type:        int(vault.TypeNote),
					Name:        encName,
					Attachments: []WireAttachment{storedMeta},
				},
			}
			raw, _ := json.Marshal(resp)
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil

		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers/c-1/attachment/att-42":
			mr, err := r.MultipartReader()
			if err != nil {
				return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader(err.Error()))}, nil
			}
			part, err := mr.NextPart()
			if err != nil {
				return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader(err.Error()))}, nil
			}
			storedBlob, _ = io.ReadAll(part)
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil

		case r.Method == http.MethodGet && r.URL.Path == "/api/ciphers/c-1/attachment/att-42":
			raw, _ := json.Marshal(storedMeta)
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil

		case r.Method == http.MethodGet && r.URL.Path == "/attachments/c-1/att-42":
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(storedBlob))}, nil

		case r.Method == http.MethodDelete && r.URL.Path == "/api/ciphers/c-1/attachment/att-42":
			deletedCalled = true
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil

		default:
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil
		}
	})

	plain := []byte("top-secret recovery codes\n1234-5678\n")
	updated, err := sess.UploadAttachment(context.Background(), "c-1", "recovery.txt", plain)
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}
	if len(updated.Attachments) != 1 || updated.Attachments[0].FileName != "recovery.txt" || updated.Attachments[0].ID != "att-42" {
		t.Fatalf("updated attachments = %+v", updated.Attachments)
	}
	if len(storedBlob) == 0 || bytes.Equal(storedBlob, plain) {
		t.Fatal("stored blob must be encrypted")
	}

	got, err := sess.DownloadAttachment(context.Background(), "c-1", updated.Attachments[0])
	if err != nil {
		t.Fatalf("DownloadAttachment: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("downloaded = %q, want %q", got, plain)
	}

	if err := sess.DeleteAttachment(context.Background(), "c-1", "att-42"); err != nil {
		t.Fatalf("DeleteAttachment: %v", err)
	}
	if !deletedCalled {
		t.Fatal("DELETE endpoint was not called")
	}
	snap := sess.Snapshot()
	if len(snap.Ciphers) != 1 || len(snap.Ciphers[0].Attachments) != 0 {
		t.Fatalf("snapshot did not remove attachment: %+v", snap.Ciphers)
	}
}

func TestAttachmentUploadAzureAndLegacyDownload(t *testing.T) {
	sess := newTestUnlockedSession(t, "https://vault.example.test", "u@example.com", "pw")

	var (
		azurePutCalled bool
		azureBlob      []byte
		encName        string
	)
	encName, _ = sess.Enc("cloud.pdf")

	sess.API.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers/c-2/attachment/v2":
			var req struct {
				FileName string `json:"fileName"`
				FileSize int64  `json:"fileSize"`
				Key      string `json:"key"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			k := req.Key
			resp := attachmentUploadResponse{
				AttachmentID:   "att-az",
				URL:            "https://blob.core.windows.net/attachments/c-2/att-az?sig=abc",
				FileUploadType: fileUploadAzure,
				CipherResponse: &WireCipher{
					ID:   "c-2",
					Type: int(vault.TypeNote),
					Name: encName,
					Attachments: []WireAttachment{{
						ID:       "att-az",
						FileName: req.FileName,
						Size:     FlexSize(req.FileSize),
						Key:      &k,
					}},
				},
			}
			raw, _ := json.Marshal(resp)
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil

		case r.Method == http.MethodPut && r.URL.Host == "blob.core.windows.net":
			if r.Header.Get("x-ms-blob-type") != "BlockBlob" {
				t.Errorf("missing Azure BlockBlob header")
			}
			if r.Header.Get("Authorization") != "" {
				t.Errorf("must not send Bearer auth to Azure blob host")
			}
			azurePutCalled = true
			azureBlob, _ = io.ReadAll(r.Body)
			return &http.Response{StatusCode: http.StatusCreated, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil

		case r.Method == http.MethodGet && r.URL.Path == "/api/ciphers/c-2/attachment/att-legacy":
			raw, _ := json.Marshal(WireAttachment{
				ID:       "att-legacy",
				URL:      "https://blob.core.windows.net/attachments/c-2/att-legacy?sig=xyz",
				FileName: encName,
				Size:     FlexSize(len(azureBlob)),
				Key:      nil, // legacy attachment uses user key directly
			})
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil

		case r.Method == http.MethodGet && r.URL.Path == "/attachments/c-2/att-legacy":
			legacyBlob, _ := crypto.EncryptFileBytes([]byte("legacy-bytes"), sess.encKey, sess.macKey)
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(legacyBlob))}, nil

		default:
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil
		}
	})

	if _, err := sess.UploadAttachment(context.Background(), "c-2", "cloud.pdf", []byte("%PDF-1.7")); err != nil {
		t.Fatalf("Azure UploadAttachment: %v", err)
	}
	if !azurePutCalled || len(azureBlob) == 0 {
		t.Fatal("Azure PUT did not receive encrypted blob")
	}

	got, err := sess.DownloadAttachment(context.Background(), "c-2", vault.Attachment{ID: "att-legacy"})
	if err != nil {
		t.Fatalf("legacy DownloadAttachment: %v", err)
	}
	if string(got) != "legacy-bytes" {
		t.Fatalf("legacy content = %q, want legacy-bytes", got)
	}
}

// TestUploadAttachmentRelativeV2URL: Vaultwarden's attachment/v2 answer
// points at "/ciphers/{id}/attachment/{attId}" (no "/api" prefix), a path
// under the API base, and the blob is posted there rather than at the origin.
func TestUploadAttachmentRelativeV2URL(t *testing.T) {
	sess := newTestUnlockedSession(t, "https://vault.example.test", "u@example.com", "pw")
	var uploadPath string
	encName, _ := sess.Enc("note.txt")
	encFile, _ := sess.Enc("note.txt")
	sess.API.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers/c-1/attachment/v2":
			k := "key"
			resp := map[string]any{
				"attachmentId":   "att-9",
				"url":            "/ciphers/c-1/attachment/att-9",
				"fileUploadType": fileUploadDirect,
				"cipherResponse": WireCipher{
					ID: "c-1", Type: int(vault.TypeNote), Name: encName,
					Attachments: []WireAttachment{{ID: "att-9", FileName: encFile, Key: &k}},
				},
			}
			raw, _ := json.Marshal(resp)
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/attachment/att-9"):
			uploadPath = r.URL.Path
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil
		}
	})
	if _, err := sess.UploadAttachment(context.Background(), "c-1", "note.txt", []byte("data")); err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}
	if uploadPath != "/api/ciphers/c-1/attachment/att-9" {
		t.Fatalf("upload path = %q, want /api/ciphers/c-1/attachment/att-9", uploadPath)
	}
}

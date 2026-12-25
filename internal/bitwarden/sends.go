package bitwarden

import (
	"bytes"
	"context"
	"encoding/json"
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

// MaxSendFileBytes is the maximum plaintext size allowed for a File Send (100 MiB).
const MaxSendFileBytes = 100 << 20

// ErrSendFileTooLarge is returned when a file exceeds MaxSendFileBytes.
var ErrSendFileTooLarge = errors.New("send file exceeds maximum size")

type WireSendText struct {
	Text   string `json:"text"`
	Hidden bool   `json:"hidden"`
}

type WireSendFile struct {
	ID       string   `json:"id,omitempty"`
	FileName string   `json:"fileName"`
	Size     FlexSize `json:"size,omitempty"`
	SizeName string   `json:"sizeName,omitempty"`
}

// SendAuthType values as Bitwarden numbers them on a Send write (the
// required authType of Vaultwarden 1.38+ / Bitwarden 2026.7+): what a
// recipient must pass before the Send's content is released. Older servers
// ignore the field.
const (
	sendAuthTypeEmail    = 0 // a code emailed to the Send's allowed addresses
	sendAuthTypePassword = 1 // the Send password
	sendAuthTypeNone     = 2 // nothing
)

type WireSend struct {
	ID             string  `json:"id"`
	AccessID       string  `json:"accessId"`
	Type           int     `json:"type"`
	Name           string  `json:"name"`
	Notes          *string `json:"notes"`
	Key            string  `json:"key"`
	MaxAccessCount *int    `json:"maxAccessCount"`
	AccessCount    int     `json:"accessCount"`
	RevisionDate   string  `json:"revisionDate"`
	ExpirationDate *string `json:"expirationDate"`
	DeletionDate   string  `json:"deletionDate"`
	Password       *string `json:"password"`
	// AuthType is the server's record of the Send's recipient check, and
	// Emails holds the addresses an email-verified Send allows. Servers
	// before 1.37.5 do not send AuthType.
	AuthType  *int          `json:"authType,omitempty"`
	Emails    *string       `json:"emails,omitempty"`
	Disabled  bool          `json:"disabled"`
	HideEmail bool          `json:"hideEmail"`
	Text      *WireSendText `json:"text"`
	File      *WireSendFile `json:"file"`
	Object    string        `json:"object,omitempty"`
}

type sendFileUploadV2Response struct {
	FileUploadType int       `json:"fileUploadType"`
	URL            string    `json:"url"`
	SendResponse   *WireSend `json:"sendResponse"`
}

type sendFileDownloadResponse struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// WebVaultURL returns the web vault origin used to construct shareable Send
// links ({webVault}/#/send/{accessId}/{key}).
func (s *Session) WebVaultURL() string {
	if s.API == nil {
		return ""
	}
	if s.API.ep.Vault != "" {
		return strings.TrimRight(s.API.ep.Vault, "/")
	}
	return strings.TrimRight(s.API.server, "/")
}

func (s *Session) decryptSends(wire []WireSend) []vault.Send {
	if len(wire) == 0 {
		return nil
	}
	out := make([]vault.Send, 0, len(wire))
	for _, w := range wire {
		dec, err := s.decryptSend(w)
		if err != nil {
			continue
		}
		out = append(out, dec)
	}
	return out
}

func (s *Session) decryptSend(w WireSend) (vault.Send, error) {
	enc, mac := s.keys()
	if len(enc) != 32 || len(mac) != 32 {
		return vault.Send{}, errors.New("session is locked")
	}
	sendKey, err := crypto.DecryptBytes(w.Key, enc, mac)
	if err != nil {
		return vault.Send{}, fmt.Errorf("decrypt send key: %w", err)
	}
	return decryptSendWithKey(w, sendKey)
}

func decryptSendWithKey(w WireSend, sendKey []byte) (vault.Send, error) {
	sEnc, sMac, err := crypto.StretchSendKey(sendKey)
	if err != nil {
		return vault.Send{}, err
	}
	kp := keyPair{enc: sEnc, mac: sMac}

	name, err := kp.dec(w.Name)
	if err != nil {
		return vault.Send{}, fmt.Errorf("decrypt send name: %w", err)
	}
	notes, err := kp.decOpt(w.Notes)
	if err != nil {
		return vault.Send{}, fmt.Errorf("decrypt send notes: %w", err)
	}

	out := vault.Send{
		ID:             w.ID,
		AccessID:       w.AccessID,
		Type:           vault.SendType(w.Type),
		Name:           name,
		Notes:          notes,
		Key:            append([]byte(nil), sendKey...),
		URLKey:         crypto.EncodeSendURLKey(sendKey),
		MaxAccessCount: cloneIntPtr(w.MaxAccessCount),
		AccessCount:    w.AccessCount,
		RevisionDate:   parseWireTime(w.RevisionDate),
		DeletionDate:   parseWireTime(w.DeletionDate),
		HasPassword:    w.Password != nil && *w.Password != "",
		Disabled:       w.Disabled,
		HideEmail:      w.HideEmail,
	}
	if w.ExpirationDate != nil && *w.ExpirationDate != "" {
		if t := parseWireTime(*w.ExpirationDate); !t.IsZero() {
			out.ExpirationDate = &t
		}
	}
	if w.Text != nil {
		txt, err := kp.dec(w.Text.Text)
		if err != nil {
			return vault.Send{}, fmt.Errorf("decrypt send text: %w", err)
		}
		out.Text = &vault.SendText{
			Text:   txt,
			Hidden: w.Text.Hidden,
		}
	}
	if w.File != nil {
		fname, err := kp.dec(w.File.FileName)
		if err != nil {
			return vault.Send{}, fmt.Errorf("decrypt send file name: %w", err)
		}
		out.File = &vault.SendFile{
			ID:       w.File.ID,
			FileName: fname,
			Size:     int64(w.File.Size),
			SizeName: w.File.SizeName,
		}
	}
	return out, nil
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (s *Session) buildSendPayload(send vault.Send, sendKey []byte, password string, fileName string, fileLength int) (map[string]any, string, error) {
	uEnc, uMac := s.keys()
	if len(uEnc) != 32 || len(uMac) != 32 {
		return nil, "", errors.New("session is locked")
	}
	wrappedKey, err := crypto.EncryptBytes(sendKey, uEnc, uMac)
	if err != nil {
		return nil, "", err
	}
	sEnc, sMac, err := crypto.StretchSendKey(sendKey)
	if err != nil {
		return nil, "", err
	}
	kp := keyPair{enc: sEnc, mac: sMac}

	encName, err := kp.encStr(send.Name)
	if err != nil {
		return nil, "", err
	}
	encNotes, err := kp.encPtr(send.Notes, false)
	if err != nil {
		return nil, "", err
	}

	deletionDate := send.DeletionDate
	if deletionDate.IsZero() {
		deletionDate = time.Now().UTC().Add(7 * 24 * time.Hour)
	}

	body := map[string]any{
		"type":         int(send.Type),
		"name":         encName,
		"notes":        encNotes,
		"key":          wrappedKey,
		"deletionDate": FormatWireTime(deletionDate),
		"disabled":     send.Disabled,
		"hideEmail":    send.HideEmail,
	}
	if send.MaxAccessCount != nil && *send.MaxAccessCount > 0 {
		body["maxAccessCount"] = *send.MaxAccessCount
	} else {
		body["maxAccessCount"] = nil
	}
	if send.ExpirationDate != nil && !send.ExpirationDate.IsZero() {
		body["expirationDate"] = FormatWireTime(*send.ExpirationDate)
	} else {
		body["expirationDate"] = nil
	}
	// authType is what a recipient must pass before the content is released:
	// a password (or a new one being set now), an emailed code, or nothing.
	// Vaultwarden 1.38+ / Bitwarden 2026.7+ require it on every Send write
	// and answer 422 without it; older servers ignore the field. A Send
	// already protected by an emailed code keeps that protection, since this
	// app cannot set it and sending authType 2 would strip the addresses.
	authType := sendAuthTypeNone
	if password != "" || send.HasPassword {
		authType = sendAuthTypePassword
	} else if w, ok := s.wireSendByID(send.ID); ok && w.AuthType != nil && *w.AuthType == sendAuthTypeEmail {
		// Keep the code check and the addresses it allows; the server
		// refuses an email-verified Send with no addresses.
		authType = sendAuthTypeEmail
		if w.Emails != nil && *w.Emails != "" {
			body["emails"] = *w.Emails
		}
	}
	body["authType"] = authType
	if password != "" {
		hash, err := crypto.SendPasswordHash(password, sendKey)
		if err != nil {
			return nil, "", err
		}
		body["password"] = hash
	}

	var encFileName string
	switch send.Type {
	case vault.SendTypeText:
		var textBody string
		var hidden bool
		if send.Text != nil {
			textBody = send.Text.Text
			hidden = send.Text.Hidden
		}
		encText, err := kp.encStr(textBody)
		if err != nil {
			return nil, "", err
		}
		body["text"] = map[string]any{
			"text":   encText,
			"hidden": hidden,
		}
		body["file"] = nil
	case vault.SendTypeFile:
		fn := fileName
		if fn == "" && send.File != nil {
			fn = send.File.FileName
		}
		if strings.TrimSpace(fn) == "" {
			return nil, "", errors.New("send file name is empty")
		}
		encFileName, err = kp.encStr(fn)
		if err != nil {
			return nil, "", err
		}
		fileObj := map[string]any{
			"fileName": encFileName,
		}
		if send.File != nil && send.File.ID != "" {
			fileObj["id"] = send.File.ID
		}
		body["file"] = fileObj
		body["text"] = nil
		if fileLength > 0 {
			body["fileLength"] = fileLength
		}
	default:
		return nil, "", fmt.Errorf("unsupported send type %d", send.Type)
	}
	return body, encFileName, nil
}

// ListSends fetches all Sends belonging to the signed-in account via GET /api/sends.
func (s *Session) ListSends(ctx context.Context) ([]vault.Send, error) {
	if s.Locked() {
		return nil, errors.New("session is locked")
	}
	var resp struct {
		Data []WireSend `json:"data"`
	}
	err := s.doWithRefresh(ctx, http.MethodGet, s.API.ep.API+"/sends", nil, &resp)
	if err != nil {
		return nil, err
	}
	return s.decryptSends(resp.Data), nil
}

// GetSend fetches one Send by ID via GET /api/sends/{id} and updates the snapshot.
func (s *Session) GetSend(ctx context.Context, id string) (vault.Send, error) {
	if s.Locked() {
		return vault.Send{}, errors.New("session is locked")
	}
	var w WireSend
	if err := s.doWithRefresh(ctx, http.MethodGet, s.API.ep.API+"/sends/"+id, nil, &w); err != nil {
		return vault.Send{}, err
	}
	out, err := s.decryptSend(w)
	if err != nil {
		return vault.Send{}, err
	}
	s.upsertWireSend(w)
	return out, nil
}

// CreateTextSend encrypts and creates a new Text Send via POST /api/sends.
func (s *Session) CreateTextSend(ctx context.Context, send vault.Send, password string) (vault.Send, error) {
	if s.Locked() {
		return vault.Send{}, errors.New("session is locked")
	}
	send.Type = vault.SendTypeText
	sendKey, err := crypto.NewSendKey()
	if err != nil {
		return vault.Send{}, err
	}
	defer clear(sendKey)

	body, _, err := s.buildSendPayload(send, sendKey, password, "", 0)
	if err != nil {
		return vault.Send{}, err
	}
	var w WireSend
	if err := s.doWithRefresh(ctx, http.MethodPost, s.API.ep.API+"/sends", body, &w); err != nil {
		return vault.Send{}, err
	}
	out, err := s.decryptSend(w)
	if err != nil {
		return vault.Send{}, err
	}
	s.upsertWireSend(w)
	return out, nil
}

// CreateFileSend encrypts plain with a fresh Send key and uploads a new File
// Send using POST /api/sends/file/v2 (falling back to legacy multipart
// POST /api/sends/file if the server answers 404).
func (s *Session) CreateFileSend(ctx context.Context, send vault.Send, fileName string, plain []byte, password string) (vault.Send, error) {
	if s.Locked() {
		return vault.Send{}, errors.New("session is locked")
	}
	if strings.TrimSpace(fileName) == "" {
		return vault.Send{}, errors.New("send file name is empty")
	}
	if len(plain) > MaxSendFileBytes {
		return vault.Send{}, fmt.Errorf("%w (%d MB)", ErrSendFileTooLarge, MaxSendFileBytes>>20)
	}

	send.Type = vault.SendTypeFile
	sendKey, err := crypto.NewSendKey()
	if err != nil {
		return vault.Send{}, err
	}
	defer clear(sendKey)

	sEnc, sMac, err := crypto.StretchSendKey(sendKey)
	if err != nil {
		return vault.Send{}, err
	}
	encData, err := crypto.EncryptFileBytes(plain, sEnc, sMac)
	if err != nil {
		return vault.Send{}, err
	}

	body, encFileName, err := s.buildSendPayload(send, sendKey, password, fileName, len(encData))
	if err != nil {
		return vault.Send{}, err
	}

	var upResp sendFileUploadV2Response
	err = s.doWithRefresh(ctx, http.MethodPost, s.API.ep.API+"/sends/file/v2", body, &upResp)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			return s.createFileSendLegacy(ctx, body, encFileName, encData)
		}
		return vault.Send{}, err
	}
	if upResp.SendResponse == nil || upResp.SendResponse.ID == "" {
		return vault.Send{}, errors.New("server did not return a sendResponse")
	}
	sendID := upResp.SendResponse.ID
	fileID := ""
	if upResp.SendResponse.File != nil {
		fileID = upResp.SendResponse.File.ID
	}

	switch upResp.FileUploadType {
	case fileUploadDirect:
		uploadURL := s.resolveSendDirectUploadURL(upResp.URL, sendID, fileID)
		if err := s.uploadAttachmentDirect(ctx, uploadURL, encFileName, encData); err != nil {
			// Best-effort cleanup of the half-created Send metadata on upload failure.
			_ = s.DeleteSend(ctx, sendID)
			return vault.Send{}, err
		}
	case fileUploadAzure:
		uploadURL := s.resolveServerURL(upResp.URL)
		if uploadURL == "" {
			_ = s.DeleteSend(ctx, sendID)
			return vault.Send{}, errors.New("server did not return an Azure upload URL")
		}
		if err := s.uploadAttachmentAzure(ctx, uploadURL, encData); err != nil {
			_ = s.DeleteSend(ctx, sendID)
			return vault.Send{}, err
		}
	default:
		_ = s.DeleteSend(ctx, sendID)
		return vault.Send{}, fmt.Errorf("unsupported send file upload type %d", upResp.FileUploadType)
	}

	// Fetch the finalized Send so file size and metadata reflect the uploaded blob.
	if refreshed, err := s.GetSend(ctx, sendID); err == nil {
		return refreshed, nil
	}
	out, err := s.decryptSend(*upResp.SendResponse)
	if err != nil {
		return vault.Send{}, err
	}
	s.upsertWireSend(*upResp.SendResponse)
	return out, nil
}

func (s *Session) createFileSendLegacy(ctx context.Context, model map[string]any, encFileName string, encData []byte) (vault.Send, error) {
	modelJSON, err := json.Marshal(model)
	if err != nil {
		return vault.Send{}, err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("model", string(modelJSON)); err != nil {
		return vault.Send{}, err
	}
	part, err := mw.CreateFormFile("data", encFileName)
	if err != nil {
		return vault.Send{}, err
	}
	if _, err := part.Write(encData); err != nil {
		return vault.Send{}, err
	}
	if err := mw.Close(); err != nil {
		return vault.Send{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.API.ep.API+"/sends/file", bytes.NewReader(buf.Bytes()))
	if err != nil {
		return vault.Send{}, err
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
		return vault.Send{}, fmt.Errorf("could not upload send file: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusUnauthorized && s.API.onUnauthorized != nil {
		s.API.onUnauthorized()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return vault.Send{}, parseAPIError(resp.StatusCode, data)
	}
	var w WireSend
	if err := json.Unmarshal(data, &w); err != nil {
		return vault.Send{}, fmt.Errorf("unexpected server answer: %w", err)
	}
	out, err := s.decryptSend(w)
	if err != nil {
		return vault.Send{}, err
	}
	s.upsertWireSend(w)
	return out, nil
}

// UpdateSend updates an existing Send via PUT /api/sends/{id}. Passing an empty
// newPassword preserves any existing password; call RemoveSendPassword to clear it.
func (s *Session) UpdateSend(ctx context.Context, send vault.Send, newPassword string) (vault.Send, error) {
	if s.Locked() {
		return vault.Send{}, errors.New("session is locked")
	}
	if send.ID == "" {
		return vault.Send{}, errors.New("missing send ID")
	}
	sendKey, err := s.resolveSendKey(send)
	if err != nil {
		return vault.Send{}, err
	}
	defer clear(sendKey)

	fileName := ""
	if send.File != nil {
		fileName = send.File.FileName
	}
	body, _, err := s.buildSendPayload(send, sendKey, newPassword, fileName, 0)
	if err != nil {
		return vault.Send{}, err
	}
	var w WireSend
	if err := s.doWithRefresh(ctx, http.MethodPut, s.API.ep.API+"/sends/"+send.ID, body, &w); err != nil {
		return vault.Send{}, err
	}
	out, err := s.decryptSend(w)
	if err != nil {
		return vault.Send{}, err
	}
	s.upsertWireSend(w)
	return out, nil
}

// RemoveSendPassword clears password protection from a Send via
// PUT /api/sends/{id}/remove-password.
func (s *Session) RemoveSendPassword(ctx context.Context, id string) (vault.Send, error) {
	if s.Locked() {
		return vault.Send{}, errors.New("session is locked")
	}
	var w WireSend
	if err := s.doWithRefresh(ctx, http.MethodPut, s.API.ep.API+"/sends/"+id+"/remove-password", nil, &w); err != nil {
		return vault.Send{}, err
	}
	out, err := s.decryptSend(w)
	if err != nil {
		return vault.Send{}, err
	}
	s.upsertWireSend(w)
	return out, nil
}

// DeleteSend permanently deletes a Send via DELETE /api/sends/{id}.
func (s *Session) DeleteSend(ctx context.Context, id string) error {
	if s.Locked() {
		return errors.New("session is locked")
	}
	if err := s.doWithRefresh(ctx, http.MethodDelete, s.API.ep.API+"/sends/"+id, nil, nil); err != nil {
		return err
	}
	s.removeWireSend(id)
	return nil
}

// AccessSend fetches a Send through the recipient access endpoint and decrypts
// it with sendKey. Current servers (Vaultwarden 1.37+ / API 2026+) issue an
// ephemeral send_access OAuth token via POST /identity/connect/token and read
// the payload from POST /api/sends/access; older servers (1.30.5) accept
// POST /api/sends/access/{accessID} directly.
func (s *Session) AccessSend(ctx context.Context, accessID string, sendKey []byte, password string) (vault.Send, error) {
	var passwordHash string
	if password != "" {
		var err error
		passwordHash, err = crypto.SendPasswordHash(password, sendKey)
		if err != nil {
			return vault.Send{}, err
		}
	}

	tok, supported, err := s.requestSendAccessToken(ctx, accessID, passwordHash)
	if err != nil {
		return vault.Send{}, err
	}
	var w WireSend
	if supported {
		if err := s.doPublicJSON(ctx, http.MethodPost, s.API.ep.API+"/sends/access", map[string]any{}, tok, &w); err != nil {
			return vault.Send{}, err
		}
		return decryptSendWithKey(w, sendKey)
	}

	body := map[string]any{}
	if passwordHash != "" {
		body["password"] = passwordHash
	}
	if err := s.doPublicJSON(ctx, http.MethodPost, s.API.ep.API+"/sends/access/"+accessID, body, "", &w); err != nil {
		return vault.Send{}, err
	}
	return decryptSendWithKey(w, sendKey)
}

// DownloadSendFile obtains a signed file download URL, fetches the encrypted
// binary blob, and decrypts it locally using send's secret key.
// Current servers (Vaultwarden 1.37+) use the send_access bearer token with
// POST /api/sends/access/file/{fileID}; older servers (1.30.5) use
// POST /api/sends/{sendID}/access/file/{fileID}.
func (s *Session) DownloadSendFile(ctx context.Context, send vault.Send, password string) ([]byte, error) {
	if send.ID == "" || send.File == nil || send.File.ID == "" {
		return nil, errors.New("missing send or file ID")
	}
	sendKey, err := s.resolveSendKey(send)
	if err != nil {
		return nil, err
	}
	defer clear(sendKey)

	var passwordHash string
	if password != "" {
		passwordHash, err = crypto.SendPasswordHash(password, sendKey)
		if err != nil {
			return nil, err
		}
	}

	var dl sendFileDownloadResponse
	var supported bool
	if send.AccessID != "" {
		var tok string
		tok, supported, err = s.requestSendAccessToken(ctx, send.AccessID, passwordHash)
		if err != nil {
			return nil, err
		}
		if supported {
			endpoint := s.API.ep.API + "/sends/access/file/" + send.File.ID
			if err := s.doPublicJSON(ctx, http.MethodPost, endpoint, map[string]any{}, tok, &dl); err != nil {
				return nil, err
			}
		}
	}
	if !supported {
		body := map[string]any{}
		if passwordHash != "" {
			body["password"] = passwordHash
		}
		endpoint := s.API.ep.API + "/sends/" + send.ID + "/access/file/" + send.File.ID
		if err := s.doPublicJSON(ctx, http.MethodPost, endpoint, body, "", &dl); err != nil {
			return nil, err
		}
	}

	downloadURL := s.resolveSendDownloadURL(dl.URL)
	if downloadURL == "" {
		return nil, errors.New("server did not return a send file download URL")
	}
	blob, err := s.fetchAttachmentBlob(ctx, downloadURL)
	if err != nil {
		return nil, err
	}
	sEnc, sMac, err := crypto.StretchSendKey(sendKey)
	if err != nil {
		return nil, err
	}
	return crypto.DecryptFileBytes(blob, sEnc, sMac)
}

// requestSendAccessToken exchanges accessID (and optional password hash) for an
// ephemeral send_access bearer token on servers that implement the 2026 Send
// access protocol (Vaultwarden 1.37+). When the server rejects grant_type
// send_access as unsupported (older servers such as 1.30.5), it returns
// supported=false with a nil error so callers fall back to legacy routes.
func (s *Session) requestSendAccessToken(ctx context.Context, accessID, passwordHash string) (token string, supported bool, err error) {
	form := url.Values{}
	form.Set("grant_type", "send_access")
	form.Set("client_id", "send")
	form.Set("scope", "api.send.access")
	form.Set("send_id", accessID)
	if passwordHash != "" {
		form.Set("password_hash_b64", passwordHash)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.API.ep.Identity+"/connect/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Bitwarden-Client-Version", clientVersion)
	req.Header.Set("Device-Type", fmt.Sprint(deviceType()))

	resp, err := s.API.http.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("could not reach the server: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", false, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return "", false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		ae := parseAPIError(resp.StatusCode, data)
		lower := strings.ToLower(ae.Message)
		if ae.Code == "unsupported_grant_type" ||
			strings.Contains(lower, "unsupported grant") ||
			strings.Contains(lower, "invalid grant_type") ||
			strings.Contains(lower, "invalid type") {
			return "", false, nil
		}
		return "", true, ae
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", true, fmt.Errorf("unexpected server answer: %w", err)
	}
	if out.AccessToken == "" {
		return "", false, nil
	}
	return out.AccessToken, true, nil
}

func (s *Session) resolveSendKey(send vault.Send) ([]byte, error) {
	if len(send.Key) == crypto.SendKeyLength {
		return append([]byte(nil), send.Key...), nil
	}
	if send.URLKey != "" {
		if k, err := crypto.DecodeSendURLKey(send.URLKey); err == nil {
			return k, nil
		}
	}
	if w, ok := s.wireSendByID(send.ID); ok && w.Key != "" {
		uEnc, uMac := s.keys()
		if len(uEnc) != 32 || len(uMac) != 32 {
			return nil, errors.New("session is locked")
		}
		return crypto.DecryptBytes(w.Key, uEnc, uMac)
	}
	return nil, errors.New("missing send key")
}

func (s *Session) resolveSendDirectUploadURL(raw, sendID, fileID string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return s.API.ep.API + "/sends/" + sendID + "/file/" + fileID
	}
	if !strings.Contains(raw, "://") && strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "/api/") {
		return strings.TrimRight(s.API.ep.API, "/") + raw
	}
	return s.resolveServerURL(raw)
}

func (s *Session) resolveSendDownloadURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	// Vaultwarden returns "/sends/{sendId}/{fileId}?t=..." relative to the web
	// server root (NOT under /api), while Azure/S3 returns an absolute URL.
	return s.resolveServerURL(raw)
}

func (s *Session) doWithRefresh(ctx context.Context, method, rawURL string, body any, out any) error {
	err := s.API.do(ctx, method, rawURL, body, nil, out)
	if err != nil && IsAuthRejected(err) && s.HasRefreshToken() {
		if rerr := s.EnsureToken(ctx); rerr == nil {
			err = s.API.do(ctx, method, rawURL, body, nil, out)
		}
	}
	return err
}

func (s *Session) doPublicJSON(ctx context.Context, method, rawURL string, body any, bearer string, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("Bitwarden-Client-Version", clientVersion)
	req.Header.Set("Device-Type", fmt.Sprint(deviceType()))
	resp, err := s.API.http.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach the server: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, data)
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("unexpected server answer: %w", err)
	}
	return nil
}

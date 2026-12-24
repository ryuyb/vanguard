package app

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
	"vanguard/internal/bitwarden"
	"vanguard/internal/passkey"
	"vanguard/internal/vault"
	"vanguard/internal/webauthn"
	"vanguard/locales"
)

// passkeyDialogRequest is the subject of the passkey dialog: the item and,
// for a rename, the credential ID. An empty CredentialID adds a new passkey.
type passkeyDialogRequest struct {
	CipherID     string
	CredentialID string
}

// canManagePasskeys reports whether this item's passkeys may be created,
// renamed or deleted: only login items this user can edit and whose secrets
// are not hidden by an organization policy.
func canManagePasskeys(c vault.Cipher) bool {
	return c.Type == vault.TypeLogin && c.Login != nil && c.CanEdit() && c.CanViewPassword() && !c.Deleted()
}

// passkeyInVault returns the cipher and the account slot holding it as of
// now, so passkey actions always work on the latest synced copy.
func (a *app) passkeyInVault(cipherID string) (vault.Cipher, *accountSlot) {
	sl := a.slotForCipher(cipherID)
	v := a.vault.Peek()
	if sl != nil {
		v = sl.Vault.Peek()
	}
	return v.ByID(cipherID), sl
}

func (a *app) openNewPasskey(c vault.Cipher) {
	if !a.canEditCipher(c) {
		return
	}
	if !canManagePasskeys(c) {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.DetailNoEditPermission(), "")
		return
	}
	a.passkeyDialog.Set(&passkeyDialogRequest{CipherID: c.ID})
}

func (a *app) openEditPasskey(c vault.Cipher, credentialID string) {
	if !a.canEditCipher(c) {
		return
	}
	if !canManagePasskeys(c) {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.DetailNoEditPermission(), "")
		return
	}
	if _, _, ok := passkey.Find(c, credentialID); !ok {
		a.toast(locales.PasskeyErrNotFound(), "", "")
		return
	}
	a.passkeyDialog.Set(&passkeyDialogRequest{CipherID: c.ID, CredentialID: credentialID})
}

// passkeyDefaultSite derives the relying party ID and origin shown for a
// new passkey from the login's first website. A login with no website gets
// empty fields.
func passkeyDefaultSite(c vault.Cipher) (rpid, origin string) {
	if c.Login == nil || len(c.Login.URIs) == 0 {
		return "", ""
	}
	raw := strings.TrimSpace(c.Login.URIs[0].URI)
	if raw == "" {
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && (scheme != "http" || !strings.EqualFold(u.Hostname(), "localhost")) {
		return "", ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", ""
	}
	origin = scheme + "://" + strings.ToLower(u.Host)
	return host, origin
}

// addPasskey creates a credential for the login and stores it. The origin
// and relying party come from the dialog; a local challenge is generated for
// the standalone creation flow (system AutoFill registrations supply their
// own client data hash through autofill.Service).
func (a *app) addPasskey(cipherID, rpID, origin, userName, displayName, rpName string) error {
	c, _ := a.passkeyInVault(cipherID)
	if c.ID == "" {
		return errors.New("item not found")
	}
	if !a.canEditCipher(c) || !canManagePasskeys(c) {
		return errors.New("cannot edit passkeys on this item")
	}
	rpID = strings.TrimSpace(rpID)
	origin = strings.TrimSpace(origin)
	challenge, err := webauthn.RandomChallenge()
	if err != nil {
		return err
	}
	reg, err := passkey.Create(passkey.CreateOptions{
		RPID: rpID, Origin: origin, Challenge: challenge,
		UserName: strings.TrimSpace(userName), UserDisplayName: strings.TrimSpace(displayName),
		RPName: strings.TrimSpace(rpName), UserVerified: true, Discoverable: true,
		Now: time.Now().UTC(),
	})
	if err != nil {
		return err
	}
	updated, ok := passkey.WithPasskey(c, reg.Passkey)
	if !ok {
		return errors.New("could not add passkey")
	}
	a.savePasskeyCipher(updated, locales.ToastPasskeyCreatedTitle(), locales.ToastPasskeyCreatedBody(reg.Passkey.RpID))
	return nil
}

// renamePasskey updates a passkey's editable labels and saves the item.
func (a *app) renamePasskey(cipherID, credentialID, userName, displayName, rpName string) error {
	c, _ := a.passkeyInVault(cipherID)
	if c.ID == "" {
		return errors.New("item not found")
	}
	if !a.canEditCipher(c) || !canManagePasskeys(c) {
		return errors.New("cannot edit passkeys on this item")
	}
	cur, _, ok := passkey.Find(c, credentialID)
	if !ok {
		return errPasskeyNotFound
	}
	rename := passkey.Rename{UserName: userName, UserDisplayName: displayName, RPName: rpName}
	if err := passkey.ValidateRename(rename); err != nil {
		return err
	}
	updated, ok := passkey.Replace(c, passkey.ApplyRename(cur, rename))
	if !ok {
		return errPasskeyNotFound
	}
	a.savePasskeyCipher(updated, locales.ToastPasskeyUpdatedTitle(), "")
	return nil
}

var errPasskeyNotFound = errors.New("passkey not found")

// deletePasskey asks to remove a passkey, then saves the login without it.
// The confirmation cannot be skipped: a passkey is deleted only on an
// explicit action.
func (a *app) deletePasskey(c vault.Cipher, credentialID string) {
	if !a.canEditCipher(c) {
		return
	}
	if !canManagePasskeys(c) {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.DetailNoEditPermission(), "")
		return
	}
	p, _, ok := passkey.Find(c, credentialID)
	if !ok {
		a.toast(locales.PasskeyErrNotFound(), "", "")
		return
	}
	site := p.RpName
	if site == "" {
		site = p.RpID
	}
	if site == "" {
		site = c.Name
	}
	cipherID := c.ID
	a.ask(locales.PasskeyDeleteTitle(site), locales.PasskeyDeleteMessage(), func() {
		cur, _ := a.passkeyInVault(cipherID)
		if cur.ID == "" {
			a.toast(locales.PasskeyErrNotFound(), "", "")
			return
		}
		updated, ok := passkey.Remove(cur, credentialID)
		if !ok {
			a.toast(locales.PasskeyErrNotFound(), "", "")
			return
		}
		a.savePasskeyCipher(updated, locales.ToastPasskeyDeletedTitle(), "")
	})
}

// savePasskeyCipher writes an updated cipher through the owning account: on
// a server it updates the item and adopts the server's copy; offline it
// updates the local vault. Errors go through the usual write-error path, so
// stale edits prompt a resync and unsupported servers are reported instead
// of silently losing the passkey.
func (a *app) savePasskeyCipher(updated vault.Cipher, successTitle, successBody string) {
	sl := a.slotForCipher(updated.ID)
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	if sess == nil {
		a.commit(updated, true)
		if successTitle != "" {
			a.toast(successTitle, successBody, "success")
		}
		return
	}
	if !a.ensureSlotSessionReady(sl) {
		return
	}
	runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Cipher, error) {
		return sess.UpdateCipher(ctx, updated)
	}, func(stored vault.Cipher) {
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
		if successTitle != "" {
			a.toast(successTitle, successBody, "success")
		}
	})
}

// passkeyErrorMessage turns a passkey validation or server error into text
// the dialog shows. Never include any secret material.
func passkeyErrorMessage(err error, rpID string) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errPasskeyNotFound):
		return locales.PasskeyErrNotFound()
	case errors.Is(err, webauthn.ErrUnsupportedAlgorithm):
		return locales.PasskeyErrAlgorithm()
	case errors.Is(err, webauthn.ErrInvalidUserHandle):
		return locales.PasskeyErrUserHandle()
	case errors.Is(err, webauthn.ErrOriginNotAllowed):
		return locales.PasskeyErrOrigin()
	case errors.Is(err, webauthn.ErrRPIDNotAllowed):
		if _, nameErr := webauthn.ValidateRPIDName(rpID); nameErr != nil {
			return locales.PasskeyErrRPID()
		}
		return locales.PasskeyErrOriginMismatch()
	case errors.Is(err, bitwarden.ErrPasskeyNotSupported):
		return locales.PasskeyErrServerUnsupported()
	}
	var msg string
	if err != nil {
		msg = err.Error()
	}
	if msg == "name is too long" || strings.Contains(msg, "too long") {
		if strings.Contains(msg, "user name") || strings.Contains(msg, "display name") || strings.Contains(msg, "relying party name") {
			return locales.PasskeyErrNameTooLong()
		}
	}
	return locales.PasskeyErrInvalid()
}

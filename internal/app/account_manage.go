package app

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"unicode/utf8"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// accountManageState holds the Preferences > Account detail and dialog signals.
// Sensitive inputs live here, not in view-local closures, so lock, dialog close
// and quit clear them reliably.
type accountManageState struct {
	accountDetailID     *ui.Signal[string]
	accountNotice       *ui.Signal[string]
	accountDialogOpen   *ui.Signal[bool]
	accountDialogKind   *ui.Signal[string]
	accountDialogSlot   *ui.Signal[string]
	accountBusy         *ui.Signal[bool]
	accountErr          *ui.Signal[string]
	accountDeleteStep   *ui.Signal[int]
	accountEmailStep    *ui.Signal[int]
	accountEmailSent    *ui.Signal[string]
	acctCurrentPw       *ui.Signal[string]
	acctNewPw           *ui.Signal[string]
	acctConfirmPw       *ui.Signal[string]
	acctShowCurrent     *ui.Signal[bool]
	acctShowNew         *ui.Signal[bool]
	acctShowConfirm     *ui.Signal[bool]
	acctCurrentPwErr    *ui.Signal[string]
	acctNewPwErr        *ui.Signal[string]
	acctConfirmPwErr    *ui.Signal[string]
	acctNewEmail        *ui.Signal[string]
	acctConfirmEmail    *ui.Signal[string]
	acctNewEmailErr     *ui.Signal[string]
	acctConfirmEmailErr *ui.Signal[string]
	acctEmailCode       *ui.Signal[string]
	acctEmailCodeErr    *ui.Signal[string]
	acctDeleteEmail     *ui.Signal[string]
	acctDeleteEmailErr  *ui.Signal[string]
	acctKDFType         *ui.Signal[int]
	acctKDFIterations   *ui.Signal[string]
	acctArgonMemory     *ui.Signal[string]
	acctArgonIters      *ui.Signal[string]
	acctArgonParallel   *ui.Signal[string]
	acctKDFErr          *ui.Signal[string]
}

func (s *accountManageState) init() {
	s.accountDetailID = ui.NewSignal("")
	s.accountNotice = ui.NewSignal("")
	s.accountDialogOpen = ui.NewSignal(false)
	s.accountDialogKind = ui.NewSignal("")
	s.accountDialogSlot = ui.NewSignal("")
	s.accountBusy = ui.NewSignal(false)
	s.accountErr = ui.NewSignal("")
	s.accountDeleteStep = ui.NewSignal(0)
	s.accountEmailStep = ui.NewSignal(0)
	s.accountEmailSent = ui.NewSignal("")
	s.acctCurrentPw = ui.NewSignal("")
	s.acctNewPw = ui.NewSignal("")
	s.acctConfirmPw = ui.NewSignal("")
	s.acctShowCurrent = ui.NewSignal(false)
	s.acctShowNew = ui.NewSignal(false)
	s.acctShowConfirm = ui.NewSignal(false)
	s.acctCurrentPwErr = ui.NewSignal("")
	s.acctNewPwErr = ui.NewSignal("")
	s.acctConfirmPwErr = ui.NewSignal("")
	s.acctNewEmail = ui.NewSignal("")
	s.acctConfirmEmail = ui.NewSignal("")
	s.acctNewEmailErr = ui.NewSignal("")
	s.acctConfirmEmailErr = ui.NewSignal("")
	s.acctEmailCode = ui.NewSignal("")
	s.acctEmailCodeErr = ui.NewSignal("")
	s.acctDeleteEmail = ui.NewSignal("")
	s.acctDeleteEmailErr = ui.NewSignal("")
	s.acctKDFType = ui.NewSignal(0)
	s.acctKDFIterations = ui.NewSignal("")
	s.acctArgonMemory = ui.NewSignal("")
	s.acctArgonIters = ui.NewSignal("")
	s.acctArgonParallel = ui.NewSignal("")
	s.acctKDFErr = ui.NewSignal("")
}

// Account management dialog kinds.
const (
	acctDialogNone     = ""
	acctDialogPassword = "password"
	acctDialogKDF      = "kdf"
	acctDialogEmail    = "email"
	acctDialogDelete   = "delete"
)

// slotRemoval describes how an account slot is removed from the vault after a
// local sign-out, a server-side email change, a deletion, or a failed local
// save. The default matches a normal sign-out: switch to a remaining account
// or return to the login screen.
type slotRemoval struct {
	// forceLogin returns to the login screen even when other accounts remain.
	forceLogin bool
	// prefillEmail and prefillServer prefill the login form.
	prefillEmail  string
	prefillServer string
	// authErr is shown under the login form after returning to it.
	authErr string
}

// ensureSessionKeyBinding pins the stable Touch ID/PIN binding hash before
// EncryptedUserKey is re-wrapped. The user key does not change when the
// master password, KDF or email changes, so the binding stays valid.
func ensureSessionKeyBinding(sess *bitwarden.Session) {
	if sess != nil && sess.KeyBindingHash == "" && sess.EncryptedUserKey != "" {
		sess.KeyBindingHash = encUserKeyHash(sess.EncryptedUserKey)
	}
}

// openAccountDetail opens the Preferences window on one account's detail page.
func (a *app) openAccountDetail(slotID string) {
	sl := a.slotByID(slotID)
	if sl == nil {
		return
	}
	a.accountNotice.Set("")
	a.accountDetailID.Set(sl.ID)
	a.prefsTab.Set(prefsAccount)
	a.openPreferencesWindow()
}

// closeAccountDetail returns from the detail page to the account list.
func (a *app) closeAccountDetail() {
	a.closeAccountDialog()
	a.accountNotice.Set("")
	a.accountDetailID.Set("")
}

func (a *app) accountDialogSlotFor() *accountSlot {
	if a.accountDialogSlot == nil {
		return nil
	}
	return a.slotByID(a.accountDialogSlot.Peek())
}

// clearAccountDialogInputs zeroes every sensitive input and inline error.
func (a *app) clearAccountDialogInputs() {
	for _, sig := range []*ui.Signal[string]{
		a.acctCurrentPw, a.acctNewPw, a.acctConfirmPw,
		a.acctNewEmail, a.acctConfirmEmail, a.acctEmailCode, a.acctDeleteEmail,
		a.acctKDFIterations, a.acctArgonMemory, a.acctArgonIters, a.acctArgonParallel,
		a.acctCurrentPwErr, a.acctNewPwErr, a.acctConfirmPwErr,
		a.acctNewEmailErr, a.acctConfirmEmailErr, a.acctEmailCodeErr,
		a.acctDeleteEmailErr, a.acctKDFErr, a.accountErr, a.accountEmailSent,
	} {
		if sig != nil {
			sig.Set("")
		}
	}
	for _, sig := range []*ui.Signal[bool]{a.acctShowCurrent, a.acctShowNew, a.acctShowConfirm} {
		if sig != nil {
			sig.Set(false)
		}
	}
	if a.accountDeleteStep != nil {
		a.accountDeleteStep.Set(0)
	}
	if a.accountEmailStep != nil {
		a.accountEmailStep.Set(0)
	}
}

// closeAccountDialog closes the dialog and clears its sensitive inputs. An
// in-flight request keeps accountBusy set until it finishes so the dialog
// cannot be submitted twice.
func (a *app) closeAccountDialog() {
	a.clearAccountDialogInputs()
	if a.accountDialogOpen != nil {
		a.accountDialogOpen.Set(false)
	}
	if a.accountDialogKind != nil {
		a.accountDialogKind.Set("")
	}
	if a.accountDialogSlot != nil {
		a.accountDialogSlot.Set("")
	}
	if a.accountBusy != nil && !a.accountBusy.Peek() {
		a.accountBusy.Set(false)
	}
}

// closeAccountDialogForLock is called when an account locks or the app quits:
// sensitive input is discarded immediately, even if a request is in flight.
func (a *app) closeAccountDialogForLock() {
	a.clearAccountDialogInputs()
	if a.accountDialogOpen != nil {
		a.accountDialogOpen.Set(false)
	}
	if a.accountDialogKind != nil {
		a.accountDialogKind.Set("")
	}
	if a.accountDialogSlot != nil {
		a.accountDialogSlot.Set("")
	}
}

// accountErrText maps local and server errors for account management. Server
// refusals keep the server's own message so actionable reasons (for example
// the only-organization-owner refusal on delete) reach the user unchanged.
func (a *app) accountErrText(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, bitwarden.ErrWrongMasterPassword):
		return locales.AccountErrWrongPassword()
	case errors.Is(err, bitwarden.ErrCurrentPasswordRequired):
		return locales.AccountErrPasswordRequired()
	case errors.Is(err, bitwarden.ErrMasterPasswordRequired):
		return locales.AccountErrNewPasswordRequired()
	case errors.Is(err, bitwarden.ErrMasterPasswordTooShort):
		return locales.AccountErrPasswordTooShort()
	case errors.Is(err, bitwarden.ErrMasterPasswordUnchanged):
		return locales.AccountErrPasswordUnchanged()
	case errors.Is(err, crypto.ErrInvalidAccountKDF):
		return locales.AccountErrInvalidKDF()
	case errors.Is(err, bitwarden.ErrEmailRequired):
		return locales.AccountErrEmailRequired()
	case errors.Is(err, bitwarden.ErrEmailUnchanged):
		return locales.AccountErrEmailUnchanged()
	case errors.Is(err, bitwarden.ErrEmailCodeRequired):
		return locales.AccountErrCodeRequired()
	case errors.Is(err, bitwarden.ErrAccountLocked):
		return locales.AccountErrLocked()
	case errors.Is(err, bitwarden.ErrUnsupportedV2Encryption):
		return locales.AuthErrUnsupportedV2()
	default:
		return bitwarden.ErrorMessage(err)
	}
}

// openAccountDialog prepares one account management dialog for sl.
func (a *app) openAccountDialog(kind string, sl *accountSlot) bool {
	if sl == nil || sl.Session == nil {
		a.accountNotice.Set(locales.AccountUnavailableLocal())
		return false
	}
	if sl.Locked.Peek() || sl.Session.Locked() {
		a.accountNotice.Set(locales.AccountLockedHint())
		return false
	}
	if a.accountBusy.Peek() {
		return false
	}
	ensureSessionKeyBinding(sl.Session)
	a.clearAccountDialogInputs()
	a.accountNotice.Set("")
	if kind == acctDialogKDF {
		a.initKDFDialog(sl.Session.KDF)
	}
	a.accountDialogSlot.Set(sl.ID)
	a.accountDialogKind.Set(kind)
	a.accountDialogOpen.Set(true)
	return true
}

func (a *app) initKDFDialog(kdf crypto.KDFParams) {
	a.acctKDFType.Set(kdf.Type)
	pbkdf := kdf.Iterations
	if kdf.Type != crypto.KDFPBKDF2 || pbkdf < crypto.MinimumAccountPBKDF2Iterations {
		pbkdf = crypto.MinimumAccountPBKDF2Iterations
	}
	a.acctKDFIterations.Set(strconv.Itoa(pbkdf))
	mem, iters, par := crypto.DefaultArgon2MemoryMiB, crypto.DefaultArgon2Iterations, crypto.DefaultArgon2Parallelism
	if kdf.Type == crypto.KDFArgon2id && kdf.Memory > 0 && kdf.Iterations > 0 && kdf.Parallelism > 0 {
		mem, iters, par = kdf.Memory, kdf.Iterations, kdf.Parallelism
	}
	a.acctArgonMemory.Set(strconv.Itoa(mem))
	a.acctArgonIters.Set(strconv.Itoa(iters))
	a.acctArgonParallel.Set(strconv.Itoa(par))
}

// kdfSummary formats the current KDF parameters for the detail page and
// dialog.
func kdfSummary(k crypto.KDFParams) string {
	switch k.Type {
	case crypto.KDFPBKDF2:
		return locales.AccountKDFSummaryPBKDF2(k.Iterations)
	case crypto.KDFArgon2id:
		return locales.AccountKDFSummaryArgon2(k.Memory, k.Iterations, k.Parallelism)
	default:
		return locales.AccountKDFSummaryUnknown(k.Type)
	}
}

// kdfIsWeak reports whether an existing PBKDF2 setting is below the client's
// recommended floor. This warns without blocking unlock.
func kdfIsWeak(k crypto.KDFParams) bool {
	return k.Type == crypto.KDFPBKDF2 && k.Iterations < crypto.MinimumAccountPBKDF2Iterations
}

// submitAccountPassword validates the change-master-password form and starts
// the background derivation and server request.
func (a *app) submitAccountPassword() {
	if a.accountBusy.Peek() {
		return
	}
	sl := a.accountDialogSlotFor()
	if sl == nil || sl.Session == nil {
		a.accountErr.Set(locales.AccountErrSessionGone())
		return
	}
	cur := a.acctCurrentPw.Peek()
	next := a.acctNewPw.Peek()
	conf := a.acctConfirmPw.Peek()
	ok := true
	if cur == "" {
		a.acctCurrentPwErr.Set(locales.AccountErrPasswordRequired())
		ok = false
	} else {
		a.acctCurrentPwErr.Set("")
	}
	switch {
	case strings.TrimSpace(next) == "":
		a.acctNewPwErr.Set(locales.AccountErrNewPasswordRequired())
		ok = false
	case utf8.RuneCountInString(next) < crypto.MinimumNewMasterPasswordLength:
		a.acctNewPwErr.Set(locales.AccountErrPasswordTooShort())
		ok = false
	case next == cur:
		a.acctNewPwErr.Set(locales.AccountErrPasswordUnchanged())
		ok = false
	default:
		a.acctNewPwErr.Set("")
	}
	switch {
	case strings.TrimSpace(conf) == "":
		a.acctConfirmPwErr.Set(locales.AccountErrConfirmRequired())
		ok = false
	case conf != next:
		a.acctConfirmPwErr.Set(locales.AccountErrConfirmMismatch())
		ok = false
	default:
		a.acctConfirmPwErr.Set("")
	}
	if !ok {
		return
	}
	sess := sl.Session
	if sess.Locked() {
		a.accountErr.Set(locales.AccountErrLocked())
		return
	}
	ensureSessionKeyBinding(sess)
	slotID := sl.ID
	a.accountBusy.Set(true)
	a.accountErr.Set("")
	go func() {
		err := sess.ChangeMasterPassword(context.Background(), cur, next)
		a.post(func() { a.finishAccountPasswordChange(slotID, sess, err) })
	}()
}

func (a *app) finishAccountPasswordChange(slotID string, sess *bitwarden.Session, err error) {
	a.accountBusy.Set(false)
	sl := a.slotByID(slotID)
	if sl == nil || sl.Session != sess {
		a.closeAccountDialog()
		return
	}
	if err != nil {
		msg := a.accountErrText(err)
		if a.accountDialogOpen.Peek() && a.accountDialogSlot.Peek() == slotID {
			a.accountErr.Set(msg)
		} else {
			a.accountNotice.Set(msg)
		}
		return
	}
	if perr := a.persistSlotKeyChange(sl); perr != nil {
		log.Printf("saving changed master password key: %v", perr)
		a.forceSignOutAfterAccountChange(sl, locales.AccountErrPersistFailed())
		return
	}
	a.afterAccountKeyChange(sl, locales.AccountNoticePasswordChanged(), locales.AccountNoticePasswordChangedReauth())
}

// submitAccountKDF validates the change-KDF form and starts the background
// derivation and server request.
func (a *app) submitAccountKDF() {
	if a.accountBusy.Peek() {
		return
	}
	sl := a.accountDialogSlotFor()
	if sl == nil || sl.Session == nil {
		a.accountErr.Set(locales.AccountErrSessionGone())
		return
	}
	cur := a.acctCurrentPw.Peek()
	ok := true
	if cur == "" {
		a.acctCurrentPwErr.Set(locales.AccountErrPasswordRequired())
		ok = false
	} else {
		a.acctCurrentPwErr.Set("")
	}
	var kdf crypto.KDFParams
	switch a.acctKDFType.Peek() {
	case crypto.KDFPBKDF2:
		n, err := strconv.Atoi(strings.TrimSpace(a.acctKDFIterations.Peek()))
		switch {
		case err != nil || n < crypto.MinimumAccountPBKDF2Iterations:
			a.acctKDFErr.Set(locales.AccountErrKDFPBKDF2Iterations())
			ok = false
		case n > crypto.MaxAccountPBKDF2Iterations:
			a.acctKDFErr.Set(locales.AccountErrKDFPBKDF2IterationsMax())
			ok = false
		default:
			a.acctKDFErr.Set("")
		}
		kdf = crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: n}
	case crypto.KDFArgon2id:
		mem, merr := strconv.Atoi(strings.TrimSpace(a.acctArgonMemory.Peek()))
		iters, ierr := strconv.Atoi(strings.TrimSpace(a.acctArgonIters.Peek()))
		par, perr := strconv.Atoi(strings.TrimSpace(a.acctArgonParallel.Peek()))
		switch {
		case merr != nil || mem < crypto.MinArgon2MemoryMiB || mem > crypto.MaxArgon2MemoryMiB:
			a.acctKDFErr.Set(locales.AccountErrArgonMemory())
			ok = false
		case ierr != nil || iters < 1:
			a.acctKDFErr.Set(locales.AccountErrArgonIterations())
			ok = false
		case iters > crypto.MaxArgon2Iterations:
			a.acctKDFErr.Set(locales.AccountErrArgonIterationsMax())
			ok = false
		case perr != nil || par < 1 || par > crypto.MaxArgon2Parallelism:
			a.acctKDFErr.Set(locales.AccountErrArgonParallelism())
			ok = false
		default:
			a.acctKDFErr.Set("")
		}
		kdf = crypto.KDFParams{Type: crypto.KDFArgon2id, Iterations: iters, Memory: mem, Parallelism: par}
	default:
		a.acctKDFErr.Set(locales.AccountErrInvalidKDF())
		ok = false
	}
	if !ok {
		return
	}
	sess := sl.Session
	if sess.Locked() {
		a.accountErr.Set(locales.AccountErrLocked())
		return
	}
	ensureSessionKeyBinding(sess)
	slotID := sl.ID
	a.accountBusy.Set(true)
	a.accountErr.Set("")
	go func() {
		err := sess.ChangeKDF(context.Background(), cur, kdf)
		a.post(func() { a.finishAccountKDFChange(slotID, sess, err) })
	}()
}

func (a *app) finishAccountKDFChange(slotID string, sess *bitwarden.Session, err error) {
	a.accountBusy.Set(false)
	sl := a.slotByID(slotID)
	if sl == nil || sl.Session != sess {
		a.closeAccountDialog()
		return
	}
	if err != nil {
		msg := a.accountErrText(err)
		if a.accountDialogOpen.Peek() && a.accountDialogSlot.Peek() == slotID {
			a.accountErr.Set(msg)
		} else {
			a.accountNotice.Set(msg)
		}
		return
	}
	if perr := a.persistSlotKeyChange(sl); perr != nil {
		log.Printf("saving changed KDF key: %v", perr)
		a.forceSignOutAfterAccountChange(sl, locales.AccountErrPersistFailed())
		return
	}
	a.afterAccountKeyChange(sl, locales.AccountNoticeKDFChanged(), locales.AccountNoticeKDFChangedReauth())
}

// afterAccountKeyChange updates the slot and UI after a successful
// master-password or KDF change. The user key did not change, so Touch ID and
// PIN envelopes stay valid; only their state signals are refreshed. When
// fresh tokens could not be obtained automatically (for example two-step
// sign-in), the notice tells the user to sign in again to resume sync.
func (a *app) afterAccountKeyChange(sl *accountSlot, notice, reauthNotice string) {
	sess := sl.Session
	if sess != nil {
		if sess.Email != "" {
			sl.Account.Email = sess.Email
			sl.User.Email = sess.Email
		}
		if sess.ReauthNeeded() {
			notice = reauthNotice
		}
	}
	if a.activeSlot() == sl {
		a.session = sess
		a.account = sl.Account
		a.user = sl.User
	}
	a.refreshSlotBiometricState(sl)
	a.refreshSlotPINState(sl)
	a.closeAccountDialog()
	a.accountNotice.Set(notice)
	a.bumpAccountsRev()
}

// forceSignOutAfterAccountChange drops the affected account's local keys and
// persisted session when the server succeeded but the new wrapped key could
// not be written locally. The user must sign in again.
func (a *app) forceSignOutAfterAccountChange(sl *accountSlot, msg string) {
	if sl == nil {
		return
	}
	server := sl.Account.Server
	email := sl.Account.Email
	if sl.Session != nil {
		if sl.Session.Server() != "" {
			server = sl.Session.Server()
		}
		if sl.Session.Email != "" {
			email = sl.Session.Email
		}
	}
	a.closeAccountDialog()
	a.removeSlot(sl, slotRemoval{
		forceLogin:    true,
		prefillEmail:  email,
		prefillServer: server,
		authErr:       msg,
	})
}

// submitAccountEmailCode validates the email step-0 form (or resends in
// step 1) and requests a verification code from the server.
func (a *app) submitAccountEmailCode() {
	if a.accountBusy.Peek() {
		return
	}
	sl := a.accountDialogSlotFor()
	if sl == nil || sl.Session == nil {
		a.accountErr.Set(locales.AccountErrSessionGone())
		return
	}
	newEmail := bitwarden.NormalizeEmail(a.acctNewEmail.Peek())
	confirm := bitwarden.NormalizeEmail(a.acctConfirmEmail.Peek())
	cur := a.acctCurrentPw.Peek()
	currentEmail := ""
	if sl.Session != nil && sl.Session.Email != "" {
		currentEmail = sl.Session.Email
	} else {
		currentEmail = sl.Account.Email
	}
	ok := true
	switch {
	case newEmail == "":
		a.acctNewEmailErr.Set(locales.AccountErrEmailRequired())
		ok = false
	case !validEmail(newEmail):
		a.acctNewEmailErr.Set(locales.AccountErrEmailInvalid())
		ok = false
	case strings.EqualFold(newEmail, currentEmail):
		a.acctNewEmailErr.Set(locales.AccountErrEmailUnchanged())
		ok = false
	default:
		a.acctNewEmailErr.Set("")
	}
	switch {
	case confirm == "":
		a.acctConfirmEmailErr.Set(locales.AccountErrConfirmEmailRequired())
		ok = false
	case confirm != newEmail:
		a.acctConfirmEmailErr.Set(locales.AccountErrEmailMismatch())
		ok = false
	default:
		a.acctConfirmEmailErr.Set("")
	}
	if cur == "" {
		a.acctCurrentPwErr.Set(locales.AccountErrPasswordRequired())
		ok = false
	} else {
		a.acctCurrentPwErr.Set("")
	}
	if !ok {
		return
	}
	sess := sl.Session
	if sess.Locked() {
		a.accountErr.Set(locales.AccountErrLocked())
		return
	}
	slotID := sl.ID
	a.accountBusy.Set(true)
	a.accountErr.Set("")
	go func() {
		sent, err := sess.SendChangeEmailCode(context.Background(), cur, newEmail)
		a.post(func() { a.finishAccountEmailCode(slotID, sess, sent, err) })
	}()
}

func (a *app) finishAccountEmailCode(slotID string, sess *bitwarden.Session, sent string, err error) {
	a.accountBusy.Set(false)
	sl := a.slotByID(slotID)
	if sl == nil || sl.Session != sess {
		a.closeAccountDialog()
		return
	}
	if err != nil {
		if a.accountDialogOpen.Peek() && a.accountDialogSlot.Peek() == slotID {
			a.accountErr.Set(a.accountErrText(err))
		} else {
			a.accountNotice.Set(a.accountErrText(err))
		}
		return
	}
	if a.accountDialogOpen.Peek() && a.accountDialogSlot.Peek() == slotID {
		a.accountErr.Set("")
		a.accountEmailSent.Set(sent)
		a.acctEmailCode.Set("")
		a.acctEmailCodeErr.Set("")
		a.accountEmailStep.Set(1)
	}
}

// submitAccountEmailVerify sends the verification code with the re-wrapped
// user key and completes the email change.
func (a *app) submitAccountEmailVerify() {
	if a.accountBusy.Peek() {
		return
	}
	sl := a.accountDialogSlotFor()
	if sl == nil || sl.Session == nil {
		a.accountErr.Set(locales.AccountErrSessionGone())
		return
	}
	newEmail := bitwarden.NormalizeEmail(a.acctNewEmail.Peek())
	if newEmail == "" {
		newEmail = bitwarden.NormalizeEmail(a.accountEmailSent.Peek())
	}
	code := strings.TrimSpace(a.acctEmailCode.Peek())
	cur := a.acctCurrentPw.Peek()
	ok := true
	if code == "" {
		a.acctEmailCodeErr.Set(locales.AccountErrCodeRequired())
		ok = false
	} else {
		a.acctEmailCodeErr.Set("")
	}
	if cur == "" {
		a.acctCurrentPwErr.Set(locales.AccountErrPasswordRequired())
		ok = false
	} else {
		a.acctCurrentPwErr.Set("")
	}
	if !ok {
		return
	}
	sess := sl.Session
	if sess.Locked() {
		a.accountErr.Set(locales.AccountErrLocked())
		return
	}
	slotID := sl.ID
	a.accountBusy.Set(true)
	a.accountErr.Set("")
	go func() {
		err := sess.ChangeEmail(context.Background(), cur, newEmail, code)
		a.post(func() { a.finishAccountEmailChange(slotID, sess, newEmail, err) })
	}()
}

func (a *app) finishAccountEmailChange(slotID string, sess *bitwarden.Session, newEmail string, err error) {
	a.accountBusy.Set(false)
	sl := a.slotByID(slotID)
	if err != nil {
		if sl != nil && sl.Session == sess && a.accountDialogOpen.Peek() && a.accountDialogSlot.Peek() == slotID {
			a.accountErr.Set(a.accountErrText(err))
		} else if sl != nil && sl.Session == sess {
			a.accountNotice.Set(a.accountErrText(err))
		}
		return
	}
	if sl == nil {
		a.closeAccountDialog()
		return
	}
	server := sl.Account.Server
	if sess != nil && sess.Server() != "" {
		server = sess.Server()
	}
	// Vaultwarden signs every session out on an email change. Only the
	// target account is removed; other accounts stay untouched, and the
	// login screen is prefilled with the new address and server.
	sess.ForgetSecrets()
	a.closeAccountDialog()
	a.removeSlot(sl, slotRemoval{
		forceLogin:    true,
		prefillEmail:  newEmail,
		prefillServer: server,
	})
}

// submitAccountDelete validates step 2 of the delete dialog and deletes the
// account on the server. Only a server success removes local state.
func (a *app) submitAccountDelete() {
	if a.accountBusy.Peek() {
		return
	}
	sl := a.accountDialogSlotFor()
	if sl == nil || sl.Session == nil {
		a.accountErr.Set(locales.AccountErrSessionGone())
		return
	}
	cur := a.acctCurrentPw.Peek()
	typed := strings.TrimSpace(a.acctDeleteEmail.Peek())
	targetEmail := sl.Account.Email
	if sl.Session != nil && sl.Session.Email != "" {
		targetEmail = sl.Session.Email
	}
	ok := true
	if cur == "" {
		a.acctCurrentPwErr.Set(locales.AccountErrPasswordRequired())
		ok = false
	} else {
		a.acctCurrentPwErr.Set("")
	}
	switch {
	case typed == "":
		a.acctDeleteEmailErr.Set(locales.AccountErrDeleteEmailRequired())
		ok = false
	case !strings.EqualFold(typed, targetEmail):
		a.acctDeleteEmailErr.Set(locales.AccountErrDeleteEmailMismatch())
		ok = false
	default:
		a.acctDeleteEmailErr.Set("")
	}
	if !ok {
		return
	}
	sess := sl.Session
	if sess.Locked() {
		a.accountErr.Set(locales.AccountErrLocked())
		return
	}
	slotID := sl.ID
	a.accountBusy.Set(true)
	a.accountErr.Set("")
	go func() {
		err := sess.DeleteAccount(context.Background(), cur)
		a.post(func() { a.finishAccountDelete(slotID, sess, err) })
	}()
}

func (a *app) finishAccountDelete(slotID string, sess *bitwarden.Session, err error) {
	a.accountBusy.Set(false)
	sl := a.slotByID(slotID)
	if sl == nil || sl.Session != sess {
		a.closeAccountDialog()
		return
	}
	if err != nil {
		msg := a.accountErrText(err)
		if bitwarden.IsNetworkError(err) {
			msg = strings.TrimSpace(msg + " " + locales.AccountDeleteNetworkHint())
		}
		if a.accountDialogOpen.Peek() && a.accountDialogSlot.Peek() == slotID {
			a.accountErr.Set(msg)
		} else {
			a.accountNotice.Set(msg)
		}
		return
	}
	name := sl.displayLabel()
	a.closeAccountDialog()
	a.removeSlot(sl, slotRemoval{})
	a.toast(locales.AccountToastDeletedTitle(), locales.AccountToastDeletedBody(name), "success")
}

// exportAccountBeforeDelete closes the delete dialog and opens the vault
// export for the target account. The account must be unlocked to export.
func (a *app) exportAccountBeforeDelete() {
	sl := a.accountDialogSlotFor()
	if sl == nil {
		return
	}
	if sl.Session == nil || sl.Locked.Peek() || sl.Session.Locked() {
		a.accountErr.Set(locales.AccountErrLocked())
		return
	}
	a.closeAccountDialog()
	if a.activeSlot() != sl {
		a.switchAccount(sl.ID)
	}
	a.closePreferences()
	a.openExportDialog()
}

// removeSlot removes one signed-in slot, cleaning only its own local files
// and memory state. Other accounts stay signed in and unlocked.
func (a *app) removeSlot(sl *accountSlot, opts slotRemoval) {
	if sl == nil {
		return
	}
	prevActive := a.activeSlot()
	isLast := len(a.slots) <= 1
	wasActive := prevActive == nil || prevActive.ID == sl.ID
	a.clearWatchtowerSession()
	a.cancelSSHAgentPending()
	if a.accountDialogOpen != nil && a.accountDialogOpen.Peek() &&
		a.accountDialogSlot != nil && a.accountDialogSlot.Peek() == sl.ID {
		a.closeAccountDialog()
	}
	if opts.prefillEmail != "" {
		a.savedEmail = opts.prefillEmail
		a.rememberEmail = true
	} else if isLast && a.rememberEmail && a.savedEmail == "" && sl.Account.Email != "" {
		a.savedEmail = sl.Account.Email
	}
	if opts.prefillServer != "" {
		a.server = opts.prefillServer
	} else if isLast && sl.Account.Server != "" {
		a.server = sl.Account.Server
	}
	a.stopSlotPush(sl)
	sl.SyncPending.Store(false)
	a.clearSlotDeviceTrustOnSignOut(sl, sl.Session)
	a.clearSlotBiometricsOnSignOut(sl, isLast)
	a.clearSlotPINOnSignOut(sl, isLast)
	a.unlocking.Set(false)
	sl.Account.MasterPassword = ""
	if sl.Session != nil {
		sl.Session.ForgetSecrets()
		sl.Session = nil
	}
	sl.Vault.Set(vault.Vault{})
	filtered := a.slots[:0]
	for _, s := range a.slots {
		if s.ID != sl.ID {
			filtered = append(filtered, s)
		}
	}
	a.slots = filtered
	if a.globalAccountFilter != nil {
		a.globalAccountFilter.Delete(sl.ID)
	}
	if a.accountDetailID != nil && a.accountDetailID.Peek() == sl.ID {
		a.accountDetailID.Set("")
	}

	if len(a.slots) == 0 {
		a.clearWebsiteIconsAll()
		a.clearLocalAttachments()
		a.clearLocalSendFiles()
		a.mergedAccounts.Set(false)
		a.addAccountOpen.Set(false)
		a.projectSlot(nil)
		a.clearPersistedSlot(sl)
		a.clearGeneratorHistoryOnLock()
		a.resetTwoFactorState()
		a.resetNewDeviceState()
		a.resetDeviceLoginState()
		a.authErr.Set(opts.authErr)
		a.screen.Set(screenLogin)
		a.resetVaultView()
		a.refreshSSHAgentState()
		a.syncFileMenuState()
		return
	}

	if len(a.slots) == 1 {
		a.mergedAccounts.Set(false)
	}
	// If another account was actively focused and remains signed in, leave its
	// session, view, and filters completely undisturbed.
	if !wasActive && prevActive != nil {
		a.clearPersistedSlot(sl)
		a.refreshLauncherVault()
		a.refreshSSHAgentState()
		a.scheduleWatchtowerScan(0, false)
		a.syncFileMenuState()
		a.bumpAccountsRev()
		if opts.forceLogin {
			a.authErr.Set(opts.authErr)
			a.screen.Set(screenLogin)
		}
		return
	}
	next := a.slots[0]
	for _, cand := range a.slots {
		if !cand.Locked.Peek() {
			next = cand
			break
		}
	}
	a.resetVaultView()
	a.projectSlot(next)
	a.refreshSlotBiometricState(next)
	a.refreshSlotPINState(next)
	a.projectSlot(next)
	a.clearPersistedSlot(sl)
	if next.Locked.Peek() {
		a.clearGeneratorHistoryOnLock()
	} else {
		a.reloadGeneratorHistory()
	}
	if opts.forceLogin {
		a.authErr.Set(opts.authErr)
		a.screen.Set(screenLogin)
	}
	a.refreshSSHAgentState()
	a.syncFileMenuState()
}

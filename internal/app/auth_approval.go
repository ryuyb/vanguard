package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vanguard/internal/biounlock"
	"vanguard/internal/bitwarden"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// authApprovalState manages pending Login-with-Device requests on already
// signed-in, unlocked accounts. Requests are strictly routed per account slot,
// blocked while locked, require explicit local re-verification before
// approval, and serialize concurrent approve/deny calls per (slotID, reqID).
type authApprovalState struct {
	authApprovalActive   *ui.Signal[*authApprovalItem]
	authApprovalTotal    *ui.Signal[int]
	authApprovalIndex    *ui.Signal[int]
	authApprovalBusy     *ui.Signal[bool]
	authApprovalDenying  *ui.Signal[bool]
	authApprovalErr      *ui.Signal[string]
	authApprovalPassword *ui.Signal[string]
	authApprovalShowPw   *ui.Signal[bool]

	authApprovalMu       sync.Mutex
	authApprovalInFlight map[string]bool
	authApprovalGen      atomic.Uint64
}

func (s *authApprovalState) init() {
	s.authApprovalActive = ui.NewSignal[*authApprovalItem](nil)
	s.authApprovalTotal = ui.NewSignal(0)
	s.authApprovalIndex = ui.NewSignal(0)
	s.authApprovalBusy = ui.NewSignal(false)
	s.authApprovalDenying = ui.NewSignal(false)
	s.authApprovalErr = ui.NewSignal("")
	s.authApprovalPassword = ui.NewSignal("")
	s.authApprovalShowPw = ui.NewSignal(false)
	s.authApprovalInFlight = map[string]bool{}
}

type authApprovalItem struct {
	SlotID       string
	AccountLabel string
	AccountEmail string
	ServerHost   string
	CanTouchID   bool
	Request      bitwarden.AuthRequest
}

func authApprovalKey(slotID, reqID string) string {
	return slotID + "\x00" + reqID
}

func (a *app) beginAuthApprovalFlight(slotID, reqID string) bool {
	key := authApprovalKey(slotID, reqID)
	a.authApprovalMu.Lock()
	defer a.authApprovalMu.Unlock()
	if a.authApprovalInFlight[key] {
		return false
	}
	a.authApprovalInFlight[key] = true
	return true
}

func (a *app) endAuthApprovalFlight(slotID, reqID string) {
	key := authApprovalKey(slotID, reqID)
	a.authApprovalMu.Lock()
	delete(a.authApprovalInFlight, key)
	a.authApprovalMu.Unlock()
}

// handleSlotAuthRequestPush routes a WebSocket UpdateAuthRequest (type 15)
// strictly to sl. Locked slots ignore it completely.
func (a *app) handleSlotAuthRequestPush(sl *accountSlot) {
	sl = a.slotOrFallback(sl)
	if sl == nil || sl.Session == nil || sl.Locked.Peek() || sl.Session.Locked() {
		return
	}
	a.refreshSlotAuthRequests(sl, true, false)
}

// refreshSlotAuthRequests fetches pending Login-with-Device requests for sl
// alone. If autoOpen is true and new requests are present, opens the approval
// dialog when none is currently shown. If reportEmpty is true, sets an inline
// Account-detail notice when no requests are pending.
func (a *app) refreshSlotAuthRequests(sl *accountSlot, autoOpen, reportEmpty bool) {
	sl = a.slotOrFallback(sl)
	if sl == nil || sl.Session == nil || sl.Locked.Peek() || sl.Session.Locked() {
		if reportEmpty && a.accountNotice != nil {
			a.accountNotice.Set(locales.AuthApprovalErrLocked())
		}
		return
	}
	sess := sl.Session
	slotID := sl.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		reqs, err := sess.PendingAuthRequests(ctx)
		a.post(func() {
			target := a.resolveSlotForApproval(slotID, sess)
			if target == nil || target.Locked.Peek() || target.Session == nil || target.Session.Locked() {
				return
			}
			if err != nil {
				if reportEmpty && a.accountNotice != nil {
					if errors.Is(err, bitwarden.ErrAuthRequestUnsupported) {
						a.accountNotice.Set(locales.DeviceLoginErrUnsupported())
					} else {
						a.accountNotice.Set(bitwarden.ErrorMessage(err))
					}
				}
				return
			}
			if target.PendingAuthRequests != nil {
				target.PendingAuthRequests.Set(reqs)
			}
			a.syncPendingAuthApprovals(autoOpen, target.ID)
			if reportEmpty && len(reqs) == 0 && a.accountNotice != nil {
				a.accountNotice.Set(locales.AccountNoPendingRequests())
			}
		})
	}()
}

// resolveSlotForApproval locates the live accountSlot matching slotID and sess
// so results from a signed-out or replaced slot are never applied.
func (a *app) resolveSlotForApproval(slotID string, sess *bitwarden.Session) *accountSlot {
	if slotID != "" {
		if sl := a.slotByID(slotID); sl != nil && sl.Session == sess {
			return sl
		}
		return nil
	}
	if a.fallbackSlot != nil && a.session == sess {
		return a.slotOrFallback(nil)
	}
	return nil
}

// allPendingAuthApprovals collects every unexpired pending Login-with-Device
// request across all currently UNLOCKED slots, preserving strict account
// attribution for each request.
func (a *app) allPendingAuthApprovals() []authApprovalItem {
	now := time.Now().UTC()
	var items []authApprovalItem
	appendSlot := func(sl *accountSlot) {
		if sl == nil || sl.Locked.Peek() {
			return
		}
		if sl.Session != nil && sl.Session.Locked() {
			return
		}
		if sl.PendingAuthRequests == nil {
			return
		}
		email := sl.Account.Email
		server := sl.Account.Server
		if sl.Session != nil {
			if sl.Session.Email != "" {
				email = sl.Session.Email
			}
			if sl.Session.Server() != "" {
				server = sl.Session.Server()
			}
		}
		canTouchID := sl.BioCanUnlock != nil && sl.BioCanUnlock.Peek() && a.bio != nil
		for _, req := range sl.PendingAuthRequests.Peek() {
			if !req.IsPending(now) {
				continue
			}
			items = append(items, authApprovalItem{
				SlotID:       sl.ID,
				AccountLabel: sl.displayLabel(),
				AccountEmail: email,
				ServerHost:   serverHost(server),
				CanTouchID:   canTouchID,
				Request:      req,
			})
		}
	}
	if len(a.slots) == 0 {
		appendSlot(a.slotOrFallback(nil))
		return items
	}
	for _, sl := range a.slots {
		appendSlot(sl)
	}
	return items
}

func (a *app) syncPendingAuthApprovals(autoOpen bool, preferSlotID string) {
	items := a.allPendingAuthApprovals()
	a.authApprovalTotal.Set(len(items))

	cur := a.authApprovalActive.Peek()
	if cur != nil {
		// Keep showing cur if it is still pending on an unlocked slot.
		for idx, it := range items {
			if it.SlotID == cur.SlotID && it.Request.ID == cur.Request.ID {
				a.authApprovalIndex.Set(idx + 1)
				return
			}
		}
		// Previously shown request vanished (locked, handled, or expired).
		a.closeAuthApprovalDialog()
	}

	if autoOpen && len(items) > 0 {
		a.openNextAuthApproval(preferSlotID)
	}
}

// openNextAuthApproval opens the approval dialog for the first pending request
// (preferring preferSlotID when specified).
func (a *app) openNextAuthApproval(preferSlotID string) {
	items := a.allPendingAuthApprovals()
	a.authApprovalTotal.Set(len(items))
	if len(items) == 0 {
		a.closeAuthApprovalDialog()
		return
	}
	chosenIdx := 0
	if preferSlotID != "" {
		for i, it := range items {
			if it.SlotID == preferSlotID {
				chosenIdx = i
				break
			}
		}
	}
	chosen := items[chosenIdx]
	a.authApprovalGen.Add(1)
	a.authApprovalPassword.Set("")
	a.authApprovalShowPw.Set(false)
	a.authApprovalErr.Set("")
	a.authApprovalBusy.Set(false)
	a.authApprovalDenying.Set(false)
	a.authApprovalIndex.Set(chosenIdx + 1)
	a.authApprovalActive.Set(&chosen)
}

// closeAuthApprovalDialog dismisses the approval modal and immediately zeroes
// its re-verification master password input.
func (a *app) closeAuthApprovalDialog() {
	a.authApprovalGen.Add(1)
	a.authApprovalPassword.Set("")
	a.authApprovalShowPw.Set(false)
	a.authApprovalErr.Set("")
	a.authApprovalBusy.Set(false)
	a.authApprovalDenying.Set(false)
	a.authApprovalActive.Set(nil)
}

// clearSlotAuthApprovalState clears sl's pending requests and cancels any
// active approval targeting sl (called on lock, lockAll, and sign-out).
func (a *app) clearSlotAuthApprovalState(sl *accountSlot) {
	if sl != nil {
		if sl.AuthPollCancel != nil {
			sl.AuthPollCancel()
			sl.AuthPollCancel = nil
		}
		if sl.PendingAuthRequests != nil {
			sl.PendingAuthRequests.Set(nil)
		}
	}
	if cur := a.authApprovalActive.Peek(); cur != nil && (sl == nil || cur.SlotID == sl.ID) {
		a.closeAuthApprovalDialog()
	}
	items := a.allPendingAuthApprovals()
	a.authApprovalTotal.Set(len(items))
}

func (a *app) removeHandledAuthRequest(slotID, reqID string) {
	var sl *accountSlot
	if slotID != "" {
		sl = a.slotByID(slotID)
	} else {
		sl = a.slotOrFallback(nil)
	}
	if sl != nil && sl.PendingAuthRequests != nil {
		prev := sl.PendingAuthRequests.Peek()
		next := make([]bitwarden.AuthRequest, 0, len(prev))
		for _, r := range prev {
			if r.ID != reqID {
				next = append(next, r)
			}
		}
		sl.PendingAuthRequests.Set(next)
	}
	a.closeAuthApprovalDialog()
	items := a.allPendingAuthApprovals()
	a.authApprovalTotal.Set(len(items))
	if len(items) > 0 {
		a.openNextAuthApproval("")
	}
}

func (a *app) slotForApprovalItem(item *authApprovalItem) *accountSlot {
	if item == nil {
		return nil
	}
	if item.SlotID != "" {
		return a.slotByID(item.SlotID)
	}
	return a.slotOrFallback(nil)
}

// approveActiveAuthRequestWithPassword performs offline local master-password
// re-verification for the target account before encrypting the user key to the
// requesting device's RSA public key and sending PUT /api/auth-requests/{id}.
// Never transmits the master password and aborts if the account locks mid-flow.
func (a *app) approveActiveAuthRequestWithPassword() {
	item := a.authApprovalActive.Peek()
	if item == nil || a.authApprovalBusy.Peek() {
		return
	}
	sl := a.slotForApprovalItem(item)
	if sl == nil || sl.Locked.Peek() || (sl.Session != nil && sl.Session.Locked()) {
		a.authApprovalErr.Set(locales.AuthApprovalErrLocked())
		a.clearSlotAuthApprovalState(sl)
		return
	}
	pw := a.authApprovalPassword.Peek()
	if pw == "" {
		a.authApprovalErr.Set(locales.AuthApprovalErrPasswordRequired())
		return
	}
	if !a.beginAuthApprovalFlight(item.SlotID, item.Request.ID) {
		return
	}
	gen := a.authApprovalGen.Load()
	a.authApprovalBusy.Set(true)
	a.authApprovalDenying.Set(false)
	a.authApprovalErr.Set("")
	a.authApprovalPassword.Set("")

	sess := sl.Session
	localPw := sl.Account.MasterPassword
	req := item.Request
	slotID := item.SlotID
	email := item.AccountEmail

	go func() {
		defer a.endAuthApprovalFlight(slotID, req.ID)
		// Step 1: Re-verify locally (offline) before touching the network.
		if sess != nil {
			if err := sess.VerifyMasterPassword(pw); err != nil {
				pw = ""
				a.post(func() {
					if a.authApprovalGen.Load() != gen {
						return
					}
					a.authApprovalBusy.Set(false)
					a.authApprovalErr.Set(locales.AuthApprovalErrWrongPassword())
				})
				return
			}
		} else if pw != localPw {
			pw = ""
			a.post(func() {
				if a.authApprovalGen.Load() != gen {
					return
				}
				a.authApprovalBusy.Set(false)
				a.authApprovalErr.Set(locales.AuthApprovalErrWrongPassword())
			})
			return
		}
		pw = ""

		// Step 2: Re-check lock state and generation before approving.
		if a.authApprovalGen.Load() != gen || (sess != nil && sess.Locked()) {
			a.post(func() {
				if a.authApprovalGen.Load() == gen {
					a.authApprovalBusy.Set(false)
					a.authApprovalErr.Set(locales.AuthApprovalErrLocked())
				}
			})
			return
		}

		var err error
		if sess != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err = sess.ApproveAuthRequest(ctx, req)
		}
		a.post(func() {
			if a.authApprovalGen.Load() != gen {
				return
			}
			a.authApprovalBusy.Set(false)
			if err != nil {
				a.authApprovalErr.Set(authApprovalErrorMessage(err))
				if errors.Is(err, bitwarden.ErrAuthRequestAlreadyHandled) || errors.Is(err, bitwarden.ErrAuthRequestExpired) {
					a.removeHandledAuthRequest(slotID, req.ID)
				}
				return
			}
			a.removeHandledAuthRequest(slotID, req.ID)
			a.toast(locales.AuthApprovalToastApprovedTitle(), locales.AuthApprovalToastApprovedBody(email), "success")
		})
	}()
}

// approveActiveAuthRequestWithTouchID re-verifies locally with Touch ID before
// approving the active login request for an unlocked slot.
func (a *app) approveActiveAuthRequestWithTouchID() {
	item := a.authApprovalActive.Peek()
	if item == nil || a.authApprovalBusy.Peek() || a.bio == nil {
		return
	}
	sl := a.slotForApprovalItem(item)
	if sl == nil || sl.Locked.Peek() || (sl.Session != nil && sl.Session.Locked()) {
		a.authApprovalErr.Set(locales.AuthApprovalErrLocked())
		a.clearSlotAuthApprovalState(sl)
		return
	}
	if !a.beginAuthApprovalFlight(item.SlotID, item.Request.ID) {
		return
	}
	gen := a.authApprovalGen.Load()
	a.authApprovalBusy.Set(true)
	a.authApprovalDenying.Set(false)
	a.authApprovalErr.Set("")
	a.authApprovalPassword.Set("")

	bio := a.bio
	sess := sl.Session
	req := item.Request
	slotID := item.SlotID
	email := item.AccountEmail

	go func() {
		defer a.endAuthApprovalFlight(slotID, req.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := bio.Authenticate(ctx, locales.AuthApprovalTitle()); err != nil {
			a.post(func() {
				if a.authApprovalGen.Load() != gen {
					return
				}
				a.authApprovalBusy.Set(false)
				if errors.Is(err, biounlock.ErrCanceled) {
					return
				}
				a.authApprovalErr.Set(authApprovalBiometricErr(err))
			})
			return
		}
		if a.authApprovalGen.Load() != gen || (sess != nil && sess.Locked()) {
			a.post(func() {
				if a.authApprovalGen.Load() == gen {
					a.authApprovalBusy.Set(false)
					a.authApprovalErr.Set(locales.AuthApprovalErrLocked())
				}
			})
			return
		}
		var err error
		if sess != nil {
			err = sess.ApproveAuthRequest(ctx, req)
		}
		a.post(func() {
			if a.authApprovalGen.Load() != gen {
				return
			}
			a.authApprovalBusy.Set(false)
			if err != nil {
				a.authApprovalErr.Set(authApprovalErrorMessage(err))
				if errors.Is(err, bitwarden.ErrAuthRequestAlreadyHandled) || errors.Is(err, bitwarden.ErrAuthRequestExpired) {
					a.removeHandledAuthRequest(slotID, req.ID)
				}
				return
			}
			a.removeHandledAuthRequest(slotID, req.ID)
			a.toast(locales.AuthApprovalToastApprovedTitle(), locales.AuthApprovalToastApprovedBody(email), "success")
		})
	}()
}

// denyActiveAuthRequest explicitly denies the active pending login request.
func (a *app) denyActiveAuthRequest() {
	item := a.authApprovalActive.Peek()
	if item == nil || a.authApprovalBusy.Peek() {
		return
	}
	sl := a.slotForApprovalItem(item)
	if sl == nil || sl.Locked.Peek() || (sl.Session != nil && sl.Session.Locked()) {
		a.authApprovalErr.Set(locales.AuthApprovalErrLocked())
		a.clearSlotAuthApprovalState(sl)
		return
	}
	if !a.beginAuthApprovalFlight(item.SlotID, item.Request.ID) {
		return
	}
	gen := a.authApprovalGen.Load()
	a.authApprovalBusy.Set(true)
	a.authApprovalDenying.Set(true)
	a.authApprovalErr.Set("")
	a.authApprovalPassword.Set("")

	sess := sl.Session
	reqID := item.Request.ID
	slotID := item.SlotID
	email := item.AccountEmail

	go func() {
		defer a.endAuthApprovalFlight(slotID, reqID)
		var err error
		if sess != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err = sess.DenyAuthRequest(ctx, reqID)
		}
		a.post(func() {
			if a.authApprovalGen.Load() != gen {
				return
			}
			a.authApprovalBusy.Set(false)
			a.authApprovalDenying.Set(false)
			if err != nil && !errors.Is(err, bitwarden.ErrAuthRequestAlreadyHandled) {
				a.authApprovalErr.Set(authApprovalErrorMessage(err))
				return
			}
			a.removeHandledAuthRequest(slotID, reqID)
			a.toast(locales.AuthApprovalToastDeniedTitle(), locales.AuthApprovalToastDeniedBody(email), "info")
		})
	}()
}

func authApprovalBiometricErr(err error) string {
	switch {
	case errors.Is(err, biounlock.ErrNotRecognized):
		return locales.AuthTouchIDErrNotRecognized()
	case errors.Is(err, biounlock.ErrBiometryLockout):
		return locales.AuthTouchIDErrLockout()
	case errors.Is(err, biounlock.ErrBiometryChanged):
		return locales.AuthTouchIDErrBiometryChanged()
	default:
		return locales.AuthTouchIDErrUnavailable()
	}
}

func authApprovalErrorMessage(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, bitwarden.ErrAuthRequestApprovalLocked):
		return locales.AuthApprovalErrLocked()
	case errors.Is(err, bitwarden.ErrAuthRequestAlreadyHandled), errors.Is(err, bitwarden.ErrAuthRequestExpired):
		return locales.AuthApprovalErrAlreadyHandled()
	case bitwarden.IsNetworkError(err):
		return locales.TwoFactorErrNetwork()
	default:
		return bitwarden.ErrorMessage(err)
	}
}

func formatAuthRequestSource(req bitwarden.AuthRequest) string {
	dev := strings.TrimSpace(req.RequestDeviceType)
	ip := strings.TrimSpace(req.RequestIPAddress)
	switch {
	case dev != "" && ip != "":
		return dev + " · " + ip
	case dev != "":
		return dev
	case ip != "":
		return ip
	default:
		return "—"
	}
}

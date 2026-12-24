package app

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"vanguard/internal/bitwarden"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// The app talks to a real Vaultwarden server through a session (session.go):
// logging in derives its keys, a sync fills the vault, every edit goes to
// the server and every push notification pulls the vault again. A vault
// opened without a session — the tests' seeded one — keeps the local
// in-memory behaviour.

// toast shows a short message near the bottom of the window. Outside a
// window (in tests) it only logs.
func (a *app) toast(title, description, kind string) {
	if a.toastFn != nil {
		a.toastFn(title, description, kind)
		return
	}
	if a.windowCtx() == nil {
		log.Printf("%s: %s", title, description)
		return
	}
	ui.Current().AddToast(ui.Toast{Title: title, Description: description, Type: kind})
}

// setCtx records the window's context (the view's), for post and after.
func (a *app) setCtx(ctx *ui.Context) {
	a.ctxP.Store(ctx)
	if a.ctxReady != nil {
		a.ctxOnce.Do(func() { close(a.ctxReady) })
	}
}

// windowCtx returns the window's context, or nil without a window.
func (a *app) windowCtx() *ui.Context { return a.ctxP.Load() }

// postedQueue holds what goroutines posted while there is no window (a
// headless test): the test goroutine runs them in drainPosted, as the
// window thread would, so no signal is written off the UI thread. One
// queue for the package: tests do not run in parallel.
var (
	postedMu sync.Mutex
	postedQ  []func()
)

// post runs fn on the window's thread: from a goroutine it posts to the
// view's context, and in a test with no window it queues fn for the test
// goroutine (drainPosted), so a signal is never written from a background
// goroutine.
func (a *app) post(fn func()) {
	if ctx := a.windowCtx(); ctx != nil {
		ctx.Post(fn)
		return
	}
	postedMu.Lock()
	postedQ = append(postedQ, fn)
	postedMu.Unlock()
}

// drainPosted runs what goroutines posted while there is no window. The
// test goroutine calls it, standing in for the window thread; a callback
// that posts again is run in the same drain, up to a bound.
func drainPosted() {
	for range 100 {
		postedMu.Lock()
		q := postedQ
		postedQ = nil
		postedMu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, fn := range q {
			fn()
		}
	}
}

// beginSync asks the server for the vault in the background and replaces
// the app's copy when it arrives. It does nothing while locked or signed
// out.
func (a *app) beginSync()      { a.beginSyncWith(false) }
func (a *app) beginSyncQuiet() { a.beginSyncWith(true) }

func (a *app) beginSyncWith(quiet bool) {
	if sl := a.activeSlot(); sl != nil {
		a.beginSlotSyncWith(sl, quiet)
		return
	}
	sess := a.session
	if sess == nil || sess.Locked() {
		return
	}
	if !a.syncing.CompareAndSwap(false, true) {
		a.syncPending.Store(true)
		return
	}
	a.syncPending.Store(false)
	a.syncingSig.Set(true)
	a.syncStatus.Set(locales.SyncSyncing())
	ctx := context.Background()
	go func() {
		if err := sess.EnsureToken(ctx); err != nil {
			a.syncPending.Store(false)
			a.syncing.Store(false)
			a.post(func() { a.handleSyncError(err, quiet) })
			return
		}
		v, err := sess.Sync(ctx)
		if err != nil {
			a.syncPending.Store(false)
			a.syncing.Store(false)
			a.post(func() { a.handleSyncError(err, quiet) })
			return
		}
		now := time.Now()
		resync := a.syncPending.Swap(false)
		a.syncing.Store(false)
		a.post(func() {
			if a.session != sess || a.locked.Peek() {
				a.syncingSig.Set(false)
				return
			}
			a.lastSyncedAt = now
			a.applySyncedVault(v)
			a.syncingSig.Set(false)
			a.syncStatus.Set(locales.SyncSynced(clock(now)))
			if resync {
				a.beginSyncQuiet()
			}
		})
	}()
}

// beginSlotSyncWith syncs a specific account slot in the background without
// interfering with other signed-in accounts.
func (a *app) beginSlotSyncWith(sl *accountSlot, quiet bool) {
	if sl == nil || sl.Session == nil || sl.Session.Locked() {
		return
	}
	sess := sl.Session
	if !sl.Syncing.CompareAndSwap(false, true) {
		sl.SyncPending.Store(true)
		return
	}
	sl.SyncPending.Store(false)
	sl.SyncingSig.Set(true)
	sl.SyncStatus.Set(locales.SyncSyncing())
	if a.activeSlot() == sl {
		a.syncingSig.Set(true)
		a.syncStatus.Set(locales.SyncSyncing())
	}
	ctx := context.Background()
	go func() {
		if err := sess.EnsureToken(ctx); err != nil {
			sl.SyncPending.Store(false)
			sl.Syncing.Store(false)
			a.post(func() { a.handleSlotSyncError(sl, err, quiet) })
			return
		}
		v, err := sess.Sync(ctx)
		if err != nil {
			sl.SyncPending.Store(false)
			sl.Syncing.Store(false)
			a.post(func() { a.handleSlotSyncError(sl, err, quiet) })
			return
		}
		now := time.Now()
		resync := sl.SyncPending.Swap(false)
		sl.Syncing.Store(false)
		a.post(func() {
			if sl.Session != sess || sl.Locked.Peek() {
				sl.SyncingSig.Set(false)
				if a.activeSlot() == sl {
					a.syncingSig.Set(false)
				}
				return
			}
			sl.LastSyncedAt = now
			a.applySyncedVaultToSlot(sl, v)
			sl.SyncingSig.Set(false)
			status := locales.SyncSynced(clock(now))
			sl.SyncStatus.Set(status)
			if a.activeSlot() == sl {
				a.lastSyncedAt = now
				a.syncingSig.Set(false)
				a.syncStatus.Set(status)
			}
			if resync {
				a.beginSlotSyncWith(sl, true)
			}
		})
	}()
}

func (a *app) handleSlotSyncError(sl *accountSlot, err error, quiet bool) {
	if sl == nil {
		a.handleSyncError(err, quiet)
		return
	}
	sl.SyncingSig.Set(false)
	var status string
	switch {
	case bitwarden.IsAuthRejected(err):
		a.stopSlotPush(sl)
		status = locales.SyncSessionExpired()
		a.toast(locales.SyncSessionExpired(), locales.ToastSessionExpiredBody(), "error")
	case bitwarden.IsNetworkError(err):
		status = offlineStatusLabel(sl.LastSyncedAt)
		if !quiet {
			a.toast(locales.ToastCouldNotSync(), bitwarden.ErrorMessage(err), "error")
		}
	default:
		status = locales.SyncNotSynced()
		if !quiet {
			a.toast(locales.ToastCouldNotSync(), bitwarden.ErrorMessage(err), "error")
		}
	}
	sl.SyncStatus.Set(status)
	if a.activeSlot() == sl {
		a.syncingSig.Set(false)
		a.syncStatus.Set(status)
	}
}

func (a *app) handleSyncError(err error, quiet bool) {
	a.syncingSig.Set(false)
	switch {
	case bitwarden.IsAuthRejected(err):
		a.stopPush()
		a.syncStatus.Set(locales.SyncSessionExpired())
		a.toast(locales.SyncSessionExpired(), locales.ToastSessionExpiredBody(), "error")
	case bitwarden.IsNetworkError(err):
		a.syncStatus.Set(offlineStatusLabel(a.lastSyncedAt))
		if !quiet {
			a.toast(locales.ToastCouldNotSync(), bitwarden.ErrorMessage(err), "error")
		}
	default:
		a.syncStatus.Set(locales.SyncNotSynced())
		if !quiet {
			a.toast(locales.ToastCouldNotSync(), bitwarden.ErrorMessage(err), "error")
		}
	}
}

func cachedStatusLabel(syncedAt time.Time) string {
	if syncedAt.IsZero() {
		return locales.SyncCached()
	}
	return locales.SyncCachedAt(clock(syncedAt.Local()))
}

func offlineStatusLabel(syncedAt time.Time) string {
	if syncedAt.IsZero() {
		return locales.SyncOffline()
	}
	return locales.SyncOfflineCached(clock(syncedAt.Local()))
}

// loadCachedVault decrypts the session's encrypted snapshot (from memory or
// disk) so unlocking works completely offline.
func (a *app) loadCachedVault(sess *bitwarden.Session) (vault.Vault, time.Time, bool) {
	return a.loadCachedVaultForSlot(a.slotForSession(sess), sess)
}

func (a *app) loadCachedVaultForSlot(sl *accountSlot, sess *bitwarden.Session) (vault.Vault, time.Time, bool) {
	if sess == nil || sess.Locked() {
		return vault.Vault{}, time.Time{}, false
	}
	snap := sess.Snapshot()
	if snap.Version == 0 && a.store != nil {
		var loaded bitwarden.VaultSnapshot
		var err error
		if sl != nil {
			loaded, err = a.store.loadVaultCacheFor(sl.ID, sl.LegacyRoot)
		} else {
			loaded, err = a.store.loadVaultCache()
		}
		if err == nil {
			snap = loaded
		}
	}
	if snap.Version == 0 {
		return vault.Vault{}, time.Time{}, false
	}
	if snap.UserID != "" && sess.UserID != "" && snap.UserID != sess.UserID {
		return vault.Vault{}, time.Time{}, false
	}
	v, err := sess.DecodeSnapshot(snap)
	if err != nil {
		log.Printf("decrypting vault cache: %v", err)
		return vault.Vault{}, time.Time{}, false
	}
	return v, snap.SyncedAt, true
}

// remoteUnlock derives the master key and decrypts the local vault cache off
// the UI thread so PBKDF2/Argon2id does not stall the window. Once unlocked
// locally, a quiet background sync refreshes from the server when reachable.
func (a *app) remoteUnlock(password string, onErr func(string)) {
	a.remoteUnlockSlot(a.activeSlot(), password, onErr)
}

func (a *app) remoteUnlockSlot(sl *accountSlot, password string, onErr func(string)) {
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	if sess == nil || a.unlocking.Peek() {
		return
	}
	a.cancelBiometricPrompt()
	a.bioErr.Set("")
	a.pinErr.Set("")
	a.unlocking.Set(true)
	go func() {
		if err := sess.UnlockWith(password); err != nil {
			a.post(func() {
				a.unlocking.Set(false)
				if onErr != nil {
					onErr(locales.AuthErrWrongPassword())
				}
			})
			return
		}
		cached, syncedAt, hasCache := a.loadCachedVaultForSlot(sl, sess)
		a.post(func() {
			a.unlocking.Set(false)
			if sl != nil {
				if sl.Session != sess {
					return
				}
				sl.BioSessionKey.clear()
				a.bioSessionKey.clear()
				a.finishRemoteUnlockSlot(sl, sess, cached, syncedAt, hasCache)
				return
			}
			if a.session != sess {
				return
			}
			a.bioSessionKey.clear()
			a.finishRemoteUnlock(sess, cached, syncedAt, hasCache)
		})
	}()
}

// finishRemoteUnlock transitions the UI out of the locked state once a server
// session has been unlocked by either master password or Touch ID.
func (a *app) finishRemoteUnlock(sess *bitwarden.Session, cached vault.Vault, syncedAt time.Time, hasCache bool) {
	if sl := a.slotForSession(sess); sl != nil {
		a.finishRemoteUnlockSlot(sl, sess, cached, syncedAt, hasCache)
		return
	}
	if hasCache {
		a.applySyncedVault(cached)
		a.lastSyncedAt = syncedAt
		a.syncStatus.Set(cachedStatusLabel(syncedAt))
	}
	a.locked.Set(false)
	a.bioAutoPromptArmed = false
	a.reloadGeneratorHistory()
	a.scheduleWatchtowerScan(0, false)
	a.syncFileMenuState()
	a.refreshSSHAgentState()
	a.refreshBiometricState()
	a.hydrateSessionPIN(sess)
	if sess.HasTokens() {
		a.startPush()
		a.beginSyncQuiet()
	} else {
		a.syncStatus.Set(locales.SyncSessionExpired())
	}
}

func (a *app) finishRemoteUnlockSlot(sl *accountSlot, sess *bitwarden.Session, cached vault.Vault, syncedAt time.Time, hasCache bool) {
	if sl == nil {
		return
	}
	if hasCache {
		a.applySyncedVaultToSlot(sl, cached)
		sl.LastSyncedAt = syncedAt
		sl.SyncStatus.Set(cachedStatusLabel(syncedAt))
	}
	sl.Locked.Set(false)
	a.bioAutoPromptArmed = false
	a.refreshSlotBiometricState(sl)
	a.hydrateSessionPINForSlot(sl, sess)
	if sess.HasTokens() {
		a.startSlotPush(sl)
		a.beginSlotSyncWith(sl, true)
	} else {
		sl.SyncStatus.Set(locales.SyncSessionExpired())
	}
	if a.activeSlot() == sl {
		a.projectSlot(sl)
		a.reloadGeneratorHistory()
	} else {
		if a.isMergedViewPeek() {
			a.locked.Set(!a.hasAnyUnlockedAccountPeek())
		}
		a.refreshLauncherVault()
		a.bumpAccountsRev()
	}
	a.scheduleWatchtowerScan(0, false)
	a.refreshSSHAgentState()
	a.syncFileMenuState()
}

// applySyncedVault replaces the vault with a fresh sync, keeping the choice
// when the chosen cipher still exists. A cipher chosen is refreshed from
// the new vault: an edit dialog holds its own copy.
func (a *app) applySyncedVault(v vault.Vault) {
	if sl := a.activeSlot(); sl != nil {
		a.applySyncedVaultToSlot(sl, v)
		return
	}
	prev := a.vault.Peek()
	a.vault.Set(v)
	a.refreshLauncherVault()
	a.refreshSSHAgentState()
	a.pruneStaleSelection(v)
	if !sameVault(prev, v) && !a.locked.Peek() {
		a.scheduleWatchtowerScan(wtScanDebounce, false)
	}
}

func (a *app) applySyncedVaultToSlot(sl *accountSlot, v vault.Vault) {
	if sl == nil {
		a.applySyncedVault(v)
		return
	}
	a.setSlotVault(sl, v)
	visible := a.displayVaultPeek()
	a.pruneStaleSelection(visible)
}

func (a *app) displayVaultPeek() vault.Vault {
	if len(a.slots) == 0 {
		return a.vault.Peek()
	}
	if a.isMergedViewPeek() {
		return a.mergedUnlockedVaultPeek()
	}
	if sl := a.activeSlot(); sl != nil {
		return sl.Vault.Peek()
	}
	return a.vault.Peek()
}

func (a *app) pruneStaleSelection(v vault.Vault) {
	if id := a.selected.Peek(); id != "" && v.ByID(id).ID == "" {
		a.selected.Set("")
		a.selectedAccount.Set("")
	}
	if a.selectedMany != nil && a.selectedMany.PeekLen() > 0 {
		for _, id := range a.selectedMany.PeekKeys() {
			if v.ByID(id).ID == "" {
				a.selectedMany.Delete(id)
			}
		}
	}
	if id := a.folder.Peek(); id != "" && id != vault.FolderNone {
		if _, ok := v.FolderByID(id); !ok {
			a.folder.Set("")
		}
	}
	if vf := a.vaultFilter.Peek(); vf != "" && vf != vault.VaultPersonal {
		if org, ok := v.OrganizationByID(vf); !ok || !org.Active() {
			a.vaultFilter.Set("")
		}
	}
	if cid := a.collection.Peek(); cid != "" {
		if _, ok := v.CollectionByID(cid); !ok {
			a.collection.Set("")
		}
	}
	if c := a.assignDialog.Peek(); c != nil {
		if latest := v.ByID(c.ID); latest.ID == "" || !latest.CanAssignCollectionsIn(v) {
			a.assignDialog.Set(nil)
		}
	}
	if req := a.collectionDialog.Peek(); req != nil {
		if org, ok := v.OrganizationByID(req.OrgID); !ok || !org.Active() {
			a.collectionDialog.Set(nil)
		} else if req.ID != "" {
			if _, ok := v.CollectionByID(req.ID); !ok {
				a.collectionDialog.Set(nil)
			}
		}
	}
	if a.shareDialog.Peek() != nil && len(v.WritableOrganizations()) == 0 {
		a.shareDialog.Set(nil)
	}
}

// startPush opens the WebSocket that tells the app when another device
// changed the vault, and syncs on every notice, coalesced while one sync is
// already running.
func (a *app) startPush() {
	if sl := a.activeSlot(); sl != nil {
		a.startSlotPush(sl)
		return
	}
	sess := a.session
	if sess == nil {
		return
	}
	a.stopPush()
	ctx, cancel := context.WithCancel(context.Background())
	a.pushCancel = cancel
	var hc *http.Client
	if sess.API != nil {
		hc = sess.API.HTTPClient()
	}
	a.notifier = bitwarden.StartNotifierWithTransport(ctx, sess.NotificationsURL(), sess.Token, hc,
		func(ev bitwarden.PushEvent) {
			if ev.Type == bitwarden.UpdateLogOut {
				a.post(func() { a.signOut() })
				return
			}
			if !ev.NeedsSync() {
				return
			}
			a.post(func() { a.scheduleSync() })
		},
		func(up bool) {
			a.post(func() { a.pushConnected.Set(up) })
		})
}

func (a *app) startSlotPush(sl *accountSlot) {
	if sl == nil || sl.Session == nil {
		return
	}
	a.stopSlotPush(sl)
	sess := sl.Session
	ctx, cancel := context.WithCancel(context.Background())
	sl.PushCancel = cancel
	var hc *http.Client
	if sess.API != nil {
		hc = sess.API.HTTPClient()
	}
	sl.Notifier = bitwarden.StartNotifierWithTransport(ctx, sess.NotificationsURL(), sess.Token, hc,
		func(ev bitwarden.PushEvent) {
			if ev.Type == bitwarden.UpdateLogOut {
				a.post(func() { a.signOutSlot(sl) })
				return
			}
			if !ev.NeedsSync() {
				return
			}
			a.post(func() { a.scheduleSlotSync(sl) })
		},
		func(up bool) {
			a.post(func() {
				sl.PushConnected.Set(up)
				if a.activeSlot() == sl {
					a.pushConnected.Set(up)
				}
			})
		})
}

// stopPush closes the active WebSocket (and all slot sockets when locking all
// or shutting down).
func (a *app) stopPush() {
	if sl := a.activeSlot(); sl != nil {
		a.stopSlotPush(sl)
	}
	if a.pushCancel != nil {
		a.pushCancel()
		a.pushCancel = nil
	}
	if a.notifier != nil {
		a.notifier.Stop()
		a.notifier = nil
	}
	a.pushConnected.Set(false)
}

func (a *app) stopSlotPush(sl *accountSlot) {
	if sl == nil {
		return
	}
	if sl.SyncTimer != nil {
		sl.SyncTimer()
		sl.SyncTimer = nil
	}
	if sl.PushCancel != nil {
		sl.PushCancel()
		sl.PushCancel = nil
	}
	if sl.Notifier != nil {
		sl.Notifier.Stop()
		sl.Notifier = nil
	}
	sl.PushConnected.Set(false)
	if a.activeSlot() == sl {
		a.pushConnected.Set(false)
	}
}

func (a *app) scheduleSlotSync(sl *accountSlot) {
	if sl == nil || sl.Session == nil || sl.Session.Locked() {
		return
	}
	if sl.SyncTimer != nil {
		sl.SyncTimer()
	}
	sl.SyncTimer = a.after(300*time.Millisecond, func() {
		sl.SyncTimer = nil
		a.beginSlotSyncWith(sl, true)
	})
}

// scheduleSync asks for a sync from a push notice, debounced: a burst of
// pushes (an import, a bulk move) becomes one sync shortly after.
func (a *app) scheduleSync() {
	if sl := a.activeSlot(); sl != nil {
		a.scheduleSlotSync(sl)
		return
	}
	if a.session == nil || a.session.Locked() {
		return
	}
	if a.syncTimer != nil {
		a.syncTimer()
	}
	a.syncTimer = a.after(300*time.Millisecond, func() {
		a.syncTimer = nil
		a.beginSyncQuiet()
	})
}

// after runs fn after d on the window's clock; in tests with no window it
// queues fn at once (post), so a test does not wait on wall time.
func (a *app) after(d time.Duration, fn func()) func() {
	ctx := a.windowCtx()
	if ctx == nil {
		a.post(fn)
		return func() {}
	}
	return ctx.After(d, fn)
}

// syncNow is the menu's Sync now: a fresh sync for the active account, or all
// unlocked remote accounts when viewing the merged vault.
func (a *app) syncNow() {
	if a.isMergedViewPeek() {
		synced := false
		for _, sl := range a.unlockedSlotsPeek() {
			if sl.Session != nil {
				a.beginSlotSyncWith(sl, false)
				synced = true
			}
		}
		if !synced {
			a.toast(locales.ToastNotConnected(), locales.ToastNotConnectedBody(), "")
		}
		return
	}
	if sl := a.activeSlot(); sl != nil {
		if sl.Session == nil {
			a.toast(locales.ToastNotConnected(), locales.ToastNotConnectedBody(), "")
			return
		}
		a.beginSlotSyncWith(sl, false)
		return
	}
	if a.session == nil {
		a.toast(locales.ToastNotConnected(), locales.ToastNotConnectedBody(), "")
		return
	}
	a.beginSync()
}

/* remote writes: each one goes to the server and applies what it answered */

// ensureSessionReady refreshes the token before a write when it is close
// to expiring, and reports a locked or missing session.
func (a *app) ensureSessionReady() bool {
	return a.ensureSlotSessionReady(a.activeSlot())
}

func (a *app) ensureSlotSessionReady(sl *accountSlot) bool {
	s := a.session
	if sl != nil {
		s = sl.Session
	}
	if s == nil {
		return false
	}
	if s.Locked() {
		a.toast(locales.ToastLocked(), locales.ToastLockedBody(), "error")
		return false
	}
	return true
}

// runRemote runs one server call on a goroutine. On success apply runs on
// the window's thread with the answer; on failure an error toast shows and
// failed runs too.
func runRemote[T any](a *app, call func(ctx context.Context) (T, error), apply func(T)) {
	runRemoteForSlot(a, a.activeSlot(), call, apply)
}

func runRemoteForSlot[T any](a *app, sl *accountSlot, call func(ctx context.Context) (T, error), apply func(T)) {
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	go func() {
		ctx := context.Background()
		if sess == nil {
			return
		}
		if err := sess.EnsureToken(ctx); err != nil {
			a.post(func() { a.toast(locales.ToastServerError(), bitwarden.ErrorMessage(err), "error") })
			return
		}
		out, err := call(ctx)
		if err != nil {
			a.post(func() { a.reportWriteErrorForSlot(sl, err) })
			return
		}
		a.post(func() { apply(out) })
	}()
}

// runRemoteVoid is runRemote for calls that answer nothing.
func runRemoteVoid(a *app, call func(ctx context.Context) error) {
	runRemoteVoidForSlot(a, a.activeSlot(), call)
}

func runRemoteVoidForSlot(a *app, sl *accountSlot, call func(ctx context.Context) error) {
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	go func() {
		ctx := context.Background()
		if sess == nil {
			return
		}
		if err := sess.EnsureToken(ctx); err != nil {
			a.post(func() { a.toast(locales.ToastServerError(), bitwarden.ErrorMessage(err), "error") })
			return
		}
		if err := call(ctx); err != nil {
			a.post(func() { a.reportWriteErrorForSlot(sl, err) })
		}
	}()
}

// reportWriteErrorForSlot shows why a write to the server failed.
func (a *app) reportWriteErrorForSlot(sl *accountSlot, err error) {
	if bitwarden.IsStaleEdit(err) {
		a.toast(locales.ToastStaleEditTitle(), locales.ToastStaleEditBody(), "error")
		a.editing.Set(nil)
		a.newOpen.Set(false)
		if a.passkeyDialog != nil {
			a.passkeyDialog.Set(nil)
		}
		if sl != nil {
			a.beginSlotSyncWith(sl, true)
		} else {
			a.beginSyncQuiet()
		}
		return
	}
	if errors.Is(err, bitwarden.ErrPasskeyNotSupported) {
		a.toast(locales.ToastPasskeyServerDroppedTitle(), locales.PasskeyErrServerUnsupported(), "error")
		if sl != nil {
			a.beginSlotSyncWith(sl, true)
		} else {
			a.beginSyncQuiet()
		}
		return
	}
	a.toast(locales.ToastCouldNotSave(), bitwarden.ErrorMessage(err), "error")
}

// openRemoteSession opens the vault view for a server session that has
// just logged in and synced: the account details come from the session.
func (a *app) openRemoteSession(sess *bitwarden.Session, v vault.Vault) {
	acc := account{Name: sess.Name, Email: sess.Email, Hint: sess.Hint, Server: sess.Server()}
	if acc.Name == "" {
		acc.Name = displayName(sess.Email)
	}
	addingMore := a.addAccountOpen != nil && a.addAccountOpen.Peek()
	keepAdding := addingMore && a.addAccountContinue != nil && a.addAccountContinue.Peek()

	sl := a.registerSlot(acc, sess, v, false)
	sl.LastSyncedAt = time.Now().UTC()
	sl.SyncStatus.Set(locales.SyncSynced(clock(time.Now())))
	a.persistSlotSession(sl)
	a.bioSessionKey.clear()
	a.pinSessionKey.clear()
	a.locked.Set(false)
	a.bioAutoPromptArmed = false
	a.screen.Set(screenVault)
	if addingMore {
		added := append(append([]string(nil), a.addAccountAdded.Peek()...), sl.displayLabel()+" ("+sl.host()+")")
		a.addAccountAdded.Set(added)
		if !keepAdding {
			a.addAccountOpen.Set(false)
			a.addAccountAdded.Set(nil)
		}
		a.mergedAccounts.Set(false)
		a.resetVaultFiltersForSwitch()
		a.projectSlot(sl)
	} else {
		a.mergedAccounts.Set(false)
		a.resetVaultView()
		a.projectSlot(sl)
	}
	a.syncFileMenuState()
	a.refreshSlotBiometricState(sl)
	a.refreshSlotPINState(sl)
	a.projectSlot(sl)
	a.reloadGeneratorHistory()
	a.applySyncedVaultToSlot(sl, v)
	a.startSlotPush(sl)
	a.syncStatus.Set(locales.SyncSynced(clock(time.Now())))
}

// remoteSignIn logs in on the server in the background: prelogin for the
// KDF, derive the keys, trade the password hash for tokens, sync the
// vault, then open the vault view. A failure shows under the form and
// leaves the form as it was.
func (a *app) remoteSignIn(email, password, server string) {
	if a.loggingIn.Peek() {
		return
	}
	a.loggingIn.Set(true)
	deviceID := a.ensureDeviceID()
	ctx := context.Background()
	tr := a.transportForServer(server)
	trust, usedTrust := a.deviceTrustForSignIn(server, email)
	go func() {
		sess, err := bitwarden.OpenSessionWithTransportAndDeviceTrust(ctx, server, email, password, deviceID, tr, trust)
		if err != nil {
			if ch, isTwoFactor := bitwarden.IsTwoFactorChallenge(err); isTwoFactor {
				a.post(func() {
					a.loggingIn.Set(false)
					if usedTrust {
						a.clearDeviceTrust(server, email)
					}
					a.beginTwoFactor(email, password, server, ch)
				})
				return
			}
			a.post(func() {
				a.loggingIn.Set(false)
				a.authErr.Set(twoFactorLoginError(err))
			})
			return
		}
		v, err := sess.Sync(ctx)
		if err != nil {
			sess.ClearTwoFactorToken()
			a.post(func() {
				a.loggingIn.Set(false)
				a.authErr.Set(friendlyAuthError(err))
			})
			return
		}
		a.post(func() {
			a.loggingIn.Set(false)
			a.authErr.Set("")
			a.rememberEmailAndServer(email, server)
			a.openRemoteSession(sess, v)
			a.adoptDeviceTokenAfterLogin(sess, false, usedTrust)
		})
	}()
}

// remoteRegister creates the account on the server in the background and
// then logs it in, as the sign-up form promises. The form waits in the
// same loggingIn state as the log-in form.
func (a *app) remoteRegister(name, email, password, hint, server string) {
	if a.loggingIn.Peek() {
		return
	}
	a.loggingIn.Set(true)
	deviceID := a.ensureDeviceID()
	ctx := context.Background()
	tr := a.transportForServer(server)
	go func() {
		sess, err := bitwarden.RegisterAccountWithTransport(ctx, server, name, email, password, hint, deviceID, tr)
		if err != nil {
			a.post(func() {
				a.loggingIn.Set(false)
				a.authErr.Set(friendlyAuthError(err))
			})
			return
		}
		sess.Name = name
		sess.Hint = hint
		v, err := sess.Sync(ctx)
		if err != nil {
			a.post(func() {
				a.loggingIn.Set(false)
				a.authErr.Set(friendlyAuthError(err))
			})
			return
		}
		a.post(func() {
			a.loggingIn.Set(false)
			a.authErr.Set("")
			a.rememberEmailAndServer("", server)
			a.openRemoteSession(sess, v)
		})
	}()
}

// rememberEmailAndServer keeps the server address (and the email when the
// log-in form asked to remember it) for the next form.
func (a *app) rememberEmailAndServer(email, server string) {
	a.rememberServer(server)
}

// friendlyAuthError turns a server error into the line the form shows:
// the server's own message when it sent one, a network one when it could
// not be reached.
func friendlyAuthError(err error) string {
	msg := bitwarden.ErrorMessage(err)
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "incorrect") || strings.Contains(lower, "invalid password") || strings.Contains(lower, "username or password is incorrect"):
		return locales.AuthErrBadCredentials()
	case strings.Contains(lower, "user already exists") || strings.Contains(lower, "registration not allowed"):
		return locales.AuthErrAccountExists()
	}
	if msg == "" {
		return locales.AuthErrUnreachable()
	}
	return msg
}

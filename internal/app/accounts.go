package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// accountColorPalette gives each signed-in account a calm, distinguishable dot
// color in merged views and cross-account search results.
var accountColorPalette = []s.Color{
	s.LightDark(s.Hex("#4F46E5"), s.Hex("#818CF8")), // Indigo
	s.LightDark(s.Hex("#059669"), s.Hex("#34D399")), // Emerald
	s.LightDark(s.Hex("#D97706"), s.Hex("#FBBF24")), // Amber
	s.LightDark(s.Hex("#DB2777"), s.Hex("#F472B6")), // Rose
	s.LightDark(s.Hex("#0D9488"), s.Hex("#2DD4BF")), // Teal
	s.LightDark(s.Hex("#2563EB"), s.Hex("#60A5FA")), // Blue
}

// accountSlot holds one signed-in account's independent runtime state: its
// server session, decrypted vault signal, lock state, live push notifier, and
// biometric/PIN unlock envelopes.
type accountSlot struct {
	ID         string
	LegacyRoot bool
	ColorIndex int

	Account account
	User    user

	Session *bitwarden.Session
	Vault   *ui.Signal[vault.Vault]
	Locked  *ui.Signal[bool]

	// EncryptedTwoFactorToken is the trusted-device token sealed with the
	// account's user key, kept in state.json only while it is still valid.
	EncryptedTwoFactorToken string
	// TimeoutAction overrides the default vault timeout action ("lock" or
	// "logout") for this account when non-empty.
	TimeoutAction string

	// Independent sync and SignalR push state.
	Syncing       atomic.Bool
	SyncPending   atomic.Bool
	SyncingSig    *ui.Signal[bool]
	SyncStatus    *ui.Signal[string]
	PushConnected *ui.Signal[bool]
	PushCancel    context.CancelFunc
	Notifier      *bitwarden.Notifier
	SyncTimer     func()
	LastSyncedAt  time.Time

	// Independent Touch ID and PIN session state.
	BioMode       string
	BioSessionKey sessionKeyVault
	BioCanUnlock  *ui.Signal[bool]
	BioModeSig    *ui.Signal[string]

	PINMode       string
	PINSessionKey pinSessionVault
	PINCanUnlock  *ui.Signal[bool]
	PINModeSig    *ui.Signal[string]

	// Independent Login-with-Device pending requests and local device-trust state.
	PendingAuthRequests *ui.Signal[[]bitwarden.AuthRequest]
	DeviceTrusted       *ui.Signal[bool]
	AuthPollCancel      context.CancelFunc
}

// globalSearchItem pairs a cipher with its owning account for cross-account
// global search (⌘K).
type globalSearchItem struct {
	AccountID string
	Cipher    vault.Cipher
}

func (g globalSearchItem) Key() string {
	if g.AccountID == "" {
		return g.Cipher.ID
	}
	return g.AccountID + "\x00" + g.Cipher.ID
}

// makeAccountID derives a stable, filesystem-safe identifier for an account on
// a given server. Using UserID when available (and falling back to lowercased
// email for offline/mock vaults) prevents collisions across servers.
func makeAccountID(server, userID, email string) string {
	srv := strings.ToLower(strings.TrimRight(strings.TrimSpace(server), "/"))
	ident := strings.TrimSpace(userID)
	if ident == "" {
		ident = strings.ToLower(strings.TrimSpace(email))
	}
	sum := sha256.Sum256([]byte(srv + "\x00" + ident))
	return hex.EncodeToString(sum[:8])
}

func newAccountSlot(id string, acc account, sess *bitwarden.Session, v vault.Vault, locked, legacyRoot bool, colorIdx int) *accountSlot {
	name := strings.TrimSpace(acc.Name)
	if name == "" {
		name = displayName(acc.Email)
	}
	acc.Name = name
	return &accountSlot{
		ID:                  id,
		LegacyRoot:          legacyRoot,
		ColorIndex:          colorIdx,
		Account:             acc,
		User:                user{Name: name, Email: acc.Email},
		Session:             sess,
		Vault:               ui.NewSignalFunc(v, sameVault),
		Locked:              ui.NewSignal(locked),
		SyncingSig:          ui.NewSignal(false),
		SyncStatus:          ui.NewSignal(""),
		PushConnected:       ui.NewSignal(false),
		BioCanUnlock:        ui.NewSignal(false),
		BioModeSig:          ui.NewSignal(""),
		PINCanUnlock:        ui.NewSignal(false),
		PINModeSig:          ui.NewSignal(""),
		PendingAuthRequests: ui.NewSignalFunc[[]bitwarden.AuthRequest](nil, sameAuthRequests),
		DeviceTrusted:       ui.NewSignal(false),
	}
}

func sameAuthRequests(x, y []bitwarden.AuthRequest) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i].ID != y[i].ID || x[i].FingerprintPhrase != y[i].FingerprintPhrase || x[i].ResponseDate != y[i].ResponseDate {
			return false
		}
	}
	return true
}

func (sl *accountSlot) displayLabel() string {
	if sl == nil {
		return ""
	}
	if lbl := strings.TrimSpace(sl.Account.Label); lbl != "" {
		return lbl
	}
	if name := strings.TrimSpace(sl.Account.Name); name != "" {
		return name
	}
	return displayName(sl.Account.Email)
}

func (sl *accountSlot) host() string {
	if sl == nil {
		return ""
	}
	return serverHost(sl.Account.Server)
}

func (sl *accountSlot) color() s.Color {
	if sl == nil {
		return cAccent
	}
	return accountColorPalette[max(sl.ColorIndex, 0)%len(accountColorPalette)]
}

func (a *app) bumpAccountsRev() {
	if a.accountsRev != nil {
		a.accountsRev.Set(a.accountsRev.Peek() + 1)
	}
}

func (a *app) slotByID(id string) *accountSlot {
	for _, sl := range a.slots {
		if sl.ID == id {
			return sl
		}
	}
	return nil
}

// findMatchingSlot locates an existing slot for the same (server, userID/email)
// so re-signing into an already added account updates it in place rather than
// creating a duplicate entry.
func (a *app) findMatchingSlot(server, userID, email string) *accountSlot {
	srv := strings.ToLower(strings.TrimRight(strings.TrimSpace(server), "/"))
	em := strings.ToLower(strings.TrimSpace(email))
	for _, sl := range a.slots {
		slSrv := strings.ToLower(strings.TrimRight(strings.TrimSpace(sl.Account.Server), "/"))
		if slSrv != srv {
			continue
		}
		if userID != "" && sl.Session != nil && sl.Session.UserID != "" && sl.Session.UserID == userID {
			return sl
		}
		if em != "" && strings.ToLower(strings.TrimSpace(sl.Account.Email)) == em {
			return sl
		}
	}
	return nil
}

// slotOrFallback resolves sl to a concrete accountSlot: sl when provided,
// otherwise the active slot, or the fallbackSlot adapter in slotless tests
// (synced from top-level fields so tests mutating a.session directly work).
func (a *app) slotOrFallback(sl *accountSlot) *accountSlot {
	if sl != nil {
		return sl
	}
	if act := a.activeSlot(); act != nil {
		return act
	}
	fb := a.fallbackSlot
	fb.Session = a.session
	fb.Account = a.account
	fb.User = a.user
	fb.LastSyncedAt = a.lastSyncedAt
	if a.bioMode != "" && fb.BioMode == "" {
		fb.BioMode = a.bioMode
	}
	return fb
}

func (a *app) isFallbackSlot(sl *accountSlot) bool {
	return sl != nil && sl == a.fallbackSlot
}

func (a *app) isActiveOrFallback(sl *accountSlot) bool {
	return sl != nil && (sl == a.fallbackSlot || a.activeSlot() == sl)
}

func (a *app) slotSession(sl *accountSlot) *bitwarden.Session {
	if sl != nil {
		return sl.Session
	}
	if act := a.activeSlot(); act != nil {
		return act.Session
	}
	return a.session
}

func (a *app) clearAllSessionKeys() {
	if a.fallbackSlot != nil {
		a.fallbackSlot.BioSessionKey.clear()
		a.fallbackSlot.PINSessionKey.clear()
	}
	for _, sl := range a.slots {
		sl.BioSessionKey.clear()
		sl.PINSessionKey.clear()
	}
}

// activeSlot returns the currently focused account slot (non-reactive).
func (a *app) activeSlot() *accountSlot {
	if a.activeAccountID != nil {
		if sl := a.slotByID(a.activeAccountID.Peek()); sl != nil {
			return sl
		}
	}
	if len(a.slots) > 0 {
		return a.slots[0]
	}
	return nil
}

// activeSlotTracked returns the currently focused account slot while tracking
// accountsRev and activeAccountID so reactive UI updates on account switch.
func (a *app) activeSlotTracked() *accountSlot {
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	if a.activeAccountID != nil {
		if sl := a.slotByID(a.activeAccountID.Get()); sl != nil {
			return sl
		}
	}
	if len(a.slots) > 0 {
		return a.slots[0]
	}
	return nil
}

// hasMultipleAccounts reports whether more than one account is signed in
// (reactive).
func (a *app) hasMultipleAccounts() bool {
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	return len(a.slots) > 1
}

// isMergedView reports whether the window is currently showing the merged
// across-accounts view (reactive).
func (a *app) isMergedView() bool {
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	return len(a.slots) > 1 && a.mergedAccounts != nil && a.mergedAccounts.Get()
}

func (a *app) isMergedViewPeek() bool {
	return len(a.slots) > 1 && a.mergedAccounts != nil && a.mergedAccounts.Peek()
}

// unlockedSlots returns all currently unlocked account slots (reactive).
func (a *app) unlockedSlots() []*accountSlot {
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	var out []*accountSlot
	for _, sl := range a.slots {
		if !sl.Locked.Get() {
			out = append(out, sl)
		}
	}
	return out
}

// unlockedSlotsPeek returns all currently unlocked account slots without
// subscribing to reactive signals.
func (a *app) unlockedSlotsPeek() []*accountSlot {
	var out []*accountSlot
	for _, sl := range a.slots {
		if !sl.Locked.Peek() {
			out = append(out, sl)
		}
	}
	return out
}

// lockedSlots returns all currently locked account slots (reactive).
func (a *app) lockedSlots() []*accountSlot {
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	var out []*accountSlot
	for _, sl := range a.slots {
		if sl.Locked.Get() {
			out = append(out, sl)
		}
	}
	return out
}

func (a *app) lockedSlotsPeek() []*accountSlot {
	var out []*accountSlot
	for _, sl := range a.slots {
		if sl.Locked.Peek() {
			out = append(out, sl)
		}
	}
	return out
}

// hasAnyUnlockedAccount reports whether at least one signed-in account is
// unlocked (or the legacy single-account vault is open and unlocked).
func (a *app) hasAnyUnlockedAccount() bool {
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	if len(a.slots) == 0 {
		return !a.locked.Get()
	}
	for _, sl := range a.slots {
		if !sl.Locked.Get() {
			return true
		}
	}
	return false
}

func (a *app) hasAnyUnlockedAccountPeek() bool {
	if len(a.slots) == 0 {
		return !a.locked.Peek()
	}
	for _, sl := range a.slots {
		if !sl.Locked.Peek() {
			return true
		}
	}
	return false
}

// displayVault returns the vault that the main list and detail views currently
// display (reactive): a.vault in single-account mode (so direct mutations to
// a.vault stay live), or the union of all unlocked slots in Merged View.
func (a *app) displayVault() vault.Vault {
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	if !a.isMergedView() {
		return a.vault.Get()
	}
	return a.mergedUnlockedVaultTracked()
}

// syncActiveSlotVaultFromApp snapshots a.vault back into the active slot so
// mutations made directly via a.vault.Update stay preserved across switches.
func (a *app) syncActiveSlotVaultFromApp() {
	if sl := a.activeSlot(); sl != nil && !sl.Locked.Peek() {
		sl.Vault.Set(a.vault.Peek())
	}
}

// slotVaultTracked returns sl's live vault signal (reading a.vault when sl is
// the active slot so single-account updates are reflected immediately).
func (a *app) slotVaultTracked(sl *accountSlot) vault.Vault {
	if sl == nil {
		return a.vault.Get()
	}
	if a.activeAccountID != nil && a.activeAccountID.Get() == sl.ID {
		return a.vault.Get()
	}
	return sl.Vault.Get()
}

func (a *app) slotVaultPeek(sl *accountSlot) vault.Vault {
	if sl == nil {
		return a.vault.Peek()
	}
	if a.activeAccountID != nil && a.activeAccountID.Peek() == sl.ID {
		return a.vault.Peek()
	}
	return sl.Vault.Peek()
}

// mergedUnlockedVaultTracked builds a combined vault across all unlocked slots
// while tracking every slot's Locked and Vault signals.
func (a *app) mergedUnlockedVaultTracked() vault.Vault {
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	if len(a.slots) == 0 {
		return a.vault.Get()
	}
	var merged vault.Vault
	for _, sl := range a.slots {
		if sl.Locked.Get() {
			continue
		}
		v := a.slotVaultTracked(sl)
		merged.Folders = append(merged.Folders, v.Folders...)
		merged.Organizations = append(merged.Organizations, v.Organizations...)
		merged.Collections = append(merged.Collections, v.Collections...)
		merged.Ciphers = append(merged.Ciphers, v.Ciphers...)
		merged.Sends = append(merged.Sends, v.Sends...)
	}
	return merged
}

// mergedUnlockedVaultPeek builds the combined unlocked vault without tracking.
func (a *app) mergedUnlockedVaultPeek() vault.Vault {
	if len(a.slots) == 0 {
		return a.vault.Peek()
	}
	var merged vault.Vault
	for _, sl := range a.slots {
		if sl.Locked.Peek() {
			continue
		}
		v := a.slotVaultPeek(sl)
		merged.Folders = append(merged.Folders, v.Folders...)
		merged.Organizations = append(merged.Organizations, v.Organizations...)
		merged.Collections = append(merged.Collections, v.Collections...)
		merged.Ciphers = append(merged.Ciphers, v.Ciphers...)
		merged.Sends = append(merged.Sends, v.Sends...)
	}
	return merged
}

// refreshLauncherVault keeps the Quick Access panel's reactive vault signal in
// sync with all unlocked accounts.
func (a *app) refreshLauncherVault() {
	if a.launcherVault == nil {
		return
	}
	a.launcherVault.Set(a.mergedUnlockedVaultPeek())
}

// slotForCipher locates the unlocked accountSlot that owns cipherID. When no
// slots exist (bare unit tests) it returns nil.
func (a *app) slotForCipher(cipherID string) *accountSlot {
	if len(a.slots) == 0 {
		return nil
	}
	if cipherID != "" {
		if preferred := a.selectedAccount.Peek(); preferred != "" {
			if sl := a.slotByID(preferred); sl != nil && !sl.Locked.Peek() && a.slotVaultPeek(sl).ByID(cipherID).ID != "" {
				return sl
			}
		}
		for _, sl := range a.slots {
			if !sl.Locked.Peek() && a.slotVaultPeek(sl).ByID(cipherID).ID != "" {
				return sl
			}
		}
	}
	return a.activeSlot()
}

// slotForCipherTracked is the reactive version of slotForCipher for detail and
// list item badges.
func (a *app) slotForCipherTracked(cipherID string) *accountSlot {
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	if len(a.slots) == 0 || cipherID == "" {
		return nil
	}
	for _, sl := range a.slots {
		if !sl.Locked.Get() && a.slotVaultTracked(sl).ByID(cipherID).ID != "" {
			return sl
		}
	}
	return nil
}

// slotForSend locates the unlocked accountSlot that owns sendID.
func (a *app) slotForSend(sendID string) *accountSlot {
	if len(a.slots) == 0 {
		return nil
	}
	if sendID != "" {
		for _, sl := range a.slots {
			if !sl.Locked.Peek() && a.slotVaultPeek(sl).SendByID(sendID).ID != "" {
				return sl
			}
		}
	}
	return a.activeSlot()
}

// slotForOrg locates the unlocked accountSlot that owns orgID.
func (a *app) slotForOrg(orgID string) *accountSlot {
	if len(a.slots) == 0 {
		return nil
	}
	if orgID != "" {
		for _, sl := range a.slots {
			if !sl.Locked.Peek() {
				if _, ok := a.slotVaultPeek(sl).OrganizationByID(orgID); ok {
					return sl
				}
			}
		}
	}
	return a.activeSlot()
}

type slotCipherGroup struct {
	slot *accountSlot
	ids  []string
}

// groupCipherIDsBySlot partitions ids by their owning unlocked accountSlot so
// bulk actions in Merged View route each mutation to the right server session.
func (a *app) groupCipherIDsBySlot(ids []string) []slotCipherGroup {
	if len(a.slots) == 0 {
		return []slotCipherGroup{{slot: nil, ids: ids}}
	}
	var groups []slotCipherGroup
	idxBySlot := map[*accountSlot]int{}
	for _, id := range ids {
		sl := a.slotForCipher(id)
		if i, ok := idxBySlot[sl]; ok {
			groups[i].ids = append(groups[i].ids, id)
		} else {
			idxBySlot[sl] = len(groups)
			groups = append(groups, slotCipherGroup{slot: sl, ids: []string{id}})
		}
	}
	return groups
}

// targetWriteSlot returns the unlocked slot that new items / imports / exports
// should target.
func (a *app) targetWriteSlot() *accountSlot {
	if len(a.slots) == 0 {
		return nil
	}
	if a.targetAccountID != nil {
		if sl := a.slotByID(a.targetAccountID.Peek()); sl != nil && !sl.Locked.Peek() {
			return sl
		}
	}
	if sl := a.activeSlot(); sl != nil && !sl.Locked.Peek() {
		return sl
	}
	if unlocked := a.unlockedSlotsPeek(); len(unlocked) > 0 {
		return unlocked[0]
	}
	return a.activeSlot()
}

// projectSlot mirrors sl onto app's top-level active fields so existing code
// and single-account tests see a consistent active session/vault/status.
func (a *app) projectSlot(sl *accountSlot) {
	if sl == nil {
		a.session = nil
		a.account = account{}
		a.user = user{}
		a.vault.Set(vault.Vault{})
		a.locked.Set(false)
		a.bioAutoPromptArmed = false
		a.syncingSig.Set(false)
		a.syncStatus.Set("")
		a.pushConnected.Set(false)
		a.lastSyncedAt = time.Time{}
		a.bioCanUnlock.Set(false)
		a.bioMode = bioModeNone
		a.bioModeSig.Set(bioModeNone)
		a.pinCanUnlock.Set(false)
		a.pinModeSig.Set(pinModeNone)
		a.refreshLauncherVault()
		a.refreshSSHAgentState()
		a.bumpAccountsRev()
		return
	}
	a.activeAccountID.Set(sl.ID)
	a.session = sl.Session
	a.account = sl.Account
	a.user = sl.User
	a.lastSyncedAt = sl.LastSyncedAt
	if sl.Account.Server != "" {
		a.server = sl.Account.Server
	}
	if tr, ok := a.serverTransports[normalizeServerKey(sl.Account.Server)]; ok {
		a.transport = tr
	}
	a.vault.Set(sl.Vault.Peek())
	if a.isMergedViewPeek() {
		a.locked.Set(!a.hasAnyUnlockedAccountPeek())
	} else {
		a.locked.Set(sl.Locked.Peek())
	}
	a.syncingSig.Set(sl.SyncingSig.Peek())
	a.syncStatus.Set(sl.SyncStatus.Peek())
	a.pushConnected.Set(sl.PushConnected.Peek())
	a.bioMode = sl.BioMode
	a.bioModeSig.Set(sl.BioModeSig.Peek())
	a.bioCanUnlock.Set(sl.BioCanUnlock.Peek())
	a.pinModeSig.Set(sl.PINModeSig.Peek())
	a.pinCanUnlock.Set(sl.PINCanUnlock.Peek())
	a.refreshLauncherVault()
	a.refreshSSHAgentState()
	a.bumpAccountsRev()
}

// setSlotVault updates sl's vault signal and mirrors it to app.vault (if active)
// and Quick Access.
func (a *app) setSlotVault(sl *accountSlot, v vault.Vault) {
	if sl == nil || a.isFallbackSlot(sl) {
		prev := a.vault.Peek()
		a.vault.Set(v)
		a.refreshLauncherVault()
		a.refreshSSHAgentState()
		if !sameVault(prev, v) && !a.locked.Peek() {
			a.scheduleWatchtowerScan(wtScanDebounce, false)
		}
		return
	}
	prev := sl.Vault.Peek()
	sl.Vault.Set(v)
	if a.activeSlot() == sl {
		a.vault.Set(v)
	}
	a.refreshLauncherVault()
	a.refreshSSHAgentState()
	if !sameVault(prev, v) && !a.locked.Peek() && !sl.Locked.Peek() {
		a.scheduleWatchtowerScan(wtScanDebounce, false)
	}
}

// updateSlotVault applies fn to sl's vault (or a.vault in slotless tests),
// mirrors to a.vault when sl is active, and refreshes Quick Access.
func (a *app) updateSlotVault(sl *accountSlot, fn func(vault.Vault) vault.Vault) {
	if sl == nil || a.isFallbackSlot(sl) {
		prev := a.vault.Peek()
		a.vault.Update(fn)
		a.refreshLauncherVault()
		a.refreshSSHAgentState()
		if !sameVault(prev, a.vault.Peek()) && !a.locked.Peek() {
			a.scheduleWatchtowerScan(wtScanDebounce, false)
		}
		return
	}
	prev := a.slotVaultPeek(sl)
	next := fn(prev)
	sl.Vault.Set(next)
	if a.activeSlot() == sl {
		a.vault.Set(next)
	}
	a.refreshLauncherVault()
	a.refreshSSHAgentState()
	if !sameVault(prev, next) && !a.locked.Peek() && !sl.Locked.Peek() {
		a.scheduleWatchtowerScan(wtScanDebounce, false)
	}
}

// registerSlot adds or replaces an accountSlot and projects it as active.
func (a *app) registerSlot(acc account, sess *bitwarden.Session, v vault.Vault, locked bool) *accountSlot {
	a.syncActiveSlotVaultFromApp()
	userID := ""
	if sess != nil {
		userID = sess.UserID
	}
	if existing := a.findMatchingSlot(acc.Server, userID, acc.Email); existing != nil {
		a.stopSlotPush(existing)
		existing.Account = acc
		if existing.Account.Name == "" {
			existing.Account.Name = displayName(acc.Email)
		}
		existing.User = user{Name: existing.Account.Name, Email: existing.Account.Email}
		existing.Session = sess
		existing.Vault.Set(v)
		existing.Locked.Set(locked)
		existing.BioSessionKey.clear()
		existing.PINSessionKey.clear()
		if sess != nil {
			a.wireSlotSessionPersistence(existing)
		}
		a.projectSlot(existing)
		return existing
	}

	id := makeAccountID(acc.Server, userID, acc.Email)
	legacyRoot := len(a.slots) == 0 && !a.hasLegacyRootSlot()
	colorIdx := len(a.slots)
	sl := newAccountSlot(id, acc, sess, v, locked, legacyRoot, colorIdx)
	a.slots = append(a.slots, sl)
	if sess != nil {
		a.wireSlotSessionPersistence(sl)
	}
	a.projectSlot(sl)
	return sl
}

func (a *app) hasLegacyRootSlot() bool {
	for _, sl := range a.slots {
		if sl.LegacyRoot {
			return true
		}
	}
	return false
}

// switchAccount focuses a single signed-in account by ID without locking or
// disconnecting other accounts.
func (a *app) switchAccount(id string) {
	sl := a.slotByID(id)
	if sl == nil {
		return
	}
	a.syncActiveSlotVaultFromApp()
	a.mergedAccounts.Set(false)
	a.vaultMenuOpen.Set(false)
	a.userMenuOpen.Set(false)
	a.resetVaultFiltersForSwitch()
	a.projectSlot(sl)
	a.reloadGeneratorHistory()
	a.scheduleWatchtowerScan(0, false)
	a.persistAccountSelection()
	a.syncFileMenuState()
	a.refreshSlotBiometricState(sl)
	a.refreshSlotPINState(sl)
}

// selectAllAccounts switches to the merged view across all unlocked accounts.
func (a *app) selectAllAccounts() {
	if len(a.slots) <= 1 {
		return
	}
	a.syncActiveSlotVaultFromApp()
	a.mergedAccounts.Set(true)
	a.vaultMenuOpen.Set(false)
	a.userMenuOpen.Set(false)
	a.resetVaultFiltersForSwitch()
	a.locked.Set(!a.hasAnyUnlockedAccountPeek())
	a.reloadGeneratorHistory()
	a.persistAccountSelection()
	a.scheduleWatchtowerScan(0, false)
	a.syncFileMenuState()
	a.bumpAccountsRev()
}

// resetVaultFiltersForSwitch clears per-account folder/collection/selection
// filters when switching account scope so stale IDs never hide items.
func (a *app) resetVaultFiltersForSwitch() {
	a.resetWatchtower()
	a.closeGeneratorPage()
	a.vaultFilter.Set("")
	a.scope.Set(vault.ScopeAll)
	a.folder.Set("")
	a.collection.Set("")
	a.selected.Set("")
	a.selectedAccount.Set("")
	a.clearMultiSelection()
	a.selectedSend.Set("")
	a.revealed = map[string]*ui.Signal[bool]{}
	a.resetOrgAdminUI()
}

// openAddAccountDialog opens the single-form Add Account overlay so the user
// can sign in to another account (and optionally keep adding more) without
// leaving their currently unlocked vaults.
func (a *app) openAddAccountDialog() {
	a.userMenuOpen.Set(false)
	a.vaultMenuOpen.Set(false)
	a.globalOpen.Set(false)
	a.authErr.Set("")
	a.twoFactor.Set(nil)
	a.resetNewDeviceState()
	a.resetDeviceLoginState()
	a.resetSSOState()
	a.addAccountAdded.Set(nil)
	a.addAccountOpen.Set(true)
}

func (a *app) closeAddAccountDialog() {
	a.addAccountOpen.Set(false)
	a.twoFactor.Set(nil)
	a.resetNewDeviceState()
	a.resetDeviceLoginState()
	a.resetSSOState()
	a.authErr.Set("")
	a.addAccountAdded.Set(nil)
}

// switchAccountByIndex handles ⌘0 (all accounts) and ⌘1..⌘9 (individual accounts).
func (a *app) switchAccountByIndex(n int) {
	if n == 0 {
		if len(a.slots) > 1 {
			a.selectAllAccounts()
		}
		return
	}
	idx := n - 1
	if idx >= 0 && idx < len(a.slots) {
		a.switchAccount(a.slots[idx].ID)
	}
}

// globalSearchMatched builds the cross-account global search results for ⌘K,
// honoring any selected account chips in globalAccountFilter.
func (a *app) globalSearchMatched() []globalSearchItem {
	q := strings.TrimSpace(a.globalQuery.Get())
	if q == "" {
		return nil
	}
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	if len(a.slots) == 0 {
		res := a.vault.Get().SearchAll(q)
		out := make([]globalSearchItem, len(res))
		for i, c := range res {
			out[i] = globalSearchItem{Cipher: c}
		}
		return out
	}
	hasFilter := a.globalAccountFilter != nil && a.globalAccountFilter.Len() > 0
	var out []globalSearchItem
	for _, sl := range a.slots {
		if sl.Locked.Get() {
			continue
		}
		if hasFilter && !a.globalAccountFilter.Has(sl.ID) {
			continue
		}
		for _, c := range a.slotVaultTracked(sl).SearchAll(q) {
			out = append(out, globalSearchItem{AccountID: sl.ID, Cipher: c})
		}
	}
	ql := strings.ToLower(q)
	slices.SortStableFunc(out, func(x, y globalSearchItem) int {
		xs := strings.HasPrefix(strings.ToLower(x.Cipher.Name), ql)
		ys := strings.HasPrefix(strings.ToLower(y.Cipher.Name), ql)
		if xs != ys {
			if xs {
				return -1
			}
			return 1
		}
		if x.Cipher.Favorite != y.Cipher.Favorite {
			if x.Cipher.Favorite {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(x.Cipher.Name), strings.ToLower(y.Cipher.Name))
	})
	return out
}

func sameGlobalSearchItems(x, y []globalSearchItem) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i].AccountID != y[i].AccountID || !sameCipherValue(x[i].Cipher, y[i].Cipher) {
			return false
		}
	}
	return true
}

func normalizeServerKey(server string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(server), "/"))
}

// activeSlotSyncSummary formats the top-bar sync indicator for either the
// focused account or the merged view.
func (a *app) activeSlotSyncSummary() (connected bool, text string, tooltip string, show bool) {
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	if len(a.slots) == 0 {
		if a.session == nil {
			return false, "", "", false
		}
		up := a.pushConnected.Get()
		tip := locales.SyncNotLive()
		if up {
			tip = locales.SyncConnected(serverHost(a.account.Server))
		}
		if a.syncingSig.Get() {
			return up, locales.SyncSyncing(), tip, true
		}
		if st := a.syncStatus.Get(); st != "" {
			return up, st, tip, true
		}
		return up, serverHost(a.account.Server), tip, true
	}

	if a.isMergedView() {
		var remoteCount, liveCount, syncingCount int
		var hosts []string
		for _, sl := range a.slots {
			if sl.Session == nil || sl.Locked.Get() {
				continue
			}
			remoteCount++
			if sl.PushConnected.Get() {
				liveCount++
			}
			if sl.SyncingSig.Get() {
				syncingCount++
			}
			hosts = append(hosts, sl.host())
		}
		if remoteCount == 0 {
			return false, "", "", false
		}
		tip := strings.Join(hosts, ", ")
		if syncingCount > 0 {
			return liveCount > 0, locales.SyncSyncing(), tip, true
		}
		return liveCount > 0, locales.AccountSyncSummary(remoteCount), tip, true
	}

	sl := a.activeSlotTracked()
	if sl == nil || sl.Session == nil {
		return false, "", "", false
	}
	up := sl.PushConnected.Get()
	tip := locales.SyncNotLive()
	if up {
		tip = locales.SyncConnected(sl.host())
	}
	if sl.SyncingSig.Get() {
		return up, locales.SyncSyncing(), tip, true
	}
	if st := sl.SyncStatus.Get(); st != "" {
		return up, st, tip, true
	}
	return up, sl.host(), tip, true
}

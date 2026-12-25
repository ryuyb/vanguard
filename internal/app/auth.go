package app

import (
	"time"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

// authScreen is which screen the window shows: the log-in form, the
// sign-up form, or the vault itself. A vault that is locked shows the
// unlock form in place of its columns.
type authScreen int

const (
	screenLogin authScreen = iota
	screenRegister
	screenVault
)

// defaultServer is the server address a fresh log-in or sign-up form
// starts with: the Bitwarden cloud, as a Bitwarden-compatible client's
// does. The field beside it takes any Vaultwarden or Bitwarden server
// address instead.
const defaultServer = "https://vault.bitwarden.com"

// account is the person the mock vault is open for, as the log-in or
// sign-up form filled it in. MasterPassword is what the unlock form asks
// for: the mock keeps it for the session only. Server is the address of
// the vault's server, as the form entered it.
type account struct {
	Name           string
	Email          string
	MasterPassword string
	Hint           string
	Server         string
	Label          string
}

// The keys the view's DynamicOn switches the screens by: the log-in form,
// adding an account, the sign-up form, the open vault, and the locked vault's
// unlock form.
const (
	keyLogin = iota
	keyRegister
	keyVault
	keyLocked
	keyTwoFactor
	keyNewDevice
	keyDeviceLogin
	keySSO
)

// authKey is the screen the window shows. It reads its signals, so the
// view's DynamicOn follows them.
func (a *app) authKey() int {
	if a.addAccountOpen != nil && a.addAccountOpen.Get() {
		if a.twoFactor.Get() != nil {
			return keyTwoFactor
		}
		if a.newDevice.Get() != nil {
			return keyNewDevice
		}
		if a.deviceLogin.Get() != nil {
			return keyDeviceLogin
		}
		if a.sso.Get() != nil {
			return keySSO
		}
		return keyLogin
	}
	switch a.screen.Get() {
	case screenLogin:
		if a.twoFactor.Get() != nil {
			return keyTwoFactor
		}
		if a.newDevice.Get() != nil {
			return keyNewDevice
		}
		if a.deviceLogin.Get() != nil {
			return keyDeviceLogin
		}
		if a.sso.Get() != nil {
			return keySSO
		}
		return keyLogin
	case screenRegister:
		return keyRegister
	}
	if a.locked.Get() {
		if a.sso.Get() != nil {
			return keySSO
		}
		return keyLocked
	}
	return keyVault
}

// signIn opens the vault for the account on the local seeded vault: the
// window shows the vault's columns, unlocked, at All items with nothing
// chosen. server is the address the form entered; empty keeps the default.
// The server-backed log-in is remoteSignIn.
func (a *app) signIn(name, email, password, hint, server string) {
	server = a.rememberServer(server)
	acc := account{Name: name, Email: email, MasterPassword: password, Hint: hint, Server: server}
	addingMore := a.addAccountOpen != nil && a.addAccountOpen.Peek()
	keepAdding := a.addAccountContinue != nil && a.addAccountContinue.Peek()

	initialVault := a.vault.Peek()
	if len(a.slots) > 0 {
		initialVault = vault.SeededVault()
	}
	sl := a.registerSlot(acc, nil, initialVault, false)
	a.locked.Set(false)
	a.bioAutoPromptArmed = false
	a.screen.Set(screenVault)

	if addingMore || keepAdding {
		added := append(append([]string(nil), a.addAccountAdded.Peek()...), sl.displayLabel()+" ("+sl.host()+")")
		a.addAccountAdded.Set(added)
		if keepAdding {
			a.addAccountOpen.Set(true)
		} else {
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
	a.reloadGeneratorHistory()
	a.scheduleWatchtowerScan(0, false)
	a.syncFileMenuState()
}

// resetVaultView puts the vault's filters and dialogs back where a fresh
// visit to the vault starts.
func (a *app) resetVaultView() {
	a.resetWatchtower()
	a.closeGeneratorPage()
	a.vaultFilter.Set("")
	a.vaultMenuOpen.Set(false)
	a.scope.Set(vault.ScopeAll)
	a.folder.Set("")
	a.collection.Set("")
	a.kind.Set(vault.CipherType(0))
	a.query.Set("")
	a.listSearchOpen.Set(false)
	a.categoryMenuOpen.Set(false)
	a.sortMenuOpen.Set(false)
	a.selected.Set("")
	a.clearMultiSelection()
	a.resetSendsView()
	a.dragOverTarget.Set("")
	a.globalQuery.Set("")
	a.globalOpen.Set(false)
	a.userMenuOpen.Set(false)
	a.newOpen.Set(false)
	a.newSeed = nil
	a.editing.Set(nil)
	a.folderDialog.Set(nil)
	a.assignDialog.Set(nil)
	a.shareDialog.Set(nil)
	a.collectionDialog.Set(nil)
	a.repromptReq.Set(nil)
	a.historyCipher.Set(nil)
	if a.passkeyDialog != nil {
		a.passkeyDialog.Set(nil)
	}
	a.confirmOpen.Set(false)
	a.closePortabilityDialogs()
	a.resetOrgAdminUI()
	a.revealed = map[string]*ui.Signal[bool]{}
	a.twoFactor.Set(nil)
	a.twoFactorSending.Set(false)
	a.newDeviceGen.Add(1)
	if p := a.newDevice.Peek(); p != nil {
		p.Password = ""
	}
	a.newDevice.Set(nil)
	a.newDeviceSending.Set(false)
	a.deviceLoginGen.Add(1)
	a.stopDeviceLoginRequest()
	a.deviceLogin.Set(nil)
	a.ssoGen.Add(1)
	a.stopSSORequest()
	a.sso.Set(nil)
	if a.hibpDialogMain != nil {
		a.hibpDialogMain.Set(hibpDialogClosed)
	}
}

// lock closes the active vault behind the unlock form (or locks all accounts
// when in merged view). Each account locks independently: locking one slot
// drops its keys, stops its push socket, and clears its decrypted vault from
// RAM without disturbing other unlocked accounts.
func (a *app) lock() {
	if a.screen.Peek() != screenVault {
		return
	}
	if a.isMergedViewPeek() {
		a.lockAll()
		return
	}
	a.lockSlot(a.slotOrFallback(nil))
}

// lockSlot locks a single signed-in account independently.
func (a *app) lockSlot(sl *accountSlot) {
	sl = a.slotOrFallback(sl)
	if sl == nil || a.screen.Peek() != screenVault {
		return
	}
	a.cancelSSHAgentPending()
	a.cancelBiometricPrompt()
	a.bioAutoPromptArmed = false
	a.stopSlotPush(sl)
	a.clearSlotAuthApprovalState(sl)
	sl.SyncPending.Store(false)
	a.closeTransientUIOnLock()
	if a.isActiveOrFallback(sl) {
		a.clearGeneratorHistoryOnLock()
	}
	if sl.Session != nil {
		a.sealSlotSessionKeyForLock(sl)
		sl.Session.DropKeys()
		sl.Vault.Set(vault.Vault{})
	}
	sl.Locked.Set(true)
	a.refreshSlotBiometricState(sl)
	a.refreshSlotPINState(sl)
	switch {
	case a.isFallbackSlot(sl):
		a.bioErr.Set("")
		a.pinErr.Set("")
		a.refreshLauncherVault()
	case a.activeSlot() == sl:
		a.bioErr.Set("")
		a.pinErr.Set("")
		a.projectSlot(sl)
	default:
		if a.isMergedViewPeek() {
			a.locked.Set(!a.hasAnyUnlockedAccountPeek())
		}
		a.refreshLauncherVault()
		a.bumpAccountsRev()
	}
	if a.globalAccountFilter != nil && sl.ID != "" {
		a.globalAccountFilter.Delete(sl.ID)
	}
	if a.hasAnyUnlockedAccountPeek() {
		a.scheduleWatchtowerScan(0, false)
	} else {
		a.resetWebsiteIconsMemory()
	}
	a.refreshSSHAgentState()
	a.syncFileMenuState()
}

// lockAll locks every signed-in account (used by ⇧⌘L, Merged View Lock, and
// OS screen-lock / sleep / idle auto-lock).
func (a *app) lockAll() {
	if a.screen.Peek() != screenVault {
		return
	}
	a.cancelSSHAgentPending()
	if len(a.slots) == 0 {
		a.lock()
		return
	}
	a.closeTransientUIOnLock()
	a.clearGeneratorHistoryOnLock()
	a.resetWebsiteIconsMemory()
	for _, sl := range a.slots {
		a.stopSlotPush(sl)
		a.clearSlotAuthApprovalState(sl)
		sl.SyncPending.Store(false)
		if sl.Session != nil {
			a.sealSlotSessionKeyForLock(sl)
			sl.Session.DropKeys()
			sl.Vault.Set(vault.Vault{})
		}
		sl.Locked.Set(true)
		a.refreshSlotBiometricState(sl)
		a.refreshSlotPINState(sl)
	}
	a.cancelBiometricPrompt()
	a.bioAutoPromptArmed = false
	a.bioErr.Set("")
	a.pinErr.Set("")
	if sl := a.activeSlot(); sl != nil {
		a.projectSlot(sl)
	}
	a.locked.Set(true)
	a.refreshLauncherVault()
	a.refreshSSHAgentState()
	a.syncFileMenuState()
}

func (a *app) closeTransientUIOnLock() {
	a.vaultMenuOpen.Set(false)
	a.listSearchOpen.Set(false)
	a.categoryMenuOpen.Set(false)
	a.sortMenuOpen.Set(false)
	a.sendsState.closeTransientOnLock()
	a.globalOpen.Set(false)
	a.userMenuOpen.Set(false)
	a.newOpen.Set(false)
	a.newSeed = nil
	a.editing.Set(nil)
	a.folderDialog.Set(nil)
	a.assignDialog.Set(nil)
	a.shareDialog.Set(nil)
	a.collectionDialog.Set(nil)
	a.repromptReq.Set(nil)
	a.historyCipher.Set(nil)
	if a.passkeyDialog != nil {
		a.passkeyDialog.Set(nil)
	}
	a.confirmOpen.Set(false)
	a.clearMultiSelection()
	a.dragOverTarget.Set("")
	a.closePortabilityDialogs()
	a.closeAccountDialogForLock()
	a.closeAuthApprovalDialog()
	a.resetOrgAdminUI()
	a.revealed = map[string]*ui.Signal[bool]{}
	a.clearWatchtowerSession()
	a.generatorUIState.closeTransientOnLock()
}

// unlock opens the active account again when password matches.
func (a *app) unlock(password string) bool {
	return a.unlockSlot(a.slotOrFallback(nil), password)
}

func (a *app) unlockSlot(sl *accountSlot, password string) bool {
	sl = a.slotOrFallback(sl)
	if sl == nil {
		return false
	}
	if sl.Session != nil {
		if err := sl.Session.UnlockWith(password); err != nil {
			return false
		}
		cached, syncedAt, hasCache := a.loadCachedVaultForSlot(sl, sl.Session)
		a.finishRemoteUnlockSlot(sl, sl.Session, cached, syncedAt, hasCache)
		return true
	}
	if password != sl.Account.MasterPassword {
		return false
	}
	sl.Locked.Set(false)
	a.bioAutoPromptArmed = false
	switch {
	case a.isFallbackSlot(sl):
		a.reloadGeneratorHistory()
		a.scheduleWatchtowerScan(0, false)
		a.refreshLauncherVault()
	case a.activeSlot() == sl:
		a.reloadGeneratorHistory()
		a.projectSlot(sl)
		a.scheduleWatchtowerScan(0, false)
	default:
		if a.isMergedViewPeek() {
			a.locked.Set(!a.hasAnyUnlockedAccountPeek())
		}
		a.refreshLauncherVault()
		a.bumpAccountsRev()
	}
	a.refreshSSHAgentState()
	a.syncFileMenuState()
	return true
}

// signOut closes the active account (leaving any other signed-in accounts
// intact). When the last account signs out, returns to the log-in screen.
func (a *app) signOut() {
	if sl := a.activeSlot(); sl != nil {
		a.signOutSlot(sl)
		return
	}
	a.cancelSSHAgentPending()
	a.stopPush()
	a.fallbackSlot.SyncPending.Store(false)
	a.clearWatchtowerSession()
	a.clearBiometricsOnSignOut()
	a.clearPINOnSignOut()
	a.unlocking.Set(false)
	a.account.MasterPassword = ""
	a.clearSlotDeviceTrustOnSignOut(a.fallbackSlot, a.session)
	if a.session != nil {
		a.session.ForgetSecrets()
		a.session = nil
		a.vault.Set(vault.Vault{})
	}
	a.syncStatus.Set("")
	a.lastSyncedAt = time.Time{}
	a.clearGeneratorHistoryOnLock()
	a.clearPersistedSession()
	a.clearWebsiteIconsAll()
	a.clearLocalAttachments()
	a.clearLocalSendFiles()
	a.locked.Set(false)
	a.bioAutoPromptArmed = false
	a.resetTwoFactorState()
	a.resetNewDeviceState()
	a.resetDeviceLoginState()
	a.resetSSOState()
	a.screen.Set(screenLogin)
	a.resetVaultView()
	a.refreshLauncherVault()
	a.refreshSSHAgentState()
	a.syncFileMenuState()
}

// signOutSlot signs out a single account, removing only its keys and persisted
// files. Remaining accounts stay signed in.
func (a *app) signOutSlot(sl *accountSlot) {
	if sl == nil {
		a.signOut()
		return
	}
	a.removeSlot(sl, slotRemoval{})
}

// serverAddr is the server address the forms start with: the one the
// account last used, or the default before any did.
func (a *app) serverAddr() string {
	if a.server != "" {
		return a.server
	}
	return defaultServer
}

// rememberServer keeps server as the address the next form starts with
// and returns the normalized address: an empty or invalid one falls back
// to what the forms already use.
func (a *app) rememberServer(server string) string {
	if s, ok := normalizeServer(server); ok {
		a.server = s
		return s
	}
	return a.serverAddr()
}

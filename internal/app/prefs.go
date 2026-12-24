package app

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"time"

	"vanguard/internal/launcher"
	"vanguard/internal/security"
	"vanguard/internal/sshagent"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// TimeoutAction values control what happens when inactivity, screen lock, or
// sleep triggers the vault timeout. Lock is the default.
const (
	TimeoutActionLock   = "lock"
	TimeoutActionLogout = "logout"
)

func normalizeTimeoutAction(action string) string {
	if action == TimeoutActionLogout {
		return TimeoutActionLogout
	}
	return TimeoutActionLock
}

// prefsState holds machine preferences and reactive mirrors for the standalone
// Preferences window.
type prefsState struct {
	prefs                  Preferences
	prefsTab               *ui.Signal[prefsTab]
	prefsRecording         *ui.Signal[bool]
	prefTheme              *ui.Signal[string]
	prefLocale             *ui.Signal[string]
	prefShowWebsiteIcons   *ui.Signal[bool]
	prefLaunchAtLogin      *ui.Signal[bool]
	prefStartMinimized     *ui.Signal[bool]
	prefAutoLock           *ui.Signal[string]
	prefTimeoutAction      *ui.Signal[string]
	prefLockScreen         *ui.Signal[bool]
	prefLockSleep          *ui.Signal[bool]
	prefTouchID            *ui.Signal[bool]
	prefPINUnlock          *ui.Signal[bool]
	prefPINRequireMaster   *ui.Signal[bool]
	prefClipClear          *ui.Signal[string]
	prefQuickEnabled       *ui.Signal[bool]
	prefQuickShortcut      *ui.Signal[string]
	prefWeakThreshold      *ui.Signal[int]
	prefHIBPEnabled        *ui.Signal[bool]
	prefShowQuickSecurity  *ui.Signal[bool]
	prefShowDetailSecurity *ui.Signal[bool]
}

func (s *prefsState) init() {
	s.prefs = defaultPreferences()
	s.prefsTab = ui.NewSignal(prefsGeneral)
	s.prefsRecording = ui.NewSignal(false)
	s.prefTheme = ui.NewSignal("system")
	s.prefLocale = ui.NewSignal("")
	s.prefShowWebsiteIcons = ui.NewSignal(false)
	s.prefLaunchAtLogin = ui.NewSignal(false)
	s.prefStartMinimized = ui.NewSignal(false)
	s.prefAutoLock = ui.NewSignal("15 minutes")
	s.prefTimeoutAction = ui.NewSignal(TimeoutActionLock)
	s.prefLockScreen = ui.NewSignal(true)
	s.prefLockSleep = ui.NewSignal(true)
	s.prefTouchID = ui.NewSignal(false)
	s.prefPINUnlock = ui.NewSignal(false)
	s.prefPINRequireMaster = ui.NewSignal(true)
	s.prefClipClear = ui.NewSignal("30 seconds")
	s.prefQuickEnabled = ui.NewSignal(true)
	s.prefQuickShortcut = ui.NewSignal(launcher.Shortcut)
	s.prefWeakThreshold = ui.NewSignal(security.DefaultWeakThreshold)
	s.prefHIBPEnabled = ui.NewSignal(false)
	s.prefShowQuickSecurity = ui.NewSignal(true)
	s.prefShowDetailSecurity = ui.NewSignal(true)
}

// Preferences holds the local machine preferences persisted in state.json
// alongside (and preserved across) account sign-outs.
type Preferences struct {
	Theme                     string `json:"theme"`                     // "system", "light", "dark"
	ShowWebsiteIcons          bool   `json:"showWebsiteIcons"`          // fetch and show website logos for logins (off by default)
	StartMinimized            bool   `json:"startMinimized"`            // hide main window when launched at login
	AutoLockMinutes           int    `json:"autoLockMinutes"`           // 0 = never
	AutoLockAction            string `json:"autoLockAction,omitempty"`  // "lock" (default) or "logout"
	LockOnScreenLock          bool   `json:"lockOnScreenLock"`          // lock when the OS screen locks
	LockOnSleep               bool   `json:"lockOnSleep"`               // lock when the computer sleeps
	TouchIDUnlock             bool   `json:"touchIDUnlock"`             // unlock with macOS Touch ID
	PINUnlock                 bool   `json:"pinUnlock"`                 // unlock with custom PIN
	PINRequireMasterOnRestart bool   `json:"pinRequireMasterOnRestart"` // require master password once after restart
	ClipboardClearSecs        int    `json:"clipboardClearSecs"`        // 0 = never
	QuickAccessEnabled        bool   `json:"quickAccessEnabled"`        // register global shortcut
	QuickAccessShortcut       string `json:"quickAccessShortcut"`       // MyGo accelerator string
	SortBy                    string `json:"sortBy,omitempty"`          // list sort order
	// WeakPasswordThreshold is the machine-wide score (1–3, default 2) at or
	// below which a password is flagged as weak by the Watchtower.
	WeakPasswordThreshold int `json:"weakPasswordThreshold"`
	// HIBPEnabled is the machine-wide opt-in for Have I Been Pwned breach
	// checks. It is off by default and survives sign-out, while all results
	// and prefix caches stay in memory only.
	HIBPEnabled bool `json:"hibpEnabled"`
	// ShowQuickAccessSecurity controls whether Quick Access displays the
	// Watchtower shield button and detail safety strip. Nil defaults to true
	// so existing state.json files keep the previous behavior on upgrade.
	ShowQuickAccessSecurity *bool `json:"showQuickAccessSecurity,omitempty"`
	// ShowDetailSecurity controls whether the main window's item detail pane
	// displays Watchtower safety hints. Nil defaults to true.
	ShowDetailSecurity *bool `json:"showDetailSecurity,omitempty"`
	// SSHAgentEnabled runs the read-only local SSH agent endpoint while the
	// app is running. It is off by default and survives sign-out.
	SSHAgentEnabled bool `json:"sshAgentEnabled"`
	// SSHAgentMode is how sign requests are authorized: "ask" (every
	// signature asks first) or "vault" (sign directly while the vault is
	// unlocked, refuse while it is locked).
	SSHAgentMode string `json:"sshAgentMode"`
}

func (p Preferences) showQuickAccessSecurity() bool {
	if p.ShowQuickAccessSecurity == nil {
		return true
	}
	return *p.ShowQuickAccessSecurity
}

func (p Preferences) showDetailSecurity() bool {
	if p.ShowDetailSecurity == nil {
		return true
	}
	return *p.ShowDetailSecurity
}

func defaultPreferences() Preferences {
	return Preferences{
		Theme:                     "system",
		StartMinimized:            false,
		AutoLockMinutes:           15,
		AutoLockAction:            TimeoutActionLock,
		LockOnScreenLock:          true,
		LockOnSleep:               true,
		PINRequireMasterOnRestart: true,
		ClipboardClearSecs:        30,
		QuickAccessEnabled:        true,
		QuickAccessShortcut:       launcher.Shortcut,
		WeakPasswordThreshold:     security.DefaultWeakThreshold,
		ShowQuickAccessSecurity:   new(true),
		ShowDetailSecurity:        new(true),
		SSHAgentMode:              string(sshagent.ModeAsk),
	}
}

func normalizePreferences(p Preferences) Preferences {
	switch p.Theme {
	case "system", "light", "dark":
	default:
		p.Theme = "system"
	}
	if p.AutoLockMinutes < 0 {
		p.AutoLockMinutes = 15
	}
	p.AutoLockAction = normalizeTimeoutAction(p.AutoLockAction)
	if p.ClipboardClearSecs < 0 {
		p.ClipboardClearSecs = 30
	}
	if strings.TrimSpace(p.QuickAccessShortcut) == "" {
		p.QuickAccessShortcut = launcher.Shortcut
	}
	if !p.PINUnlock {
		p.PINRequireMasterOnRestart = true
	}
	switch vault.SortBy(p.SortBy) {
	case vault.SortDefault, vault.SortNameAsc, vault.SortNameDesc, vault.SortUpdatedDesc, vault.SortCreatedDesc:
	default:
		p.SortBy = string(vault.SortDefault)
	}
	p.WeakPasswordThreshold = security.NormalizeThreshold(p.WeakPasswordThreshold)
	if p.ShowQuickAccessSecurity == nil {
		p.ShowQuickAccessSecurity = new(true)
	}
	if p.ShowDetailSecurity == nil {
		p.ShowDetailSecurity = new(true)
	}
	if p.SSHAgentMode != string(sshagent.ModeVaultLock) {
		p.SSHAgentMode = string(sshagent.ModeAsk)
	}
	return p
}

// Label/value tables for the Preferences dropdowns. The labels are the
// messages the pickers show, so they follow the language the app shows: a
// picker's choice is its label, and what the label stands for is read back
// from the same table.
type intOption struct {
	label func() string
	value int
}

var autoLockOptions = []intOption{
	{locales.PrefsOption1Minute, 1},
	{locales.PrefsOption5Minutes, 5},
	{locales.PrefsOption15Minutes, 15},
	{locales.PrefsOption30Minutes, 30},
	{locales.PrefsOption1Hour, 60},
	{locales.PrefsOptionNever, 0},
}

var clipboardClearOptions = []intOption{
	{locales.PrefsOptionNever, 0},
	{locales.PrefsOption15Seconds, 15},
	{locales.PrefsOption30Seconds, 30},
	{locales.PrefsOption1Minute, 60},
	{locales.PrefsOption2Minutes, 120},
}

func optionLabels(opts []intOption) []string {
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = o.label()
	}
	return out
}

func labelForInt(opts []intOption, val int) string {
	for _, o := range opts {
		if o.value == val {
			return o.label()
		}
	}
	return opts[0].label()
}

func intForLabel(opts []intOption, label string) (int, bool) {
	for _, o := range opts {
		if o.label() == label {
			return o.value, true
		}
	}
	return 0, false
}

// languageOption is one choice of the Language setting: the tag passed to
// mygo.App.SetLocale and the name the control shows, as a language names
// itself.
type languageOption struct {
	tag   string
	label string
}

// languageOptions are the Language setting's choices: the system's
// language, then each language the app's catalogs are written in. The tags
// are the languages of the catalog the generated accessors registered with
// package i18n.
func languageOptions() []languageOption {
	out := make([]languageOption, 0, 1+len(locales.Catalog.Languages()))
	out = append(out, languageOption{"", locales.PrefsLanguageSystem()})
	for _, tag := range locales.Catalog.Languages() {
		name := i18n.Autonym(tag)
		if name == "" {
			name = tag
		}
		out = append(out, languageOption{tag, name})
	}
	return out
}

// setLocalePreference makes the app show the language of tag, "" to follow
// the user's languages again, and keeps it for the next launches.
func (a *app) setLocalePreference(tag string) {
	a.prefLocale.Set(tag)
	mygo.App.SetLocale(tag)
}

// syncPrefsSignals mirrors a.prefs into the reactive signals that the
// Preferences window reads.
func (a *app) syncPrefsSignals() {
	if a.prefTheme == nil {
		return
	}
	a.prefTheme.Set(a.prefs.Theme)
	if a.prefShowWebsiteIcons != nil {
		a.prefShowWebsiteIcons.Set(a.prefs.ShowWebsiteIcons)
	}
	a.prefStartMinimized.Set(a.prefs.StartMinimized)
	a.prefAutoLock.Set(labelForInt(autoLockOptions, a.prefs.AutoLockMinutes))
	if a.prefTimeoutAction != nil {
		a.prefTimeoutAction.Set(normalizeTimeoutAction(a.prefs.AutoLockAction))
	}
	a.prefLockScreen.Set(a.prefs.LockOnScreenLock)
	a.prefLockSleep.Set(a.prefs.LockOnSleep)
	if a.prefTouchID != nil {
		a.prefTouchID.Set(a.prefs.TouchIDUnlock)
	}
	if a.prefPINUnlock != nil {
		a.prefPINUnlock.Set(a.prefs.PINUnlock)
	}
	if a.prefPINRequireMaster != nil {
		a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
	}
	a.prefClipClear.Set(labelForInt(clipboardClearOptions, a.prefs.ClipboardClearSecs))
	a.prefQuickEnabled.Set(a.prefs.QuickAccessEnabled)
	a.prefQuickShortcut.Set(a.prefs.QuickAccessShortcut)
	a.prefLocale.Set(shownChosenLocale())
	if a.prefWeakThreshold != nil {
		a.prefWeakThreshold.Set(a.prefs.WeakPasswordThreshold)
	}
	if a.prefHIBPEnabled != nil {
		a.prefHIBPEnabled.Set(a.prefs.HIBPEnabled)
	}
	if a.prefShowQuickSecurity != nil {
		a.prefShowQuickSecurity.Set(a.prefs.showQuickAccessSecurity())
	}
	if a.prefShowDetailSecurity != nil {
		a.prefShowDetailSecurity.Set(a.prefs.showDetailSecurity())
	}
	if a.prefSSHAgentEnabled != nil {
		a.prefSSHAgentEnabled.Set(a.prefs.SSHAgentEnabled)
	}
	if a.prefSSHAgentMode != nil {
		a.prefSSHAgentMode.Set(a.prefs.SSHAgentMode)
	}
	if a.sortBy != nil && a.prefs.SortBy != "" {
		a.sortBy.Set(vault.SortBy(a.prefs.SortBy))
	}
}

// setWeakThresholdPreference changes the machine-wide weak-password
// threshold (1–3). The Watchtower report recomputes from the signal, so any
// open report and its wording follow at once without touching breach checks.
func (a *app) setWeakThresholdPreference(n int) {
	n = security.NormalizeThreshold(n)
	if a.prefs.WeakPasswordThreshold == n {
		return
	}
	a.prefs.WeakPasswordThreshold = n
	if a.prefWeakThreshold != nil {
		a.prefWeakThreshold.Set(n)
	}
	a.savePreferences()
}

func (a *app) setShowQuickSecurityPreference(on bool) {
	if a.prefs.ShowQuickAccessSecurity != nil && *a.prefs.ShowQuickAccessSecurity == on {
		return
	}
	a.prefs.ShowQuickAccessSecurity = new(on)
	if a.prefShowQuickSecurity != nil {
		a.prefShowQuickSecurity.Set(on)
	}
	a.savePreferences()
	a.bumpQuickSecurity()
}

func (a *app) setShowDetailSecurityPreference(on bool) {
	if a.prefs.ShowDetailSecurity != nil && *a.prefs.ShowDetailSecurity == on {
		return
	}
	a.prefs.ShowDetailSecurity = new(on)
	if a.prefShowDetailSecurity != nil {
		a.prefShowDetailSecurity.Set(on)
	}
	a.savePreferences()
}

func (a *app) setSortPreference(by vault.SortBy) {
	switch by {
	case vault.SortDefault, vault.SortNameAsc, vault.SortNameDesc, vault.SortUpdatedDesc, vault.SortCreatedDesc:
	default:
		by = vault.SortDefault
	}
	a.prefs.SortBy = string(by)
	a.sortBy.Set(by)
	a.savePreferences()
}

func (a *app) applyThemePreference() {
	src := mygo.ThemeSystem
	switch a.prefs.Theme {
	case "light":
		src = mygo.ThemeLight
	case "dark":
		src = mygo.ThemeDark
	}
	if a.setThemeFn != nil {
		a.setThemeFn(src)
		return
	}
	if a.win != nil {
		mygo.Theme.SetSource(src)
	}
}

func (a *app) setThemePreference(theme string) {
	switch theme {
	case "system", "light", "dark":
	default:
		return
	}
	a.prefs.Theme = theme
	a.prefTheme.Set(theme)
	a.applyThemePreference()
	a.savePreferences()
}

func (a *app) setShowWebsiteIconsPreference(on bool) {
	if a.prefs.ShowWebsiteIcons == on && (a.prefShowWebsiteIcons == nil || a.prefShowWebsiteIcons.Peek() == on) {
		return
	}
	a.prefs.ShowWebsiteIcons = on
	if a.prefShowWebsiteIcons != nil {
		a.prefShowWebsiteIcons.Set(on)
	}
	if !on {
		a.clearWebsiteIconsAll()
	} else {
		a.bumpWebsiteIconsRev()
	}
	a.savePreferences()
}

func (a *app) setLaunchAtLoginPreference(on bool) {
	if a.setOpenAtLoginFn != nil {
		if err := a.setOpenAtLoginFn(on); err != nil {
			log.Printf("set open at login: %v", err)
			a.prefLaunchAtLogin.Set(!on)
			return
		}
		a.prefLaunchAtLogin.Set(on)
		return
	}
	if a.win != nil {
		if err := mygo.App.SetOpenAtLogin(on); err != nil {
			log.Printf("set open at login: %v", err)
			a.prefLaunchAtLogin.Set(mygo.App.OpenAtLogin())
			return
		}
		a.prefLaunchAtLogin.Set(mygo.App.OpenAtLogin())
		return
	}
	a.prefLaunchAtLogin.Set(on)
}

func (a *app) setStartMinimizedPreference(on bool) {
	a.prefs.StartMinimized = on
	a.prefStartMinimized.Set(on)
	a.savePreferences()
}

func (a *app) setAutoLockPreference(minutes int) {
	if minutes < 0 {
		return
	}
	a.prefs.AutoLockMinutes = minutes
	a.prefAutoLock.Set(labelForInt(autoLockOptions, minutes))
	a.savePreferences()
}

// slotTimeoutAction returns the effective timeout action ("lock" or "logout")
// for sl, falling back to the machine default when sl has no per-account
// override.
func (a *app) slotTimeoutAction(sl *accountSlot) string {
	if sl != nil && sl.TimeoutAction != "" {
		return normalizeTimeoutAction(sl.TimeoutAction)
	}
	return normalizeTimeoutAction(a.prefs.AutoLockAction)
}

// setTimeoutActionPreference updates the default vault timeout action ("lock"
// or "logout"). In single-account mode it also aligns the sole account slot so
// Security preferences and Account details stay in sync.
func (a *app) setTimeoutActionPreference(action string) {
	action = normalizeTimeoutAction(action)
	a.prefs.AutoLockAction = action
	if a.prefTimeoutAction != nil {
		a.prefTimeoutAction.Set(action)
	}
	if len(a.slots) == 1 {
		a.slots[0].TimeoutAction = action
		a.persistAllAccounts()
		a.bumpAccountsRev()
	}
	a.savePreferences()
}

// setSlotTimeoutAction sets the timeout action for one specific account slot
// without changing other accounts' timeout actions.
func (a *app) setSlotTimeoutAction(sl *accountSlot, action string) {
	if sl == nil {
		a.setTimeoutActionPreference(action)
		return
	}
	action = normalizeTimeoutAction(action)
	sl.TimeoutAction = action
	if len(a.slots) == 1 {
		a.prefs.AutoLockAction = action
		if a.prefTimeoutAction != nil {
			a.prefTimeoutAction.Set(action)
		}
		a.savePreferences()
	}
	a.persistAllAccounts()
	a.bumpAccountsRev()
}

func (a *app) setLockOnScreenLockPreference(on bool) {
	a.prefs.LockOnScreenLock = on
	a.prefLockScreen.Set(on)
	a.savePreferences()
}

func (a *app) setLockOnSleepPreference(on bool) {
	a.prefs.LockOnSleep = on
	a.prefLockSleep.Set(on)
	a.savePreferences()
}

func (a *app) setClipboardClearPreference(secs int) {
	if secs < 0 {
		return
	}
	a.prefs.ClipboardClearSecs = secs
	a.prefClipClear.Set(labelForInt(clipboardClearOptions, secs))
	if secs == 0 {
		a.cancelClipboardClear()
	}
	a.savePreferences()
}

// setQuickAccessShortcut updates the Quick Access enabled state and/or global
// shortcut, registering it immediately. If registration fails (for example,
// another app holds that shortcut), the previous setting is kept and an error
// is returned so the UI can show it inline.
func (a *app) setQuickAccessShortcut(enabled bool, acc string) error {
	if strings.TrimSpace(acc) == "" {
		acc = launcher.Shortcut
	}
	if a.setShortcutFn != nil {
		if err := a.setShortcutFn(enabled, acc); err != nil {
			return err
		}
	} else if a.quick != nil {
		if err := a.quick.SetShortcut(enabled, acc); err != nil {
			return err
		}
	}
	a.prefs.QuickAccessEnabled = enabled
	a.prefs.QuickAccessShortcut = acc
	a.prefQuickEnabled.Set(enabled)
	a.prefQuickShortcut.Set(acc)
	a.savePreferences()
	return nil
}

// startSecurityMonitors wires OS lock-screen, sleep, and idle-time auto-lock.
func (a *app) startSecurityMonitors() {
	a.stopSecurityMonitors()
	offLock := mygo.Power.OnLockScreen(func() {
		a.handleScreenLockEvent()
	})
	offSuspend := mygo.Power.OnSuspend(func() {
		a.handleSleepEvent()
	})
	stopIdle := make(chan struct{})
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopIdle:
				return
			case <-ticker.C:
				a.checkIdleLock(mygo.Power.IdleTime())
			}
		}
	}()
	a.stopMonitors = func() {
		offLock()
		offSuspend()
		close(stopIdle)
	}
}

func (a *app) stopSecurityMonitors() {
	if a.stopMonitors != nil {
		a.stopMonitors()
		a.stopMonitors = nil
	}
}

func (a *app) handleScreenLockEvent() {
	if !a.prefs.LockOnScreenLock {
		return
	}
	a.post(a.handleTimeoutAll)
}

func (a *app) handleSleepEvent() {
	if !a.prefs.LockOnSleep {
		return
	}
	a.post(a.handleTimeoutAll)
}

func (a *app) checkIdleLock(idle time.Duration) {
	mins := a.prefs.AutoLockMinutes
	if mins <= 0 {
		return
	}
	if idle < time.Duration(mins)*time.Minute {
		return
	}
	a.post(func() {
		if a.screen.Peek() == screenVault && a.hasPendingTimeoutActionPeek() {
			a.handleTimeoutAll()
		}
	})
}

func (a *app) hasPendingTimeoutActionPeek() bool {
	if !a.locked.Peek() {
		return true
	}
	if len(a.slots) == 0 {
		return a.slotTimeoutAction(nil) == TimeoutActionLogout
	}
	for _, sl := range a.slots {
		if !sl.Locked.Peek() || a.slotTimeoutAction(sl) == TimeoutActionLogout {
			return true
		}
	}
	return false
}

// handleTimeoutAll applies each signed-in account's configured timeout action
// ("lock" or "logout") consistently across single- and multi-account states.
func (a *app) handleTimeoutAll() {
	if a.screen.Peek() != screenVault {
		return
	}
	if len(a.slots) == 0 {
		if a.slotTimeoutAction(nil) == TimeoutActionLogout {
			a.signOutForTimeout()
			return
		}
		if !a.locked.Peek() {
			a.lockAll()
		}
		return
	}
	snapshot := append([]*accountSlot(nil), a.slots...)
	var toLock, toLogout []*accountSlot
	for _, sl := range snapshot {
		if a.slotTimeoutAction(sl) == TimeoutActionLogout {
			toLogout = append(toLogout, sl)
		} else {
			toLock = append(toLock, sl)
		}
	}
	if len(toLogout) == 0 {
		a.lockAll()
		return
	}
	for _, sl := range toLock {
		if !sl.Locked.Peek() {
			a.lockSlot(sl)
		}
	}
	for _, sl := range toLogout {
		a.signOutSlotForTimeout(sl)
	}
	if len(a.slots) > 0 && !a.hasAnyUnlockedAccountPeek() {
		a.locked.Set(true)
	}
}

// handleTimeoutSlot applies the configured timeout action to a single account
// slot without disturbing any other signed-in account's session or data.
func (a *app) handleTimeoutSlot(sl *accountSlot) {
	if a.screen.Peek() != screenVault {
		return
	}
	if sl == nil {
		if len(a.slots) == 0 {
			if a.slotTimeoutAction(nil) == TimeoutActionLogout {
				a.signOutForTimeout()
			} else if !a.locked.Peek() {
				a.lock()
			}
			return
		}
		sl = a.activeSlot()
	}
	if sl == nil {
		return
	}
	if a.slotTimeoutAction(sl) == TimeoutActionLogout {
		a.signOutSlotForTimeout(sl)
		return
	}
	if !sl.Locked.Peek() {
		a.lockSlot(sl)
	}
}

func (a *app) signOutForTimeout() {
	if a.account.Server != "" {
		a.server = a.account.Server
	}
	if a.rememberEmail && a.savedEmail == "" && a.account.Email != "" {
		a.savedEmail = a.account.Email
	}
	a.signOut()
}

func (a *app) signOutSlotForTimeout(sl *accountSlot) {
	if sl == nil {
		a.signOutForTimeout()
		return
	}
	// Never triggers server-side account deletion; preserves non-secret server
	// and remembered-email fields for re-login while removing local keys,
	// tokens, PIN/biometric envelopes, and caches for this account only.
	opts := slotRemoval{}
	if len(a.slots) <= 1 && sl.Account.Server != "" {
		opts.prefillServer = sl.Account.Server
	}
	a.removeSlot(sl, opts)
}

// scheduleClipboardClear schedules clearing the clipboard after the configured
// timeout, but only if the clipboard still holds copied (so anything the user
// copied afterwards is never overwritten).
func (a *app) scheduleClipboardClear(copied string) {
	a.clipMu.Lock()
	if a.clipTimer != nil {
		a.clipTimer.Stop()
		a.clipTimer = nil
	}
	secs := a.prefs.ClipboardClearSecs
	if copied == "" || secs <= 0 {
		a.clipMu.Unlock()
		return
	}
	a.clipGen++
	gen := a.clipGen
	delay := time.Duration(secs) * time.Second
	if a.clipDelayOverride > 0 {
		delay = a.clipDelayOverride
	}
	a.clipTimer = time.AfterFunc(delay, func() {
		a.runClipboardClear(gen, copied)
	})
	a.clipMu.Unlock()
}

func (a *app) cancelClipboardClear() {
	a.clipMu.Lock()
	if a.clipTimer != nil {
		a.clipTimer.Stop()
		a.clipTimer = nil
	}
	a.clipGen++
	a.clipMu.Unlock()
}

func (a *app) runClipboardClear(gen uint64, expected string) {
	a.clipMu.Lock()
	if a.clipGen != gen {
		a.clipMu.Unlock()
		return
	}
	a.clipTimer = nil
	readFn := a.readClipboardFn
	clearFn := a.clearClipboardFn
	a.clipMu.Unlock()

	if readFn == nil {
		readFn = mygo.Clipboard.ReadText
	}
	if clearFn == nil {
		clearFn = mygo.Clipboard.Clear
	}
	if readFn() == expected {
		clearFn()
	}
}

// recordKeyEvent converts a pressed KeyEvent into a MyGo accelerator string.
// Bare modifier presses return ("", "", false) so the recorder keeps waiting;
// invalid combos (like a letter without Cmd/Ctrl/Alt) return an error hint.
func recordKeyEvent(e ui.KeyEvent) (acc string, hint string, ok bool) {
	if e.Key == ui.KeyUnknown {
		return "", "", false
	}
	keyName, isFunc, valid := acceleratorKeyName(e.Key)
	if !valid {
		return "", locales.PrefsShortcutErrKey(), false
	}
	hasPrimary := e.Mods&(ui.Super|ui.Ctrl|ui.Alt) != 0
	if !isFunc && !hasPrimary {
		if runtime.GOOS == "darwin" {
			return "", locales.PrefsShortcutErrModMac(), false
		}
		return "", locales.PrefsShortcutErrMod(), false
	}
	var parts []string
	if runtime.GOOS == "darwin" {
		if e.Mods&ui.Super != 0 {
			parts = append(parts, "Cmd")
		}
		if e.Mods&ui.Ctrl != 0 {
			parts = append(parts, "Ctrl")
		}
		if e.Mods&ui.Alt != 0 {
			parts = append(parts, "Alt")
		}
		if e.Mods&ui.Shift != 0 {
			parts = append(parts, "Shift")
		}
	} else {
		if e.Mods&ui.Ctrl != 0 {
			parts = append(parts, "Ctrl")
		}
		if e.Mods&ui.Alt != 0 {
			parts = append(parts, "Alt")
		}
		if e.Mods&ui.Shift != 0 {
			parts = append(parts, "Shift")
		}
		if e.Mods&ui.Super != 0 {
			parts = append(parts, "Super")
		}
	}
	parts = append(parts, keyName)
	return strings.Join(parts, "+"), "", true
}

func acceleratorKeyName(k ui.Key) (name string, isFunc bool, ok bool) {
	if k >= ui.KeyA && k <= ui.KeyZ {
		return string(rune('A' + (k - ui.KeyA))), false, true
	}
	if k >= ui.Key0 && k <= ui.Key9 {
		return string(rune('0' + (k - ui.Key0))), false, true
	}
	if k >= ui.KeyF1 && k <= ui.KeyF12 {
		return fmt.Sprintf("F%d", int(k-ui.KeyF1)+1), true, true
	}
	switch k {
	case ui.KeySpace:
		return "Space", false, true
	case ui.KeyTab:
		return "Tab", false, true
	case ui.KeyEnter:
		return "Enter", false, true
	case ui.KeyBackspace:
		return "Backspace", false, true
	case ui.KeyDelete:
		return "Delete", false, true
	case ui.KeyInsert:
		return "Insert", false, true
	case ui.KeyHome:
		return "Home", false, true
	case ui.KeyEnd:
		return "End", false, true
	case ui.KeyPageUp:
		return "PageUp", false, true
	case ui.KeyPageDown:
		return "PageDown", false, true
	case ui.KeyUp:
		return "Up", false, true
	case ui.KeyDown:
		return "Down", false, true
	case ui.KeyLeft:
		return "Left", false, true
	case ui.KeyRight:
		return "Right", false, true
	case ui.KeyMinus:
		return "-", false, true
	case ui.KeyEqual:
		return "=", false, true
	case ui.KeyComma:
		return ",", false, true
	case ui.KeyPeriod:
		return ".", false, true
	case ui.KeySlash:
		return "/", false, true
	case ui.KeySemicolon:
		return ";", false, true
	case ui.KeyQuote:
		return "'", false, true
	case ui.KeyBracketLeft:
		return "[", false, true
	case ui.KeyBracketRight:
		return "]", false, true
	case ui.KeyBackslash:
		return "\\", false, true
	case ui.KeyBackquote:
		return "`", false, true
	}
	return "", false, false
}

// acceleratorKeycaps splits a MyGo accelerator string into display labels for
// each keycap (e.g. ["⌘", "⇧", "Space"] on macOS, ["Ctrl", "Shift", "Space"]
// on Windows).
func acceleratorKeycaps(acc string) []string {
	if strings.TrimSpace(acc) == "" {
		return nil
	}
	raw := strings.Split(acc, "+")
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if runtime.GOOS == "darwin" {
			switch strings.ToLower(p) {
			case "cmdorctrl", "cmd", "command", "super":
				out = append(out, "⌘")
			case "ctrl", "control":
				out = append(out, "⌃")
			case "alt", "option":
				out = append(out, "⌥")
			case "shift":
				out = append(out, "⇧")
			case "space":
				out = append(out, "Space")
			case "up":
				out = append(out, "↑")
			case "down":
				out = append(out, "↓")
			case "left":
				out = append(out, "←")
			case "right":
				out = append(out, "→")
			case "enter", "return":
				out = append(out, "↩")
			case "backspace":
				out = append(out, "⌫")
			case "delete":
				out = append(out, "⌦")
			case "tab":
				out = append(out, "⇥")
			default:
				out = append(out, p)
			}
			continue
		}
		switch strings.ToLower(p) {
		case "cmdorctrl":
			out = append(out, "Ctrl")
		case "cmd", "super":
			if runtime.GOOS == "windows" {
				out = append(out, "Win")
			} else {
				out = append(out, "Super")
			}
		default:
			out = append(out, p)
		}
	}
	return out
}

// shownChosenLocale is the language the app chose, "" while it follows the
// user's languages. mygo.App.ChosenLocale waits on the main thread, which
// only an app that runs has: before then, and in the tests, the setting
// shows the system's language.
func shownChosenLocale() string {
	if !mygo.App.IsReady() {
		return ""
	}
	return mygo.App.ChosenLocale()
}

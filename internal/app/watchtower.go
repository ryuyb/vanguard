package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"hash"
	"reflect"
	"slices"
	"strings"
	"time"

	"vanguard/internal/launcher"
	"vanguard/internal/security"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// watchtowerState holds the in-memory security Watchtower UI signals, HIBP
// client, score cache, and background scan cancellation state.
type watchtowerState struct {
	wtActive         *ui.Signal[bool]
	wtSelected       *ui.Signal[security.CheckKind]
	wtAccount        *ui.Signal[string]
	wtReturnCipher   *ui.Signal[string]
	wtScanTick       *ui.Signal[int]
	wtScanning       *ui.Signal[bool]
	wtHIBPRev        *ui.Signal[int]
	wtReports        *ui.Memo[[]wtAccountReport]
	hibp             *security.HIBPClient
	wtScores         *security.ItemScoreCache
	hibpDialogMain   *ui.Signal[hibpDialogMode]
	hibpDialogPrefs  *ui.Signal[hibpDialogMode]
	quickSecurityRev *ui.Signal[int]
	wtScanCancel     context.CancelFunc
	wtScanTimer      func()
	wtScanGen        uint64
}

func (s *watchtowerState) init() {
	s.wtActive = ui.NewSignal(false)
	s.wtSelected = ui.NewSignal[security.CheckKind]("")
	s.wtAccount = ui.NewSignal("")
	s.wtReturnCipher = ui.NewSignal("")
	s.wtScanTick = ui.NewSignal(0)
	s.wtScanning = ui.NewSignal(false)
	s.wtHIBPRev = ui.NewSignal(0)
	s.hibp = security.NewHIBPClient(security.HIBPOptions{UserAgent: "vanguard/" + appVersion})
	s.wtScores = security.NewItemScoreCache()
	s.hibpDialogMain = ui.NewSignal(hibpDialogClosed)
	s.hibpDialogPrefs = ui.NewSignal(hibpDialogClosed)
	s.quickSecurityRev = ui.NewSignal(0)
}

const (
	// wtScanDebounce is how long a vault change waits before a background
	// pass so a burst of edits or a sync only scans once.
	wtScanDebounce = 300 * time.Millisecond
	// wtReportFreshFor is how long an opened report trusts its timestamp.
	wtReportFreshFor = 5 * time.Minute
)

// wtAccountReport pairs one account's Watchtower report with the slot that
// owns it. Each account is checked alone, so merged views never compare
// passwords across accounts or add up their counts.
type wtAccountReport struct {
	SlotID string
	Name   string
	Report security.Report
}

func sameWTAccountReports(a, b []wtAccountReport) bool {
	return reflect.DeepEqual(a, b)
}

// computeWatchtowerReports runs the local checks over every vault the
// window can see: the active account in single-account mode (or the seeded
// local vault when no account slot exists), and each unlocked account
// separately in the merged view. Passwords only live in memory for the
// duration of the run; nothing is persisted or logged.
func (a *app) computeWatchtowerReports() []wtAccountReport {
	threshold := security.NormalizeThreshold(a.prefWeakThreshold.Get())
	breachEnabled := a.prefHIBPEnabled.Get()
	a.wtScanTick.Get()
	if breachEnabled {
		a.wtHIBPRev.Get()
	}
	if len(a.slots) == 0 {
		if a.locked.Get() {
			return nil
		}
		return []wtAccountReport{{Report: a.analyzeWatchtowerVault(a.vault.Get(), threshold, breachEnabled)}}
	}
	if a.accountsRev != nil {
		a.accountsRev.Get()
	}
	if a.isMergedView() {
		var out []wtAccountReport
		for _, sl := range a.slots {
			if sl.Locked.Get() {
				continue
			}
			out = append(out, wtAccountReport{
				SlotID: sl.ID,
				Name:   sl.displayLabel(),
				Report: a.analyzeWatchtowerVault(a.slotVaultTracked(sl), threshold, breachEnabled),
			})
		}
		return out
	}
	sl := a.activeSlotTracked()
	if sl == nil || sl.Locked.Get() {
		return nil
	}
	return []wtAccountReport{{
		SlotID: sl.ID,
		Name:   sl.displayLabel(),
		Report: a.analyzeWatchtowerVault(a.slotVaultTracked(sl), threshold, breachEnabled),
	}}
}

// watchtowerLoginEligible reports whether a cipher participates in the
// Watchtower checks: an active (neither trashed nor archived), readable login
// that holds a password.
func watchtowerLoginEligible(c vault.Cipher) bool {
	return c.Type == vault.TypeLogin && c.DeletedAt == nil && c.ArchivedAt == nil && !c.ReadOnly() && c.Login != nil && c.Login.Password != ""
}

// vaultSecurityItems collects the eligible logins from a vault. Passwords
// only live in memory for the duration of the analysis.
func vaultSecurityItems(v vault.Vault) []security.Item {
	items := make([]security.Item, 0, len(v.Ciphers))
	for _, c := range v.Ciphers {
		if !watchtowerLoginEligible(c) {
			continue
		}
		items = append(items, security.Item{
			ID:        c.ID,
			Name:      c.Name,
			Username:  c.Login.Username,
			Password:  c.Login.Password,
			Vault:     v.OrganizationName(c.OrganizationID),
			UpdatedAt: c.UpdatedAt,
		})
	}
	return items
}

// analyzeVault collects active login items that hold a password (trashed
// items, other types and unsupported read-only items stay out) and runs the
// local checks. The report keeps only item IDs, scores and counts.
func analyzeVault(v vault.Vault, threshold int) security.Report {
	return security.Analyze(security.Options{
		Items:              vaultSecurityItems(v),
		WeakThreshold:      threshold,
		TwoFactor:          security.TwoFactorFrom(v.Security.TwoFactorEnabled),
		TwoFactorCheckedAt: v.Security.SyncedAt,
	})
}

// analyzeWatchtowerVault runs the local checks and, when the user opted in,
// folds in the breach counts currently held in the in-memory prefix cache.
// A prefix without a fresh successful response marks the breach check
// unavailable so it is never shown as passed.
func (a *app) analyzeWatchtowerVault(v vault.Vault, threshold int, breachEnabled bool) security.Report {
	opts := security.Options{
		Items:              vaultSecurityItems(v),
		WeakThreshold:      threshold,
		TwoFactor:          security.TwoFactorFrom(v.Security.TwoFactorEnabled),
		TwoFactorCheckedAt: v.Security.SyncedAt,
		BreachEnabled:      breachEnabled,
		ScoreCache:         a.wtScores,
	}
	if breachEnabled && a.hibp != nil {
		counts := make(map[string]int)
		var unavailable, failed bool
		var unchecked int
		var checkedAt time.Time
		for _, c := range v.Ciphers {
			if !watchtowerLoginEligible(c) {
				continue
			}
			lk := a.hibp.Lookup(c.Login.Password)
			if lk.HasResult {
				if lk.Count > 0 {
					counts[c.ID] = lk.Count
				}
				if lk.FetchedAt.After(checkedAt) {
					checkedAt = lk.FetchedAt
				}
			}
			if !lk.Ready() {
				unavailable = true
				unchecked++
			}
			if lk.Failed {
				failed = true
			}
		}
		if len(counts) > 0 {
			opts.BreachCounts = counts
		}
		opts.BreachUnavailable = unavailable
		opts.BreachFailed = failed
		opts.BreachUnchecked = unchecked
		opts.BreachCheckedAt = checkedAt
	}
	return security.Analyze(opts)
}

// openWatchtower switches the middle and right panes to the security
// report and one check's detail.
func (a *app) openWatchtower() {
	a.closeGeneratorPage()
	a.clearMultiSelection()
	a.selected.Set("")
	a.wtReturnCipher.Set("")
	a.wtActive.Set(true)
	a.ensureWatchtowerFresh()
	reps := a.wtReports.Peek()
	if len(reps) == 0 {
		return
	}
	cur := a.wtAccount.Peek()
	found := false
	for _, r := range reps {
		if r.SlotID == cur {
			found = true
			break
		}
	}
	if !found {
		a.wtAccount.Set(reps[0].SlotID)
	}
	if a.wtSelected.Peek() == "" {
		kind := security.CheckWeak
		for _, r := range reps {
			if r.SlotID != a.wtAccount.Peek() {
				continue
			}
			for _, k := range security.CheckKinds {
				if r.Report.Status(k) == security.CheckFinding {
					kind = k
					break
				}
			}
		}
		a.wtSelected.Set(kind)
	}
}

// selectWatchtowerCheck points the detail pane at one account's check.
func (a *app) selectWatchtowerCheck(slotID string, kind security.CheckKind) {
	a.wtAccount.Set(slotID)
	a.wtSelected.Set(kind)
}

// rescanWatchtower forces a fresh local run and, when breach checks are
// enabled, refreshes every unique prefix while bypassing the cache TTL.
func (a *app) rescanWatchtower() {
	a.runWatchtowerScan(true)
}

// openWatchtowerCipher opens one login item from a check's list and leaves a
// way back to the check it came from.
func (a *app) openWatchtowerCipher(slotID, cipherID string) {
	a.closeGeneratorPage()
	a.wtActive.Set(false)
	a.wtReturnCipher.Set(cipherID)
	a.wtAccount.Set(slotID)
	a.vaultFilter.Set("")
	a.scope.Set(vault.ScopeAll)
	a.folder.Set("")
	a.collection.Set("")
	a.kind.Set(vault.CipherType(0))
	a.query.Set("")
	a.globalQuery.Set("")
	a.globalOpen.Set(false)
	a.clearMultiSelection()
	a.selectedAccount.Set(slotID)
	a.selected.Set(cipherID)
}

// backToWatchtower returns from an item detail to its check, keeping the
// selected check.
func (a *app) backToWatchtower() {
	a.wtReturnCipher.Set("")
	a.selected.Set("")
	a.wtActive.Set(true)
}

// watchtowerReturnIfNeeded puts the report back when the cipher the user
// was inspecting from the Watchtower disappears (deleted or trashed).
func (a *app) watchtowerReturnIfNeeded(cipherID string) {
	if a.wtReturnCipher != nil && a.wtReturnCipher.Peek() == cipherID {
		a.wtReturnCipher.Set("")
		a.wtActive.Set(true)
	}
}

// leaveWatchtower closes the Watchtower panes when another view takes the
// middle or right column (a folder, filter, account or search result).
func (a *app) leaveWatchtower() {
	if a.wtActive != nil && a.wtActive.Peek() {
		a.wtActive.Set(false)
	}
	if a.wtReturnCipher != nil && a.wtReturnCipher.Peek() != "" {
		a.wtReturnCipher.Set("")
	}
}

// resetWatchtower drops the selection, panes and item return state. Locking,
// signing out and switching accounts call it; the report memo empties itself
// as the vaults lock or change.
func (a *app) resetWatchtower() {
	a.wtActive.Set(false)
	a.wtSelected.Set("")
	a.wtAccount.Set("")
	a.wtReturnCipher.Set("")
}

// clearWatchtowerSession cancels any pending or in-flight scan, drops the
// in-memory breach cache and resets the report panes. Locking and signing
// out call it; machine preferences such as HIBPEnabled are preserved.
func (a *app) clearWatchtowerSession() {
	a.cancelWatchtowerScan()
	if a.hibp != nil {
		a.hibp.Clear()
	}
	if a.wtScores != nil {
		a.wtScores.Clear()
	}
	if a.wtHIBPRev != nil {
		a.wtHIBPRev.Update(func(n int) int { return n + 1 })
	}
	if a.wtScanTick != nil {
		a.wtScanTick.Update(func(n int) int { return n + 1 })
	}
	if a.hibpDialogMain != nil {
		a.hibpDialogMain.Set(hibpDialogClosed)
	}
	if a.hibpDialogPrefs != nil {
		a.hibpDialogPrefs.Set(hibpDialogClosed)
	}
	a.resetWatchtower()
	a.bumpQuickSecurity()
}

// cancelWatchtowerScan cancels the debounce timer and any in-flight request.
func (a *app) cancelWatchtowerScan() {
	if a.wtScanTimer != nil {
		a.wtScanTimer()
		a.wtScanTimer = nil
	}
	a.cancelWatchtowerRequest()
}

func (a *app) cancelWatchtowerRequest() {
	if a.wtScanCancel != nil {
		a.wtScanCancel()
		a.wtScanCancel = nil
	}
	a.wtScanGen++
	if a.wtScanning != nil {
		a.wtScanning.Set(false)
	}
}

// scheduleWatchtowerScan runs runWatchtowerScan after delay, replacing any
// pending debounce so a burst of vault changes scans once.
func (a *app) scheduleWatchtowerScan(delay time.Duration, force bool) {
	if a.wtScanTimer != nil {
		a.wtScanTimer()
		a.wtScanTimer = nil
	}
	if delay <= 0 {
		a.runWatchtowerScan(force)
		return
	}
	a.wtScanTimer = a.after(delay, func() {
		a.wtScanTimer = nil
		a.runWatchtowerScan(force)
	})
}

type wtVaultView struct {
	SlotID string
	Vault  vault.Vault
}

// wtUnlockedVaultsPeek returns the unlocked vaults the window is currently
// showing, without tracking signals.
func (a *app) wtUnlockedVaultsPeek() []wtVaultView {
	if len(a.slots) == 0 {
		if a.locked.Peek() {
			return nil
		}
		return []wtVaultView{{Vault: a.vault.Peek()}}
	}
	if a.isMergedViewPeek() {
		var out []wtVaultView
		for _, sl := range a.slots {
			if sl.Locked.Peek() {
				continue
			}
			out = append(out, wtVaultView{SlotID: sl.ID, Vault: a.slotVaultPeek(sl)})
		}
		return out
	}
	sl := a.activeSlot()
	if sl == nil || sl.Locked.Peek() {
		return nil
	}
	return []wtVaultView{{SlotID: sl.ID, Vault: a.slotVaultPeek(sl)}}
}

// wtUniquePrefixes collects the unique five-character SHA-1 prefixes of
// every eligible password in the visible unlocked vaults. Only these
// prefixes may leave the device.
func (a *app) wtUniquePrefixes() []string {
	seen := make(map[string]bool)
	var out []string
	for _, vv := range a.wtUnlockedVaultsPeek() {
		for _, c := range vv.Vault.Ciphers {
			if !watchtowerLoginEligible(c) {
				continue
			}
			prefix, _ := security.HIBPParts(c.Login.Password)
			if prefix == "" || seen[prefix] {
				continue
			}
			seen[prefix] = true
			out = append(out, prefix)
		}
	}
	return out
}

// runWatchtowerScan recomputes the local report and, when HIBP is enabled,
// refreshes missing prefixes (or all prefixes when force is true) in the
// background. It may run on the UI thread only.
func (a *app) runWatchtowerScan(force bool) {
	if a.wtScanTimer != nil {
		a.wtScanTimer()
		a.wtScanTimer = nil
	}
	if a.wtScanTick != nil {
		a.wtScanTick.Update(func(n int) int { return n + 1 })
	}
	a.cancelWatchtowerRequest()
	if !a.prefHIBPEnabled.Peek() || a.hibp == nil {
		a.bumpQuickSecurity()
		return
	}
	prefixes := a.wtUniquePrefixes()
	if !force {
		filtered := prefixes[:0]
		for _, p := range prefixes {
			if a.hibp.NeedsRefresh(p) {
				filtered = append(filtered, p)
			}
		}
		prefixes = filtered
	}
	if len(prefixes) == 0 {
		if a.wtHIBPRev != nil {
			a.wtHIBPRev.Update(func(n int) int { return n + 1 })
		}
		a.bumpQuickSecurity()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.wtScanCancel = cancel
	a.wtScanGen++
	gen := a.wtScanGen
	a.wtScanning.Set(true)
	a.bumpQuickSecurity()
	go func() {
		_ = a.hibp.RefreshPrefixes(ctx, prefixes, force)
		a.post(func() {
			if gen != a.wtScanGen || ctx.Err() != nil {
				return
			}
			a.wtScanning.Set(false)
			a.wtScanCancel = nil
			if a.wtHIBPRev != nil {
				a.wtHIBPRev.Update(func(n int) int { return n + 1 })
			}
			if a.wtScanTick != nil {
				a.wtScanTick.Update(func(n int) int { return n + 1 })
			}
			a.bumpQuickSecurity()
		})
	}()
}

// ensureWatchtowerFresh runs an immediate scan when the report is empty,
// older than five minutes, or missing a fresh breach response for a
// visible password.
func (a *app) ensureWatchtowerFresh() {
	reps := a.wtReports.Peek()
	needs := len(reps) == 0
	if !needs {
		oldest := reps[0].Report.CheckedAt
		for _, r := range reps[1:] {
			if r.Report.CheckedAt.Before(oldest) {
				oldest = r.Report.CheckedAt
			}
		}
		if oldest.IsZero() || time.Since(oldest) > wtReportFreshFor {
			needs = true
		}
	}
	if !needs && a.prefHIBPEnabled.Peek() && a.hibp != nil {
		needs = slices.ContainsFunc(a.wtUniquePrefixes(), a.hibp.NeedsRefresh)
	}
	if needs && !a.wtScanning.Peek() {
		a.runWatchtowerScan(false)
	}
}

// quickAccessOpened starts a background pass when Quick Access is shown
// before any cached summary exists, without blocking the search field.
func (a *app) quickAccessOpened() {
	if a.locked.Peek() || !a.prefs.showQuickAccessSecurity() {
		return
	}
	if len(a.wtReports.Peek()) == 0 {
		a.scheduleWatchtowerScan(0, false)
		return
	}
	if a.prefHIBPEnabled.Peek() && a.hibp != nil && !a.wtScanning.Peek() {
		if slices.ContainsFunc(a.wtUniquePrefixes(), a.hibp.NeedsRefresh) {
			a.scheduleWatchtowerScan(0, false)
			return
		}
	}
}

// wtVaultSig fingerprints the visible vault state so the view can schedule
// a debounced rescan when ciphers or unlock state change.
type wtVaultSig [32]byte

func (a *app) watchtowerVaultSignature() wtVaultSig {
	h := sha256.New()
	locked := a.locked.Get()
	merged := a.isMergedView()
	fmt.Fprintf(h, "l:%v|m:%v", locked, merged)
	if len(a.slots) == 0 {
		fmt.Fprint(h, "|s:")
		hashWatchtowerVault(h, a.vault.Get())
	} else if merged {
		for _, sl := range a.slots {
			fmt.Fprintf(h, "|m:%s:%v:", sl.ID, sl.Locked.Get())
			if !sl.Locked.Get() {
				hashWatchtowerVault(h, a.slotVaultTracked(sl))
			}
		}
	} else if sl := a.activeSlotTracked(); sl != nil {
		fmt.Fprintf(h, "|a:%s:%v:", sl.ID, sl.Locked.Get())
		if !sl.Locked.Get() {
			hashWatchtowerVault(h, a.slotVaultTracked(sl))
		}
	}
	var out wtVaultSig
	copy(out[:], h.Sum(nil))
	return out
}

func hashWatchtowerVault(h hash.Hash, v vault.Vault) {
	fmt.Fprintf(h, "%d|", len(v.Ciphers))
	if v.Security.TwoFactorEnabled != nil {
		fmt.Fprintf(h, "tf:%v", *v.Security.TwoFactorEnabled)
	} else {
		fmt.Fprint(h, "tf:nil")
	}
	fmt.Fprintf(h, "@%d;", v.Security.SyncedAt.UnixNano())
	for _, c := range v.Ciphers {
		if !watchtowerLoginEligible(c) {
			fmt.Fprintf(h, "-%s|%d|%v|%v|%v;", c.ID, c.Type, c.DeletedAt != nil, c.ArchivedAt != nil, c.ReadOnly())
			continue
		}
		fmt.Fprintf(h, "+%s|%d|%d|%s;", c.ID, c.UpdatedAt.UnixNano(), c.Type, c.Login.Password)
	}
}

func (a *app) bumpQuickSecurity() {
	if a.quickSecurityRev != nil {
		a.quickSecurityRev.Update(func(n int) int { return n + 1 })
	}
}

// quickSecuritySummary is the Quick Access shield state: the pending check
// count (1–4) and a state key. It reads the active account's report so
// merged views never add accounts together.
func (a *app) quickSecuritySummary() (int, string) {
	if !a.prefs.showQuickAccessSecurity() {
		return 0, launcher.SecurityHidden
	}
	reps := a.wtReports.Peek()
	if len(reps) == 0 {
		return 0, launcher.SecurityEmpty
	}
	rep := reps[0]
	if sl := a.activeSlot(); sl != nil {
		for _, r := range reps {
			if r.SlotID == sl.ID {
				rep = r
				break
			}
		}
	}
	if rep.Report.Empty() {
		if a.wtScanning.Peek() {
			return 0, launcher.SecurityChecking
		}
		return 0, launcher.SecurityEmpty
	}
	if n := rep.Report.PendingCount(); n > 0 {
		return n, launcher.SecurityFinding
	}
	if rep.Report.AllPassed() {
		return 0, launcher.SecurityPassed
	}
	if a.wtScanning.Peek() {
		return 0, launcher.SecurityChecking
	}
	return 0, launcher.SecurityNeutral
}

// quickSecurityHint is the compact safety line for an item's Quick Access
// detail page. An item with no finding has no strip.
func (a *app) quickSecurityHint(cipherID string) (text, tone string) {
	if !a.prefs.showQuickAccessSecurity() {
		return "", ""
	}
	f, rep, ok := a.wtFindingForPeek(cipherID)
	if !ok {
		return "", ""
	}
	parts := make([]string, 0, 3)
	if f.Weak {
		parts = append(parts, locales.WatchtowerHintWeak(f.WeakScore))
	}
	if f.ReuseGroupSize > 1 {
		parts = append(parts, locales.WatchtowerHintReuse(f.ReuseGroupSize-1))
	}
	breached := rep.BreachEnabled && f.BreachCount > 0
	if breached {
		parts = append(parts, locales.WatchtowerHintBreach(f.BreachCount))
	}
	if len(parts) == 0 {
		return "", ""
	}
	tone = "warning"
	if breached {
		tone = "danger"
	}
	return strings.Join(parts, " · "), tone
}

// openWatchtowerFromQuick brings the main window forward on the report.
func (a *app) openWatchtowerFromQuick() {
	a.show()
	a.openWatchtower()
}

// openWatchtowerCipherFromQuick opens the matching item in the main window
// with the Watchtower as its return path.
func (a *app) openWatchtowerCipherFromQuick(cipherID string) {
	sl := a.slotForCipher(cipherID)
	a.show()
	if sl == nil {
		a.openWatchtower()
		return
	}
	if !a.isMergedViewPeek() && a.activeSlot() != sl {
		a.switchAccount(sl.ID)
	}
	if a.wtVaultPeek(sl.ID).ByID(cipherID).ID == "" {
		a.openWatchtower()
		return
	}
	a.openWatchtowerCipher(sl.ID, cipherID)
	if f, _, ok := a.wtFindingForPeek(cipherID); ok {
		switch {
		case f.Weak:
			a.wtSelected.Set(security.CheckWeak)
		case f.ReuseGroupSize > 1:
			a.wtSelected.Set(security.CheckReuse)
		case f.BreachCount > 0:
			a.wtSelected.Set(security.CheckBreach)
		}
	}
}

// selectedWTReport returns the report the detail pane is showing, preferring
// the account chosen in the merged view.
func (a *app) selectedWTReport() (wtAccountReport, bool) {
	reps := a.wtReports.Get()
	if len(reps) == 0 {
		return wtAccountReport{}, false
	}
	acc := a.wtAccount.Get()
	for _, r := range reps {
		if r.SlotID == acc {
			return r, true
		}
	}
	return reps[0], true
}

func (a *app) selectedWTReportPeek() (wtAccountReport, bool) {
	reps := a.wtReports.Peek()
	if len(reps) == 0 {
		return wtAccountReport{}, false
	}
	acc := a.wtAccount.Peek()
	for _, r := range reps {
		if r.SlotID == acc {
			return r, true
		}
	}
	return reps[0], true
}

// wtDetailKey changes whenever the shown report or selected check changes,
// so the detail body is rebuilt from the current snapshot.
func (a *app) wtDetailKey() string {
	rep, ok := a.selectedWTReport()
	if !ok {
		return "none"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%d|%d|%d|%d|%d|%d|%v|%v|%v|%d|%d|%v|%s",
		rep.SlotID, string(a.wtSelected.Get()), rep.Report.CheckedAt.UnixNano(),
		rep.Report.WeakThreshold, rep.Report.ItemCount, rep.Report.PendingCount(),
		rep.Report.ReuseGroupCount(), rep.Report.TwoFactor, rep.Report.BreachEnabled,
		rep.Report.BreachUnavailable, rep.Report.BreachFailed,
		rep.Report.BreachUnchecked,
		rep.Report.BreachCheckedAt.UnixNano(), a.wtScanning.Get(),
		wtBreachCountsKey(rep.Report))
	return b.String()
}

// wtReportsKey changes whenever any report changes, so the middle pane
// re-renders its rows from fresh snapshots.
func (a *app) wtReportsKey() string {
	var b strings.Builder
	fmt.Fprintf(&b, "scan:%v;", a.wtScanning.Get())
	for _, r := range a.wtReports.Get() {
		fmt.Fprintf(&b, "%s|%d|%d|%d|%d|%d|%d|%d|%v|%v|%v|%d|%d|%s;",
			r.SlotID, r.Report.CheckedAt.UnixNano(), r.Report.WeakThreshold,
			r.Report.ItemCount, r.Report.WeakCount(), r.Report.ReuseGroupCount(),
			r.Report.TwoFactor, r.Report.BreachCount(), r.Report.BreachEnabled,
			r.Report.BreachUnavailable, r.Report.BreachFailed,
			r.Report.BreachUnchecked,
			r.Report.BreachCheckedAt.UnixNano(), wtBreachCountsKey(r.Report))
	}
	return b.String()
}

func wtBreachCountsKey(r security.Report) string {
	var b strings.Builder
	for _, br := range r.Breach {
		fmt.Fprintf(&b, "%s:%d;", br.CipherID, br.Count)
	}
	return b.String()
}

// wtPendingCount is the number of checks with a finding for the badge. The
// merged view keeps accounts apart and shows none of them as one total.
func (a *app) wtPendingCount() int {
	if a.isMergedView() {
		return 0
	}
	reps := a.wtReports.Get()
	if len(reps) == 0 {
		return 0
	}
	if reps[0].Report.Empty() {
		return 0
	}
	return reps[0].Report.PendingCount()
}

// wtFindingFor looks for what the watchtower found for one cipher across
// the visible accounts (tracked).
func (a *app) wtFindingFor(cipherID string) (security.ItemFinding, security.Report, bool) {
	for _, r := range a.wtReports.Get() {
		if f, ok := r.Report.Finding(cipherID); ok {
			return f, r.Report, true
		}
	}
	return security.ItemFinding{}, security.Report{}, false
}

func (a *app) wtFindingForPeek(cipherID string) (security.ItemFinding, security.Report, bool) {
	for _, r := range a.wtReports.Peek() {
		if f, ok := r.Report.Finding(cipherID); ok {
			return f, r.Report, true
		}
	}
	return security.ItemFinding{}, security.Report{}, false
}

// wtVaultPeek returns the vault that belongs to a report without tracking:
// the account slot's own vault, or the seeded local vault in slotless tests.
func (a *app) wtVaultPeek(slotID string) vault.Vault {
	if sl := a.slotByID(slotID); sl != nil {
		return a.slotVaultPeek(sl)
	}
	return a.vault.Peek()
}

// wtWebVaultBase is the web vault origin for the account whose 2FA status is
// shown, so "Turn on in web vault" opens the right server.
func (a *app) wtWebVaultBase(slotID string) string {
	return strings.TrimRight(a.sendWebVaultBaseForSlot(a.slotByID(slotID)), "/")
}

func (a *app) openWatchtowerWebVault(slotID string) {
	if base := a.wtWebVaultBase(slotID); base != "" {
		openURL(base)
	}
}

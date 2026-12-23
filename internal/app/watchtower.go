package app

import (
	"fmt"
	"reflect"
	"strings"

	"vanguard/internal/security"
	"vanguard/internal/vault"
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
	a.wtScanTick.Get()
	if len(a.slots) == 0 {
		if a.locked.Get() {
			return nil
		}
		return []wtAccountReport{{Report: analyzeVault(a.vault.Get(), threshold)}}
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
				Report: analyzeVault(a.slotVaultTracked(sl), threshold),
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
		Report: analyzeVault(a.slotVaultTracked(sl), threshold),
	}}
}

// analyzeVault collects active login items that hold a password (trashed
// items, other types and unsupported read-only items stay out) and runs the
// local checks. The report keeps only item IDs, scores and counts.
func analyzeVault(v vault.Vault, threshold int) security.Report {
	items := make([]security.Item, 0, len(v.Ciphers))
	for _, c := range v.Ciphers {
		if c.Type != vault.TypeLogin || c.DeletedAt != nil || c.ReadOnly() || c.Login == nil || c.Login.Password == "" {
			continue
		}
		items = append(items, security.Item{
			ID:       c.ID,
			Name:     c.Name,
			Username: c.Login.Username,
			Password: c.Login.Password,
			Vault:    v.OrganizationName(c.OrganizationID),
		})
	}
	return security.Analyze(security.Options{
		Items:              items,
		WeakThreshold:      threshold,
		TwoFactor:          security.TwoFactorFrom(v.Security.TwoFactorEnabled),
		TwoFactorCheckedAt: v.Security.SyncedAt,
	})
}

// openWatchtower switches the middle and right panes to the security
// report and one check's detail.
func (a *app) openWatchtower() {
	a.clearMultiSelection()
	a.selected.Set("")
	a.wtReturnCipher.Set("")
	a.wtActive.Set(true)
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

// rescanWatchtower asks for a fresh local run; the report memo recomputes
// its timestamp and findings. No network request is made.
func (a *app) rescanWatchtower() {
	a.wtScanTick.Update(func(n int) int { return n + 1 })
}

// openWatchtowerCipher opens one login item from a check's list and leaves a
// way back to the check it came from.
func (a *app) openWatchtowerCipher(slotID, cipherID string) {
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
	fmt.Fprintf(&b, "%s|%s|%d|%d|%d|%d|%d|%d|%v",
		rep.SlotID, string(a.wtSelected.Get()), rep.Report.CheckedAt.UnixNano(),
		rep.Report.WeakThreshold, rep.Report.ItemCount, rep.Report.PendingCount(),
		rep.Report.ReuseGroupCount(), rep.Report.TwoFactor, rep.Report.BreachEnabled)
	return b.String()
}

// wtReportsKey changes whenever any report changes, so the middle pane
// re-renders its rows from fresh snapshots.
func (a *app) wtReportsKey() string {
	var b strings.Builder
	for _, r := range a.wtReports.Get() {
		fmt.Fprintf(&b, "%s|%d|%d|%d|%d|%d|%d|%d|%v;",
			r.SlotID, r.Report.CheckedAt.UnixNano(), r.Report.WeakThreshold,
			r.Report.ItemCount, r.Report.WeakCount(), r.Report.ReuseGroupCount(),
			r.Report.TwoFactor, r.Report.BreachCount(), r.Report.BreachEnabled)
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
	if sl := a.slotByID(slotID); sl != nil {
		if sl.Session != nil {
			if base := sl.Session.WebVaultURL(); base != "" {
				return base
			}
		}
		if sl.Account.Server != "" {
			return strings.TrimRight(sl.Account.Server, "/")
		}
	}
	return a.sendWebVaultBase()
}

func (a *app) openWatchtowerWebVault(slotID string) {
	if base := a.wtWebVaultBase(slotID); base != "" {
		openURL(base)
	}
}

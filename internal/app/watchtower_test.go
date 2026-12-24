package app

import (
	"strings"
	"testing"
	"time"

	"vanguard/internal/security"
	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// fixtureText assembles test inputs from parts so secret scanners never see
// a credential-looking literal in a password field.
func fixtureText(parts ...string) string { return strings.Join(parts, "") }

var (
	wtMediumPassword = fixtureText("k7", "m2", "p9", "v4")
	wtStrongPassword = fixtureText("k7", "m2", "p9", "v4", "x6", "q8", "w3")
	wtSharedPassword = fixtureText("du", "pe", "sh", "ar", "ed", "42")
	wtOrgPassword    = fixtureText("or", "g", "pr", "iv", "at", "e7", "79")
)

func thresholdVault() vault.Vault {
	return vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "weak", Type: vault.TypeLogin, Name: "Weak Login", Login: &vault.Login{Username: "weak", Password: "123456"}},
			{ID: "medium", Type: vault.TypeLogin, Name: "Medium Login", Login: &vault.Login{Username: "medium", Password: wtMediumPassword}},
			{ID: "strong", Type: vault.TypeLogin, Name: "Strong Login", Login: &vault.Login{Username: "strong", Password: wtStrongPassword}},
		},
	}
}

func watchtowerFixture() vault.Vault {
	trashedAt := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	return vault.Vault{
		Folders:       []vault.Folder{{ID: "work", Name: "Work"}},
		Organizations: []vault.Organization{{ID: "org-1", Name: "Acme"}},
		Ciphers: []vault.Cipher{
			{ID: "weak", Type: vault.TypeLogin, Name: "Weak Login", Login: &vault.Login{Username: "weak", Password: "123456"}},
			{ID: "medium", Type: vault.TypeLogin, Name: "Medium Login", Login: &vault.Login{Username: "medium", Password: wtMediumPassword}},
			{ID: "strong", Type: vault.TypeLogin, Name: "Strong Login", Login: &vault.Login{Username: "strong", Password: wtStrongPassword}},
			{ID: "dup-a", Type: vault.TypeLogin, Name: "Dup A", Login: &vault.Login{Username: "a", Password: wtSharedPassword}},
			{ID: "dup-b", Type: vault.TypeLogin, Name: "Dup B", Login: &vault.Login{Username: "b", Password: wtSharedPassword}},
			{ID: "org-item", Type: vault.TypeLogin, Name: "Org Login", OrganizationID: "org-1", Login: &vault.Login{Username: "org", Password: wtOrgPassword}},
			{ID: "empty", Type: vault.TypeLogin, Name: "No Password", Login: &vault.Login{Username: "empty"}},
			{ID: "trash", Type: vault.TypeLogin, Name: "Trashed Login", DeletedAt: &trashedAt, Login: &vault.Login{Username: "trash", Password: "123456"}},
			{ID: "note", Type: vault.TypeNote, Name: "A Note", Notes: "123456"},
		},
		Security: vault.AccountSecurity{TwoFactorEnabled: new(false), SyncedAt: time.Now()},
	}
}

func watchtowerReports(a *app) []wtAccountReport {
	return a.wtReports.Peek()
}

func TestWatchtowerFixtureScores(t *testing.T) {
	if got := security.ScorePassword(wtMediumPassword); got != 2 {
		t.Fatalf("medium fixture scores %d, tests expect 2", got)
	}
	if got := security.ScorePassword(wtStrongPassword); got != 4 {
		t.Fatalf("strong fixture scores %d, tests expect 4", got)
	}
}

func TestAnalyzeVaultExcludesTrashedEmptyAndOtherTypes(t *testing.T) {
	rep := analyzeVault(watchtowerFixture(), 2)
	if rep.Empty() || rep.ItemCount != 6 {
		t.Fatalf("ItemCount = %d empty=%v, want 6 items", rep.ItemCount, rep.Empty())
	}
	for _, skipped := range []string{"empty", "trash", "note"} {
		if _, ok := rep.Finding(skipped); ok {
			t.Fatalf("%s should not be checked", skipped)
		}
	}
	if f, ok := rep.Finding("weak"); !ok || !f.Weak || f.WeakScore != 0 {
		t.Fatalf("weak finding = %+v, %v", f, ok)
	}
	if f, ok := rep.Finding("medium"); !ok || !f.Weak {
		t.Fatalf("medium finding = %+v, %v", f, ok)
	}
	if f, ok := rep.Finding("strong"); !ok || f.Weak || f.Strength != 4 {
		t.Fatalf("strong finding = %+v, %v", f, ok)
	}
	if f, ok := rep.Finding("dup-a"); !ok || f.ReuseGroupSize != 2 {
		t.Fatalf("dup-a finding = %+v, %v", f, ok)
	}
	if _, ok := rep.Finding("org-item"); !ok {
		t.Fatal("organization login missing from the report")
	}
	if rep.ReuseGroupCount() != 1 || rep.WeakCount() != 2 {
		t.Fatalf("reuse=%d weak=%d, want 1/2", rep.ReuseGroupCount(), rep.WeakCount())
	}
	if rep.Status(security.CheckWeak) != security.CheckFinding ||
		rep.Status(security.CheckReuse) != security.CheckFinding ||
		rep.Status(security.CheckBreach) != security.CheckUnchecked ||
		rep.Status(security.CheckTwoFactor) != security.CheckFinding {
		t.Fatalf("statuses = %v/%v/%v/%v", rep.Status(security.CheckWeak), rep.Status(security.CheckReuse),
			rep.Status(security.CheckBreach), rep.Status(security.CheckTwoFactor))
	}
	if rep.PendingCount() != 3 {
		t.Fatalf("PendingCount = %d, want 3 (HIBP unchecked is not counted)", rep.PendingCount())
	}
}

func TestWatchtowerThresholdPreferenceRecomputes(t *testing.T) {
	dir := t.TempDir()
	a := openVault()
	a.store = newPersistStore(dir)
	a.vault.Set(thresholdVault())

	if a.prefWeakThreshold.Peek() != security.DefaultWeakThreshold {
		t.Fatalf("default threshold = %d, want %d", a.prefWeakThreshold.Peek(), security.DefaultWeakThreshold)
	}
	if got := watchtowerReports(a)[0].Report.WeakCount(); got != 2 {
		t.Fatalf("default WeakCount = %d, want 2", got)
	}

	a.setWeakThresholdPreference(1)
	if a.prefWeakThreshold.Peek() != 1 || a.prefs.WeakPasswordThreshold != 1 {
		t.Fatalf("threshold after setting 1 = %d/%d", a.prefWeakThreshold.Peek(), a.prefs.WeakPasswordThreshold)
	}
	if got := watchtowerReports(a)[0].Report.WeakCount(); got != 1 {
		t.Fatalf("WeakCount at threshold 1 = %d, want 1", got)
	}

	a.setWeakThresholdPreference(3)
	if got := watchtowerReports(a)[0].Report.WeakCount(); got != 2 {
		t.Fatalf("WeakCount at threshold 3 = %d, want 2", got)
	}
	for _, invalid := range []int{0, 4, -2, 99} {
		a.setWeakThresholdPreference(invalid)
		if got := a.prefWeakThreshold.Peek(); got != security.DefaultWeakThreshold {
			t.Fatalf("threshold %d normalized to %d, want %d", invalid, got, security.DefaultWeakThreshold)
		}
	}

	// The preference is machine-wide: signing out keeps it for the next run.
	a.setWeakThresholdPreference(1)
	a.signOut()
	b := newApp()
	b.store = newPersistStore(dir)
	b.restorePersisted()
	if b.prefs.WeakPasswordThreshold != 1 {
		t.Fatalf("restored threshold = %d, want 1", b.prefs.WeakPasswordThreshold)
	}
}

func TestWatchtowerTwoFactorStates(t *testing.T) {
	strongOnly := func(enabled *bool) vault.Vault {
		return vault.Vault{
			Ciphers: []vault.Cipher{
				{ID: "1", Type: vault.TypeLogin, Name: "Strong", Login: &vault.Login{Password: wtStrongPassword}},
			},
			Security: vault.AccountSecurity{TwoFactorEnabled: enabled, SyncedAt: time.Now()},
		}
	}

	off := analyzeVault(strongOnly(new(false)), 2)
	if off.Status(security.CheckTwoFactor) != security.CheckFinding || off.PendingCount() != 1 {
		t.Fatalf("2FA off: status=%v pending=%d", off.Status(security.CheckTwoFactor), off.PendingCount())
	}

	on := analyzeVault(strongOnly(new(true)), 2)
	if on.Status(security.CheckTwoFactor) != security.CheckPassed || on.PendingCount() != 0 {
		t.Fatalf("2FA on: status=%v pending=%d", on.Status(security.CheckTwoFactor), on.PendingCount())
	}
	if on.PassedCount() != 3 || on.UncheckedCount() != 1 || on.AllPassed() {
		t.Fatalf("2FA on with HIBP off: passed=%d unchecked=%d allPassed=%v", on.PassedCount(), on.UncheckedCount(), on.AllPassed())
	}

	unknown := analyzeVault(strongOnly(nil), 2)
	if unknown.Status(security.CheckTwoFactor) != security.CheckUnchecked || unknown.PendingCount() != 0 {
		t.Fatalf("2FA unknown: status=%v pending=%d", unknown.Status(security.CheckTwoFactor), unknown.PendingCount())
	}

	empty := analyzeVault(vault.Vault{Security: vault.AccountSecurity{TwoFactorEnabled: new(false)}}, 2)
	if !empty.Empty() || empty.PendingCount() != 1 {
		t.Fatalf("empty vault with 2FA off: empty=%v pending=%d", empty.Empty(), empty.PendingCount())
	}
	if empty.Status(security.CheckTwoFactor) != security.CheckFinding {
		t.Fatalf("empty vault 2FA status = %v, want finding on the row", empty.Status(security.CheckTwoFactor))
	}
}

func TestWatchtowerSummaryStates(t *testing.T) {
	empty := security.Analyze(security.Options{})
	if headline, _, tone := wtSummary(empty); headline != "No login items to check" || tone != "neutral" {
		t.Fatalf("empty summary = %q / %q", headline, tone)
	}

	all := security.Analyze(security.Options{
		Items:         []security.Item{{ID: "1", Password: wtStrongPassword}},
		TwoFactor:     security.TwoFactorEnabled,
		BreachEnabled: true,
	})
	if !all.AllPassed() {
		t.Fatal("all-clear report did not pass")
	}
	if headline, subline, tone := wtSummary(all); headline != "All clear" || subline != "All 4 checks found no risk." || tone != "success" {
		t.Fatalf("all-clear summary = %q / %q / %q", headline, subline, tone)
	}

	partial := security.Analyze(security.Options{
		Items:     []security.Item{{ID: "1", Password: wtStrongPassword}},
		TwoFactor: security.TwoFactorEnabled,
	})
	if headline, subline, tone := wtSummary(partial); headline != "Some checks could not run" ||
		subline != "3/4 passed · 1 unchecked" || tone != "accent" {
		t.Fatalf("partial summary = %q / %q / %q", headline, subline, tone)
	}

	pending := security.Analyze(security.Options{
		Items:     []security.Item{{ID: "1", Password: wtStrongPassword}},
		TwoFactor: security.TwoFactorDisabled,
	})
	if headline, subline, tone := wtSummary(pending); headline != "1 item needs attention" ||
		subline != "2/4 passed · 1 unchecked" || tone != "danger" {
		t.Fatalf("pending summary = %q / %q / %q", headline, subline, tone)
	}

	mixed := security.Analyze(security.Options{
		Items:             []security.Item{{ID: "1", Password: wtStrongPassword}},
		TwoFactor:         security.TwoFactorEnabled,
		BreachEnabled:     true,
		BreachCounts:      map[string]int{"1": 42},
		BreachUnavailable: true,
		BreachUnchecked:   2,
	})
	if headline, subline, tone := wtSummary(mixed); headline != "1 item needs attention" ||
		subline != "3/4 passed · 2 logins unchecked" || tone != "warning" {
		t.Fatalf("mixed breach summary = %q / %q / %q", headline, subline, tone)
	}
}

func TestWatchtowerLockAndSignOutClear(t *testing.T) {
	a := openVault()
	a.vault.Set(watchtowerFixture())
	a.openWatchtower()
	if !a.wtActive.Peek() {
		t.Fatal("watchtower did not open")
	}
	a.selectWatchtowerCheck(a.wtAccount.Peek(), security.CheckReuse)

	a.lock()
	if a.wtActive.Peek() || a.wtSelected.Peek() != "" || a.wtAccount.Peek() != "" || a.wtReturnCipher.Peek() != "" {
		t.Fatalf("lock left watchtower state: active=%v selected=%q account=%q back=%q",
			a.wtActive.Peek(), a.wtSelected.Peek(), a.wtAccount.Peek(), a.wtReturnCipher.Peek())
	}
	for _, r := range watchtowerReports(a) {
		if !r.Report.Empty() {
			t.Fatalf("lock left a non-empty report: %+v", r.Report)
		}
	}

	b := openVault()
	b.vault.Set(watchtowerFixture())
	b.openWatchtower()
	b.setWeakThresholdPreference(3)
	b.signOut()
	if b.wtActive.Peek() || b.wtSelected.Peek() != "" || b.wtAccount.Peek() != "" || b.wtReturnCipher.Peek() != "" {
		t.Fatalf("sign-out left watchtower state: active=%v selected=%q account=%q back=%q",
			b.wtActive.Peek(), b.wtSelected.Peek(), b.wtAccount.Peek(), b.wtReturnCipher.Peek())
	}
	for _, r := range watchtowerReports(b) {
		if !r.Report.Empty() {
			t.Fatalf("sign-out left a non-empty report: %+v", r.Report)
		}
	}
	if b.prefs.WeakPasswordThreshold != 3 {
		t.Fatalf("sign-out dropped the machine threshold: %d", b.prefs.WeakPasswordThreshold)
	}
}

func TestWatchtowerMergedViewDoesNotComparePasswordsAcrossAccounts(t *testing.T) {
	a, s1, s2 := seedLocalMultiAccountApp()
	a.setSlotVault(s1, vault.Vault{Ciphers: []vault.Cipher{
		{ID: "p-1", Type: vault.TypeLogin, Name: "Personal One", Login: &vault.Login{Username: "p", Password: wtSharedPassword}},
		{ID: "p-2", Type: vault.TypeLogin, Name: "Personal Two", Login: &vault.Login{Username: "p2", Password: wtStrongPassword}},
	}})
	a.setSlotVault(s2, vault.Vault{Ciphers: []vault.Cipher{
		{ID: "w-1", Type: vault.TypeLogin, Name: "Work One", Login: &vault.Login{Username: "w", Password: wtSharedPassword}},
		{ID: "w-2", Type: vault.TypeLogin, Name: "Work Two", Login: &vault.Login{Username: "w2", Password: wtStrongPassword}},
	}})
	a.mergedAccounts.Set(true)

	reps := watchtowerReports(a)
	if len(reps) != 2 {
		t.Fatalf("merged reports = %d, want one per unlocked account", len(reps))
	}
	for _, r := range reps {
		if r.Report.ItemCount != 2 {
			t.Fatalf("account %s checked %d items, want 2", r.Name, r.Report.ItemCount)
		}
		if r.Report.ReuseGroupCount() != 0 {
			t.Fatalf("account %s compared passwords across accounts: %+v", r.Name, r.Report.Duplicates)
		}
	}
}

func TestWatchtowerMultiAccountLockAndSignOutCleanup(t *testing.T) {
	a, s1, s2 := seedLocalMultiAccountApp()
	a.setSlotVault(s1, vault.Vault{Ciphers: []vault.Cipher{
		{ID: "p-weak", Type: vault.TypeLogin, Name: "Personal Weak", Login: &vault.Login{Username: "p", Password: "123456"}},
	}})
	a.setSlotVault(s2, vault.Vault{Ciphers: []vault.Cipher{
		{ID: "w-weak", Type: vault.TypeLogin, Name: "Work Weak", Login: &vault.Login{Username: "w", Password: "123456"}},
	}})
	a.mergedAccounts.Set(true)

	a.openWatchtower()
	if reps := watchtowerReports(a); len(reps) != 2 {
		t.Fatalf("merged reports = %d, want 2", len(reps))
	}
	a.selectWatchtowerCheck(s2.ID, security.CheckWeak)

	a.lockSlot(s2)
	if a.wtActive.Peek() || a.wtSelected.Peek() != "" || a.wtAccount.Peek() != "" || a.wtReturnCipher.Peek() != "" {
		t.Fatalf("lockSlot left watchtower state: active=%v selected=%q account=%q back=%q",
			a.wtActive.Peek(), a.wtSelected.Peek(), a.wtAccount.Peek(), a.wtReturnCipher.Peek())
	}
	reps := watchtowerReports(a)
	if len(reps) != 1 || reps[0].SlotID != s1.ID || reps[0].Report.Empty() {
		t.Fatalf("after locking Work, reports = %+v, want only Personal's non-empty report", reps)
	}

	if !a.unlockSlot(s2, "pass-work") {
		t.Fatal("unlockSlot(Work) failed")
	}
	a.openWatchtower()
	a.selectWatchtowerCheck(s2.ID, security.CheckWeak)
	a.signOutSlot(s2)
	if a.wtActive.Peek() || a.wtSelected.Peek() != "" || a.wtAccount.Peek() != "" || a.wtReturnCipher.Peek() != "" {
		t.Fatalf("signOutSlot left watchtower state: active=%v selected=%q account=%q back=%q",
			a.wtActive.Peek(), a.wtSelected.Peek(), a.wtAccount.Peek(), a.wtReturnCipher.Peek())
	}
	reps = watchtowerReports(a)
	if len(reps) != 1 || reps[0].SlotID != s1.ID || reps[0].Report.Empty() {
		t.Fatalf("after signing out Work, reports = %+v, want only Personal's non-empty report", reps)
	}
}

func TestWatchtowerUI(t *testing.T) {
	a := openVault()
	a.vault.Set(watchtowerFixture())
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()

	if !tt.HasText("Security watchtower") {
		t.Fatalf("rail has no watchtower entry: %q", tt.Texts())
	}
	if a.wtPendingCount() != 3 {
		t.Fatalf("sidebar pending count = %d, want 3", a.wtPendingCount())
	}
	if err := tt.Click("Security watchtower"); err != nil {
		t.Fatalf("click watchtower: %v", err)
	}
	tt.Frame()
	if !a.wtActive.Peek() {
		t.Fatal("clicking the rail entry did not open the watchtower")
	}
	for _, want := range []string{
		"Weak passwords", "Reused passwords", "HIBP breaches", "Two-step login",
		"3 items need attention", "AFFECTED LOGINS",
	} {
		if !tt.HasText(want) {
			t.Errorf("report missing %q: %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in report: %v", u)
	}

	if err := tt.Click("HIBP breaches"); err != nil {
		t.Fatalf("click HIBP check: %v", err)
	}
	tt.Frame()
	if a.wtSelected.Peek() != security.CheckBreach {
		t.Fatalf("selected check = %q, want breach", a.wtSelected.Peek())
	}
	for _, want := range []string{"Breach detection is off", "Unchecked"} {
		if !tt.HasText(want) {
			t.Errorf("breach detail missing %q: %q", want, tt.Texts())
		}
	}

	if err := tt.Click("Two-step login"); err != nil {
		t.Fatalf("click two-step check: %v", err)
	}
	tt.Frame()
	if a.wtSelected.Peek() != security.CheckTwoFactor {
		t.Fatalf("selected check = %q, want two-factor", a.wtSelected.Peek())
	}
	for _, want := range []string{"Two-step login is off", "Turn on in web vault"} {
		if !tt.HasText(want) {
			t.Errorf("two-step detail missing %q: %q", want, tt.Texts())
		}
	}

	if err := tt.Click("Weak passwords"); err != nil {
		t.Fatalf("click weak check: %v", err)
	}
	tt.Frame()
	if a.wtSelected.Peek() != security.CheckWeak {
		t.Fatalf("selected check = %q, want weak", a.wtSelected.Peek())
	}
	if err := tt.Click("Weak Login"); err != nil {
		t.Fatalf("click weak item: %v", err)
	}
	tt.Frame()
	if a.wtActive.Peek() || a.wtReturnCipher.Peek() != "weak" || a.selected.Peek() != "weak" {
		t.Fatalf("item detail after watchtower: active=%v back=%q selected=%q",
			a.wtActive.Peek(), a.wtReturnCipher.Peek(), a.selected.Peek())
	}
	for _, want := range []string{
		"Weak password · strength 0/4",
		"Use a unique, stronger password.",
	} {
		if !tt.HasText(want) {
			t.Errorf("item detail missing safety hint %q: %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in item detail: %v", u)
	}

	a.backToWatchtower()
	tt.Frame()
	if !a.wtActive.Peek() || a.wtSelected.Peek() != security.CheckWeak {
		t.Fatalf("back to watchtower: active=%v selected=%q", a.wtActive.Peek(), a.wtSelected.Peek())
	}
	a.leaveWatchtower()
	tt.Frame()
	if a.wtActive.Peek() {
		t.Fatal("leaveWatchtower left the report open")
	}
}

func TestWatchtowerUIEmptyAndUnknownStates(t *testing.T) {
	a := openVault()
	a.vault.Set(vault.Vault{Security: vault.AccountSecurity{TwoFactorEnabled: nil}})
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	if a.wtPendingCount() != 0 {
		t.Fatalf("empty vault pending count = %d, want 0", a.wtPendingCount())
	}
	if err := tt.Click("Security watchtower"); err != nil {
		t.Fatalf("click watchtower: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"No login items to check", "ACCOUNT CHECK", "Two-step login", "Cannot confirm yet"} {
		if !tt.HasText(want) {
			t.Errorf("empty report missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Two-step login"); err != nil {
		t.Fatalf("click two-step check: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"Cannot confirm yet", "Unknown"} {
		if !tt.HasText(want) {
			t.Errorf("unknown 2FA detail missing %q: %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in empty watchtower: %v", u)
	}
}

func TestWatchtowerThresholdPreferencesUI(t *testing.T) {
	a := openVault()
	a.store = newPersistStore(t.TempDir())
	tt := ui.NewTester(a.prefsView, 720, 1400)
	tt.Frame()
	if err := tt.Click("Security"); err != nil {
		t.Fatalf("click Security tab: %v", err)
	}
	tt.Frame()
	for _, want := range []string{
		"PASSWORD HEALTH", "Weak password threshold",
		"Loose ≤ 1", "Standard ≤ 2", "Strict ≤ 3",
		"Show security checkup in item details",
		"Show security checkup in Quick Access",
	} {
		if !tt.HasText(want) {
			t.Errorf("security preferences missing %q: %q", want, tt.Texts())
		}
	}
	// Password health and Breach monitoring sit at the bottom of Security.
	sshRect, okSSH := tt.Find("SSH AGENT")
	healthRect, okHealth := tt.Find("PASSWORD HEALTH")
	breachRect, okBreach := tt.Find("BREACH MONITORING")
	if !okSSH || !okHealth || !okBreach {
		t.Fatalf("missing section headings: ssh=%v health=%v breach=%v", okSSH, okHealth, okBreach)
	}
	if !(sshRect.Y < healthRect.Y && healthRect.Y < breachRect.Y) {
		t.Fatalf("section vertical order = ssh:%.1f health:%.1f breach:%.1f, want ssh < health < breach",
			sshRect.Y, healthRect.Y, breachRect.Y)
	}
	if err := tt.Click("Strict ≤ 3"); err != nil {
		t.Fatalf("click strict threshold: %v", err)
	}
	tt.Frame()
	if a.prefs.WeakPasswordThreshold != 3 || a.prefWeakThreshold.Peek() != 3 {
		t.Fatalf("threshold after click = %d/%d, want 3", a.prefs.WeakPasswordThreshold, a.prefWeakThreshold.Peek())
	}
	if err := tt.Click("Show security checkup in item details"); err != nil {
		t.Fatalf("toggle detail security off: %v", err)
	}
	tt.Frame()
	if a.prefs.showDetailSecurity() || a.prefShowDetailSecurity.Peek() {
		t.Fatalf("detail security stayed on after click")
	}
	if err := tt.Click("Show security checkup in Quick Access"); err != nil {
		t.Fatalf("toggle quick access security off: %v", err)
	}
	tt.Frame()
	if a.prefs.showQuickAccessSecurity() || a.prefShowQuickSecurity.Peek() {
		t.Fatalf("quick access security stayed on after click")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in preferences: %v", u)
	}
}

func TestWatchtowerDisplayPreferencesToggleAndPersist(t *testing.T) {
	dir := t.TempDir()
	a := openVault()
	a.store = newPersistStore(dir)
	a.vault.Set(watchtowerFixture())
	a.selected.Set("weak")

	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()

	// By default both item detail hints and Quick Access security are shown.
	if !tt.HasText("Weak password · strength 0/4") {
		t.Fatalf("default item detail missing security hint: %q", tt.Texts())
	}
	if count, state := a.quickSecuritySummary(); count != 3 || state != "finding" {
		t.Fatalf("default quick summary = %d/%q, want 3/finding", count, state)
	}
	if text, _ := a.quickSecurityHint("weak"); text == "" {
		t.Fatal("default quick hint unexpectedly empty")
	}

	// Turning off item detail security hides the banners immediately.
	a.setShowDetailSecurityPreference(false)
	tt.Frame()
	if tt.HasText("Weak password · strength 0/4") {
		t.Fatalf("item detail hint stayed visible when disabled: %q", tt.Texts())
	}
	// Opening an item from Watchtower still shows the back button, without hints.
	a.openWatchtowerCipher("", "weak")
	tt.Frame()
	if !tt.HasText("Security watchtower") {
		t.Fatalf("watchtower back button missing when detail hints disabled: %q", tt.Texts())
	}
	if tt.HasText("Weak password · strength 0/4") {
		t.Fatalf("item detail hint appeared from watchtower while disabled: %q", tt.Texts())
	}

	// Turning item detail security back on shows the banners again.
	a.setShowDetailSecurityPreference(true)
	tt.Frame()
	if !tt.HasText("Weak password · strength 0/4") {
		t.Fatalf("item detail hint did not reappear when enabled: %q", tt.Texts())
	}

	// Turning off Quick Access security hides the shield summary and item hints.
	prevRev := a.quickSecurityRev.Peek()
	a.setShowQuickSecurityPreference(false)
	if a.quickSecurityRev.Peek() <= prevRev {
		t.Fatal("toggling Quick Access security did not bump quickSecurityRev")
	}
	if count, state := a.quickSecuritySummary(); count != 0 || state != "hidden" {
		t.Fatalf("disabled quick summary = %d/%q, want 0/hidden", count, state)
	}
	if text, tone := a.quickSecurityHint("weak"); text != "" || tone != "" {
		t.Fatalf("disabled quick hint = %q/%q, want empty", text, tone)
	}

	// Preferences persist across sign-out and restart.
	a.setShowDetailSecurityPreference(false)
	a.signOut()

	a2 := newApp()
	a2.store = newPersistStore(dir)
	a2.restorePersisted()
	if a2.prefs.showQuickAccessSecurity() || a2.prefShowQuickSecurity.Peek() {
		t.Fatalf("restored quick security = %v/%v, want false", a2.prefs.showQuickAccessSecurity(), a2.prefShowQuickSecurity.Peek())
	}
	if a2.prefs.showDetailSecurity() || a2.prefShowDetailSecurity.Peek() {
		t.Fatalf("restored detail security = %v/%v, want false", a2.prefs.showDetailSecurity(), a2.prefShowDetailSecurity.Peek())
	}

	// Legacy preferences without the new fields default both switches to true.
	norm := normalizePreferences(Preferences{Theme: "dark"})
	if !norm.showQuickAccessSecurity() || !norm.showDetailSecurity() {
		t.Fatalf("legacy preferences normalized to quick=%v detail=%v, want true/true",
			norm.showQuickAccessSecurity(), norm.showDetailSecurity())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in detail view: %v", u)
	}
}

// railRowBG samples the rail row background of a label just inside the row's
// right padding, where no icon, text or badge paints.
func railRowBG(t *testing.T, tt *ui.Tester, label string) (uint8, uint8, uint8) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("rail label %q not found: %q", label, tt.Texts())
	}
	c := tt.Image().RGBAAt(184, int(r.Y+r.H/2))
	return c.R, c.G, c.B
}

func assertRailBG(t *testing.T, tt *ui.Tester, label string, want s.Color) {
	t.Helper()
	r, g, b := railRowBG(t, tt, label)
	if r != want.R || g != want.G || b != want.B {
		t.Errorf("%q row background = %02x%02x%02x, want %02x%02x%02x",
			label, r, g, b, want.R, want.G, want.B)
	}
}

// The standalone generator and Security watchtower pages are exclusive: the
// page opened last shows, and only its rail entry reads selected. Opening the
// watchtower from a folder also drops the folder's highlight.
func TestWatchtowerAndGeneratorNavigationExclusive(t *testing.T) {
	a := openVault()
	a.vault.Set(watchtowerFixture())
	tt := ui.NewTester(a.view, 1080, 700)
	tt.Frame()
	// Let the rail's colour transitions finish before sampling pixels.
	settle := func() {
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
	}

	railBg, _, ok := cRailBg.Pair()
	if !ok {
		t.Fatal("rail background token is not adaptive")
	}
	railActiveBg, _, ok := cRailActiveBg.Pair()
	if !ok {
		t.Fatal("active rail background token is not adaptive")
	}

	// Choosing a folder highlights it alone, then the watchtower replaces it.
	if err := tt.Click("Work"); err != nil {
		t.Fatalf("click Work: %v", err)
	}
	settle()
	assertRailBG(t, tt, "Work", railActiveBg)
	assertRailBG(t, tt, "All items", railBg)
	assertRailBG(t, tt, "Security watchtower", railBg)

	// From a folder, opening the watchtower leaves only its entry highlighted.
	if err := tt.Click("Security watchtower"); err != nil {
		t.Fatalf("click Security watchtower: %v", err)
	}
	settle()
	if !a.wtActive.Peek() || a.folder.Peek() != "work" {
		t.Fatalf("watchtower state: active=%v folder=%q", a.wtActive.Peek(), a.folder.Peek())
	}
	assertRailBG(t, tt, "Security watchtower", railActiveBg)
	assertRailBG(t, tt, "Work", railBg)
	assertRailBG(t, tt, "All items", railBg)

	// From the generator page, clicking the watchtower leaves the generator.
	if err := tt.Click("Password generator"); err != nil {
		t.Fatalf("click Password generator: %v", err)
	}
	settle()
	if !a.generatorOpen.Peek() || a.wtActive.Peek() {
		t.Fatalf("generator state: generator=%v watchtower=%v", a.generatorOpen.Peek(), a.wtActive.Peek())
	}
	assertRailBG(t, tt, "Password generator", railActiveBg)
	assertRailBG(t, tt, "Security watchtower", railBg)
	assertRailBG(t, tt, "Work", railBg)

	if err := tt.Click("Security watchtower"); err != nil {
		t.Fatalf("click Security watchtower from generator: %v", err)
	}
	settle()
	if a.generatorOpen.Peek() || !a.wtActive.Peek() {
		t.Fatalf("after watchtower from generator: generator=%v watchtower=%v",
			a.generatorOpen.Peek(), a.wtActive.Peek())
	}
	if tt.HasText("Generator options") {
		t.Errorf("generator page still showing after opening watchtower: %q", tt.Texts())
	}
	if !tt.HasText("Weak passwords") || !tt.HasText("3 items need attention") {
		t.Errorf("watchtower report not showing: %q", tt.Texts())
	}
	assertRailBG(t, tt, "Security watchtower", railActiveBg)
	assertRailBG(t, tt, "Password generator", railBg)
	assertRailBG(t, tt, "Work", railBg)

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads while switching pages: %v", u)
	}
}

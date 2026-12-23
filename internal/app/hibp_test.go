package app

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vanguard/internal/launcher"
	"vanguard/internal/security"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

var (
	hibpLeakedPassword  = fixtureText("p7", "x2", "m9", "q4", "v8", "n3", "k6", "s9")
	hibpCleanPassword   = fixtureText("w5", "r8", "t2", "y7", "u3", "i9", "o4", "g6")
	hibpNewPassword     = fixtureText("h6", "j2", "l9", "z3", "c8", "b5", "d7", "f4")
	hibpChangedPassword = fixtureText("d3", "f8", "g2", "k7", "q5", "v9", "x4", "z6")
)

type hibpCount struct {
	password string
	count    int
}

// hibpBackend is a local stand-in for the HIBP range API: it answers
// prefix requests with the suffixes of known test passwords and counts
// every request by prefix.
type hibpBackend struct {
	mu       sync.Mutex
	counts   map[string]map[string]int
	requests map[string]int
	fail     atomic.Bool
	block    chan struct{}
	started  chan struct{}
}

func newHIBPBackend(t *testing.T, entries ...hibpCount) *hibpBackend {
	t.Helper()
	b := &hibpBackend{
		counts:   make(map[string]map[string]int),
		requests: make(map[string]int),
	}
	for _, e := range entries {
		prefix, suffix := security.HIBPParts(e.password)
		if len(prefix) != 5 {
			t.Fatalf("password fixture has empty prefix")
		}
		if b.counts[prefix] == nil {
			b.counts[prefix] = make(map[string]int)
		}
		b.counts[prefix][suffix] = e.count
	}
	return b
}

func (b *hibpBackend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	prefix := strings.TrimPrefix(r.URL.Path, "/range/")
	if r.Method != http.MethodGet || len(prefix) != 5 || r.URL.RawQuery != "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	b.mu.Lock()
	b.requests[prefix]++
	b.mu.Unlock()
	if b.started != nil {
		select {
		case b.started <- struct{}{}:
		default:
		}
	}
	if b.block != nil {
		select {
		case <-r.Context().Done():
			return
		case <-b.block:
		}
	}
	if r.Context().Err() != nil {
		return
	}
	if b.fail.Load() {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	b.mu.Lock()
	lines := make([]string, 0, len(b.counts[prefix])+1)
	for suffix, n := range b.counts[prefix] {
		if n > 0 {
			lines = append(lines, fmt.Sprintf("%s:%d", suffix, n))
		}
	}
	b.mu.Unlock()
	sort.Strings(lines)
	lines = append(lines, strings.Repeat("0", 35)+":0")
	_, _ = io.WriteString(w, strings.Join(lines, "\r\n"))
}

func (b *hibpBackend) requestsFor(password string) int {
	prefix, _ := security.HIBPParts(password)
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.requests[prefix]
}

func (b *hibpBackend) totalRequests() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, count := range b.requests {
		n += count
	}
	return n
}

// newHIBPApp makes an open vault whose HIBP client points at a local test
// server, so no test ever reaches the real HIBP endpoint.
func newHIBPApp(t *testing.T, b *hibpBackend) *app {
	t.Helper()
	srv := httptest.NewServer(b)
	t.Cleanup(srv.Close)
	a := openVault()
	a.hibp = security.NewHIBPClient(security.HIBPOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
		UserAgent:  "vanguard/test",
	})
	return a
}

// waitScanDone drains posted callbacks and tester frames until the scan is
// idle and cond holds, or fails the test after a deadline.
func waitScanDone(t *testing.T, tt *ui.Tester, a *app, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted()
		if tt != nil {
			tt.Frame()
		}
		if !a.wtScanning.Peek() && cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("watchtower scan did not settle")
}

func singleStrongVault() vault.Vault {
	return vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "strong", Type: vault.TypeLogin, Name: "Strong Login", Login: &vault.Login{Username: "u", Password: wtStrongPassword}},
		},
		Security: vault.AccountSecurity{TwoFactorEnabled: new(true), SyncedAt: time.Now()},
	}
}

func TestWatchtowerHIBPDefaultOffAndConfirmFlow(t *testing.T) {
	b := newHIBPBackend(t, hibpCount{wtStrongPassword, 42})
	a := newHIBPApp(t, b)
	a.vault.Set(singleStrongVault())

	if a.prefs.HIBPEnabled || a.prefHIBPEnabled.Peek() {
		t.Fatal("HIBP must default to off")
	}
	rep := watchtowerReports(a)[0].Report
	if rep.BreachEnabled || rep.Status(security.CheckBreach) != security.CheckUnchecked {
		t.Fatalf("breach with HIBP off: enabled=%v status=%v", rep.BreachEnabled, rep.Status(security.CheckBreach))
	}
	if rep.AllPassed() || rep.PendingCount() != 0 || rep.PassedCount() != 3 || rep.UncheckedCount() != 1 {
		t.Fatalf("HIBP off must be unchecked, never passed: pending=%d passed=%d unchecked=%d allPassed=%v",
			rep.PendingCount(), rep.PassedCount(), rep.UncheckedCount(), rep.AllPassed())
	}
	if got := b.totalRequests(); got != 0 {
		t.Fatalf("requests while HIBP is off = %d, want 0", got)
	}

	// Asking to enable opens the privacy confirmation; nothing is saved or sent yet.
	a.requestHIBPEnableMain()
	if a.hibpDialogMain.Peek() != hibpDialogConfirm {
		t.Fatalf("dialog = %v, want confirm", a.hibpDialogMain.Peek())
	}
	if a.prefs.HIBPEnabled || b.totalRequests() != 0 {
		t.Fatalf("confirmation request already enabled HIBP or sent traffic")
	}
	a.hibpDialogMain.Set(hibpDialogClosed)
	if a.prefs.HIBPEnabled || a.hibpDialogMain.Peek() != hibpDialogClosed {
		t.Fatal("cancelling left HIBP enabled or the dialog open")
	}

	a.requestHIBPEnableMain()
	a.confirmHIBPEnable(a.hibpDialogMain)
	if a.prefs.HIBPEnabled != true || !a.prefHIBPEnabled.Peek() || a.hibpDialogMain.Peek() != hibpDialogClosed {
		t.Fatalf("after confirm: pref=%v signal=%v dialog=%v", a.prefs.HIBPEnabled, a.prefHIBPEnabled.Peek(), a.hibpDialogMain.Peek())
	}
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachEnabled && reps[0].Report.BreachCount() == 1
	})
	rep = watchtowerReports(a)[0].Report
	if rep.Status(security.CheckBreach) != security.CheckFinding || rep.Breach[0].CipherID != "strong" || rep.Breach[0].Count != 42 {
		t.Fatalf("breach result = %+v", rep.Breach)
	}
	if rep.PendingCount() != 1 || rep.AllPassed() {
		t.Fatalf("pending=%d allPassed=%v, want 1/false", rep.PendingCount(), rep.AllPassed())
	}
	if got := b.requestsFor(wtStrongPassword); got != 1 {
		t.Fatalf("prefix requests = %d, want 1", got)
	}

	// Privacy dialogs can be opened from both windows without enabling anything.
	a.openHIBPPrivacyMain()
	if a.hibpDialogMain.Peek() != hibpDialogPrivacy {
		t.Fatalf("main privacy dialog = %v", a.hibpDialogMain.Peek())
	}
	a.hibpDialogMain.Set(hibpDialogClosed)
	a.openHIBPPrivacyPrefs()
	if a.hibpDialogPrefs.Peek() != hibpDialogPrivacy {
		t.Fatalf("prefs privacy dialog = %v", a.hibpDialogPrefs.Peek())
	}
}

func TestWatchtowerHIBPPersistsAndDisableClears(t *testing.T) {
	dir := t.TempDir()
	b := newHIBPBackend(t, hibpCount{wtStrongPassword, 7})
	a := newHIBPApp(t, b)
	a.store = newPersistStore(dir)
	a.vault.Set(singleStrongVault())
	a.setHIBPEnabled(true)
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 1
	})
	if got := a.hibp.CacheLen(); got != 1 {
		t.Fatalf("cache len = %d, want 1", got)
	}

	a.signOut()
	if !a.prefs.HIBPEnabled {
		t.Fatal("sign-out dropped the machine-wide HIBP preference")
	}
	if got := a.hibp.CacheLen(); got != 0 {
		t.Fatalf("sign-out left %d cached prefixes", got)
	}
	if reps := watchtowerReports(a); len(reps) > 0 && !reps[0].Report.Empty() {
		t.Fatalf("sign-out left a non-empty report: %+v", reps[0].Report)
	}
	for _, r := range watchtowerReports(a) {
		if !r.Report.Empty() || r.Report.BreachCount() != 0 || !r.Report.BreachCheckedAt.IsZero() {
			t.Fatalf("sign-out left breach state: %+v", r.Report)
		}
	}

	// A fresh process restores the opt-in from state.json.
	restored := newApp()
	restored.store = newPersistStore(dir)
	restored.restorePersisted()
	if !restored.prefs.HIBPEnabled || !restored.prefHIBPEnabled.Peek() {
		t.Fatalf("restored HIBP preference = %v/%v, want true", restored.prefs.HIBPEnabled, restored.prefHIBPEnabled.Peek())
	}
	if restored.hibp.CacheLen() != 0 {
		t.Fatal("breach cache was persisted or restored from disk")
	}

	// Turning it off stops requests, clears the cache and returns to unchecked.
	b2 := newHIBPBackend(t, hibpCount{wtStrongPassword, 9})
	a2 := newHIBPApp(t, b2)
	a2.store = newPersistStore(t.TempDir())
	a2.vault.Set(singleStrongVault())
	a2.setHIBPEnabled(true)
	waitScanDone(t, nil, a2, func() bool {
		reps := watchtowerReports(a2)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 1
	})
	requests := b2.requestsFor(wtStrongPassword)
	a2.setHIBPEnabled(false)
	if a2.prefs.HIBPEnabled || a2.prefHIBPEnabled.Peek() {
		t.Fatal("turning HIBP off did not clear the preference")
	}
	if a2.hibp.CacheLen() != 0 || a2.wtScanning.Peek() {
		t.Fatalf("turning HIBP off left cache=%d scanning=%v", a2.hibp.CacheLen(), a2.wtScanning.Peek())
	}
	rep := watchtowerReports(a2)[0].Report
	if rep.BreachEnabled || rep.BreachCount() != 0 || rep.Status(security.CheckBreach) != security.CheckUnchecked {
		t.Fatalf("after turning HIBP off: enabled=%v count=%d status=%v",
			rep.BreachEnabled, rep.BreachCount(), rep.Status(security.CheckBreach))
	}
	if got := b2.requestsFor(wtStrongPassword); got != requests {
		t.Fatalf("turning HIBP off made a request: %d -> %d", requests, got)
	}
}

func TestWatchtowerHIBPBreachCountsCacheAndInvalidation(t *testing.T) {
	if security.ScorePassword(hibpLeakedPassword) <= security.DefaultWeakThreshold ||
		security.ScorePassword(hibpCleanPassword) <= security.DefaultWeakThreshold ||
		security.ScorePassword(hibpNewPassword) <= security.DefaultWeakThreshold ||
		security.ScorePassword(hibpChangedPassword) <= security.DefaultWeakThreshold {
		t.Fatal("HIBP fixture passwords must not be weak")
	}
	pLeaked, _ := security.HIBPParts(hibpLeakedPassword)
	pClean, _ := security.HIBPParts(hibpCleanPassword)
	pNew, _ := security.HIBPParts(hibpNewPassword)
	pChanged, _ := security.HIBPParts(hibpChangedPassword)
	if pLeaked == pClean || pLeaked == pNew || pClean == pNew || pChanged == pLeaked {
		t.Fatal("HIBP test fixtures share a SHA-1 prefix")
	}

	b := newHIBPBackend(t,
		hibpCount{hibpLeakedPassword, 11},
		hibpCount{hibpCleanPassword, 0},
		hibpCount{hibpNewPassword, 23},
		hibpCount{hibpChangedPassword, 5},
	)
	a := newHIBPApp(t, b)
	v1 := vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "leaked", Type: vault.TypeLogin, Name: "Leaked", Login: &vault.Login{Username: "l", Password: hibpLeakedPassword}},
			{ID: "clean", Type: vault.TypeLogin, Name: "Clean", Login: &vault.Login{Username: "c", Password: hibpCleanPassword}},
		},
		Security: vault.AccountSecurity{TwoFactorEnabled: new(true), SyncedAt: time.Now()},
	}
	a.vault.Set(v1)
	a.setHIBPEnabled(true)
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 1 && !a.wtScanning.Peek()
	})
	rep := watchtowerReports(a)[0].Report
	if rep.Status(security.CheckBreach) != security.CheckFinding || rep.Breach[0].Count != 11 || rep.Breach[0].CipherID != "leaked" {
		t.Fatalf("breach report = %+v", rep.Breach)
	}
	if b.requestsFor(hibpLeakedPassword) != 1 || b.requestsFor(hibpCleanPassword) != 1 || b.totalRequests() != 2 {
		t.Fatalf("requests = %d/%d total %d, want 1/1 total 2",
			b.requestsFor(hibpLeakedPassword), b.requestsFor(hibpCleanPassword), b.totalRequests())
	}
	if f, ok := rep.Finding("clean"); !ok || f.BreachCount != 0 {
		t.Fatalf("clean finding = %+v, %v", f, ok)
	}

	if count, state := a.quickSecuritySummary(); count != 1 || state != launcher.SecurityFinding {
		t.Fatalf("quick summary = %d/%q, want 1/finding", count, state)
	}
	if text, tone := a.quickSecurityHint("leaked"); !strings.Contains(text, "11 times") || tone != "danger" {
		t.Fatalf("leaked hint = %q/%q", text, tone)
	}
	if text, _ := a.quickSecurityHint("clean"); text != "" {
		t.Fatalf("clean item hint = %q, want empty", text)
	}

	// Automatic passes reuse fresh cached prefixes.
	a.runWatchtowerScan(false)
	waitScanDone(t, nil, a, func() bool { return !a.wtScanning.Peek() })
	if got := b.totalRequests(); got != 2 {
		t.Fatalf("automatic rescan re-requested prefixes: %d", got)
	}

	// Adding an item fetches only the new prefix.
	v2 := v1
	v2.Ciphers = append(append([]vault.Cipher(nil), v1.Ciphers...),
		vault.Cipher{ID: "new", Type: vault.TypeLogin, Name: "New", Login: &vault.Login{Username: "n", Password: hibpNewPassword}})
	a.setSlotVault(nil, v2)
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 2 && !a.wtScanning.Peek()
	})
	if b.requestsFor(hibpNewPassword) != 1 || b.requestsFor(hibpLeakedPassword) != 1 || b.requestsFor(hibpCleanPassword) != 1 {
		t.Fatalf("add requests = %d/%d/%d, want 1/1/1",
			b.requestsFor(hibpNewPassword), b.requestsFor(hibpLeakedPassword), b.requestsFor(hibpCleanPassword))
	}
	if got := a.hwtBreachCount("new"); got != 23 {
		t.Fatalf("new item breach count = %d, want 23", got)
	}

	// Deleting an item removes it from the report without re-requesting fresh prefixes.
	a.setSlotVault(nil, v1)
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 1 && !a.wtScanning.Peek()
	})
	if b.totalRequests() != 3 {
		t.Fatalf("delete re-requested prefixes: %d", b.totalRequests())
	}
	if _, ok := watchtowerReports(a)[0].Report.Finding("new"); ok {
		t.Fatal("deleted item stayed in the report")
	}

	// Changing a password invalidates the item's old finding and fetches the new prefix.
	v3 := vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "leaked", Type: vault.TypeLogin, Name: "Leaked", Login: &vault.Login{Username: "l", Password: hibpChangedPassword}},
			{ID: "clean", Type: vault.TypeLogin, Name: "Clean", Login: &vault.Login{Username: "c", Password: hibpCleanPassword}},
		},
		Security: v1.Security,
	}
	a.setSlotVault(nil, v3)
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		if len(reps) != 1 || reps[0].Report.BreachCount() != 1 || a.wtScanning.Peek() {
			return false
		}
		b, ok := reps[0].Report.Finding("leaked")
		return ok && b.BreachCount == 5
	})
	if b.requestsFor(hibpChangedPassword) != 1 || b.totalRequests() != 4 {
		t.Fatalf("change requests = %d total %d, want 1/4", b.requestsFor(hibpChangedPassword), b.totalRequests())
	}

	// Manual rescan bypasses the cache for every unique password.
	a.rescanWatchtower()
	waitScanDone(t, nil, a, func() bool {
		return !a.wtScanning.Peek() && b.totalRequests() == 6
	})
	if b.requestsFor(hibpChangedPassword) != 2 || b.requestsFor(hibpCleanPassword) != 2 {
		t.Fatalf("manual rescan requests = %d/%d, want 2/2",
			b.requestsFor(hibpChangedPassword), b.requestsFor(hibpCleanPassword))
	}
}

// hwtBreachCount is a small helper to read one item's breach count without
// reaching into the report map from every assertion.
func (a *app) hwtBreachCount(cipherID string) int {
	for _, r := range watchtowerReports(a) {
		if f, ok := r.Report.Finding(cipherID); ok {
			return f.BreachCount
		}
	}
	return 0
}

func TestWatchtowerHIBPFailureKeepsPriorAndNeverPasses(t *testing.T) {
	b := newHIBPBackend(t, hibpCount{wtStrongPassword, 42})
	a := newHIBPApp(t, b)
	a.vault.Set(singleStrongVault())
	a.setHIBPEnabled(true)
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 1
	})

	b.fail.Store(true)
	a.rescanWatchtower()
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachFailed && !a.wtScanning.Peek()
	})
	rep := watchtowerReports(a)[0].Report
	if rep.Status(security.CheckBreach) != security.CheckFinding || rep.BreachCount() != 1 || rep.Breach[0].Count != 42 {
		t.Fatalf("failed refresh dropped the prior hit: %+v", rep.Breach)
	}
	if !rep.BreachUnavailable || rep.BreachCheckedAt.IsZero() {
		t.Fatalf("failed refresh: unavailable=%v checkedAt=%v", rep.BreachUnavailable, rep.BreachCheckedAt)
	}
	if rep.BreachUnchecked != 1 {
		t.Fatalf("failed refresh unchecked logins = %d, want 1", rep.BreachUnchecked)
	}
	if headline, subline, tone := wtSummary(rep); headline != "1 item needs attention" ||
		subline != "3/4 passed · 1 login unchecked" || tone != "warning" {
		t.Fatalf("failed refresh summary = %q / %q / %q", headline, subline, tone)
	}

	// Automatic scans do not retry a prefix whose last refresh failed.
	before := b.requestsFor(wtStrongPassword)
	a.runWatchtowerScan(false)
	waitScanDone(t, nil, a, func() bool { return !a.wtScanning.Peek() })
	if got := b.requestsFor(wtStrongPassword); got != before {
		t.Fatalf("automatic scan retried a failed prefix: %d -> %d", before, got)
	}

	// With no earlier result, a failure is unchecked (not passed) and offers a retry.
	b2 := newHIBPBackend(t, hibpCount{wtStrongPassword, 42})
	b2.fail.Store(true)
	a2 := newHIBPApp(t, b2)
	a2.vault.Set(singleStrongVault())
	a2.setHIBPEnabled(true)
	waitScanDone(t, nil, a2, func() bool {
		reps := watchtowerReports(a2)
		return len(reps) == 1 && reps[0].Report.BreachFailed && !a2.wtScanning.Peek()
	})
	rep = watchtowerReports(a2)[0].Report
	if rep.Status(security.CheckBreach) != security.CheckUnchecked {
		t.Fatalf("failed first scan status = %v, want unchecked", rep.Status(security.CheckBreach))
	}
	if rep.AllPassed() || rep.PendingCount() != 0 || rep.PassedCount() != 3 || rep.UncheckedCount() != 1 {
		t.Fatalf("failed first scan: allPassed=%v pending=%d passed=%d unchecked=%d",
			rep.AllPassed(), rep.PendingCount(), rep.PassedCount(), rep.UncheckedCount())
	}
	if count, state := a2.quickSecuritySummary(); count != 0 || state == launcher.SecurityPassed {
		t.Fatalf("quick summary after failure = %d/%q, must never be passed", count, state)
	}

	b2.fail.Store(false)
	a2.rescanWatchtower()
	waitScanDone(t, nil, a2, func() bool {
		reps := watchtowerReports(a2)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 1 && !a2.wtScanning.Peek()
	})
	if rep := watchtowerReports(a2)[0].Report; rep.BreachFailed || rep.BreachUnavailable || rep.Breach[0].Count != 42 {
		t.Fatalf("manual retry = failed:%v unavailable:%v breach:%+v", rep.BreachFailed, rep.BreachUnavailable, rep.Breach)
	}

	// A zero-count success must not survive a failed refresh as "passed".
	b3 := newHIBPBackend(t, hibpCount{wtStrongPassword, 0})
	a3 := newHIBPApp(t, b3)
	a3.vault.Set(singleStrongVault())
	a3.setHIBPEnabled(true)
	waitScanDone(t, nil, a3, func() bool {
		reps := watchtowerReports(a3)
		return len(reps) == 1 && reps[0].Report.Status(security.CheckBreach) == security.CheckPassed && !a3.wtScanning.Peek()
	})
	if count, state := a3.quickSecuritySummary(); count != 0 || state != launcher.SecurityPassed {
		t.Fatalf("all-clear quick summary = %d/%q, want 0/passed", count, state)
	}
	b3.fail.Store(true)
	a3.rescanWatchtower()
	waitScanDone(t, nil, a3, func() bool {
		reps := watchtowerReports(a3)
		return len(reps) == 1 && reps[0].Report.BreachFailed && !a3.wtScanning.Peek()
	})
	rep = watchtowerReports(a3)[0].Report
	if rep.Status(security.CheckBreach) != security.CheckUnchecked || rep.AllPassed() || rep.PassedCount() != 3 {
		t.Fatalf("failed refresh of a clean result: status=%v allPassed=%v passed=%d",
			rep.Status(security.CheckBreach), rep.AllPassed(), rep.PassedCount())
	}
	if count, state := a3.quickSecuritySummary(); count != 0 || state == launcher.SecurityPassed {
		t.Fatalf("quick summary after failed clean refresh = %d/%q", count, state)
	}
}

func TestWatchtowerHIBPThresholdChangeDoesNotRefetch(t *testing.T) {
	b := newHIBPBackend(t, hibpCount{wtStrongPassword, 4})
	a := newHIBPApp(t, b)
	a.vault.Set(singleStrongVault())
	a.setHIBPEnabled(true)
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 1 && !a.wtScanning.Peek()
	})
	requests := b.totalRequests()
	cached := a.hibp.CacheLen()

	for _, threshold := range []int{1, 3} {
		a.setWeakThresholdPreference(threshold)
		rep := watchtowerReports(a)[0].Report
		if rep.WeakThreshold != threshold {
			t.Fatalf("report threshold = %d, want %d", rep.WeakThreshold, threshold)
		}
	}
	if b.totalRequests() != requests {
		t.Fatalf("threshold change requested HIBP: %d -> %d", requests, b.totalRequests())
	}
	if a.hibp.CacheLen() != cached {
		t.Fatalf("threshold change altered the prefix cache: %d -> %d", cached, a.hibp.CacheLen())
	}
}

func TestWatchtowerHIBPLockCancelsAndClears(t *testing.T) {
	b := newHIBPBackend(t, hibpCount{wtStrongPassword, 13})
	b.block = make(chan struct{})
	b.started = make(chan struct{}, 1)
	a := newHIBPApp(t, b)
	a.store = newPersistStore(t.TempDir())
	a.vault.Set(singleStrongVault())
	a.openWatchtower()
	a.setHIBPEnabled(true)

	select {
	case <-b.started:
	case <-time.After(5 * time.Second):
		t.Fatal("HIBP request never started")
	}
	if !a.wtScanning.Peek() {
		t.Fatal("scan is not marked in progress while a request is in flight")
	}

	a.lock()
	if a.wtScanning.Peek() {
		t.Fatal("lock left the scan marked in progress")
	}
	if a.hibp.CacheLen() != 0 {
		t.Fatalf("lock left %d cached prefixes", a.hibp.CacheLen())
	}
	if a.wtActive.Peek() || a.wtSelected.Peek() != "" || a.wtReturnCipher.Peek() != "" {
		t.Fatalf("lock left watchtower panes: active=%v selected=%q back=%q",
			a.wtActive.Peek(), a.wtSelected.Peek(), a.wtReturnCipher.Peek())
	}
	if a.hibpDialogMain.Peek() != hibpDialogClosed {
		t.Fatal("lock left the HIBP dialog open")
	}
	if count, state := a.quickSecuritySummary(); count != 0 || state != launcher.SecurityEmpty {
		t.Fatalf("quick summary after lock = %d/%q, want 0/empty", count, state)
	}

	close(b.block)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted()
		if a.hibp.CacheLen() == 0 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if a.hibp.CacheLen() != 0 {
		t.Fatalf("in-flight response repopulated the cache after lock: %d", a.hibp.CacheLen())
	}
	if lk := a.hibp.Lookup(wtStrongPassword); !lk.Missing || lk.HasResult {
		t.Fatalf("lookup after lock = %+v, want missing", lk)
	}

	// Unlocking rescans from a clean cache: the old in-flight response is never shown.
	sl := a.activeSlot()
	if sl == nil || !a.unlock(sl.Account.MasterPassword) {
		t.Fatal("unlock failed")
	}
	a.vault.Set(singleStrongVault())
	a.runWatchtowerScan(false)
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 1 && !a.wtScanning.Peek()
	})
	if got := b.requestsFor(wtStrongPassword); got != 2 {
		t.Fatalf("prefix requests after unlock = %d, want 2", got)
	}
	if rep := watchtowerReports(a)[0].Report; rep.Breach[0].Count != 13 {
		t.Fatalf("breach count after unlock = %d, want 13", rep.Breach[0].Count)
	}
	if a.wtScores.Len() == 0 {
		t.Fatal("score cache was not populated while unlocked")
	}

	a.signOut()
	if a.hibp.CacheLen() != 0 {
		t.Fatalf("sign-out left %d cached prefixes", a.hibp.CacheLen())
	}
	if a.wtScores.Len() != 0 {
		t.Fatalf("sign-out left %d cached scores", a.wtScores.Len())
	}
	if !a.prefs.HIBPEnabled {
		t.Fatal("sign-out dropped the HIBP preference")
	}
}

func TestQuickAccessSecuritySummaryAndNavigation(t *testing.T) {
	// Empty vault: neutral shield and no count.
	b := newHIBPBackend(t, hibpCount{hibpLeakedPassword, 30})
	a := newHIBPApp(t, b)
	a.vault.Set(vault.Vault{Security: vault.AccountSecurity{TwoFactorEnabled: new(true)}})
	if count, state := a.quickSecuritySummary(); count != 0 || state != launcher.SecurityEmpty {
		t.Fatalf("empty quick summary = %d/%q", count, state)
	}
	if text, tone := a.quickSecurityHint("missing"); text != "" || tone != "" {
		t.Fatalf("missing item hint = %q/%q", text, tone)
	}

	// A weak login is counted, and its hint is shown in Quick Access.
	v := vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "weak", Type: vault.TypeLogin, Name: "Weak", Login: &vault.Login{Username: "w", Password: "123456"}},
			{ID: "strong", Type: vault.TypeLogin, Name: "Strong", Login: &vault.Login{Username: "s", Password: wtStrongPassword}},
		},
		Security: vault.AccountSecurity{TwoFactorEnabled: new(true), SyncedAt: time.Now()},
	}
	a.vault.Set(v)
	if count, state := a.quickSecuritySummary(); count != 1 || state != launcher.SecurityFinding {
		t.Fatalf("weak quick summary = %d/%q, want 1/finding", count, state)
	}
	if text, tone := a.quickSecurityHint("weak"); !strings.Contains(text, "strength 0/4") || tone != "warning" {
		t.Fatalf("weak hint = %q/%q", text, tone)
	}
	if text, _ := a.quickSecurityHint("strong"); text != "" {
		t.Fatalf("strong hint = %q, want empty", text)
	}

	// Local checks passing while HIBP is off is neutral, not green.
	strongOnly := vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "strong", Type: vault.TypeLogin, Name: "Strong", Login: &vault.Login{Username: "s", Password: wtStrongPassword}},
		},
		Security: v.Security,
	}
	a.vault.Set(strongOnly)
	if count, state := a.quickSecuritySummary(); count != 0 || state != launcher.SecurityNeutral {
		t.Fatalf("HIBP-off quick summary = %d/%q, want 0/unchecked", count, state)
	}

	// Enable breach checks: a hit produces a danger hint, then all-clear is green.
	a.vault.Set(vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "strong", Type: vault.TypeLogin, Name: "Strong", Login: &vault.Login{Username: "s", Password: wtStrongPassword}},
			{ID: "leaked", Type: vault.TypeLogin, Name: "Leaked", Login: &vault.Login{Username: "l", Password: hibpLeakedPassword}},
		},
		Security: v.Security,
	})
	a.setHIBPEnabled(true)
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 1 && !a.wtScanning.Peek()
	})
	if count, state := a.quickSecuritySummary(); count != 1 || state != launcher.SecurityFinding {
		t.Fatalf("breach quick summary = %d/%q, want 1/finding", count, state)
	}
	if text, tone := a.quickSecurityHint("leaked"); !strings.Contains(text, "30 times") || tone != "danger" {
		t.Fatalf("breached hint = %q/%q", text, tone)
	}

	// Opening the report from Quick Access targets the first finding.
	a.openWatchtowerFromQuick()
	if !a.wtActive.Peek() {
		t.Fatal("openWatchtowerFromQuick did not open the report")
	}
	if a.wtSelected.Peek() != security.CheckBreach {
		t.Fatalf("selected check = %q, want breach", a.wtSelected.Peek())
	}

	// Opening an item from Quick Access lands on the matching check.
	a.openWatchtowerCipherFromQuick("leaked")
	if a.wtActive.Peek() || a.wtReturnCipher.Peek() != "leaked" || a.selected.Peek() != "leaked" {
		t.Fatalf("open leaked: active=%v back=%q selected=%q",
			a.wtActive.Peek(), a.wtReturnCipher.Peek(), a.selected.Peek())
	}
	if a.wtSelected.Peek() != security.CheckBreach {
		t.Fatalf("leaked check = %q, want breach", a.wtSelected.Peek())
	}
	a.openWatchtowerCipherFromQuick("strong")
	if a.wtReturnCipher.Peek() != "strong" || a.selected.Peek() != "strong" {
		t.Fatalf("open strong: back=%q selected=%q", a.wtReturnCipher.Peek(), a.selected.Peek())
	}
	a.openWatchtowerCipherFromQuick("gone")
	if !a.wtActive.Peek() || a.wtReturnCipher.Peek() != "" {
		t.Fatalf("open missing: active=%v back=%q, want report open", a.wtActive.Peek(), a.wtReturnCipher.Peek())
	}

	// Empty vault while scanning reports the checking state.
	emptyScanning := newHIBPApp(t, newHIBPBackend(t))
	emptyScanning.vault.Set(vault.Vault{})
	emptyScanning.wtScanning.Set(true)
	if count, state := emptyScanning.quickSecuritySummary(); count != 0 || state != launcher.SecurityChecking {
		t.Fatalf("scanning empty summary = %d/%q, want 0/checking", count, state)
	}
	emptyScanning.wtScanning.Set(false)

	// All-clear with HIBP on is green.
	cleanApp := newHIBPApp(t, newHIBPBackend(t, hibpCount{wtStrongPassword, 0}))
	cleanApp.vault.Set(singleStrongVault())
	cleanApp.setHIBPEnabled(true)
	waitScanDone(t, nil, cleanApp, func() bool {
		reps := watchtowerReports(cleanApp)
		return len(reps) == 1 && reps[0].Report.Status(security.CheckBreach) == security.CheckPassed && !cleanApp.wtScanning.Peek()
	})
	if count, state := cleanApp.quickSecuritySummary(); count != 0 || state != launcher.SecurityPassed {
		t.Fatalf("all-clear summary = %d/%q, want 0/passed", count, state)
	}
	if text, _ := cleanApp.quickSecurityHint("strong"); text != "" {
		t.Fatalf("all-clear item hint = %q, want empty", text)
	}
}

func TestWatchtowerHIBPMultiAccountLockAndSignOutCleanup(t *testing.T) {
	b := newHIBPBackend(t,
		hibpCount{hibpLeakedPassword, 10},
		hibpCount{hibpChangedPassword, 20},
	)
	a, s1, s2 := seedLocalMultiAccountApp()
	srv := httptest.NewServer(b)
	t.Cleanup(srv.Close)
	a.hibp = security.NewHIBPClient(security.HIBPOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
		UserAgent:  "vanguard/test",
	})
	a.setSlotVault(s1, vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "one", Type: vault.TypeLogin, Name: "One", Login: &vault.Login{Username: "one", Password: hibpLeakedPassword}},
		},
		Security: vault.AccountSecurity{TwoFactorEnabled: new(true), SyncedAt: time.Now()},
	})
	a.setSlotVault(s2, vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "two", Type: vault.TypeLogin, Name: "Two", Login: &vault.Login{Username: "two", Password: hibpChangedPassword}},
		},
		Security: vault.AccountSecurity{TwoFactorEnabled: new(true), SyncedAt: time.Now()},
	})
	a.mergedAccounts.Set(true)
	a.setHIBPEnabled(true)
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		if len(reps) != 2 || a.wtScanning.Peek() {
			return false
		}
		for _, r := range reps {
			if r.Report.BreachCount() != 1 {
				return false
			}
		}
		return b.requestsFor(hibpLeakedPassword) == 1 && b.requestsFor(hibpChangedPassword) == 1
	})

	// Locking one account clears the shared cache and never leaves the other
	// account's prefix behind after the rescan.
	a.lockSlot(s2)
	if got := a.hibp.CacheLen(); got != 0 {
		t.Fatalf("lockSlot left %d cached prefixes", got)
	}
	waitScanDone(t, nil, a, func() bool {
		reps := watchtowerReports(a)
		if len(reps) != 1 || reps[0].SlotID != s1.ID || a.wtScanning.Peek() {
			return false
		}
		return reps[0].Report.BreachCount() == 1 && b.requestsFor(hibpLeakedPassword) == 2
	})
	if got := b.requestsFor(hibpChangedPassword); got != 1 {
		t.Fatalf("locked account's prefix was re-requested: %d", got)
	}
	if lk := a.hibp.Lookup(hibpChangedPassword); !lk.Missing || lk.HasResult {
		t.Fatalf("locked account's prefix stayed cached: %+v", lk)
	}

	a.signOutSlot(s1)
	if got := a.hibp.CacheLen(); got != 0 {
		t.Fatalf("signOutSlot left %d cached prefixes", got)
	}
	drainPosted()
	for _, r := range watchtowerReports(a) {
		if !r.Report.Empty() || r.Report.BreachEnabled || r.Report.BreachCount() != 0 {
			t.Fatalf("signOutSlot left a report: %+v", r.Report)
		}
	}
}

func TestWatchtowerHIBPUIAndPreferences(t *testing.T) {
	b := newHIBPBackend(t, hibpCount{wtStrongPassword, 42})
	a := newHIBPApp(t, b)
	a.store = newPersistStore(t.TempDir())
	a.vault.Set(singleStrongVault())
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()

	if err := tt.Click("Security watchtower"); err != nil {
		t.Fatalf("click watchtower: %v", err)
	}
	tt.Frame()
	if err := tt.Click("HIBP breaches"); err != nil {
		t.Fatalf("click breach check: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"Breach detection is off", "Enable and check"} {
		if !tt.HasText(want) {
			t.Errorf("disabled breach detail missing %q: %q", want, tt.Texts())
		}
	}

	// Enabling from the report first opens the privacy confirmation.
	if err := tt.Click("Enable and check"); err != nil {
		t.Fatalf("click enable: %v", err)
	}
	tt.Frame()
	if a.hibpDialogMain.Peek() != hibpDialogConfirm {
		t.Fatalf("dialog = %v, want confirm", a.hibpDialogMain.Peek())
	}
	if a.prefs.HIBPEnabled {
		t.Fatal("clicking enable persisted the preference before confirmation")
	}
	for _, want := range []string{
		"Turn on breach detection?",
		"Where it connects",
		"What is sent",
		"What is never sent",
		"Memory-only cache",
		"You stay in control",
	} {
		if !tt.HasText(want) {
			t.Errorf("confirmation dialog missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Enable and check"); err != nil {
		t.Fatalf("confirm enable: %v", err)
	}
	waitScanDone(t, tt, a, func() bool {
		reps := watchtowerReports(a)
		return len(reps) == 1 && reps[0].Report.BreachCount() == 1 && !a.wtScanning.Peek()
	})
	tt.Frame()
	if !a.prefs.HIBPEnabled || a.hibpDialogMain.Peek() != hibpDialogClosed {
		t.Fatalf("confirm did not enable and close: pref=%v dialog=%v", a.prefs.HIBPEnabled, a.hibpDialogMain.Peek())
	}
	for _, want := range []string{"Appeared 42 times in breaches", "1 item needs attention"} {
		if !tt.HasText(want) {
			t.Errorf("breach detail missing %q: %q", want, tt.Texts())
		}
	}

	// The privacy link in the report opens the explanation.
	if err := tt.Click("Privacy details"); err != nil {
		t.Fatalf("click privacy details: %v", err)
	}
	tt.Frame()
	if a.hibpDialogMain.Peek() != hibpDialogPrivacy {
		t.Fatalf("privacy dialog = %v", a.hibpDialogMain.Peek())
	}
	if !tt.HasText("Breach detection & privacy") || !tt.HasText("Turn it off anytime in Preferences › Security. Turning it off stops requests and clears the cache immediately; the check then shows as unchecked, never passed.") {
		t.Errorf("privacy dialog content missing: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in breach UI: %v", u)
	}

	// Preferences: the switch asks for confirmation and only then enables.
	pt := ui.NewTester(a.prefsView, 1400, 1400)
	pt.Frame()
	if err := pt.Click("Security"); err != nil {
		t.Fatalf("click Security tab: %v", err)
	}
	pt.Frame()
	for _, want := range []string{
		"BREACH MONITORING", "HIBP breach detection",
		"On. Only the first 5 SHA-1 characters of each password are sent to api.pwnedpasswords.com; results stay in memory and clear on lock or sign-out.",
		"Privacy details",
	} {
		if !pt.HasText(want) {
			t.Errorf("breach preferences missing %q: %q", want, pt.Texts())
		}
	}
	if err := pt.Click("Breach-check privacy"); err != nil {
		t.Fatalf("click prefs privacy details: %v", err)
	}
	pt.Frame()
	if a.hibpDialogPrefs.Peek() != hibpDialogPrivacy {
		t.Fatalf("prefs privacy dialog = %v", a.hibpDialogPrefs.Peek())
	}
	if err := pt.Click("Close"); err != nil {
		t.Fatalf("close privacy dialog: %v", err)
	}
	pt.Frame()
	if a.hibpDialogPrefs.Peek() != hibpDialogClosed {
		t.Fatalf("privacy dialog did not close: %v", a.hibpDialogPrefs.Peek())
	}
	// Turn it off from preferences: cache clears immediately and the note flips.
	if err := pt.Click("HIBP breach detection"); err != nil {
		t.Fatalf("click HIBP switch off: %v", err)
	}
	pt.Frame()
	if a.prefs.HIBPEnabled || a.hibpDialogPrefs.Peek() != hibpDialogClosed {
		t.Fatalf("switch off: pref=%v dialog=%v", a.prefs.HIBPEnabled, a.hibpDialogPrefs.Peek())
	}
	if a.hibp.CacheLen() != 0 {
		t.Fatalf("switch off left %d cached prefixes", a.hibp.CacheLen())
	}
	if !pt.HasText("Off. Breach checks show as unchecked, not passed.") {
		t.Errorf("disabled note missing: %q", pt.Texts())
	}

	// Turning it on again asks first; cancelling keeps it off.
	if err := pt.Click("HIBP breach detection"); err != nil {
		t.Fatalf("click HIBP switch on: %v", err)
	}
	pt.Frame()
	if a.hibpDialogPrefs.Peek() != hibpDialogConfirm || a.prefs.HIBPEnabled {
		t.Fatalf("switch on before confirm: pref=%v dialog=%v", a.prefs.HIBPEnabled, a.hibpDialogPrefs.Peek())
	}
	if err := pt.Click("Cancel"); err != nil {
		t.Fatalf("cancel enable: %v", err)
	}
	pt.Frame()
	if a.prefs.HIBPEnabled || a.hibpDialogPrefs.Peek() != hibpDialogClosed {
		t.Fatalf("cancel enable: pref=%v dialog=%v", a.prefs.HIBPEnabled, a.hibpDialogPrefs.Peek())
	}
	if u := pt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in preferences: %v", u)
	}
}

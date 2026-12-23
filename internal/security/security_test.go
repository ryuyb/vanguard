package security

import (
	"strings"
	"testing"
	"time"
)

// fixtureText assembles test inputs from parts so secret scanners never see
// a credential-looking literal in a password field.
func fixtureText(parts ...string) string { return strings.Join(parts, "") }

var (
	fixtureMedium = fixtureText("k7", "m2", "p9", "v4")
	fixtureStrong = fixtureText("k7", "m2", "p9", "v4", "x6", "q8", "w3")
	fixtureUnique = fixtureText("un", "iq", "ue", "pa", "ss", "77")
	fixtureOther  = fixtureText("un", "iq", "ue", "pa", "ss", "99")
)

func TestNormalizeThreshold(t *testing.T) {
	for _, tc := range []struct{ in, want int }{
		{0, 2}, {1, 1}, {2, 2}, {3, 3}, {4, 2}, {-1, 2},
	} {
		if got := NormalizeThreshold(tc.in); got != tc.want {
			t.Errorf("NormalizeThreshold(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestAnalyzeWeakThresholdAndSorting(t *testing.T) {
	items := []Item{
		{ID: "a", Name: "Weak A", Password: "123456"},
		{ID: "b", Name: "Strong B", Password: fixtureStrong},
		{ID: "c", Name: "Medium C", Password: fixtureMedium},
		{ID: "d", Name: "No Password"},
	}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	rep := Analyze(Options{Items: items, WeakThreshold: 2, TwoFactor: TwoFactorUnknown, Now: now})
	if rep.ItemCount != 3 {
		t.Fatalf("ItemCount = %d, want 3 (empty password excluded)", rep.ItemCount)
	}
	if rep.WeakCount() != 2 {
		t.Fatalf("WeakCount = %d, want 2", rep.WeakCount())
	}
	if rep.Weak[0].Score > rep.Weak[1].Score {
		t.Fatalf("weak findings not sorted by score: %+v", rep.Weak)
	}
	if f, _ := rep.Finding("b"); f.Weak {
		t.Fatalf("strong item flagged weak: %+v", f)
	}

	// Lowering the threshold to 1 must let the medium item pass.
	rep = Analyze(Options{Items: items, WeakThreshold: 1})
	for _, w := range rep.Weak {
		if w.Score > 1 {
			t.Fatalf("threshold 1 kept score %d", w.Score)
		}
	}
	if f, _ := rep.Finding("c"); f.Weak {
		t.Fatalf("score %d flagged at threshold 1", f.WeakScore)
	}

	// Out-of-range thresholds normalise to the default 2.
	rep = Analyze(Options{Items: items, WeakThreshold: 9})
	if rep.WeakThreshold != DefaultWeakThreshold {
		t.Fatalf("WeakThreshold = %d, want %d", rep.WeakThreshold, DefaultWeakThreshold)
	}
	if rep.WeakCount() != 2 {
		t.Fatalf("WeakCount with normalised threshold = %d, want 2", rep.WeakCount())
	}
}

func TestAnalyzeReuseGroups(t *testing.T) {
	shared := fixtureStrong
	items := []Item{
		{ID: "1", Name: "One", Password: shared},
		{ID: "2", Name: "Two", Password: fixtureUnique},
		{ID: "3", Name: "Three", Password: shared, Vault: "Work"},
		{ID: "4", Name: "Four", Password: ""},
		{ID: "5", Name: "Five", Password: shared},
		{ID: "6", Name: "Six", Password: fixtureOther},
	}
	rep := Analyze(Options{Items: items, WeakThreshold: 2})
	if rep.ReuseGroupCount() != 1 || rep.ReuseItemCount() != 3 {
		t.Fatalf("reuse = %d groups / %d items, want 1 / 3", rep.ReuseGroupCount(), rep.ReuseItemCount())
	}
	got := rep.Duplicates[0].CipherIDs
	want := []string{"1", "3", "5"}
	if len(got) != len(want) {
		t.Fatalf("group = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("group = %v, want %v", got, want)
		}
	}
	for _, id := range want {
		if f, _ := rep.Finding(id); f.ReuseGroupSize != 3 {
			t.Fatalf("finding %s reuse group size = %d, want 3", id, f.ReuseGroupSize)
		}
	}
	if f, _ := rep.Finding("2"); f.ReuseGroupSize != 0 {
		t.Fatalf("unique item has reuse group size %d", f.ReuseGroupSize)
	}
	if rep.Status(CheckReuse) != CheckFinding {
		t.Fatalf("reuse status = %v, want finding", rep.Status(CheckReuse))
	}
}

func TestAnalyzeTwoFactorAndBreachStates(t *testing.T) {
	strong := Item{ID: "1", Password: fixtureStrong}

	// Unknown 2FA and disabled breach checking: no pending items, but the
	// report is not "all passed" — both checks count as unchecked.
	rep := Analyze(Options{Items: []Item{strong}, TwoFactor: TwoFactorUnknown})
	if rep.PendingCount() != 0 {
		t.Fatalf("PendingCount = %d, want 0", rep.PendingCount())
	}
	if rep.PassedCount() != 2 || rep.UncheckedCount() != 2 {
		t.Fatalf("passed/unchecked = %d/%d, want 2/2", rep.PassedCount(), rep.UncheckedCount())
	}
	if rep.AllPassed() {
		t.Fatal("report with unchecked checks reported AllPassed")
	}
	if rep.Status(CheckTwoFactor) != CheckUnchecked || rep.Status(CheckBreach) != CheckUnchecked {
		t.Fatalf("statuses = %v/%v, want unchecked", rep.Status(CheckTwoFactor), rep.Status(CheckBreach))
	}

	// Disabled 2FA is a finding.
	rep = Analyze(Options{Items: []Item{strong}, TwoFactor: TwoFactorDisabled})
	if rep.PendingCount() != 1 || rep.Status(CheckTwoFactor) != CheckFinding {
		t.Fatalf("disabled 2FA: pending=%d status=%v", rep.PendingCount(), rep.Status(CheckTwoFactor))
	}
	if f, ok := rep.Finding("1"); !ok || f.ReuseGroupSize != 0 {
		t.Fatalf("finding = %+v, %v", f, ok)
	}

	// Everything checked and clear: all four checks pass.
	rep = Analyze(Options{
		Items:         []Item{strong},
		TwoFactor:     TwoFactorEnabled,
		BreachEnabled: true,
		BreachCounts:  map[string]int{"1": 0},
	})
	if !rep.AllPassed() || rep.PendingCount() != 0 || rep.PassedCount() != 4 {
		t.Fatalf("all-clear report: passed=%d pending=%d allPassed=%v", rep.PassedCount(), rep.PendingCount(), rep.AllPassed())
	}
	rep = Analyze(Options{
		Items:             []Item{strong},
		TwoFactor:         TwoFactorEnabled,
		BreachEnabled:     true,
		BreachUnavailable: true,
	})
	if rep.Status(CheckBreach) != CheckUnchecked || rep.AllPassed() {
		t.Fatalf("unavailable breach check status=%v allPassed=%v, want unchecked and not passed",
			rep.Status(CheckBreach), rep.AllPassed())
	}

	// A breach hit is a finding only when breach checking is enabled.
	rep = Analyze(Options{
		Items:         []Item{strong},
		TwoFactor:     TwoFactorEnabled,
		BreachEnabled: true,
		BreachCounts:  map[string]int{"1": 1234},
	})
	if rep.PendingCount() != 1 || rep.BreachCount() != 1 || rep.Status(CheckBreach) != CheckFinding {
		t.Fatalf("breach finding: pending=%d breaches=%d status=%v", rep.PendingCount(), rep.BreachCount(), rep.Status(CheckBreach))
	}
	if f, _ := rep.Finding("1"); f.BreachCount != 1234 {
		t.Fatalf("finding breach count = %d, want 1234", f.BreachCount)
	}
	rep = Analyze(Options{
		Items:         []Item{strong},
		TwoFactor:     TwoFactorEnabled,
		BreachEnabled: false,
		BreachCounts:  map[string]int{"1": 1234},
	})
	if rep.BreachCount() != 0 || rep.Status(CheckBreach) != CheckUnchecked {
		t.Fatalf("disabled breach check reported %d breaches", rep.BreachCount())
	}
}

func TestAnalyzeBreachSkipsEmptyPasswordAndDuplicateIDs(t *testing.T) {
	rep := Analyze(Options{
		Items: []Item{
			{ID: "empty", Name: "Empty", Password: ""},
			{ID: "dup", Name: "Dup One", Password: fixtureStrong},
			{ID: "dup", Name: "Dup Two", Password: fixtureMedium},
		},
		TwoFactor:     TwoFactorEnabled,
		BreachEnabled: true,
		BreachCounts: map[string]int{
			"empty": 42,
			"dup":   7,
			"ghost": 9,
		},
	})
	if rep.ItemCount != 1 {
		t.Fatalf("ItemCount = %d, want 1 unique valid item", rep.ItemCount)
	}
	if len(rep.Breach) != 1 || rep.Breach[0].CipherID != "dup" || rep.Breach[0].Count != 7 {
		t.Fatalf("breach = %+v, want only dup=7", rep.Breach)
	}
	if _, ok := rep.Finding("empty"); ok {
		t.Fatal("empty-password item got a ghost finding")
	}
	if _, ok := rep.Finding("ghost"); ok {
		t.Fatal("ID not in the checked items got a ghost finding")
	}
	if f, ok := rep.Finding("dup"); !ok || f.BreachCount != 7 {
		t.Fatalf("dup finding = %+v, %v", f, ok)
	}
}

func TestTwoFactorFrom(t *testing.T) {
	if got := TwoFactorFrom(nil); got != TwoFactorUnknown {
		t.Errorf("nil = %v, want unknown", got)
	}
	if got := TwoFactorFrom(new(false)); got != TwoFactorDisabled {
		t.Errorf("false = %v, want disabled", got)
	}
	if got := TwoFactorFrom(new(true)); got != TwoFactorEnabled {
		t.Errorf("true = %v, want enabled", got)
	}
}

func TestAnalyzeScoreCacheInvalidatesChangedItems(t *testing.T) {
	cache := NewItemScoreCache()
	updated := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	items := []Item{
		{ID: "a", Password: "123456", UpdatedAt: updated},
		{ID: "b", Password: fixtureStrong, UpdatedAt: updated},
	}
	rep := Analyze(Options{Items: items, ScoreCache: cache})
	if cache.Len() != 2 {
		t.Fatalf("cache len after first pass = %d, want 2", cache.Len())
	}
	if rep.Items["a"].Strength != 0 || rep.Items["b"].Strength != 4 {
		t.Fatalf("scores = %d/%d, want 0/4", rep.Items["a"].Strength, rep.Items["b"].Strength)
	}

	// Unchanged items reuse their cached scores.
	rep = Analyze(Options{Items: items, ScoreCache: cache})
	if cache.Len() != 2 {
		t.Fatalf("cache len after unchanged pass = %d, want 2", cache.Len())
	}
	if rep.Items["a"].Strength != 0 || rep.Items["b"].Strength != 4 {
		t.Fatalf("cached scores = %d/%d, want 0/4", rep.Items["a"].Strength, rep.Items["b"].Strength)
	}

	// Changing a password without touching its revision still misses the cache.
	items[0].Password = fixtureStrong
	rep = Analyze(Options{Items: items, ScoreCache: cache})
	if cache.Len() != 3 || rep.Items["a"].Strength != 4 || rep.Items["a"].Weak {
		t.Fatalf("changed password: len=%d score=%d weak=%v", cache.Len(), rep.Items["a"].Strength, rep.Items["a"].Weak)
	}

	// A revision bump creates a new key as well.
	items[0].UpdatedAt = updated.Add(time.Hour)
	Analyze(Options{Items: items, ScoreCache: cache})
	if cache.Len() != 4 {
		t.Fatalf("cache len after revision bump = %d, want 4", cache.Len())
	}

	cache.Clear()
	if cache.Len() != 0 {
		t.Fatalf("cache len after Clear = %d, want 0", cache.Len())
	}
}

func TestAnalyzeEmpty(t *testing.T) {
	rep := Analyze(Options{})
	if !rep.Empty() {
		t.Fatal("empty options produced non-empty report")
	}
	if rep.WeakThreshold != DefaultWeakThreshold {
		t.Fatalf("WeakThreshold = %d", rep.WeakThreshold)
	}
	if rep.PendingCount() != 0 {
		t.Fatalf("PendingCount = %d, want 0", rep.PendingCount())
	}
	if rep.Status(CheckWeak) != CheckUnchecked || rep.Status(CheckReuse) != CheckUnchecked ||
		rep.Status(CheckBreach) != CheckUnchecked {
		t.Fatalf("empty report statuses = %v/%v/%v, want unchecked",
			rep.Status(CheckWeak), rep.Status(CheckReuse), rep.Status(CheckBreach))
	}
	if rep.PassedCount() != 0 || rep.UncheckedCount() != 4 {
		t.Fatalf("empty report passed/unchecked = %d/%d, want 0/4", rep.PassedCount(), rep.UncheckedCount())
	}

	// An empty vault with two-step login off still shows no sidebar badge;
	// the 2FA row itself reports the finding.
	rep = Analyze(Options{TwoFactor: TwoFactorDisabled})
	if rep.PendingCount() != 1 {
		t.Fatalf("empty vault with 2FA off PendingCount = %d, want 1", rep.PendingCount())
	}
	if rep.Status(CheckTwoFactor) != CheckFinding {
		t.Fatalf("2FA status on empty vault = %v, want finding", rep.Status(CheckTwoFactor))
	}
	if rep.UncheckedCount() != 3 {
		t.Fatalf("UncheckedCount = %d, want 3", rep.UncheckedCount())
	}
	if rep.AllPassed() {
		t.Fatal("empty report reported AllPassed")
	}
}

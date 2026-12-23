// Package security holds the Watchtower's local checks: weak-password
// scoring, reused-password groups and the account's two-factor state. It is
// pure domain logic over decrypted items and never talks to the network,
// writes results to disk or imports the app package.
package security

import (
	"crypto/sha256"
	"slices"
	"sync"
	"time"
)

// CheckKind names one of the four checks in the report.
type CheckKind string

const (
	CheckWeak      CheckKind = "weak"
	CheckReuse     CheckKind = "reuse"
	CheckBreach    CheckKind = "breach"
	CheckTwoFactor CheckKind = "two-factor"
)

// CheckKinds is the order the report lists the checks in.
var CheckKinds = []CheckKind{CheckWeak, CheckReuse, CheckBreach, CheckTwoFactor}

// CheckStatus is the outcome of one check.
type CheckStatus int

const (
	// CheckUnchecked means the check could not run (breach monitoring is off
	// or the server did not report two-factor state). It is neither a pass
	// nor a finding.
	CheckUnchecked CheckStatus = iota
	CheckPassed
	CheckFinding
)

// TwoFactorStatus is the account-level two-step sign-in state.
type TwoFactorStatus int

const (
	TwoFactorUnknown TwoFactorStatus = iota
	TwoFactorDisabled
	TwoFactorEnabled
)

// TwoFactorFrom converts the server's optional pointer into a status: nil is
// unknown (older servers or offline snapshots without the field) and must not
// be reported as a warning.
func TwoFactorFrom(enabled *bool) TwoFactorStatus {
	switch {
	case enabled == nil:
		return TwoFactorUnknown
	case *enabled:
		return TwoFactorEnabled
	default:
		return TwoFactorDisabled
	}
}

// DefaultWeakThreshold is the default score at or below which a password is
// weak, on the 0–4 scale.
const DefaultWeakThreshold = 2

// NormalizeThreshold keeps the weak-password threshold within the supported
// 1–3 range, falling back to the default of 2 for out-of-range values.
func NormalizeThreshold(n int) int {
	if n < 1 || n > 3 {
		return DefaultWeakThreshold
	}
	return n
}

// Item is one decrypted login item offered to the checks. Password stays in
// memory; the report only carries IDs, scores and counts.
type Item struct {
	ID       string
	Name     string
	Username string
	Password string
	// Vault is the organization's name for shared items, empty for personal
	// ones; the UI labels where a reused password lives.
	Vault string
	// UpdatedAt is the item's last revision time, part of the score cache
	// key so an edited item is rescored.
	UpdatedAt time.Time
}

// ItemScoreCache remembers password strength scores for unchanged items so
// a sync scan only rescores passwords that were added or changed. Entries
// are keyed by item ID, revision time and a SHA-256 of the password; the
// password itself is never kept.
type ItemScoreCache struct {
	mu      sync.Mutex
	entries map[itemScoreKey]int
}

type itemScoreKey struct {
	id        string
	updatedAt int64
	password  [32]byte
}

const itemScoreCacheLimit = 4096

// NewItemScoreCache returns an empty cache.
func NewItemScoreCache() *ItemScoreCache {
	return &ItemScoreCache{entries: make(map[itemScoreKey]int)}
}

func (c *ItemScoreCache) Score(it Item, passwordHash [32]byte) int {
	key := itemScoreKey{id: it.ID, updatedAt: it.UpdatedAt.UnixNano(), password: passwordHash}
	c.mu.Lock()
	if score, ok := c.entries[key]; ok {
		c.mu.Unlock()
		return score
	}
	c.mu.Unlock()
	score := ScorePassword(it.Password)
	c.mu.Lock()
	if len(c.entries) >= itemScoreCacheLimit {
		clear(c.entries)
	}
	c.entries[key] = score
	c.mu.Unlock()
	return score
}

// Clear drops every cached score and derived key.
func (c *ItemScoreCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
}

// Len reports how many score entries are cached.
func (c *ItemScoreCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Options are the inputs of one analysis run.
type Options struct {
	Items              []Item
	WeakThreshold      int
	TwoFactor          TwoFactorStatus
	TwoFactorCheckedAt time.Time
	BreachEnabled      bool
	// ScoreCache, when set, reuses the strength score of items whose ID,
	// revision and password are unchanged since the last scan.
	ScoreCache *ItemScoreCache
	// BreachUnavailable marks that at least one needed prefix has no fresh
	// successful response. Any retained prior counts are still included.
	BreachUnavailable bool
	// BreachFailed marks that the last attempt for a needed prefix failed;
	// the UI offers a retry instead of presenting the check as passed.
	BreachFailed bool
	// BreachUnchecked counts logins whose prefix has no fresh successful
	// response, including when earlier counts are retained.
	BreachUnchecked int
	BreachCheckedAt time.Time
	// BreachCounts maps cipher IDs to how many times their password appeared
	// in the breach corpus. Only read when BreachEnabled is true.
	BreachCounts map[string]int
	Now          time.Time
}

// WeakFinding is one login whose password scored at or below the threshold.
type WeakFinding struct {
	CipherID string
	Score    int
}

// DuplicateGroup is a set of logins sharing the exact same password.
type DuplicateGroup struct {
	CipherIDs []string
}

// BreachFinding is one login whose password appeared in a public breach.
type BreachFinding struct {
	CipherID string
	Count    int
}

// ItemFinding is what the checks found for one login item.
type ItemFinding struct {
	Weak      bool
	WeakScore int
	// Strength is the item's local score (0–4) whether or not it was
	// flagged, so a passed check can still list every login it scored.
	Strength       int
	ReuseGroupSize int
	BreachCount    int
}

// Report is the in-memory result of one Watchtower scan. It never holds a
// password or a password-derived hash.
type Report struct {
	CheckedAt          time.Time
	ItemCount          int
	WeakThreshold      int
	Weak               []WeakFinding
	Duplicates         []DuplicateGroup
	BreachEnabled      bool
	BreachUnavailable  bool
	BreachFailed       bool
	BreachUnchecked    int
	BreachCheckedAt    time.Time
	Breach             []BreachFinding
	TwoFactor          TwoFactorStatus
	TwoFactorCheckedAt time.Time
	Items              map[string]ItemFinding
}

// Analyze runs the local checks over items. Empty passwords, items of other
// types and trashed items are the caller's responsibility to exclude before
// calling.
func Analyze(opts Options) Report {
	threshold := NormalizeThreshold(opts.WeakThreshold)
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	rep := Report{
		CheckedAt:          now,
		WeakThreshold:      threshold,
		BreachEnabled:      opts.BreachEnabled,
		BreachUnavailable:  opts.BreachUnavailable,
		BreachFailed:       opts.BreachFailed,
		BreachUnchecked:    opts.BreachUnchecked,
		BreachCheckedAt:    opts.BreachCheckedAt,
		TwoFactor:          opts.TwoFactor,
		TwoFactorCheckedAt: opts.TwoFactorCheckedAt,
		Items:              make(map[string]ItemFinding, len(opts.Items)),
	}

	// Password hashes live only for the duration of this call.
	type bucket struct {
		hash [32]byte
		ids  []string
	}
	var buckets []bucket
	byHash := make(map[[32]byte]int, len(opts.Items))
	seen := make(map[string]bool, len(opts.Items))
	for _, it := range opts.Items {
		if it.Password == "" || it.ID == "" || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		rep.ItemCount++
		f := ItemFinding{}
		sum := sha256.Sum256([]byte(it.Password))
		score := ScorePassword(it.Password)
		if opts.ScoreCache != nil {
			score = opts.ScoreCache.Score(it, sum)
		}
		f.Strength = score
		if score <= threshold {
			f.Weak = true
			f.WeakScore = score
			rep.Weak = append(rep.Weak, WeakFinding{CipherID: it.ID, Score: score})
		}
		rep.Items[it.ID] = f

		idx, ok := byHash[sum]
		if !ok {
			idx = len(buckets)
			byHash[sum] = idx
			buckets = append(buckets, bucket{hash: sum})
		}
		buckets[idx].ids = append(buckets[idx].ids, it.ID)
	}
	for i := range buckets {
		if len(buckets[i].ids) < 2 {
			continue
		}
		rep.Duplicates = append(rep.Duplicates, DuplicateGroup{CipherIDs: slices.Clone(buckets[i].ids)})
	}
	clear(buckets)
	clear(byHash)
	slices.SortStableFunc(rep.Duplicates, func(a, b DuplicateGroup) int {
		if len(a.CipherIDs) != len(b.CipherIDs) {
			if len(a.CipherIDs) > len(b.CipherIDs) {
				return -1
			}
			return 1
		}
		return stringsCompare(a.CipherIDs[0], b.CipherIDs[0])
	})
	for _, g := range rep.Duplicates {
		for _, id := range g.CipherIDs {
			f := rep.Items[id]
			f.ReuseGroupSize = len(g.CipherIDs)
			rep.Items[id] = f
		}
	}

	slices.SortStableFunc(rep.Weak, func(a, b WeakFinding) int {
		if a.Score != b.Score {
			return a.Score - b.Score
		}
		return stringsCompare(a.CipherID, b.CipherID)
	})

	if opts.BreachEnabled {
		for id := range rep.Items {
			if n := opts.BreachCounts[id]; n > 0 {
				rep.Breach = append(rep.Breach, BreachFinding{CipherID: id, Count: n})
				f := rep.Items[id]
				f.BreachCount = n
				rep.Items[id] = f
			}
		}
		slices.SortStableFunc(rep.Breach, func(a, b BreachFinding) int {
			return stringsCompare(a.CipherID, b.CipherID)
		})
	}
	return rep
}

// stringsCompare compares two IDs without importing strings for two lines.
func stringsCompare(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// Empty reports whether there were no login items with a password to check.
func (r Report) Empty() bool { return r.ItemCount == 0 }

// WeakCount is the number of logins flagged as weak.
func (r Report) WeakCount() int { return len(r.Weak) }

// ReuseItemCount is the number of logins in reused-password groups.
func (r Report) ReuseItemCount() int {
	n := 0
	for _, g := range r.Duplicates {
		n += len(g.CipherIDs)
	}
	return n
}

// ReuseGroupCount is the number of distinct reused-password groups.
func (r Report) ReuseGroupCount() int { return len(r.Duplicates) }

// BreachCount is the number of logins found in breaches.
func (r Report) BreachCount() int { return len(r.Breach) }

// PendingCount is the number of checks with a finding (0–4), the number the
// sidebar badge shows.
func (r Report) PendingCount() int {
	n := 0
	for _, k := range CheckKinds {
		if r.Status(k) == CheckFinding {
			n++
		}
	}
	return n
}

// PassedCount is the number of checks that ran and found nothing.
func (r Report) PassedCount() int {
	n := 0
	for _, k := range CheckKinds {
		if r.Status(k) == CheckPassed {
			n++
		}
	}
	return n
}

// UncheckedCount is the number of checks that could not run, such as breach
// monitoring while it is disabled or two-factor state the server did not
// report.
func (r Report) UncheckedCount() int {
	n := 0
	for _, k := range CheckKinds {
		if r.Status(k) == CheckUnchecked {
			n++
		}
	}
	return n
}

// AllPassed reports whether all four checks ran and none found a risk.
func (r Report) AllPassed() bool {
	return r.PendingCount() == 0 && r.UncheckedCount() == 0
}

// Status returns the outcome of one check.
func (r Report) Status(kind CheckKind) CheckStatus {
	switch kind {
	case CheckWeak:
		if r.Empty() {
			return CheckUnchecked
		}
		if len(r.Weak) > 0 {
			return CheckFinding
		}
		return CheckPassed
	case CheckReuse:
		if r.Empty() {
			return CheckUnchecked
		}
		if len(r.Duplicates) > 0 {
			return CheckFinding
		}
		return CheckPassed
	case CheckBreach:
		if !r.BreachEnabled || r.Empty() {
			return CheckUnchecked
		}
		if len(r.Breach) > 0 {
			return CheckFinding
		}
		if r.BreachUnavailable {
			return CheckUnchecked
		}
		return CheckPassed
	case CheckTwoFactor:
		switch r.TwoFactor {
		case TwoFactorDisabled:
			return CheckFinding
		case TwoFactorEnabled:
			return CheckPassed
		default:
			return CheckUnchecked
		}
	}
	return CheckUnchecked
}

// Finding returns what the checks found for one cipher.
func (r Report) Finding(cipherID string) (ItemFinding, bool) {
	f, ok := r.Items[cipherID]
	return f, ok
}

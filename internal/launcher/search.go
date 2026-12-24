package launcher

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"vanguard/internal/vault"
)

// find returns the ciphers to show: those matching the query, or the items
// used last (then favorites, then the latest changed) when it is empty.
func (l *Launcher) find() []vault.Cipher {
	// Nothing to search while the vault is locked or closed: the note
	// says to unlock it.
	if l.enabled != nil && !l.enabled() {
		return nil
	}
	v := l.vault.Get()
	if scope := l.accountScope.Get(); scope != "" && l.AccountOf != nil {
		filtered := make([]vault.Cipher, 0, len(v.Ciphers))
		for _, c := range v.Ciphers {
			if l.AccountOf(c.ID) == scope {
				filtered = append(filtered, c)
			}
		}
		v.Ciphers = filtered
	}
	if q := strings.TrimSpace(l.query.Get()); q != "" {
		return filterCiphers(v, q)
	}
	return recentCiphers(v, l.recent.Get())
}

// cycleAccountScope advances Quick Access's account filter (All -> Acc1 -> Acc2 -> All).
func (l *Launcher) cycleAccountScope() {
	if l.Accounts == nil {
		return
	}
	accs := l.Accounts()
	if len(accs) <= 1 {
		l.accountScope.Set("")
		return
	}
	cur := l.accountScope.Peek()
	if cur == "" {
		l.accountScope.Set(accs[0].ID)
		return
	}
	for i, a := range accs {
		if a.ID == cur {
			if i+1 < len(accs) {
				l.accountScope.Set(accs[i+1].ID)
			} else {
				l.accountScope.Set("")
			}
			return
		}
	}
	l.accountScope.Set("")
}

// recentCiphers is the default list before a search: the items used last,
// newest first, then favorites, then the latest changed, up to recentLimit.
// Items in the trash or archive are left out.
func recentCiphers(v vault.Vault, recent []string) []vault.Cipher {
	var out []vault.Cipher
	seen := map[string]bool{}
	add := func(c vault.Cipher) {
		if len(out) == recentLimit || c.ID == "" || c.Deleted() || c.Archived() || seen[c.ID] {
			return
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	for _, id := range recent {
		add(v.ByID(id))
	}
	favs := make([]vault.Cipher, 0, len(v.Ciphers))
	for _, c := range v.Ciphers {
		if c.Favorite && !c.Deleted() && !c.Archived() && !seen[c.ID] {
			favs = append(favs, c)
		}
	}
	slices.SortStableFunc(favs, func(a, b vault.Cipher) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	for _, c := range favs {
		add(c)
	}
	latest := make([]vault.Cipher, 0, len(v.Ciphers))
	for _, c := range v.Ciphers {
		if !c.Deleted() && !c.Archived() && !seen[c.ID] {
			latest = append(latest, c)
		}
	}
	slices.SortStableFunc(latest, func(a, b vault.Cipher) int {
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			if a.UpdatedAt.After(b.UpdatedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	for _, c := range latest {
		add(c)
	}
	return out
}

// filterCiphers ranks the vault's items that match the query: supports
// advanced search operators (folder:, type:, is:, has:, etc.) and fuzzy name
// ranking for plain queries.
func filterCiphers(v vault.Vault, query string) []vault.Cipher {
	parsed := vault.ParseQuery(query)
	if parsed.Empty() {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(query))
	plain := parsed.PlainTerms()
	hasOps := parsed.HasOperators()
	type ranked struct {
		c    vault.Cipher
		rank int
		name string
	}
	var found []ranked
	for _, c := range v.Ciphers {
		if c.Deleted() || c.Archived() {
			continue
		}
		name := strings.ToLower(c.Name)
		if hasOps {
			if !parsed.Matches(c, v) {
				continue
			}
			r := 0
			if plain != "" {
				if nr := rank(name, plain); nr >= 0 {
					r = nr
				} else {
					r = 4
				}
			}
			found = append(found, ranked{c, r, name})
			continue
		}
		r := rank(name, q)
		if r < 0 {
			if !parsed.Matches(c, v) {
				continue
			}
			r = 4
		}
		found = append(found, ranked{c, r, name})
	}
	slices.SortStableFunc(found, func(a, b ranked) int {
		if a.rank != b.rank {
			return cmp.Compare(a.rank, b.rank)
		}
		return strings.Compare(a.name, b.name)
	})
	out := make([]vault.Cipher, len(found))
	for i, f := range found {
		out[i] = f.c
	}
	return out
}

// rank scores a name against the lowercased query: 0 for a prefix, 1 for a
// word starting with it, 2 for containing it, 3 for its letters in order,
// and -1 for no match.
func rank(name, q string) int {
	switch {
	case q == "" || strings.HasPrefix(name, q):
		return 0
	case strings.Contains(name, " "+q) || strings.Contains(name, "-"+q) || strings.Contains(name, "_"+q):
		return 1
	case strings.Contains(name, q):
		return 2
	}
	rest := name
	for _, r := range q {
		i := strings.IndexRune(rest, r)
		if i < 0 {
			return -1
		}
		// IndexRune counts bytes, and the rune's width is the size of it
		// in UTF-8, which utf8.RuneLen gives without making a string.
		rest = rest[i+utf8.RuneLen(r):]
	}
	return 3
}

// move chooses the result by from the chosen one.
func (l *Launcher) move(by int) {
	results := l.results.Peek()
	n := len(results)
	if n == 0 {
		return
	}
	// The list wraps: Down past the last row is the first, Up past the
	// first is the last.
	i := slices.IndexFunc(results, func(c vault.Cipher) bool { return c.ID == l.chosen.Peek() })
	if i < 0 {
		i = 0
	} else {
		i = ((i+by)%n + n) % n
	}
	l.chosen.Set(results[i].ID)
	if l.list != nil {
		l.list.ScrollTo(i, 0)
	}
}

// open chooses the chosen cipher, notes it as used, and hides the panel.
func (l *Launcher) open() {
	results := l.results.Peek()
	i := slices.IndexFunc(results, func(c vault.Cipher) bool { return c.ID == l.chosen.Peek() })
	if i < 0 {
		return
	}
	c := results[i]
	l.hide()
	l.used(c.ID)
	if l.choose != nil {
		l.choose(c)
	}
}

// used puts an ID first among those used last, and saves them.
func (l *Launcher) used(id string) {
	recent := append([]string{id}, slices.DeleteFunc(slices.Clone(l.recent.Peek()), func(p string) bool { return p == id })...)
	if len(recent) > recentLimit {
		recent = recent[:recentLimit]
	}
	l.recent.Set(recent)
	l.saveRecent()
}

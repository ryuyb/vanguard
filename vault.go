package main

import (
	"slices"
	"strings"
)

// item is one saved password: what it opens, where, and for whom.
type item struct {
	ID       string
	Name     string
	Username string
	Password string
	URL      string
	Notes    string
	// Category is the sidebar group it belongs to: "login", "card" or
	// "note".
	Category string
	// Favorite pins it to the top of its category.
	Favorite bool
}

// vault is the saved items, as the window shows them. It is a plain value,
// not a signal: the signals the view reads live in app.
type vault struct {
	items []item
}

// categories are the sidebar's groups, in the order they show. Their icons
// are categoryIcon's, by ID: one place names them.
var categories = []struct {
	ID, Label string
}{
	{"all", "All Items"},
	{"login", "Logins"},
	{"card", "Cards"},
	{"note", "Secure Notes"},
	{"favorite", "Favorites"},
}

// categoryLabel is the name of a category, for the header above its items.
func categoryLabel(id string) string {
	for _, c := range categories {
		if c.ID == id {
			return c.Label
		}
	}
	return "Items"
}

// count is how many items show under category. It reads no query, and
// sorts nothing: the sidebar only needs the number.
func (v vault) count(category string) int {
	n := 0
	for _, it := range v.items {
		if inCategory(it, category) {
			n++
		}
	}
	return n
}

// matching returns the items of a category whose name, username or URL
// holds the query, favorites first. An empty query keeps them all.
func (v vault) matching(category, query string) []item {
	q := strings.ToLower(strings.TrimSpace(query))
	// Each name is lowered once, as it is taken: sorting on it would
	// otherwise lower both sides of every comparison.
	type match struct {
		it   item
		name string
	}
	var out []match
	for _, it := range v.items {
		if !inCategory(it, category) {
			continue
		}
		if q != "" && !holds(it, q) {
			continue
		}
		out = append(out, match{it, strings.ToLower(it.Name)})
	}
	// Favorites first, then by name.
	slices.SortStableFunc(out, func(a, b match) int {
		if a.it.Favorite != b.it.Favorite {
			if a.it.Favorite {
				return -1
			}
			return 1
		}
		return strings.Compare(a.name, b.name)
	})
	items := make([]item, len(out))
	for i, m := range out {
		items[i] = m.it
	}
	return items
}

// inCategory reports whether it shows under category.
func inCategory(it item, category string) bool {
	switch category {
	case "", "all":
		return true
	case "favorite":
		return it.Favorite
	}
	return it.Category == category
}

// holds reports whether the query appears in what the item says of itself.
func holds(it item, q string) bool {
	for _, f := range []string{it.Name, it.Username, it.URL} {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

// seededVault is the vault a new install shows, so the window has something
// to be.
func seededVault() vault {
	return vault{items: []item{
		{ID: "1", Name: "GitHub", Username: "ryuyb", Password: "gh-2f9c-A7bQxR4t",
			URL: "https://github.com", Category: "login", Favorite: true,
			Notes: "Personal account. 2FA in the Authenticator app."},
		{ID: "2", Name: "Alma", Username: "ryuyb@example.com", Password: "correct-horse-battery",
			URL: "https://alma.app", Category: "login", Favorite: true},
		{ID: "3", Name: "Cloudflare", Username: "ryuyb", Password: "cf-Kd83nZ1pWq7L",
			URL: "https://dash.cloudflare.com", Category: "login"},
		{ID: "4", Name: "Visa •••• 4021", Username: "RYUYB", Password: "09/28",
			URL: "", Category: "card", Notes: "CVV 812. Billing address on file."},
		{ID: "5", Name: "Recovery codes", Username: "", Password: "",
			URL: "", Category: "note",
			Notes: "GitHub recovery codes live here. Keep offline."},
		{ID: "6", Name: "Linear", Username: "ryuyb", Password: "lin-tR5mY2vBh9Xc",
			URL: "https://linear.app", Category: "login"},
	}}
}

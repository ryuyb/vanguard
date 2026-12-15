package launcher

import (
	"cmp"
	"log"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

// find returns the apps to show: those matching the query, or the ones used
// last when it is empty.
func (l *Launcher) find() []mygo.InstalledApp {
	apps := l.apps.Get()
	if q := strings.TrimSpace(l.query.Get()); q != "" {
		return filterApps(apps, q)
	}
	byPath := make(map[string]mygo.InstalledApp, len(apps))
	for _, app := range apps {
		byPath[app.Path] = app
	}
	var out []mygo.InstalledApp
	for _, path := range l.recent.Get() {
		if app, ok := byPath[path]; ok {
			out = append(out, app)
			if len(out) == recentLimit {
				break
			}
		}
	}
	return out
}

// filter ranks the apps matching the query: names starting with it first,
// then those with a word starting with it, those containing it, and those
// with its letters in order, as "vsc" finds Visual Studio Code.
func filterApps(apps []mygo.InstalledApp, query string) []mygo.InstalledApp {
	q := strings.ToLower(query)
	type ranked struct {
		app  mygo.InstalledApp
		rank int
	}
	var found []ranked
	for _, app := range apps {
		if r := rank(strings.ToLower(app.Name), q); r >= 0 {
			found = append(found, ranked{app, r})
		}
	}
	slices.SortStableFunc(found, func(a, b ranked) int { return cmp.Compare(a.rank, b.rank) })
	out := make([]mygo.InstalledApp, 0, len(found))
	for _, f := range found {
		out = append(out, f.app)
	}
	return out
}

func rank(name, q string) int {
	switch {
	case q == "" || strings.HasPrefix(name, q):
		return 0
	case strings.Contains(name, " "+q) || strings.Contains(name, "-"+q):
		return 1
	case strings.Contains(name, q):
		return 2
	}
	// Its letters in order, as "vsc" finds Visual Studio Code.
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
	i := slices.IndexFunc(results, func(a mygo.InstalledApp) bool { return a.Path == l.chosen.Peek() })
	if i < 0 {
		i = 0
	} else {
		i = ((i+by)%n + n) % n
	}
	l.chosen.Set(results[i].Path)
	if l.list != nil {
		l.list.ScrollTo(i, 0)
	}
}

// open launches the chosen app, notes it as used, and hides the panel: the
// keyboard goes back to the app the user was in before the launched one
// takes it.
func (l *Launcher) open() {
	results := l.results.Peek()
	i := slices.IndexFunc(results, func(a mygo.InstalledApp) bool { return a.Path == l.chosen.Peek() })
	if i < 0 {
		return
	}
	app := results[i]
	l.hide()
	l.used(app.Path)
	if err := l.launch(app); err != nil {
		log.Printf("launching %s: %v", app.Name, err)
	}
}

// used puts a path first among those used last, and saves them.
func (l *Launcher) used(path string) {
	recent := append([]string{path}, slices.DeleteFunc(slices.Clone(l.recent.Peek()), func(p string) bool { return p == path })...)
	if len(recent) > recentLimit {
		recent = recent[:recentLimit]
	}
	l.recent.Set(recent)
	l.saveRecent()
}

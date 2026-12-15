package launcher

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

// recentFile is where the apps used last are kept, in the user's data
// directory.
func (l *Launcher) recentFile() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "recent-apps.json")
}

// loadRecent reads the apps used last. It is called as the panel shows,
// before the installed apps are listed.
func (l *Launcher) loadRecent() {
	p := l.recentFile()
	if p == "" {
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return // none yet: the first run
	}
	var paths []string
	if json.Unmarshal(data, &paths) == nil {
		l.recent.Set(paths)
	}
}

// saveRecent keeps the apps used last for the next launch.
func (l *Launcher) saveRecent() {
	p := l.recentFile()
	if p == "" {
		return
	}
	data, err := json.Marshal(l.recent.Peek())
	if err != nil {
		return
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		log.Printf("saving recent apps: %v", err)
	}
}

// appsTTL is how long the list of installed apps is trusted: a new install
// shows up on the next summon after it, not on every one.
const appsTTL = 2 * time.Minute

// load reads the apps used last, and lists the installed apps on a
// goroutine, as apps may have come or gone since the panel last showed.
// The list is kept for appsTTL, so that summoning the panel twice in a
// row reads the disk once.
func (l *Launcher) load() {
	// A fresh list needs no disk read, and used keeps the recent list in
	// memory as apps launch: only a stale one reads both.
	if l.apps.Peek() != nil && time.Since(l.appsAt) < appsTTL {
		return
	}
	l.loadRecent()
	l.loading.Set(true)
	go func() {
		apps, err := mygo.Shell.InstalledApps()
		if err != nil {
			log.Print(err)
		}
		l.win.Update(func() {
			l.apps.Set(apps)
			l.appsAt = time.Now()
			l.loading.Set(false)
		})
	}()
}

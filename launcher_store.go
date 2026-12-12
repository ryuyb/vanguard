package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// recentFile is where the apps used last are kept, in the user's data
// directory.
func (l *launcher) recentFile() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "recent-apps.json")
}

// loadRecent reads the apps used last. It is called as the panel shows,
// before the installed apps are listed.
func (l *launcher) loadRecent() {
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
		l.recent = paths
	}
}

// saveRecent keeps the apps used last for the next launch.
func (l *launcher) saveRecent() {
	p := l.recentFile()
	if p == "" {
		return
	}
	data, err := json.Marshal(l.recent)
	if err != nil {
		return
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		log.Printf("saving recent apps: %v", err)
	}
}

// load reads the apps used last, and lists the installed apps on a
// goroutine, as apps may have come or gone since the panel last showed.
func (l *launcher) load() {
	l.loadRecent()
	l.loading.Set(true)
	go func() {
		apps, err := mygo.Shell.InstalledApps()
		if err != nil {
			log.Print(err)
		}
		l.win.Update(func() {
			l.apps.Set(apps)
			l.loading.Set(false)
		})
	}()
}

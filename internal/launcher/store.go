package launcher

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// recentFile is where the items opened last are kept, in the user's data
// directory. The file name predates the vault: it is still recent-apps.json
// so an existing file is replaced rather than orphaned.
func (l *Launcher) recentFile() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "recent-apps.json")
}

// loadRecent reads the items opened last. It is called as the panel shows.
func (l *Launcher) loadRecent() {
	p := l.recentFile()
	if p == "" {
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return // none yet: the first run
	}
	var ids []string
	if json.Unmarshal(data, &ids) == nil {
		l.recent.Set(ids)
	}
}

// saveRecent keeps the items opened last for the next launch.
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
		log.Printf("saving recent items: %v", err)
	}
}

// ClearRecent forgets the recently opened items both in memory and on disk.
func (l *Launcher) ClearRecent() {
	l.recent.Set(nil)
	p := l.recentFile()
	if p == "" {
		return
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		log.Printf("clearing recent items: %v", err)
	}
}

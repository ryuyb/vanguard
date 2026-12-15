package launcher

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// icon returns an app's icon, drawn for the sharpest display the first time
// it shows, and kept by path.
func (l *Launcher) icon(app mygo.InstalledApp) *ui.Bitmap {
	if b, ok := l.icons[app.Path]; ok {
		return b
	}
	scale := 1.0
	for _, d := range mygo.Screen.Displays() {
		scale = max(scale, d.ScaleFactor)
	}
	var bitmap *ui.Bitmap
	// A nil bitmap leaves the row its initial, which keeps its height.
	if data, err := mygo.Shell.FileIcon(app.Path, int(iconSize*scale)); err == nil {
		bitmap, _ = ui.DecodeBitmap(data)
	}
	l.icons[app.Path] = bitmap
	return bitmap
}

// where says where an app is, shortly: its folder under the home directory
// or a system folder, or its path without the leading slash.
func where(app mygo.InstalledApp) string {
	dir := filepath.Dir(app.Path)
	// A prefix alone is not the home directory: /Users/ryuyb2 starts with
	// /Users/ryuyb, and is someone else's.
	if home, err := os.UserHomeDir(); err == nil && within(dir, home) {
		return "~" + dir[len(home):]
	}
	for _, system := range []string{
		"/System/Applications",
		"/System/Library/CoreServices/Applications",
		"/System/Library/CoreServices",
	} {
		if within(dir, system) {
			return "System" + dir[len(system):]
		}
	}
	return strings.TrimPrefix(dir, "/")
}

// within reports whether dir is base or lies under it, by path segments.
func within(dir, base string) bool {
	rest, ok := strings.CutPrefix(dir, base)
	return ok && (rest == "" || rest[0] == '/')
}

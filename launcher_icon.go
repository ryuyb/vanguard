package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// icon returns an app's icon, drawn for the sharpest display the first time
// it shows, and kept by path.
func (l *launcher) icon(app mygo.InstalledApp) *ui.Bitmap {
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
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(dir, home) {
		return "~" + dir[len(home):]
	}
	for _, system := range []string{
		"/System/Applications",
		"/System/Library/CoreServices/Applications",
		"/System/Library/CoreServices",
	} {
		if rest, ok := strings.CutPrefix(dir, system); ok {
			return "System" + rest
		}
	}
	return strings.TrimPrefix(dir, "/")
}

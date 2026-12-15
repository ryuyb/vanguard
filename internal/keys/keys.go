// Package keys spells keyboard accelerators the way the platform writes
// them, for the keycaps the window shows.
package keys

import (
	"runtime"
	"strings"
)

// keyGlyphs writes the modifiers the way macOS does.
var keyGlyphs = strings.NewReplacer(
	"CmdOrCtrl+", "⌘", "Cmd+", "⌘", "Ctrl+", "⌃",
	"Alt+", "⌥", "Shift+", "⇧",
)

// windowsKeys writes the modifiers the way Windows does: Ctrl+Shift+Space.
var windowsKeys = strings.NewReplacer(
	"CmdOrCtrl+", "Ctrl+", "Cmd+", "Win+", "Ctrl+", "Ctrl+",
	"Alt+", "Alt+", "Shift+", "Shift+",
)

// Keys spells the shortcut the way the platform writes it: ⌘⇧Space on
// macOS, Ctrl+Shift+Space on Windows, and the plain accelerator elsewhere.
func Keys(acc string) string {
	switch runtime.GOOS {
	case "darwin":
		return keyGlyphs.Replace(acc)
	case "windows":
		return windowsKeys.Replace(acc)
	}
	return acc
}

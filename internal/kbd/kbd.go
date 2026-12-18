// Package kbd draws keyboard shortcuts as keycaps: the main window's ⌘K
// hint, the quick-access panel's footer and the keys beside the fields a
// shortcut copies. A keycap is only a picture of a key; binding one is the
// caller's, with ui.Shortcut.
package kbd

import (
	"runtime"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	capBg     = s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(255, 255, 255, 0.09))
	capBorder = s.LightDark(s.RGBA(15, 23, 42, 0.09), s.RGBA(255, 255, 255, 0.11))
	capText   = s.LightDark(s.RGBA(17, 24, 39, 0.60), s.RGBA(243, 245, 248, 0.60))

	// capStyle is one key: a small mono label in a translucent hairline box
	// that sits naturally on both opaque chrome and vibrant glass.
	capStyle = s.Of(
		s.FontSize(10), s.Font("SF Mono"), s.FontWeight(s.Medium),
		s.TextColor(capText), s.Padding(1, 5), s.Radius(4),
		s.Background(capBg), s.BorderWidth(0.5), s.BorderColor(capBorder),
		s.NoShrink(true),
	)
	capsRow = s.Of(s.Direction(s.Horizontal), s.Gap(3), s.Align(s.Center), s.NoShrink(true))
	hintRow = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.NoShrink(true))
	hintTxt = s.Of(s.FontSize(11), s.TextColor(capText), s.SingleLine(true))
)

// Key draws one keycap showing label as given: "⌘K", "esc", "↑↓", or a
// spelling from internal/keys.
func Key(label string) ui.Element {
	return ui.Text(label).Style(capStyle)
}

// Combo draws a shortcut's keys, one cap each: ⇧ ⌘ C on macOS, Ctrl Shift C
// elsewhere, in the order the platform's menus write them. A shortcut with
// no modifier, as → or esc, is one cap.
func Combo(mods ui.Modifiers, key ui.Key) ui.Element {
	return ui.Row().Style(capsRow).Children(func() {
		for _, part := range parts(mods, key) {
			Key(part)
		}
	})
}

// Hint is a shortcut with what it does: [⌘C] Username. An empty label
// leaves the keys alone, as a bare [esc].
func Hint(mods ui.Modifiers, key ui.Key, label string) ui.Element {
	return ui.Row().Style(hintRow).Children(func() {
		Combo(mods, key)
		if label != "" {
			ui.Text(label).Style(hintTxt)
		}
	})
}

// Binding is one key of a hint, with its modifiers.
type Binding struct {
	Mods ui.Modifiers
	Key  ui.Key
}

// HintKeys is several keys that do the same thing, each its own cap, with
// what they do: [←] [⎋] Back, [↑] [↓] Choose field.
func HintKeys(label string, keys ...Binding) ui.Element {
	return ui.Row().Style(hintRow).Children(func() {
		for _, k := range keys {
			Combo(k.Mods, k.Key)
		}
		if label != "" {
			ui.Text(label).Style(hintTxt)
		}
	})
}

// parts splits a shortcut into the labels of its keys: on macOS the leading
// modifiers (⌃⌥⇧⌘) each a cap and the rest the key, kept whole so F1 and ↩
// stay one; elsewhere the "+"-separated parts, as Ctrl+Shift+C.
func parts(mods ui.Modifiers, key ui.Key) []string {
	text := ui.ShortcutText(mods, key)
	if text == "" {
		return nil
	}
	if runtime.GOOS != "darwin" {
		return strings.Split(text, "+")
	}
	var out []string
	for len(text) > 0 {
		r, n := utf8.DecodeRuneInString(text)
		if strings.ContainsRune("⌃⌥⇧⌘", r) {
			out = append(out, string(r))
			text = text[n:]
			continue
		}
		out = append(out, text) // the key itself: C, F1, ↩, →
		break
	}
	return out
}

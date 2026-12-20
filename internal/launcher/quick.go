package launcher

import (
	"strings"

	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// quickKind is a field the copy shortcuts take, named by what it is on the
// item rather than by the field's label.
type quickKind string

const (
	quickUsername quickKind = "username"
	quickPassword quickKind = "password"
	quickOTP      quickKind = "otp"
)

// quickKey is one of the copy shortcuts: the keys that take it, the field
// they copy, and the words the footer says it by.
type quickKey struct {
	kind quickKind
	mods ui.Modifiers
	key  ui.Key
	// label names the key in the list page's footer: "Username".
	label func() string
	// note names what the shortcut copies, in the footer's flash: "✓ Copied
	// username".
	note func() string
}

// text is the shortcut's label in the language the app shows now.
func (q quickKey) text() string { return q.label() }

// noteText is what the footer's flash says the shortcut copied.
func (q quickKey) noteText() string { return q.note() }

// quickKeys are the copy shortcuts, in the order the footer names them:
// Cmd+C copies the username, Cmd+Shift+C the password, Cmd+T the current
// one-time code. They work on both pages: on the list they take the chosen
// row's item, on the detail page the item shown.
var quickKeys = [...]quickKey{
	{quickUsername, ui.Cmd, ui.KeyC, locales.QaQuickUsername, locales.QaFieldUsername},
	{quickPassword, ui.Cmd | ui.Shift, ui.KeyC, locales.QaQuickPassword, locales.QaFieldPassword},
	{quickOTP, ui.Cmd, ui.KeyT, locales.QaQuickOTP, locales.QaFieldOneTimeCode},
}

// quickFor is the quick shortcut of a field's kind, if one takes it.
func quickFor(kind quickKind) (quickKey, bool) {
	for _, q := range quickKeys {
		if q.kind == kind {
			return q, true
		}
	}
	return quickKey{}, false
}

// quickTarget is the field shortcut q copies, with the item it belongs to
// and the field's index: the item the detail page shows while it shows,
// else the chosen row on the list. False when the item has no such field —
// a card holds no password — or nothing is chosen.
func (l *Launcher) quickTarget(q quickKind) (c vault.Cipher, idx int, f detailField, ok bool) {
	if l.detailID.Get() != "" {
		c = l.detail.Get()
		for i, f := range detailFields(c) {
			if f.quick == q && !f.noCopy {
				return c, i, f, true
			}
		}
		return vault.Cipher{}, 0, detailField{}, false
	}
	results := l.results.Get()
	i := slicesIndexCipher(results, l.chosen.Get())
	if i < 0 {
		return vault.Cipher{}, 0, detailField{}, false
	}
	c = results[i]
	for _, f := range detailFields(c) {
		if f.quick == q && !f.noCopy {
			return c, -1, f, true
		}
	}
	return vault.Cipher{}, 0, detailField{}, false
}

// quickCopy copies the field shortcut q takes. On the detail page the mark
// is that of the field's own row, so its copy button flashes its check;
// on the list the mark is the shortcut's, and the footer says what was
// copied.
func (l *Launcher) quickCopy(q quickKind) {
	c, idx, f, ok := l.quickTarget(q)
	if !ok {
		return
	}
	doCopy := func() {
		key := "quick:" + string(q)
		if idx >= 0 {
			key = detailKey(c.ID, idx)
			l.fieldSel.Set(idx)
			if idx < len(l.fieldEls) && l.fieldEls[idx].Valid() {
				l.fieldEls[idx].ScrollIntoView(ui.ScrollIntoViewOptions{Align: 0, Animation: &ui.Smooth})
			}
		}
		l.copyToClipboard(fieldCopyText(f), key, f.isSecret())
	}
	if q == quickPassword || q == quickOTP {
		l.requireReprompt(c, doCopy)
		return
	}
	doCopy()
}

// listKey takes the copy shortcuts as the search field sees them, before
// the field takes the key itself: Cmd+C copies the chosen item's username,
// Cmd+Shift+C its password, Cmd+T its one-time code. Cmd+C with text
// selected in the field is left to the field, which copies the selection,
// as a text field does; that is the only key here the field would take.
func (l *Launcher) listKey(k ui.TextKey) bool {
	for _, q := range quickKeys {
		if k.Key != q.key || k.Mods != q.mods {
			continue
		}
		if q.kind == quickUsername {
			if a, b := l.input.TextSelection(); a != b {
				return false
			}
		}
		l.quickCopy(q.kind)
		return true
	}
	return false
}

// quickNote is the list footer's word on the copy just made — "✓ Copied
// username" — or empty when none flashed, or the detail page shows, whose
// footer says so itself.
func (l *Launcher) quickNote() string {
	if l.detailID.Get() != "" {
		return ""
	}
	kind, ok := strings.CutPrefix(l.copied.Get(), "quick:")
	if !ok {
		return ""
	}
	q, ok := quickFor(quickKind(kind))
	if !ok {
		return ""
	}
	return locales.QaCopiedField(q.noteText())
}

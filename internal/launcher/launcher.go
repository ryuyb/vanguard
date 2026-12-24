package launcher

import (
	"log"

	"vanguard/internal/autopaste"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// AccountScope names one unlocked account for cross-account filtering in Quick Access.
type AccountScope struct {
	ID    string
	Label string
	Host  string
}

// Security summary states Quick Access shows on its shield button.
const (
	SecurityHidden   = "hidden"
	SecurityEmpty    = "empty"
	SecurityFinding  = "finding"
	SecurityPassed   = "passed"
	SecurityChecking = "checking"
	SecurityNeutral  = "unchecked"
)

// Launcher is the quick-access panel the shortcut summons: a search field
// over the vault. Summoned with nothing typed, it shows the items opened
// last; typing searches every item's name, username, websites and notes.
//
// The view is in view.go, the search in search.go, and the items used last
// in store.go.
type Launcher struct {
	win     *mygo.Window
	viewCtx *ui.Context
	input   *ui.TextInputElement

	vault   *ui.Signal[vault.Vault]
	enabled func() bool
	choose  func(vault.Cipher)

	query   *ui.Signal[string]
	results *ui.Memo[[]vault.Cipher]
	chosen  *ui.Signal[string]
	list    *ui.ListElement[vault.Cipher, string]

	// recent are the IDs of the items opened last, newest first, as the
	// disk keeps them. It is a signal: find reads it, and choosing an item
	// changes the rows without the vault changing.
	recent *ui.Signal[[]string]
	// detailID is the item whose detail page shows: empty on the list page,
	// set when → is pressed on the chosen item, cleared by ← or Escape.
	detailID *ui.Signal[string]
	// detail is the cipher of detailID, the zero cipher when it is gone.
	detail *ui.Memo[vault.Cipher]
	// copied is the key of the row whose field was just copied, for the
	// flash its check mark and the footer's note; copiedNote overrides the
	// default "✓ Copied" footer message when non-empty; cancelCopy stops the
	// timer that clears it.
	copied     *ui.Signal[string]
	copiedNote *ui.Signal[string]
	cancelCopy func()
	// Paster handles pasting detail fields into the previously focused app.
	Paster             autopaste.Paster
	pasteReady         *ui.Signal[bool]
	permissionPrompted bool
	// revealed says which secrets show, by field key.
	revealed map[string]*ui.Signal[bool]
	// fieldSel is the index of the field ↑↓ chose on the detail page; -1
	// when none is chosen. fieldEls are the field rows as the detail page
	// drew them, so the chosen one scrolls into view.
	fieldSel *ui.Signal[int]
	fieldEls []ui.Element
	// size steps the panel's height to its rows.
	size *sizer
	// Quitting is set while the app quits, when the panel closes rather
	// than hides.
	Quitting bool

	// OnCopy runs after the panel copies a field to the clipboard, so the
	// app can schedule automatic clipboard clearing.
	OnCopy func(text string)

	// VerifyPassword verifies the user's master password for Reprompt-protected
	// items and calls done with the verification outcome.
	VerifyPassword func(password string, done func(ok bool))

	// Optional multi-account hooks: when Accounts returns more than one
	// unlocked account, Quick Access lets Tab cycle the active account scope
	// and shows a subtle account label on each row.
	Accounts     func() []AccountScope
	AccountOf    func(cipherID string) string
	AccountBadge func(cipherID string) string
	accountScope *ui.Signal[string]

	// Optional security watchtower hooks: SecuritySummary reports the
	// pending check count (1–4) and state for the shield button;
	// SecurityRev is bumped by the app when the summary or item hints
	// change so the panel re-renders. OpenSecurity opens the main window's
	// report; ItemSecurity returns the compact safety hint for one item,
	// and OpenSecurityItem opens that item from the report.
	SecurityRev      *ui.Signal[int]
	SecuritySummary  func() (count int, state string)
	OpenSecurity     func()
	ItemSecurity     func(cipherID string) (text, tone string)
	OpenSecurityItem func(cipherID string)
	OnShow           func()

	// Optional website icon hooks: when enabled in Preferences, WebsiteIcon
	// resolves a login cipher's cached website logo and WebsiteIconRev bumps
	// whenever icons arrive or the preference toggles.
	WebsiteIconRev *ui.Signal[int]
	WebsiteIcon    func(c vault.Cipher) ui.ImageSource

	repromptItem       *ui.Signal[*vault.Cipher]
	repromptAction     func()
	repromptInput      *ui.Signal[string]
	repromptErr        *ui.Signal[string]
	repromptBusy       *ui.Signal[bool]
	repromptUnlockedID string

	registeredShortcut string
	suspendedShortcut  string

	// hide hides the panel: the window's, but in tests.
	hide func()
}

const (
	Shortcut = "CmdOrCtrl+Shift+Space"
	// recentLimit is how many items the panel shows before a search.
	recentLimit = 8
	iconSize    = 26 // DIPs

	panelWidth = 680
	// The panel is as tall as its rows, within bounds: one row is never
	// taller than it needs, and a long list stops at maxHeight and scrolls.
	//
	// minHeight floors the height, though the chrome alone is taller than
	// it: it is the guard for a smaller chrome, and the height the window is
	// made at before it is sized to its rows.
	minHeight = 150
	maxHeight = 520

	// The heights of the parts that do not change with the rows, in DIPs,
	// as they measure: the search row and its rule, the footer and its
	// rule, and the list's padding above and below its rows. They are
	// measured from the drawn panel: change a padding or a font size above
	// and they change with it.
	chromeHeight = 79 + 33 + 16
	rowHeight    = 46
	// sectionHeight is the rule and label above the items used last, which
	// a search does not show.
	sectionHeight = 29
)

// New makes the panel over v: enabled reports whether the vault can be
// searched (it is open and unlocked), and choose opens the item picked.
func New(v *ui.Signal[vault.Vault], enabled func() bool, choose func(vault.Cipher)) *Launcher {
	l := &Launcher{
		vault:         v,
		enabled:       enabled,
		choose:        choose,
		query:         ui.NewSignal(""),
		chosen:        ui.NewSignal(""),
		detailID:      ui.NewSignal(""),
		copied:        ui.NewSignal(""),
		copiedNote:    ui.NewSignal(""),
		pasteReady:    ui.NewSignal(false),
		revealed:      map[string]*ui.Signal[bool]{},
		fieldSel:      ui.NewSignal(-1),
		recent:        ui.NewSignalFunc[[]string](nil, sameStrings),
		repromptItem:  ui.NewSignal[*vault.Cipher](nil),
		repromptInput: ui.NewSignal(""),
		repromptErr:   ui.NewSignal(""),
		repromptBusy:  ui.NewSignal(false),
		accountScope:  ui.NewSignal(""),
	}
	l.detail = ui.NewMemoFunc(l.detailCipher, sameCipherValue)
	l.hide = func() {
		// Hiding masks any revealed secrets, forgets any temporary reprompt
		// unlock, and cancels any pending copy flash, while preserving the
		// active detail page for non-reprompt items.
		l.resetReveal()
		l.repromptUnlockedID = ""
		l.repromptItem.Set(nil)
		l.repromptAction = nil
		l.repromptInput.Set("")
		l.repromptErr.Set("")
		l.repromptBusy.Set(false)
		if id := l.detailID.Peek(); id != "" {
			if c := l.detail.Peek(); c.Reprompt != 0 {
				l.resetDetail()
			}
		}
		l.copied.Set("")
		l.copiedNote.Set("")
		if l.cancelCopy != nil {
			l.cancelCopy()
			l.cancelCopy = nil
		}
		if l.win != nil {
			l.win.Hide()
		}
	}
	return l
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// HeightFor is the panel's height for n rows: as tall as them, and no
// taller than maxHeight, where a longer list scrolls within it. cols > 0
// keeps the heading's room above the recent items.
func HeightFor(rows, cols int) int {
	h := chromeHeight + rows*rowHeight
	if cols > 0 {
		h += sectionHeight
	}
	return max(minHeight, min(h, maxHeight))
}

// Fit tells the sizer the height the rows ask for, or the detail page's
// height while it shows, which steps the panel towards it, keeping its top
// where it is so that it grows and shrinks downwards, as Spotlight does.
func (l *Launcher) Fit() {
	if l.size == nil {
		return
	}
	if l.repromptItem.Peek() != nil {
		l.size.Want(repromptHeight)
		return
	}
	if id := l.detailID.Peek(); id != "" {
		if c := l.detail.Peek(); c.ID != "" {
			l.size.Want(l.detailHeightFor(c))
			return
		}
	}
	rows, cols := len(l.results.Peek()), 0
	if l.query.Peek() == "" {
		cols = 1 // the recent items keep their heading
	}
	l.size.Want(HeightFor(rows, cols))
}

// Show puts the panel on the display the pointer is on, a third of the way
// down as Spotlight does. If the panel was hidden on an item's detail page
// (for example, after copying a field), it reopens directly on that detail
// page with the search query and field selection preserved.
func (l *Launcher) Show() {
	l.refreshPasteTarget()
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	// Stop the step before anything changes the height, so the panel opens
	// at its size rather than growing to it from the last one.
	l.size.Stop()
	if l.canResumeDetail() {
		h := l.detailHeightFor(l.detail.Peek())
		l.win.SetBounds(mygo.Rectangle{
			X:      d.WorkArea.X + (d.WorkArea.Width-panelWidth)/2,
			Y:      d.WorkArea.Y + (d.WorkArea.Height-h)/3,
			Width:  panelWidth,
			Height: h,
		})
		l.size.Sync(h)
		l.win.Show()
		l.win.Focus()
		l.notifyShown()
		return
	}
	l.resetDetail()
	l.query.Set("")
	l.loadRecent()
	h := HeightFor(len(l.results.Peek()), 1)
	l.win.SetBounds(mygo.Rectangle{
		X:      d.WorkArea.X + (d.WorkArea.Width-panelWidth)/2,
		Y:      d.WorkArea.Y + (d.WorkArea.Height-h)/3,
		Width:  panelWidth,
		Height: h,
	})
	// The rows, and the query, set the height it opens at: tell the sizer
	// so it steps from there, not from whatever it last asked for.
	l.size.Sync(h)
	l.input.Focus()
	l.win.Show()
	l.win.Focus()
	l.notifyShown()
}

func (l *Launcher) notifyShown() {
	if l.OnShow != nil {
		l.OnShow()
	}
}

// refreshPasteTarget captures the foreground external application before the
// panel shows so Enter on Username, Password, or One-time code can paste back
// into the active input field.
func (l *Launcher) refreshPasteTarget() {
	if l.Paster == nil {
		l.pasteReady.Set(false)
		return
	}
	st := l.Paster.Status()
	hasTarget := false
	if st.Supported {
		hasTarget = l.Paster.CaptureTarget()
	}
	l.pasteReady.Set(st.Supported && hasTarget)
}

// canResumeDetail reports whether reopening the panel should stay on the
// current detail page instead of resetting to a fresh search.
func (l *Launcher) canResumeDetail() bool {
	if l.detailID.Peek() == "" {
		return false
	}
	if l.enabled != nil && !l.enabled() {
		return false
	}
	return l.detail.Peek().ID != ""
}

// Toggle shows the panel, or hides it when it shows.
func (l *Launcher) Toggle() {
	if l.win.IsVisible() {
		l.hide()
		return
	}
	l.Show()
}

// Register binds the default shortcut that summons the panel.
func (l *Launcher) Register() {
	if err := l.SetShortcut(true, Shortcut); err != nil {
		log.Printf("shortcut %s: %v", Shortcut, err)
	}
}

// SetShortcut enables, disables, or updates the global shortcut that toggles
// the panel. If registering the new shortcut fails, any previously active
// shortcut is restored and the error is returned.
func (l *Launcher) SetShortcut(enabled bool, acc string) error {
	l.suspendedShortcut = ""
	if !enabled {
		if l.registeredShortcut != "" {
			mygo.GlobalShortcut.Unregister(l.registeredShortcut)
			l.registeredShortcut = ""
		}
		return nil
	}
	if acc == "" {
		acc = Shortcut
	}
	if acc == l.registeredShortcut {
		return nil
	}
	prev := l.registeredShortcut
	if prev != "" {
		mygo.GlobalShortcut.Unregister(prev)
		l.registeredShortcut = ""
	}
	if err := mygo.GlobalShortcut.Register(acc, l.Toggle); err != nil {
		if prev != "" {
			if rerr := mygo.GlobalShortcut.Register(prev, l.Toggle); rerr == nil {
				l.registeredShortcut = prev
			}
		}
		return err
	}
	l.registeredShortcut = acc
	return nil
}

// SuspendShortcut temporarily unregisters the active global shortcut while
// the preferences recorder captures a new key combination.
func (l *Launcher) SuspendShortcut() {
	if l.registeredShortcut == "" {
		return
	}
	l.suspendedShortcut = l.registeredShortcut
	mygo.GlobalShortcut.Unregister(l.registeredShortcut)
	l.registeredShortcut = ""
}

// ResumeShortcut restores the shortcut suspended by SuspendShortcut if no new
// shortcut replaced it.
func (l *Launcher) ResumeShortcut() {
	if l.suspendedShortcut == "" || l.registeredShortcut != "" {
		l.suspendedShortcut = ""
		return
	}
	acc := l.suspendedShortcut
	l.suspendedShortcut = ""
	if err := mygo.GlobalShortcut.Register(acc, l.Toggle); err == nil {
		l.registeredShortcut = acc
	} else {
		log.Printf("restoring shortcut %s: %v", acc, err)
	}
}

// Ready makes the panel, hidden, and binds the default shortcut.
func (l *Launcher) Ready() {
	l.ReadyWith(true, Shortcut)
}

// ReadyWith makes the panel, hidden, and applies the initial shortcut setting.
func (l *Launcher) ReadyWith(enabled bool, acc string) {
	l.win = mygo.NewWindow(mygo.WindowOptions{
		Title:         locales.WindowQuickAccess(),
		Width:         panelWidth,
		Height:        minHeight, // sized to its rows as it shows
		Hidden:        true,
		Panel:         true,
		Frameless:     true,
		Transparent:   true,
		Vibrancy:      mygo.VibrancyGlass,
		CornerRadius:  16,
		DisableResize: true,
		Content:       ui.View(l.view),
	})
	// The panel's title is set once, so it follows the language as the app's
	// changes.
	mygo.App.OnLocaleChanged(func(string) {
		if l.win != nil {
			l.win.SetTitle(locales.WindowQuickAccess())
		}
	})
	l.win.OnClose(func(e *mygo.CloseEvent) {
		if l.Quitting {
			return
		}
		e.PreventDefault()
		l.hide()
	})
	l.win.OnBlur(l.hide)
	if err := l.SetShortcut(enabled, acc); err != nil {
		log.Printf("shortcut %s: %v", acc, err)
	}
}

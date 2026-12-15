package main

import (
	"fmt"
	"strings"
	"time"
	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"vanguard/internal/keys"
)

// sshKeyColor and noteColor name the accent of the two types the theme's
// palette has no color for: an SSH key's violet and a note's teal, each a
// pair for the light and the dark appearance.
var (
	sshKeyColor = s.LightDark(s.Hex("#7c3aed"), s.Hex("#a78bfa"))
	noteColor   = s.LightDark(s.Hex("#0d9488"), s.Hex("#2dd4bf"))
)

// typeColor is the color of a type: its icon in the list and the detail
// header, and the tint of its tile.
func typeColor(t vault.CipherType) s.Color {
	switch t {
	case vault.TypeLogin:
		return s.Palette.Accent
	case vault.TypeCard:
		return s.Palette.Warning
	case vault.TypeIdentity:
		return s.Palette.Success
	case vault.TypeSSHKey:
		return sshKeyColor
	case vault.TypeNote:
		return noteColor
	}
	return s.Palette.TextMuted
}

var (
	root = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background))

	// The top bar spans the window above all three columns, and drags it.
	// It is the sidebar's color, so the rail runs up into it as a
	// sidebar does in a window with a unified toolbar.
	topBar = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Height(44), s.Padding(0, 10, 0, 0), s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 0.5, 0), s.BorderColor(s.Palette.Border),
	)

	// The global search is a field on the bar: the window's own color on
	// its surface, a hairline border, and a keycap for the shortcut.
	globalSearch = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(false),
		s.Height(30), s.Padding(0, 9), s.Radius(8),
		s.Background(s.Palette.Background),
		s.BorderWidth(0.5), s.BorderColor(s.Palette.Border),
		s.Hover(s.BorderColor(s.Palette.BorderStrong)),
	)
	globalFieldOpen = s.Of(
		s.Width(s.Fill), s.Height(30), s.FontSize(12.5), s.Radius(8),
		s.PaddingLeft(28), s.Background(s.Palette.Background),
	)
	// The global search's results panel: a row per cipher found, the one
	// ↑ and ↓ chose tinted as the list's chosen row is.
	globalEmpty = s.Of(
		s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8, 10),
	)
	globalHintLine = s.Of(
		s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Padding(4, 10, 3, 10),
	)
	globalResult = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Padding(5, 8), s.Radius(6), s.SingleLine(true),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	globalResultOn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Padding(5, 8), s.Radius(6), s.SingleLine(true),
		s.Background(s.Palette.Accent.Alpha(0.12)),
	)
	globalResultTile = s.Of(
		s.Width(24), s.Height(24), s.Radius(7), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
	)
	globalResultName = s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.SingleLine(true))
	globalResultSub  = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	globalHint       = s.Of(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(0), s.SingleLine(true))
	keycap           = s.Of(
		s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Padding(1, 5), s.Radius(4),
		s.Background(s.Palette.Surface), s.BorderWidth(0.5), s.BorderColor(s.Palette.Border),
		s.NoShrink(true),
	)

	userChip = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true),
		s.Padding(3, 9, 3, 3), s.Radius(99),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	userName = s.Of(s.FontSize(12), s.FontWeight(s.Medium))

	/* the rail */

	rail = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Padding(4, 0, 10, 0),
		s.Background(s.Palette.Surface),
	)
	railSection = s.Of(
		s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted),
		s.LetterSpacing(0.3), s.Padding(16, 12, 4, 12),
	)
	// railSectionRow heads a section that has an action, as Folders has.
	railSectionRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Padding(16, 8, 4, 12),
	)
	railSectionText = s.Of(
		s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted),
		s.LetterSpacing(0.3),
	)
	railAction = s.Of(
		s.Width(20), s.Height(20), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(5), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
	)
	railItem = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Height(30), s.Padding(6, 10), s.Margin(0, 8), s.Radius(7),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	railItemOn = s.Of(
		railItem, s.Background(s.Palette.Accent), s.Hover(s.Background(s.Palette.Accent)),
	)
	railLabel   = s.Of(s.FontSize(13), s.SingleLine(true))
	railLabelOn = s.Of(railLabel, s.TextColor(s.Palette.AccentText), s.FontWeight(s.Medium))
	railCount   = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	railCountOn = s.Of(railCount, s.TextColor(s.Palette.AccentText), s.Opacity(0.8))
	// railTree holds a folder and its subfolders, each row indented by its
	// depth; the chevron toggles a folder open or closed.
	railTree      = s.Of(s.Direction(s.Vertical))
	chevronButton = s.Of(
		s.Width(16), s.Height(20), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(4), s.Hover(s.Background(s.Palette.SurfacePressed)),
	)
	chevronSpacer = s.Of(s.Width(16), s.Height(20), s.NoShrink(true))

	/* the middle column */

	column = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background))

	searchRow   = s.Of(s.Padding(10, 10, 0, 10))
	searchField = s.Of(
		s.Height(28), s.FontSize(12.5), s.Radius(7),
		s.Background(s.Palette.Surface), s.BorderColor(s.Transparent),
		s.Hover(s.BorderColor(s.Palette.Border)),
		s.Focused(s.BorderColor(s.Palette.Accent), s.Background(s.Palette.Background)),
	)

	// The type filter is a segmented icon picker, one segment per type.
	chipTrack = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2),
		s.Height(30), s.Padding(2), s.Margin(4, 10, 0, 10), s.Radius(8),
		s.Background(s.Palette.Surface),
	)
	chip = s.Of(
		s.Grow(1), s.Basis(0), s.Height(24), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(6), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)),
	)
	chipOn = s.Of(
		s.Grow(1), s.Basis(0), s.Height(24), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(6), s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText),
		s.Hover(s.Background(s.Palette.Accent)),
	)

	listHead  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(8, 14, 6, 14))
	listTitle = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.SingleLine(true))
	listCount = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))

	rowBase = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Padding(6, 8), s.Radius(8),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	// A chosen row is a tint of the accent, not the accent itself: the
	// rail keeps the solid fill for where one is in the vault.
	rowOn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Padding(6, 8), s.Radius(8),
		s.Background(s.Palette.Accent.Alpha(0.12)),
	)
	rowTile = s.Of(
		s.Width(30), s.Height(30), s.Radius(8), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
	)
	rowName = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true))
	rowSub  = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	// rowStar is the row's favorite toggle: its star shows on the row's
	// hover even while the item is not a favorite, so a click is one reach
	// away.
	rowStar = s.Of(
		s.Width(22), s.Height(22), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(5), s.Hover(s.Background(s.Palette.SurfacePressed)),
	)
	// rowStarIdle is the star of an item that is not a favorite: it shows
	// as the row is hovered, so the row stays clean until then.
	rowStarIdle = s.Of(rowStar, s.Opacity(0), s.GroupHover(s.Opacity(1)))

	listBox = s.Of(s.Grow(1), s.Basis(0), s.Padding(0, 6, 8, 6))

	emptyState = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
		s.Gap(8), s.Padding(24),
	)
	emptyTile = s.Of(
		s.Width(72), s.Height(72), s.Radius(18), s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Palette.Surface),
	)
	mutedText  = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	emptyTitle = s.Of(s.FontSize(14), s.FontWeight(s.Medium))

	/* the detail pane */

	detail = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Basis(0),
		s.Background(s.Palette.Background),
	)

	// The pane's content keeps a readable measure: on a wide window it
	// centers instead of spanning the whole column.
	contentCol = s.Of(
		s.Width(s.Fill), s.MaxWidth(680), s.AlignSelf(s.Center),
		s.Gap(14), s.Padding(0, 28, 8, 28),
	)

	// The hero's right padding makes up the card's inset (its border and
	// row padding) so that its buttons end at the same place as the card
	// rows' actions.
	hero = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14),
		s.Width(s.Fill), s.MaxWidth(680), s.AlignSelf(s.Center),
		s.Padding(22, 42.5, 18, 28),
	)
	heroTile = s.Of(
		s.Width(54), s.Height(54), s.Radius(14), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
	)
	heroTitle = s.Of(s.FontSize(23), s.FontWeight(s.Semibold), s.SingleLine(true))
	heroSub   = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))

	// The first group is a card; the rest are cards too, one per group, as
	// a vault's client lays a login out.
	fieldCard = s.Of(
		s.Width(s.Fill), s.BorderWidth(0.5), s.BorderColor(s.Palette.Border),
		s.Radius(10), s.Overflow(s.Clip), s.Background(s.Palette.Background),
	)
	cardRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Padding(10, 14),
		s.BorderWidth(0.5, 0, 0, 0), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	cardRowFirst = s.Of(cardRow, s.BorderWidth(0))

	// The label is small, quiet and above the value: the value is what one
	// reads first.
	fieldLabel   = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.LetterSpacing(0.2), s.SingleLine(true))
	fieldValue   = s.Of(s.FontSize(16), s.SingleLine(true))
	fieldValueSm = s.Of(s.FontSize(15), s.SingleLine(true))
	fieldMono    = s.Of(s.FontSize(14.5), s.Font("SF Mono"), s.SingleLine(true))
	fieldWrap    = s.Of(s.FontSize(14), s.LineHeight(1.55))

	// The row's right end is one slot: the adorn a row keeps showing (a
	// password's strength, a code's dial, a match badge) and its actions
	// share the same right edge. On hover the adorn hides and the actions
	// appear in its place, so nothing shifts and every right edge lines up.
	rowSlot = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.End), s.NoShrink(true),
		s.Height(26), s.MinWidth(2*26+2),
	)
	// The adorn hides on hover only when the row has actions to replace it
	// with; a row that only reports a value keeps it.
	adornWrap      = s.Of(s.Align(s.Center), s.NoShrink(true))
	adornWrapHover = s.Of(adornWrap, s.GroupHover(s.Opacity(0)))
	actionButton   = s.Of(
		s.Width(26), s.Height(26), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(6), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)),
	)
	// Absolute in the slot, flush right: the actions take no room in the
	// flow, so the slot is as wide as the adorn or two buttons, whichever
	// is wider, and both end at the same edge.
	fieldActions = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.End), s.Gap(2),
		s.Position(s.Absolute), s.Right(0), s.Top(0), s.Bottom(0),
		s.Width(2*26+2), s.Height(26), s.NoShrink(true),
		s.Opacity(0), s.GroupHover(s.Opacity(1)),
	)
	heroButton = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
		s.Height(28), s.Padding(0, 10), s.Radius(7),
		s.FontSize(12), s.FontWeight(s.Medium),
		s.BorderWidth(0.5), s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Background),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	// favButton is the hero's star: a click adds the item to favorites or
	// takes it out. A favorite's star is filled in the warning color.
	favButton = s.Of(
		s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(7), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
	)
	favButtonOn = s.Of(favButton, s.TextColor(s.Palette.Warning),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Warning)))

	metaLine = s.Of(
		s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center),
		s.Padding(10, 28, 12, 28), s.SingleLine(true),
		s.BorderWidth(0.5, 0, 0, 0), s.BorderColor(s.Palette.Border),
	)

	/* the user's menu */

	menuPanel = s.Of(s.Width(242), s.Padding(4))
	menuHead  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(10, 10, 11, 10))
	menuName  = s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true))
	menuEmail = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	menuItem  = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Padding(5, 10), s.Radius(6), s.FontSize(12.5),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	menuKey    = s.Of(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Font("SF Mono"))
	menuDanger = s.Of(menuItem, s.TextColor(s.Palette.Danger))

	menuStatus   = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(7, 10, 5, 10))
	statusDot    = s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Success))
	statusDotOff = s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.TextMuted))
)

// view makes the window's interface: the bar over everything, then the
// sections, the items of the chosen one, and the chosen item's fields.
func (a *app) view() {
	// Remember the window's context, so a goroutine that finishes a
	// request can post its result back to the window.
	a.ctx = ui.Current()
	// The screen follows the session: the log-in and sign-up forms, the
	// vault's columns, or the unlock form while the vault is locked. Each
	// branch is made anew as the screen changes, so the vault's shortcuts
	// and dialogs belong to the vault alone.
	ui.DynamicOn(a.authKey, func(key int) {
		switch key {
		case keyLogin:
			a.loginView()
		case keyRegister:
			a.registerView()
		case keyLocked:
			a.lockedView()
		default:
			a.vaultView()
		}
	})
}

// vaultView is the open vault: the top bar over the three columns, and
// the dialogs over them.
func (a *app) vaultView() {
	// ⌘K opens the vault-wide search, from anywhere in the window; ⌘N
	// starts a new item. ⌘L locks the vault, and ⇧⌘Q signs out.
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { a.globalOpen.Set(true) })
	ui.Shortcut(ui.Cmd, ui.KeyN, func() { a.newItem() })
	ui.Shortcut(ui.Cmd, ui.KeyL, a.lock)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyQ, a.signOut)

	ui.Column().Style(root).Children(func() {
		a.topBar()
		ui.Row().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Split(a.railWidth, a.rail, func() {
				ui.Split(a.listWidth, a.items, a.detailPane).
					Limits(ui.SplitLimits{FirstMin: 220, SecondMin: 300}).
					Style(s.Width(s.Fill), s.Height(s.Fill))
			}).Limits(ui.SplitLimits{FirstMin: 150, SecondMin: 220 + 1 + 300}).
				Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	})
	a.dialogs()
}

// topBar draws the window's bar: the room the traffic lights take, a global
// search, and the user. The bar drags the window, so the whole strip moves
// it, as a native title bar does.
func (a *app) topBar() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(topBar).Children(func() {
		// The traffic lights sit over the rail, so the bar keeps their
		// room: it is zero in full screen, where they hide.
		ui.Box().Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Width(bar.Get().Left+8), s.NoShrink(true))
		}))
		ui.Box().Style(
			s.Grow(1), s.Basis(0), s.Direction(s.Horizontal),
			s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			a.globalField()
		})
		a.syncIndicator()
		a.userChip()
		// On Windows the minimize, maximize and close buttons sit over the
		// top-right corner, so the bar keeps their room after the user
		// chip: it is zero on macOS and in full screen, where the controls
		// are elsewhere or hidden.
		ui.Box().Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Width(bar.Get().Right+8), s.NoShrink(true))
		}))
	})
}

// syncIndicator is the small status beside the user chip shown for a
// server session: a dot that is green while the push socket is up, the
// sync state, and the server's host. The local vault shows nothing.
func (a *app) syncIndicator() {
	ui.Show(func() bool { return a.session != nil }, func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
			s.Padding(2, 6, 2, 6), s.Radius(99)).Tooltip(func() string {
			if a.pushConnected.Get() {
				return "Connected to " + serverHost(a.account.Server)
			}
			return "Not receiving live updates"
		}).Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				base := s.Of(s.Width(6), s.Height(6), s.Radius(3))
				if a.pushConnected.Get() {
					return s.Of(base, s.Background(s.Palette.Success))
				}
				return s.Of(base, s.Background(s.Palette.TextMuted.Alpha(0.5)))
			}))
			ui.Text(func() string {
				if a.syncingSig.Get() {
					return "Syncing…"
				}
				if st := a.syncStatus.Get(); st != "" {
					return st
				}
				return serverHost(a.account.Server)
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
	})
}

// globalField is the search over the whole vault, whatever the filter is.
// Typing in it narrows every cipher, and the results show in a panel under
// the field: ↑ and ↓ move through them, Enter chooses the one they are on,
// and a click chooses any. It sits centered on the bar with a measure of
// its own, rather than spanning it.
func (a *app) globalField() {
	anchor := ui.Box().Style(s.Width(s.Fill), s.MaxWidth(460)).Children(func() {
		ui.Show(func() bool { return !a.globalOpen.Get() }, func() {
			ui.Row().Style(globalSearch).OnClick(func() { a.globalOpen.Set(true) }).Children(func() {
				ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text("Search all items").Style(globalHint)
				ui.Text(keys.Keys("CmdOrCtrl+K")).Style(keycap)
			})
		})
		ui.Show(a.globalOpen.Get, func() {
			ui.TextInput(a.globalQuery).
				Placeholder("Search all items").
				OnTextKey(func(k ui.TextKey) bool {
					if k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyEscape:
						a.closeGlobal()
						return true
					case ui.KeyDown:
						a.moveGlobal(1)
						return true
					case ui.KeyUp:
						a.moveGlobal(-1)
						return true
					case ui.KeyEnter:
						if c := a.globalChosen(); c.ID != "" {
							a.chooseGlobal(c)
						}
						return true
					}
					return false
				}).
				Label("Search all items").
				AutoFocus().
				Style(globalFieldOpen).Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(9), s.Top(0), s.Bottom(0), s.Align(s.Center)).Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
	})
	ui.Watch(a.globalOpen.Get, func(on, _ bool) {
		if !on {
			a.globalQuery.Set("")
			a.globalCursor.Set(0)
		}
	})
	ui.Watch(func() int { return len(a.globalResults.Get()) }, func(n, _ int) {
		if cur := a.globalCursor.Peek(); cur >= n {
			a.globalCursor.Set(max(n-1, 0))
		}
	})
	ui.Popover(anchor, a.globalOpen, a.globalPanel, ui.Placement{
		Side:       ui.SideBottom,
		Align:      s.Start,
		Offset:     4,
		MatchWidth: true,
	})
}

// globalPanel is the panel under the search field: the ciphers the query
// found, each a row that chooses it.
func (a *app) globalPanel(panel ui.Element) {
	panel.Style(s.Padding(4), s.Width(s.Fill))
	ui.Show(func() bool { return a.globalQuery.Get() == "" }, func() {
		ui.Text("Type to search names, usernames, websites, and notes.").Style(globalEmpty)
	})
	ui.Show(func() bool {
		return a.globalQuery.Get() != "" && len(a.globalResults.Get()) == 0
	}, func() {
		ui.Text("No items match").Style(globalEmpty)
	})
	ui.Show(func() bool {
		return a.globalQuery.Get() != "" && len(a.globalResults.Get()) > 0
	}, func() {
		ui.Show(func() bool { return len(a.globalResults.Get()) > 1 }, func() {
			ui.Text("Use ↑ ↓ to move, Enter to open").Style(globalHintLine)
		})
		ui.Column().Style(s.Gap(1)).Children(func() {
			ui.For(a.globalResults, func(c vault.Cipher) string { return c.ID }, func(c vault.Cipher) {
				cursor := func() int {
					cur := a.globalCursor.Get()
					if n := len(a.globalResults.Get()); cur >= n {
						return max(n-1, 0)
					}
					return cur
				}
				idx := func() int {
					for i, r := range a.globalResults.Get() {
						if r.ID == c.ID {
							return i
						}
					}
					return -1
				}
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if idx() == cursor() {
						return globalResultOn
					}
					return globalResult
				})).Role(ui.RoleButton).Label(c.Name).Focusable().
					OnClick(func() { a.chooseGlobal(c) }).Children(func() {
					fg := typeColor(c.Type)
					ui.Box().Style(globalResultTile, s.Background(fg.Alpha(0.13))).Children(func() {
						ui.Icon(typeIcon(c.Type)).Style(s.Width(13), s.Height(13), s.TextColor(fg))
					})
					ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
						ui.Text(c.Name).Style(globalResultName)
						ui.Text(func() string { return vault.Describe(c, a.vault.Get()) }).Style(globalResultSub)
					})
				})
			})
		})
	})
}

// closeGlobal closes the global search, clearing the query.
func (a *app) closeGlobal() {
	a.globalOpen.Set(false)
}

// moveGlobal moves the choice through the results by delta, wrapping.
func (a *app) moveGlobal(delta int) {
	n := len(a.globalResults.Peek())
	if n == 0 {
		return
	}
	cur := a.globalCursor.Peek()
	if cur >= n {
		cur = n - 1
	}
	a.globalCursor.Set((cur + delta + n) % n)
}

// globalChosen is the cipher the cursor is on, or the zero cipher when
// there are no results.
func (a *app) globalChosen() vault.Cipher {
	res := a.globalResults.Peek()
	if len(res) == 0 {
		return vault.Cipher{}
	}
	cur := a.globalCursor.Peek()
	if cur >= len(res) {
		cur = len(res) - 1
	}
	return res[cur]
}

// chooseGlobal opens c and closes the search.
func (a *app) chooseGlobal(c vault.Cipher) {
	a.selected.Set(c.ID)
	a.closeGlobal()
}

// userChip is the person the vault is open for, and the menu they act
// through: lock, sync, preferences, and the way out.
func (a *app) userChip() {
	open := a.userMenuOpen
	chip := ui.Row().Style(userChip).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		ui.Avatar(a.user.Name, nil).Style(s.Width(22), s.Height(22))
		ui.Text(a.user.Name).Style(userName)
		ui.Icon(chevronSVG).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.TextMuted))
	})
	ui.Popover(chip, open, a.userMenu, ui.Placement{Side: ui.SideBottom, Align: s.End})
}

// userMenu is the panel under the chip.
func (a *app) userMenu(panel ui.Element) {
	panel.Style(menuPanel)
	ui.Column().Children(func() {
		ui.Row().Style(menuHead).Children(func() {
			ui.Avatar(a.user.Name, nil).Style(s.Width(34), s.Height(34))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
				ui.Text(a.user.Name).Style(menuName)
				ui.Text(a.user.Email).Style(menuEmail)
			})
		})
		ui.Divider()
		ui.Row().Style(menuStatus).Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				if a.locked.Get() {
					return statusDotOff
				}
				return statusDot
			}))
			ui.Text(func() string {
				if a.locked.Get() {
					return "Locked"
				}
				if a.session != nil && a.syncStatus.Get() != "" {
					return "Unlocked · " + a.syncStatus.Get()
				}
				return "Unlocked"
			})
		})
		ui.Divider()
		a.menuEntry("Lock now", keys.Keys("CmdOrCtrl+L"), lockSVG, a.lock, false)
		a.menuEntry("Sync now", keys.Keys("CmdOrCtrl+R"), syncSVG, a.sync, false)
		ui.Divider()
		a.menuEntry("Preferences…", keys.Keys("CmdOrCtrl+,"), settingsSVG, a.preferences, false)
		a.menuEntry("About vanguard", "", infoSVG, a.about, false)
		ui.Divider()
		a.menuEntry("Sign out", keys.Keys("CmdOrCtrl+Shift+Q"), signOutSVG, a.signOut, true)
	})
}

// menuEntry is one line of the user's menu: its icon, its name, and the key
// that does the same, if one does.
func (a *app) menuEntry(label, key string, icon *ui.SVG, do func(), danger bool) {
	style := menuItem
	if danger {
		style = menuDanger
	}
	ui.Row().Style(style).OnClick(func() {
		a.userMenuOpen.Set(false)
		do()
	}).Children(func() {
		ui.Icon(icon).Style(s.Width(13), s.Height(13))
		ui.Text(label).Style(s.Grow(1), s.Basis(0))
		if key != "" {
			ui.Text(key).Style(menuKey)
		}
	})
}

// rail is the first column: the vault's sections, and its folders under
// them. A folder narrows what the section holds; the type filter narrows it
// again, so a folder's logins is both.
func (a *app) rail() {
	ui.Column().Style(rail).Children(func() {
		ui.Row().Style(railSectionRow).Children(func() {
			ui.Text("Vault").Style(railSectionText)
			a.railButton("New item", plusSVG, a.newItem)
		})
		a.railEntry(vault.ScopeAll, "All items")
		a.railEntry(vault.ScopeFavorites, "Favorites")
		// The Folders section shows even while it is empty, so a new
		// vault can make its first one.
		ui.Row().Style(railSectionRow).Children(func() {
			ui.Text("Folders").Style(railSectionText)
			a.railButton("New folder", plusSVG, a.newFolder)
		})
		ui.Column().Style(railTree).Children(func() {
			ui.For(func() []vault.FolderNode { return a.vault.Get().FolderTree() }, func(n vault.FolderNode) string {
				return n.Folder.ID
			}, func(n vault.FolderNode) {
				a.folderBranch(n)
			})
		})
		ui.Box().Style(s.Grow(1), s.Basis(0))
		ui.Divider().Style(s.Margin(0, 8, 6, 8))
		a.railEntry(vault.ScopeTrash, "Trash")
	})
}

// railButton is a small icon button on a section header, as the plus that
// adds an item or a folder.
func (a *app) railButton(label string, icon *ui.SVG, do func()) {
	ui.Box().Style(railAction).Tooltip(label).Label(label).Role(ui.RoleButton).Focusable().
		OnClick(do).Children(func() {
		ui.Icon(icon).Style(s.Width(13), s.Height(13))
	})
}

// railEntry is one section of the rail: its icon, its name, and how many
// ciphers it holds with the type filter's choice.
func (a *app) railEntry(sc vault.Scope, label string) {
	chosen := func() bool {
		return a.scope.Get() == sc && a.folder.Get() == ""
	}
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return railItemOn
		}
		return railItem
	})).OnClick(func() {
		a.scope.Set(sc)
		a.folder.Set("")
		a.selected.Set("")
	}).Children(func() {
		ui.Icon(scopeIcon(sc)).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(16), s.Height(16), s.TextColor(s.Palette.AccentText))
			}
			return s.Of(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		}), s.NoShrink(true))
		ui.Text(label).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1))
		// The count follows the type filter, and nothing else here reads a
		// signal outside a binding.
		ui.Show(func() bool {
			return a.vault.Get().Count(vault.Filter{Scope: sc, Type: a.kind.Get()}) > 0
		}, func() {
			ui.Text(func() string {
				return fmt.Sprint(a.vault.Get().Count(vault.Filter{Scope: sc, Type: a.kind.Get()}))
			}).Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return railCountOn
				}
				return railCount
			}))
		})
	})
}

// folderBranch is one node of the rail's folder tree: the folder's row,
// then its subfolders when it is open. A leaf has no chevron; a folder
// with subfolders can be closed and opened without choosing it.
func (a *app) folderBranch(n vault.FolderNode) {
	depth := strings.Count(n.Folder.Name, "/")
	chosen := func() bool {
		return a.folder.Get() == n.Folder.ID
	}
	hasChildren := len(n.Children) > 0

	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return railItemOn
		}
		return railItem
	}), s.PaddingLeft(float32(10+depth*14))).OnClick(func() {
		a.folder.Set(n.Folder.ID)
		a.selected.Set("")
	}).ContextMenu(func(m *ui.Menu) {
		f := n.Folder
		m.Item("New subfolder").OnClick(func() {
			a.folderDialog.Set(&folderRequest{Parent: f.ID})
		})
		m.Item("Rename folder").OnClick(func() { a.renameFolder(f) })
		m.Item("Delete folder").Danger().OnClick(func() { a.removeFolder(f) })
	}).Children(func() {
		if hasChildren {
			ui.Box().Style(chevronButton).Role(ui.RoleButton).Label(
				func() string {
					if a.expanded.Has(n.Folder.ID) {
						return "Collapse " + vault.FolderBase(n.Folder.Name)
					}
					return "Expand " + vault.FolderBase(n.Folder.Name)
				}).Focusable().OnClick(func() {
				a.expanded.Toggle(n.Folder.ID)
			}).Children(func() {
				ui.Icon(chevronSVG).Style(s.Width(11), s.Height(11), s.Dynamic(func() s.Attr {
					rot := func() float32 {
						if a.expanded.Has(n.Folder.ID) {
							return 0
						}
						return -90
					}
					if chosen() {
						return s.Of(s.TextColor(s.Palette.AccentText), s.Rotate(rot))
					}
					return s.Of(s.TextColor(s.Palette.TextMuted), s.Rotate(rot))
				}))
			})
		} else {
			ui.Box().Style(chevronSpacer)
		}
		ui.Icon(folderSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(16), s.Height(16), s.TextColor(s.Palette.AccentText))
			}
			return s.Of(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		}), s.NoShrink(true))
		ui.Text(vault.FolderBase(n.Folder.Name)).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1), s.SingleLine(true))
		count := func() int {
			return a.vault.Get().Count(vault.Filter{
				Scope: a.scope.Get(), Folder: n.Folder.ID, Type: a.kind.Get(),
			})
		}
		ui.Show(func() bool { return count() > 0 }, func() {
			ui.Text(func() string { return fmt.Sprint(count()) }).Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return railCountOn
				}
				return railCount
			}))
		})
	})

	if hasChildren {
		ui.Show(func() bool { return a.expanded.Has(n.Folder.ID) }, func() {
			ui.Column().Style(railTree).Children(func() {
				ui.For(n.Children, func(c vault.FolderNode) string { return c.Folder.ID }, func(c vault.FolderNode) {
					a.folderBranch(c)
				})
			})
		})
	}
}

// items is the second column: the filter's field and type, the heading,
// then the items they leave.
func (a *app) items() {
	ui.Column().Style(column).Children(func() {
		ui.Box().Style(searchRow).Children(func() {
			ui.SearchField(a.query).
				Placeholder("Filter items").
				Label("Filter these items").
				Style(searchField)
		})
		a.typeChips()
		ui.Row().Style(listHead).Children(func() {
			ui.Text(func() string { return a.where() }).Style(listTitle)
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(func() string {
					n := len(a.shown.Get())
					if n == 1 {
						return "1 item"
					}
					return fmt.Sprintf("%d items", n)
				}).Style(listCount)
				ui.Box().Style(railAction).Tooltip("New item").Label("New item").Role(ui.RoleButton).Focusable().
					OnClick(a.newItem).Children(func() {
					ui.Icon(plusSVG).Style(s.Width(13), s.Height(13))
				})
			})
		})
		a.itemList()
	})
}

// typeChips is the type filter as a segmented picker of icons: one segment
// per type, the chosen one filled in the accent. It takes less room than a
// drop-down and shows every choice at once.
func (a *app) typeChips() {
	ui.Row().Style(chipTrack).Children(func() {
		for _, t := range []vault.CipherType{0, vault.TypeLogin, vault.TypeCard, vault.TypeNote, vault.TypeIdentity, vault.TypeSSHKey} {
			t := t
			name := "All types"
			if t != 0 {
				name = t.Label()
			}
			chosen := func() bool { return a.kind.Get() == t }
			ui.Box().Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return chipOn
				}
				return chip
			})).Tooltip(name).Label(name).Role(ui.RoleButton).Focusable().
				OnClick(func() {
					a.kind.Set(t)
					a.selected.Set("")
				}).Children(func() {
				ui.Icon(typeIcon(t)).Style(s.Width(15), s.Height(15))
			})
		}
	})
}

// where names what the list shows: the section, and the folder under it.
// It reads its signals through Get, so a binding calling it follows them.
func (a *app) where() string {
	if id := a.folder.Get(); id != "" {
		if name := a.vault.Get().FolderName(id); name != "" {
			return name
		}
	}
	switch a.scope.Get() {
	case vault.ScopeFavorites:
		return "Favorites"
	case vault.ScopeTrash:
		return "Trash"
	}
	return "All items"
}

// itemList shows the ciphers the filter leaves, the chosen one tinted, or
// says there are none.
func (a *app) itemList() {
	ui.Box().Style(listBox).Children(func() {
		found := func() bool { return len(a.shown.Get()) > 0 }
		ui.Show(found, func() {
			ui.List(a.shown, func(c vault.Cipher) string { return c.ID }, a.itemRow).
				Select(a.selected).
				RowLabel(func(c vault.Cipher) string { return c.Name }).
				RowStyle(s.Of(s.Padding(0), s.Radius(8))).
				SelectionColor(s.Transparent).
				OnActivate(func(c vault.Cipher) { a.editCipher(c) }).
				Style(s.Grow(1), s.Background(s.Transparent))
		})
		ui.Show(func() bool { return !found() }, func() {
			ui.Column().Style(emptyState).Children(func() {
				ui.Icon(noMatchSVG).Style(s.Width(28), s.Height(28), s.TextColor(s.Palette.TextMuted))
				ui.Text("No items match").Style(mutedText)
			})
		})
	})
}

// itemRow is one cipher in the list: its type's tinted tile, its name, and
// the line under it. The row paints its own chosen look, so that hovering
// it does not cover the tint.
func (a *app) itemRow(c vault.Cipher, r ui.ListRow) {
	fg := typeColor(c.Type)
	ui.Row().Group().Style(s.Dynamic(func() s.Attr {
		if r.Selected() {
			return rowOn
		}
		return rowBase
	})).ContextMenu(func(m *ui.Menu) {
		a.itemMenu(c, m)
	}).Children(func() {
		ui.Box().Style(rowTile, s.Background(fg.Alpha(0.13))).Children(func() {
			ui.Icon(typeIcon(c.Type)).Style(s.Width(15), s.Height(15), s.TextColor(fg))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
			ui.Text(c.Name).Style(rowName)
			ui.Text(c.Subtitle()).Style(rowSub)
		})
		// The row's star toggles the favorite: a click adds the item to
		// favorites or takes it out without a menu in the way.
		ui.Box().Style(s.Dynamic(func() s.Attr {
			if c.Favorite {
				return rowStar
			}
			return rowStarIdle
		})).Tooltip(func() string {
			if c.Favorite {
				return "Remove from favorites"
			}
			return "Add to favorites"
		}).Label(func() string {
			if c.Favorite {
				return "Remove from favorites"
			}
			return "Add to favorites"
		}).Role(ui.RoleButton).Focusable().OnClick(func() {
			a.toggleFavorite(c)
		}).Children(func() {
			if c.Favorite {
				ui.Icon(starFilledSVG).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Warning))
			} else {
				ui.Icon(starSVG).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
			}
		})
	})
}

// detailPane is the third column: the chosen cipher, or a note asking for
// one. The cipher changes under the pane as the choice moves, so ui.For
// makes its fields anew for each, keyed by ID.
func (a *app) detailPane() {
	chosen := func() []vault.Cipher {
		if c := a.chosenCipher.Get(); c.ID != "" {
			return []vault.Cipher{c}
		}
		return nil
	}
	ui.Box().Style(detail).Children(func() {
		ui.Show(func() bool { return a.chosenCipher.Get().ID == "" }, func() {
			ui.Column().Style(emptyState).Children(func() {
				ui.Box().Style(emptyTile).Children(func() {
					ui.Icon(allSVG).Style(s.Width(30), s.Height(30), s.TextColor(s.Palette.TextMuted))
				})
				ui.Text("Choose an item to see its fields").Style(emptyTitle)
				ui.Text(func() string {
					return "Pick an item from the list, or press " + keys.Keys("CmdOrCtrl+K") + " to search the whole vault."
				}).Style(mutedText)
			})
		})
		ui.For(chosen, func(c vault.Cipher) string { return c.ID }, a.detailView)
	})
}

// detailView is one cipher: its hero, a card per group of fields, and the
// times it changed.
func (a *app) detailView(c vault.Cipher) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.hero(c)
		// The fields scroll; the hero stays over them, and the times under
		// them, as a vault's client keeps both in place.
		ui.ScrollView().Style(s.Grow(1), s.Basis(0)).Children(func() {
			// The column starts at the top and keeps its rows at their own
			// height: a scrolled child that stretches spreads the rows over
			// the room the view has, not the room they need.
			ui.Column().Style(s.Grow(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(contentCol).Children(func() {
					a.fieldCard(c)
					a.looseFields(c)
				})
			})
		})
		a.meta(c)
	})
}

// hero is the cipher's icon and name, with its kind and folder under them.
func (a *app) hero(c vault.Cipher) {
	fg := typeColor(c.Type)
	ui.Row().Style(hero).Children(func() {
		ui.Box().Style(heroTile, s.Background(fg.Alpha(0.13))).Children(func() {
			ui.Icon(typeIcon(c.Type)).Style(s.Width(26), s.Height(26), s.TextColor(fg))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(c.Name).Style(heroTitle, s.SingleLine(true))
			ui.Text(func() string { return vault.Describe(c, a.vault.Get()) }).Style(heroSub, s.SingleLine(true))
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			a.favButton(c)
			ui.Row().Style(heroButton).Tooltip("Edit item").Label("Edit item").Role(ui.RoleButton).Focusable().
				OnClick(func() { a.editCipher(c) }).Children(func() {
				ui.Icon(editSVG).Style(s.Width(13), s.Height(13))
				ui.Text("Edit")
			})
			a.actionMenu(c)
		})
	})
}

// favButton is the hero's star: a click adds the item to favorites or
// takes it out, without a menu in the way. Its fill says which state it is
// in, and the item moves to the top of its section as it changes.
func (a *app) favButton(c vault.Cipher) {
	ui.Box().Style(s.Dynamic(func() s.Attr {
		if c.Favorite {
			return favButtonOn
		}
		return favButton
	})).Tooltip(func() string {
		if c.Favorite {
			return "Remove from favorites"
		}
		return "Add to favorites"
	}).Label(func() string {
		if c.Favorite {
			return "Remove from favorites"
		}
		return "Add to favorites"
	}).Role(ui.RoleButton).Focusable().OnClick(func() {
		a.toggleFavorite(c)
	}).Children(func() {
		ui.Icon(func() *ui.SVG {
			if c.Favorite {
				return starFilledSVG
			}
			return starSVG
		}).Style(s.Width(16), s.Height(16))
	})
}

// itemMenu is the item's actions, shared by the hero's ⋯ button and the
// list's context menu. The star is the hero's own button and the list's
// star mark, so the menu does not repeat it.
func (a *app) itemMenu(c vault.Cipher, m *ui.Menu) {
	if c.Deleted() {
		m.Item("Restore").OnClick(func() { a.TrashCipher(c, false) })
		m.Separator()
		m.Item("Delete permanently").Danger().OnClick(func() { a.deleteForever(c) })
		return
	}
	m.Item("Edit item").OnClick(func() { a.editCipher(c) })
	m.Separator()
	m.Item("Move to trash").Danger().OnClick(func() { a.TrashCipher(c, true) })
}

func (a *app) actionMenu(c vault.Cipher) {
	ui.Box().Style(actionButton, s.NoShrink(true)).Tooltip("More actions").Label("More actions").
		Role(ui.RoleButton).Focusable().
		PopoverMenuButton(func(m *ui.Menu) {
			a.itemMenu(c, m)
		}, ui.PopoverMenuButtonOptions{
			Placement: ui.Placement{Side: ui.SideBottom, Align: s.End},
		}).Children(func() {
		ui.Icon(moreSVG).Style(s.Width(15), s.Height(15))
	})
}

// fieldCard is the cipher's own fields, in the bordered card. It holds the
// first group of every type: the credentials of a login, the numbers of a
// card, the name of an identity, the key of an SSH key.
func (a *app) fieldCard(c vault.Cipher) {
	rows := a.cardRows(c)
	if len(rows) == 0 {
		return
	}
	a.card(rows)
}

// card lays rows out in one bordered card, each row divided from the one
// above it. Every row is a group, so its actions show as it is hovered.
func (a *app) card(rows []detailRow) {
	ui.Column().Style(fieldCard).Children(func() {
		for i, row := range rows {
			row := row
			style := cardRow
			if i == 0 {
				style = cardRowFirst
			}
			ui.Row().Group().Style(style).Children(func() {
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
					if row.label != "" {
						ui.Text(row.label).Style(fieldLabel)
					}
					row.value(a)
				})
				// The right end: the adorn the row shows, and the actions
				// that replace it on hover, both flush to the same edge.
				ui.Box().Style(rowSlot).Children(func() {
					if row.adorn != nil {
						adornStyle := adornWrap
						if len(row.actions) > 0 {
							adornStyle = adornWrapHover
						}
						ui.Row().Style(adornStyle).Children(func() { row.adorn(a) })
					}
					if len(row.actions) > 0 {
						ui.Row().Style(fieldActions).Children(func() {
							for _, act := range row.actions {
								act := act
								a.action(act.icon, act.label, act.do)
							}
						})
					}
				})
			})
		}
	})
}

// looseFields are the cipher's other fields, under the first card: its
// websites, its custom fields, and its notes. Each group of rows is a card
// of its own, rows of the same group sharing one.
func (a *app) looseFields(c vault.Cipher) {
	var group string
	var run []detailRow
	flush := func() {
		if len(run) == 0 {
			return
		}
		rows := run
		run = nil
		a.card(rows)
	}
	for _, row := range a.looseRows(c) {
		if row.group != group {
			flush()
			group = row.group
		}
		run = append(run, row)
	}
	flush()
}

// meta is the times of the cipher, centered under its fields.
func (a *app) meta(c vault.Cipher) {
	ui.Text(func() string {
		parts := []string{
			"Edited " + stamp(c.UpdatedAt),
			"Created " + stamp(c.CreatedAt),
		}
		if c.Login != nil && !c.Login.PasswordRevisionDate.IsZero() {
			parts = append(parts, "Password changed "+stamp(c.Login.PasswordRevisionDate))
		}
		return strings.Join(parts, "  ·  ")
	}).Style(metaLine)
}

// action is an icon button of the detail pane: its icon, its name for the
// pointer, and what it does.
func (a *app) action(icon *ui.SVG, label string, do func()) {
	ui.Box().Style(actionButton, s.NoShrink(true)).Tooltip(label).Role(ui.RoleButton).Label(label).OnClick(do).Children(func() {
		ui.Icon(icon).Style(s.Width(15), s.Height(15))
	})
}

// stamp writes a time as the detail pane shows it.
func stamp(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("Jan 2, 2006")
}

// masked is a secret as dots, of the same length. Repeat counts runes, so a
// secret of characters outside ASCII still gets one dot each.
func masked(secret string) string {
	return strings.Repeat("•", utf8RuneCount(secret))
}

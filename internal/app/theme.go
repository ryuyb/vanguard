package app

import (
	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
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

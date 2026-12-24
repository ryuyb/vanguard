package app

import (
	"time"

	"vanguard/internal/theme"
	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type (
	globalSearchMatch struct{}
	listSearchMatch   struct{}
)

// Apple Atelier design tokens aliased from internal/theme so the main window
// and quick-access panel stay visually identical.
var (
	cRailBg           = theme.RailBg
	cListBg           = theme.ListBg
	cDetailBg         = theme.DetailBg
	cCardBg           = theme.CardBg
	cTopBarBg         = theme.TopBarBg
	cInputBg          = theme.InputBg
	cHoverBg          = theme.HoverBg
	cPressedBg        = theme.PressedBg
	cRailActiveBg     = theme.RailActiveBg
	cListActiveBg     = theme.ListActiveBg
	cDivider          = theme.Divider
	cCardBorder       = theme.CardBorder
	cInputBorder      = theme.InputBorder
	cInputBorderFocus = theme.InputBorderFocus
	cListActiveBorder = theme.ListActiveBorder

	cTextPrimary   = theme.TextPrimary
	cTextSecondary = theme.TextSecondary
	cTextMuted     = theme.TextMuted

	cAccent      = theme.Accent
	cAccentHover = theme.AccentHover
	cAccentSoft  = theme.AccentSoft
	cAccentText  = theme.AccentText

	cSuccess     = theme.Success
	cSuccessSoft = theme.SuccessSoft
	cWarning     = theme.Warning
	cWarningSoft = theme.WarningSoft
	cDanger      = theme.Danger
	cDangerSoft  = theme.DangerSoft
	cTeal        = theme.Teal
	cTealSoft    = theme.TealSoft
	cOrg         = theme.Org
	cOrgSoft     = theme.OrgSoft
)

func (a *app) cipherTile(c vault.Cipher, size, radius, iconSz, fontSz float32, hero bool) {
	if c.Type != vault.TypeLogin {
		theme.CipherTile(c, size, radius, iconSz, fontSz, hero)
		return
	}
	ui.Show(func() bool {
		return a.websiteIconSourceFor(c) != nil
	}, func() {
		theme.CipherTileWithIconFunc(c, func() ui.ImageSource {
			return a.websiteIconSourceFor(c)
		}, size, radius, iconSz, fontSz, hero)
	}, func() {
		theme.CipherTile(c, size, radius, iconSz, fontSz, hero)
	})
}

var (
	root = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(cDetailBg))

	// The unified top bar spans the window above all three columns and drags it.
	// It hosts the brand mark, global command search (⌘K), sync indicator,
	// primary New Item CTA, and user chip.
	topBar = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Height(46), s.Padding(0, 10, 0, 0), s.Background(cTopBarBg),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
	)
	topBrand = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6),
		s.Padding(0, 6, 0, 2), s.NoShrink(true),
	)
	topBrandName = s.Of(
		s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextSecondary),
		s.LetterSpacing(0.15), s.SingleLine(true),
	)
	uiColorFast = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond}, Colors: true})
	uiFadeFast  = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Colors: true, Opacity: true})
	popoverAnim = s.Of(
		s.Enter(s.Opacity(0), s.Y(-6), s.Scale(0.97)),
		s.Exit(s.Opacity(0), s.Y(-4), s.Scale(0.98)),
		ui.Animate(&ui.Transition{
			Animation:    ui.Snappy,
			Opacity:      true,
			Pose:         true,
			ExitDuration: 110 * time.Millisecond,
		}),
	)
	dialogAnim = s.Of(
		s.Enter(s.Opacity(0), s.Y(6), s.Scale(0.96)),
		s.Exit(s.Opacity(0), s.Y(4), s.Scale(0.97)),
		ui.Animate(&ui.Transition{
			Animation:    ui.Snappy,
			Opacity:      true,
			Pose:         true,
			ExitDuration: 110 * time.Millisecond,
		}),
	)
	detailEnter = s.Of(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Enter(s.Opacity(0), s.Y(5)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Opacity: true, Pose: true}),
	)

	topNewButton = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
		s.Height(28), s.Padding(0, 11), s.Radius(7),
		s.Background(cAccent), s.TextColor(cAccentText),
		s.Hover(s.Background(cAccentHover)),
		uiColorFast,
	)
	topNewLabel = s.Of(
		s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cAccentText), s.SingleLine(true),
	)

	// Global search pill in the top bar: smoothly morphs from a calm centered
	// resting pill to an expanded full-width command input with a soft focus halo.
	globalSearchAnim = ui.Animate(&ui.Transition{
		Animation: ui.Snappy,
		Match:     globalSearchMatch{},
		Fly:       true,
		Colors:    true,
		Radius:    true,
		Shadow:    true,
		Opacity:   true,
		Size:      true,
	})
	globalPanelAnim = s.Of(
		s.Enter(s.Opacity(0), s.Y(-6), s.Scale(0.98)),
		s.Exit(s.Opacity(0), s.Y(-4), s.Scale(0.98)),
		ui.Animate(&ui.Transition{
			Animation:    ui.Snappy,
			Opacity:      true,
			Pose:         true,
			ExitDuration: 120 * time.Millisecond,
		}),
	)
	globalSearch = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(false),
		s.Width(s.Fill), s.MaxWidth(320), s.Height(30), s.Padding(0, 10), s.Radius(8),
		s.Background(cCardBg),
		s.BorderWidth(1), s.BorderColor(cInputBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.04)}),
		s.Hover(s.BorderColor(cInputBorderFocus.Alpha(0.55))),
		globalSearchAnim,
	)
	globalFieldOpen = s.Of(
		s.Width(s.Fill), s.MaxWidth(440), s.Height(30), s.FontSize(12.5), s.Radius(8),
		s.PaddingLeft(30), s.Background(cCardBg),
		s.BorderWidth(1), s.BorderColor(cInputBorderFocus),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: cAccent.Alpha(0.12)}),
		globalSearchAnim,
	)
	globalEmpty = s.Of(
		s.FontSize(12), s.TextColor(cTextMuted), s.Padding(10, 12),
	)
	globalHintLine = s.Of(
		s.FontSize(10.5), s.TextColor(cTextMuted), s.Padding(5, 10, 4, 10),
	)
	globalResult = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Padding(6, 9), s.Radius(7), s.SingleLine(true),
		s.Hover(s.Background(cHoverBg)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond}, Colors: true}),
	)
	globalResultOn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Padding(6, 9), s.Radius(7), s.SingleLine(true),
		s.Background(cListActiveBg),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond}, Colors: true}),
	)
	globalResultName = s.Of(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
	globalResultSub  = s.Of(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
	globalHint       = s.Of(s.FontSize(12.5), s.TextColor(cTextMuted), s.Grow(1), s.Basis(0), s.SingleLine(true))
	userChip         = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true),
		s.Padding(3, 9, 3, 4), s.Radius(99),
		s.Hover(s.Background(cHoverBg)),
		uiColorFast,
	)
	userName = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))

	/* the rail (Column 1) */

	rail = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Padding(6, 0, 10, 0),
		s.Background(cRailBg),
	)
	railSectionRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Padding(14, 10, 5, 16),
	)
	railSectionText = s.Of(
		s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(cTextMuted),
		s.LetterSpacing(0.7),
	)
	railAction = s.Of(
		s.Width(22), s.Height(22), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(6), s.TextColor(cTextMuted),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	railItem = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Height(30), s.Padding(0, 10), s.Margin(1, 8), s.Radius(8),
		s.Hover(s.Background(cHoverBg)),
		uiColorFast,
	)
	// Calm macOS-native selection capsule instead of glaring solid accent fill.
	railItemOn = s.Of(
		railItem, s.Background(cRailActiveBg), s.Hover(s.Background(cRailActiveBg)),
	)
	railLabel     = s.Of(s.FontSize(12.5), s.TextColor(cTextSecondary), s.SingleLine(true))
	railLabelOn   = s.Of(railLabel, s.TextColor(cTextPrimary), s.FontWeight(s.Semibold))
	railCount     = s.Of(s.FontSize(11), s.TextColor(cTextMuted))
	railCountOn   = s.Of(railCount, s.TextColor(cTextSecondary), s.FontWeight(s.Medium))
	railTree      = s.Of(s.Direction(s.Vertical))
	chevronButton = s.Of(
		s.Width(16), s.Height(20), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(4), s.Hover(s.Background(cPressedBg)),
	)
	chevronSpacer = s.Of(s.Width(16), s.Height(20), s.NoShrink(true))

	/* the middle column (Column 2) */

	column = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(cListBg))

	listToolbar = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6),
		s.Padding(8, 10), s.Height(46), s.NoShrink(true),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
	)
	listSearchAnim = ui.Animate(&ui.Transition{
		Animation: ui.Snappy,
		Match:     listSearchMatch{},
		Fly:       true,
		Colors:    true,
		Radius:    true,
		Shadow:    true,
		Opacity:   true,
		Size:      true,
	})
	listSearchBtn = s.Of(
		s.Width(30), s.Height(30), s.Radius(8), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(cInputBg), s.BorderWidth(1), s.BorderColor(s.Transparent),
		s.TextColor(cTextMuted),
		s.Hover(s.Background(cHoverBg), s.BorderColor(cInputBorder), s.TextColor(cTextPrimary)),
		listSearchAnim,
	)
	listSearchWrap = s.Of(
		s.Width(s.Fill), s.Height(30), s.Radius(8),
		listSearchAnim,
	)
	listSearchField = s.Of(
		s.Width(s.Fill), s.Height(30), s.FontSize(12.5), s.Radius(8),
		s.PaddingLeft(28), s.PaddingRight(26),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cInputBorderFocus),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 4, Color: cAccent.Alpha(0.10)}),
	)
	listSearchClose = s.Of(
		s.Position(s.Absolute), s.Right(4), s.Top(4), s.Bottom(4),
		s.Width(22), s.Radius(5), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(cTextMuted),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
	)
	catTrigger = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
		s.Height(30), s.Padding(0, 8, 0, 9), s.Radius(8),
		s.Background(cInputBg), s.BorderWidth(1), s.BorderColor(s.Transparent),
		s.TextColor(cTextSecondary),
		s.Hover(s.Background(cHoverBg), s.BorderColor(cInputBorder), s.TextColor(cTextPrimary)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Colors: true}),
	)
	catTriggerOn = s.Of(
		catTrigger,
		s.Background(cAccentSoft), s.BorderColor(cAccent.Alpha(0.24)), s.TextColor(cAccent),
		s.Hover(s.Background(cAccent.Alpha(0.18)), s.BorderColor(cAccent.Alpha(0.32)), s.TextColor(cAccent)),
	)
	catTriggerLabel = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
	catPanel        = s.Of(
		s.Width(196), s.Padding(5), s.Gap(1),
		s.Enter(s.Opacity(0), s.Y(-6), s.Scale(0.97)),
		s.Exit(s.Opacity(0), s.Y(-4), s.Scale(0.98)),
		ui.Animate(&ui.Transition{
			Animation:    ui.Snappy,
			Opacity:      true,
			Pose:         true,
			ExitDuration: 110 * time.Millisecond,
		}),
	)
	catItem = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
		s.Height(30), s.Padding(0, 9), s.Radius(7), s.Width(s.Fill),
		s.FontSize(12.5), s.TextColor(cTextSecondary),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
	)
	catItemOn = s.Of(
		catItem,
		s.Background(cListActiveBg), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary),
		s.Hover(s.Background(cListActiveBg), s.TextColor(cTextPrimary)),
	)

	rowBase = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Padding(8, 10), s.Radius(8),
		s.BorderWidth(1), s.BorderColor(s.Transparent),
		s.Hover(s.Background(cHoverBg.Alpha(0.65))),
		uiColorFast,
	)
	rowOn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Padding(8, 10), s.Radius(8),
		s.Background(cListActiveBg),
		s.BorderWidth(1), s.BorderColor(cListActiveBorder),
		uiColorFast,
	)
	rowName = s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
	rowSub  = s.Of(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
	rowStar = s.Of(
		s.Width(22), s.Height(22), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(5), s.Hover(s.Background(cPressedBg)),
		uiFadeFast,
	)
	rowStarIdle = s.Of(rowStar, s.Opacity(0), s.GroupHover(s.Opacity(1)))

	listBox = s.Of(s.Grow(1), s.Basis(0), s.Padding(8, 8, 10, 8))

	emptyState = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
		s.Gap(10), s.Padding(28),
	)
	emptyTile = s.Of(
		s.Width(64), s.Height(64), s.Radius(16), s.Align(s.Center), s.Justify(s.Center),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: s.RGBA(15, 23, 42, 0.05)}),
	)
	mutedText  = s.Of(s.FontSize(12.5), s.TextColor(cTextMuted))
	emptyTitle = s.Of(s.FontSize(14.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))

	/* the detail pane (Column 3) */

	detail = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Basis(0),
		s.Background(cDetailBg),
	)
	contentCol = s.Of(
		s.Width(s.Fill), s.MaxWidth(700), s.AlignSelf(s.Center),
		s.Gap(14), s.Padding(0, 28, 20, 28),
	)
	hero = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14),
		s.Width(s.Fill), s.MaxWidth(700), s.AlignSelf(s.Center),
		s.Padding(22, 28, 16, 28),
	)
	heroTitle = s.Of(s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
	heroSub   = s.Of(s.FontSize(12), s.TextColor(cTextMuted), s.SingleLine(true))

	// Elevated white cards floating on the cool detail canvas.
	fieldCard = s.Of(
		s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Radius(12), s.Overflow(s.Clip), s.Background(cCardBg),
		s.Shadow(
			s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.04)},
			s.BoxShadow{Y: 3, Blur: 10, Color: s.RGBA(15, 23, 42, 0.03)},
		),
	)
	cardRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Stretch),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider),
	)
	cardRowFirst = s.Of(cardRow, s.BorderWidth(0))

	// Primary clickable hit area spans full height from the far left of the row
	// through the right edge of the Copy/Open cap, highlighting as one unified
	// surface on hover and flashing briefly on successful click.
	rowPrimaryStatic = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Stretch),
		s.Grow(1), s.Basis(0),
	)
	rowPrimaryHit = s.Of(
		rowPrimaryStatic,
		s.Hover(s.Background(cAccent.Alpha(0.08))),
		uiColorFast,
	)
	rowPrimaryFlash = s.Of(
		rowPrimaryStatic,
		s.Background(cAccent.Alpha(0.20)),
		s.Hover(s.Background(cAccent.Alpha(0.20))),
		uiColorFast,
	)
	rowContentCol = s.Of(
		s.Grow(1), s.Basis(0), s.Justify(s.Center), s.Gap(2),
		s.Padding(11, 12, 11, 16),
	)

	rowAdornAbs = s.Of(
		s.Position(s.Absolute), s.Right(16), s.Top(0), s.Bottom(0),
		s.Direction(s.Horizontal), s.Align(s.Center), s.NoShrink(true),
		uiFadeFast,
	)
	rowAdornAbsHover = s.Of(rowAdornAbs, s.GroupHover(s.Opacity(0)))

	// Full-height square-ish action cap ("Copy" / "Open") at the right end of
	// the primary clickable zone; invisible at rest, revealed on row hover.
	rowCueCap = s.Of(
		s.MinWidth(60), s.Padding(0, 12), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cAccent),
		s.Opacity(0), s.GroupHover(s.Opacity(1)),
		uiFadeFast,
	)
	rowCueCapFlash = s.Of(
		rowCueCap,
		s.Opacity(1),
	)

	// Secondary dropdown button ("▾") is flush top, right, and bottom with its
	// own independent hover highlight, separated by a hairline on row hover.
	rowMoreBtn = s.Of(
		s.Width(52), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.BorderWidth(0, 0, 0, 1), s.BorderColor(s.Transparent),
		s.TextColor(cTextSecondary),
		s.Opacity(0),
		s.GroupHover(s.Opacity(1), s.BorderColor(cDivider)),
		s.FocusVisible(s.Opacity(1), s.BorderColor(cDivider)),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiFadeFast,
	)

	fieldLabel   = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cTextMuted), s.SingleLine(true))
	fieldValueSm = s.Of(s.FontSize(14.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.SingleLine(true))
	fieldMono    = s.Of(s.FontSize(14), s.Font("SF Mono"), s.LetterSpacing(0.8), s.TextColor(cTextPrimary), s.SingleLine(true))
	fieldOTP     = s.Of(s.FontSize(19), s.Font("SF Mono"), s.FontWeight(s.Bold), s.LetterSpacing(1.5), s.TextColor(cAccent), s.SingleLine(true))
	fieldWrap    = s.Of(s.FontSize(13.5), s.LineHeight(1.55), s.TextColor(cTextSecondary))
	heroButton   = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6),
		s.Height(30), s.Padding(0, 12), s.Radius(8),
		s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Background(cCardBg),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.04)}),
		s.Hover(s.Background(cHoverBg)),
		uiColorFast,
	)
	heroIconButton = s.Of(
		s.Width(30), s.Height(30), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(8), s.TextColor(cTextSecondary),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Background(cCardBg),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.04)}),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	favButton   = heroIconButton
	favButtonOn = s.Of(
		heroIconButton, s.TextColor(cWarning),
		s.Hover(s.Background(cHoverBg), s.TextColor(cWarning)),
	)

	strengthPill = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
		s.Padding(2, 8), s.Radius(99), s.Background(cSuccessSoft),
	)
	strengthDot  = s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(cSuccess))
	strengthText = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cSuccess))

	metaBar = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Width(s.Fill), s.MaxWidth(700), s.AlignSelf(s.Center),
		s.Padding(8, 28, 12, 28),
	)
	metaText = s.Of(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))

	/* the user's menu */

	menuPanel = s.Of(
		s.Width(272), s.Padding(8), s.Radius(12),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		popoverAnim,
	)
	menuBody     = s.Of(s.Width(s.Fill), s.Gap(2))
	menuHeadCard = s.Of(
		s.Width(s.Fill), s.Padding(11, 12), s.Gap(9), s.Margin(0, 0, 6, 0),
		s.Radius(9), s.Background(cDetailBg),
		s.BorderWidth(1), s.BorderColor(cDivider),
	)
	menuHead    = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(11), s.Width(s.Fill))
	menuName    = s.Of(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
	menuEmail   = s.Of(s.FontSize(11.5), s.TextColor(cTextMuted), s.SingleLine(true))
	menuDivider = s.Of(
		s.Height(1), s.Margin(5, 10), s.Background(cDivider), s.AlignSelf(s.Stretch),
	)
	menuItem = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Height(34), s.Padding(0, 12), s.Radius(8), s.Width(s.Fill),
		s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cTextPrimary),
		s.Hover(s.Background(cHoverBg)),
		s.Pressed(s.Background(cPressedBg)),
		uiColorFast,
	)
	menuIcon   = s.Of(s.Width(14), s.Height(14), s.TextColor(cTextSecondary), s.NoShrink(true))
	menuKey    = s.Of(s.FontSize(11), s.TextColor(cTextMuted), s.Font("SF Mono"), s.LetterSpacing(0.3), s.NoShrink(true))
	menuDanger = s.Of(
		menuItem, s.TextColor(cDanger),
		s.Hover(s.Background(cDanger.Alpha(0.08))),
		s.Pressed(s.Background(cDanger.Alpha(0.14))),
	)
	menuDangerIcon = s.Of(s.Width(14), s.Height(14), s.TextColor(cDanger), s.NoShrink(true))

	menuStatus = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6),
		s.Padding(4, 9), s.Radius(6), s.AlignSelf(s.Start), s.MaxWidth(s.Fill),
		s.Background(cSuccessSoft),
		s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cSuccess),
	)
	menuStatusOff = s.Of(
		menuStatus,
		s.Background(cHoverBg), s.TextColor(cTextMuted),
	)
	statusDot    = s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(cSuccess), s.NoShrink(true))
	statusDotOff = s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(cTextMuted), s.NoShrink(true))
)

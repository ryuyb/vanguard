package app

import (
	"fmt"
	"math"

	"vanguard/internal/crypto"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Icons used by the password generator page, editor controls, and history
// dialog. All are stroke SVGs in currentColor, like the window's other icons.
var (
	generatorDiceSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3.5" y="3.5" width="17" height="17" rx="4"/><circle cx="8.5" cy="8.5" r="1" fill="currentColor" stroke="none"/><circle cx="15.5" cy="8.5" r="1" fill="currentColor" stroke="none"/><circle cx="12" cy="12" r="1" fill="currentColor" stroke="none"/><circle cx="8.5" cy="15.5" r="1" fill="currentColor" stroke="none"/><circle cx="15.5" cy="15.5" r="1" fill="currentColor" stroke="none"/></svg>`))

	generatorCopySVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V6a2 2 0 0 1 2-2h9"/></svg>`))

	generatorClockSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/></svg>`))
)

var (
	genPageInner = s.Of(
		s.Width(s.Fill), s.MaxWidth(960), s.Align(s.Center),
		s.Padding(20, 26, 22, 26), s.Gap(14),
	)
	genHeadRow = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10))
	genBadge   = s.Of(
		s.Width(34), s.Height(34), s.Radius(10), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.Background(cAccentSoft),
	)
	genPageTitle   = s.Of(s.FontSize(18), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
	genPageSub     = s.Of(s.FontSize(11.5), s.TextColor(cTextMuted))
	genGrid        = s.Of(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(12))
	genCard        = s.Of(dlgSection)
	genResultValue = s.Of(
		fieldMono, s.FontSize(16), s.Padding(10, 12), s.Radius(9),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.SingleLine(true), s.Width(s.Fill),
	)
	genActionPrimary = s.Of(
		s.Height(30), s.Padding(0, 12), s.Radius(7), s.FontSize(12), s.FontWeight(s.Semibold),
	)
	genActionSecondary = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
		s.Height(30), s.Padding(0, 11), s.Radius(7), s.FontSize(12), s.FontWeight(s.Medium),
		s.Background(cCardBg), s.TextColor(cTextPrimary),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Hover(s.Background(cHoverBg)), uiColorFast,
	)
	genIconButton = s.Of(
		s.Width(28), s.Height(28), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(7), s.TextColor(cTextMuted),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)), uiColorFast,
	)
	genIconButtonDanger = s.Of(
		s.Width(26), s.Height(26), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(6), s.TextColor(cTextMuted),
		s.Hover(s.Background(cHoverBg), s.TextColor(cDanger)), uiColorFast,
	)
	genLink = s.Of(
		s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cAccent),
		s.Padding(2, 5), s.Radius(5),
		s.Hover(s.Background(cAccentSoft)), uiColorFast,
	)
	genNote = s.Of(s.FontSize(10.5), s.TextColor(cTextMuted), s.Wrap(true), s.LineHeight(1.45))
	genChip = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center),
		s.Height(24), s.Padding(0, 8), s.Radius(6),
		s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cTextSecondary),
		s.Background(cInputBg), s.BorderWidth(1), s.BorderColor(s.Transparent),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)), uiColorFast,
	)
	genChipOn = s.Of(
		genChip, s.Background(cAccentSoft), s.TextColor(cAccent), s.BorderColor(cAccent.Alpha(0.28)),
	)
	genHistLauncherCard = s.Of(dlgSection, s.Padding(0), s.Gap(0), s.Overflow(s.Clip))
	genHistLauncher     = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Padding(10, 12),
		s.Width(s.Fill), s.Hover(s.Background(cHoverBg)), uiColorFast,
	)
	genHistIconBox = s.Of(
		s.Width(26), s.Height(26), s.Radius(8), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.Background(cAccentSoft),
	)
	genHistCountPill = s.Of(
		s.Height(18), s.Padding(0, 6), s.Radius(99), s.Background(cAccentSoft),
		s.TextColor(cAccent), s.FontSize(10.5), s.FontWeight(s.Semibold),
		s.Align(s.Center), s.Justify(s.Center),
	)
	genHistRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
		s.Padding(8, 10), s.Radius(8), s.Background(cCardBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	genHistRowValue = s.Of(
		s.Font("SF Mono"), s.FontSize(12), s.TextColor(cTextPrimary), s.SingleLine(true),
	)
	genHint  = s.Of(s.FontSize(10.5), s.TextColor(cTextMuted))
	genCheck = s.Of(s.FontSize(12), s.TextColor(cTextSecondary))

	genKbd = s.Of(
		s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(cTextSecondary),
		s.Padding(1, 5), s.Radius(4), s.Background(cCardBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
)

// generatorPage is the standalone generator page shown in the main window's
// content area when the sidebar Tools entry is active.
func (a *app) generatorPage() {
	g := a.generatorMain
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(cDetailBg)).Children(func() {
		ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(genPageInner).Children(func() {
				ui.Row().Style(genHeadRow).Children(func() {
					ui.Box().Style(genBadge).Children(func() {
						ui.Icon(generatorDiceSVG).Style(s.Width(17), s.Height(17), s.TextColor(cAccent))
					})
					ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
						ui.Text(locales.GeneratorTitle()).Style(genPageTitle)
						ui.Text(locales.GeneratorSubtitle()).Style(genPageSub)
					})
				})
				ui.Row().Style(genGrid).Children(func() {
					ui.Box().Style(genCard, s.Grow(1), s.Basis(0)).Children(func() {
						a.generatorResultCard(g)
					})
					ui.Box().Style(genCard, s.Grow(1), s.Basis(0)).Children(func() {
						a.generatorOptions(g, false, true)
					})
				})
				ui.Show(func() bool { return a.generatorHistoryOpen.Get() }, func() {
					a.generatorHistoryPanel()
				}, func() {
					a.generatorHistoryLauncher(func() { a.toggleMainGeneratorHistory() }, false)
				})
				a.generatorPageHints()
			})
		})
	})
}

func (a *app) generatorPageHints() {
	hint := func(k, text string) {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Text(k).Style(genKbd)
			ui.Text(text).Style(genHint)
		})
	}
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
		hint("H", locales.GeneratorHintHistory())
		hint("R", locales.GeneratorHintRegenerate())
		hint("Esc", locales.GeneratorHintEscape())
	})
}

func (a *app) generatorResultCard(g *generatorState) {
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(locales.GeneratorResultLabel()).Style(dlgSectionHead)
			ui.Show(func() bool { return g.current.Get().Value != "" }, func() {
				ui.Row().Style(s.Dynamic(func() s.Attr {
					_, bg, fg := strengthBadgeColors(crypto.GeneratorStrengthScore(g.current.Get().Bits))
					return s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.Padding(3, 8), s.Radius(99),
						s.Background(bg), s.TextColor(fg), uiColorFast)
				})).Children(func() {
					ui.Box().Style(s.Dynamic(func() s.Attr {
						dot, _, _ := strengthBadgeColors(crypto.GeneratorStrengthScore(g.current.Get().Bits))
						return s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(dot))
					}))
					ui.Text(func() string { return generatorStrengthLabel(g.current.Get().Bits) }).Style(
						s.FontSize(11), s.FontWeight(s.Medium),
						s.Dynamic(func() s.Attr {
							_, _, fg := strengthBadgeColors(crypto.GeneratorStrengthScore(g.current.Get().Bits))
							return s.TextColor(fg)
						}))
				})
			})
		})
		ui.Text(func() string {
			res := g.current.Get()
			if res.Value == "" {
				return ""
			}
			if !g.revealed.Get() {
				return masked(res.Value)
			}
			return res.Value
		}).Style(genResultValue)
		ui.Show(func() bool { return g.current.Get().Value != "" }, func() {
			a.generatorStrengthMeter(func() float64 { return g.current.Get().Bits })
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7), s.Wrap(true)).Children(func() {
			ui.PrimaryButton(locales.GeneratorCopy()).Style(genActionPrimary).
				Disabled(func() bool { return g.current.Get().Value == "" }).
				OnClick(func() {
					res := g.current.Peek()
					if res.Value == "" {
						return
					}
					a.copySecretText(res.Value)
					g.draftID.Set("")
					a.toast(locales.GeneratorCopiedToast(), "", "success")
				})
			ui.Button(locales.GeneratorRegenerate()).Style(genActionSecondary).OnClick(func() {
				a.regenerateGenerator(g)
			})
			ui.Box().Style(genIconButton).Role(ui.RoleButton).
				Label(func() string {
					if g.revealed.Get() {
						return locales.GeneratorHistoryHide()
					}
					return locales.GeneratorHistoryShow()
				}).
				Tooltip(func() string {
					if g.revealed.Get() {
						return locales.GeneratorHistoryHide()
					}
					return locales.GeneratorHistoryShow()
				}).
				Focusable().
				OnClick(func() { g.revealed.Set(!g.revealed.Peek()) }).
				Children(func() {
					ui.Icon(func() *ui.SVG {
						if g.revealed.Get() {
							return eyeSVG
						}
						return eyeOffSVG
					}).Style(s.Width(14), s.Height(14))
				})
			ui.Box().Style(s.Grow(1), s.Basis(0))
			ui.Text(func() string {
				res := g.current.Get()
				if res.Value == "" {
					return ""
				}
				return generatorSummary(res)
			}).Style(genHint)
		})
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7), s.Wrap(true),
			s.Padding(9, 10), s.Radius(9), s.Background(cInputBg),
			s.BorderWidth(1), s.BorderColor(cCardBorder),
		).Children(func() {
			ui.Text(locales.GeneratorUseWith()).Style(genHint)
			ui.Button(locales.GeneratorNewLogin()).Style(genActionSecondary).
				Disabled(func() bool { return g.current.Get().Value == "" }).
				OnClick(func() { a.openNewLoginWithGeneratorPassword() })
			ui.Button(locales.GeneratorNewSend()).Style(genActionSecondary).
				Disabled(func() bool { return g.current.Get().Value == "" }).
				OnClick(func() { a.openNewSendWithGeneratorPassword() })
		})
	})
}

// generatorStrengthMeter draws four bars, the strength word, and the
// estimated entropy bits for a generated password.
func (a *app) generatorStrengthMeter(bits func() float64) {
	score := func() int { return crypto.GeneratorStrengthScore(bits()) }
	ui.Column().Style(s.Gap(5)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Grow(1), s.Basis(0)).Children(func() {
				for i := range 4 {
					idx := i
					ui.Box().Style(s.Dynamic(func() s.Attr {
						base := s.Of(s.Height(4), s.Grow(1), s.Basis(0), s.Radius(2), uiColorFast)
						if idx <= score() {
							return s.Of(base, s.Background(passwordScoreColor(score())))
						}
						return s.Of(base, s.Background(s.Palette.Border))
					}))
				}
			})
			ui.Text(func() string { return generatorStrengthLabel(bits()) }).Style(s.Dynamic(func() s.Attr {
				return s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(passwordScoreColor(score())), uiColorFast)
			}))
			ui.Text(func() string { return fmt.Sprintf("≈ %d bit", int(math.Round(bits()))) }).Style(genHint)
		})
	})
}

// generatorOptions renders the generation method, options, and defaults
// reset. collapsible adds a hide/show control (used inside editor dialogs);
// autoPreview regenerates a draft whenever an option changes (main page).
func (a *app) generatorOptions(g *generatorState, collapsible, autoPreview bool) {
	if autoPreview {
		ui.Watch(g.configKeyTracked, func(next, prev string) {
			if next == prev || g.syncedConfig == next {
				return
			}
			if g.current.Peek().Value == "" {
				return
			}
			a.generateState(g, false)
		})
	}
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
		ui.Text(locales.GeneratorOptions()).Style(dlgSectionHead)
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Row().Style(genLink).Role(ui.RoleButton).Label(locales.GeneratorResetDefaults()).Focusable().
				OnClick(func() {
					g.resetDefaults()
				}).Children(func() {
				ui.Text(locales.GeneratorResetDefaults())
			})
			if collapsible {
				ui.Box().Style(genIconButton).Role(ui.RoleButton).
					Label(func() string {
						if g.optionsOpen.Get() {
							return locales.GeneratorHideOptions()
						}
						return locales.GeneratorShowOptions()
					}).
					Tooltip(func() string {
						if g.optionsOpen.Get() {
							return locales.GeneratorHideOptions()
						}
						return locales.GeneratorShowOptions()
					}).
					Focusable().
					OnClick(func() { g.optionsOpen.Set(!g.optionsOpen.Peek()) }).
					Children(func() {
						ui.Icon(chevronSVG).Style(s.Width(12), s.Height(12), s.Dynamic(func() s.Attr {
							if g.optionsOpen.Get() {
								return s.Of(s.Rotate(180))
							}
							return s.Of(s.Rotate(0))
						}))
					})
			}
		})
	})
	if collapsible {
		ui.Show(func() bool { return !g.optionsOpen.Get() }, func() {
			ui.Text(func() string {
				cur := g.current.Get()
				summary := generatorPendingSummary(g)
				if cur.Value != "" {
					summary = generatorSummary(cur)
				}
				return summary + " · " + generatorStrengthLabel(cur.Bits)
			}).Style(genHint)
		})
	}
	ui.Show(func() bool { return !collapsible || g.optionsOpen.Get() }, func() {
		ui.Column().Style(s.Gap(10)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.Padding(3), s.Radius(9),
				s.Background(cInputBg), s.BorderWidth(1), s.BorderColor(cCardBorder)).Children(func() {
				algorithmTab := func(algo, label string) {
					chosen := func() bool { return g.algorithm.Get() == algo }
					ui.Row().Style(s.Dynamic(func() s.Attr {
						base := s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(5),
							s.Grow(1), s.Basis(0), s.Height(27), s.Radius(7), s.FontSize(11.5), uiColorFast)
						if chosen() {
							return s.Of(base, s.Background(cCardBg), s.TextColor(cTextPrimary), s.FontWeight(s.Semibold),
								s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(15, 23, 42, 0.08)}))
						}
						return s.Of(base, s.TextColor(cTextSecondary))
					})).Role(ui.RoleTab).Label(label).Focusable().
						OnClick(func() {
							if g.algorithm.Peek() != algo {
								g.algorithm.Set(algo)
							}
						}).Children(func() {
						ui.Text(label)
					})
				}
				algorithmTab(crypto.GeneratorAlgorithmRandom, locales.GeneratorRandom())
				algorithmTab(crypto.GeneratorAlgorithmPassphrase, locales.GeneratorPassphrase())
			})

			ui.Show(func() bool { return g.algorithm.Get() == crypto.GeneratorAlgorithmRandom }, func() {
				a.generatorRandomOptions(g)
			})
			ui.Show(func() bool { return g.algorithm.Get() == crypto.GeneratorAlgorithmPassphrase }, func() {
				a.generatorPassphraseOptions(g)
			})
		})
	})
}

func (a *app) generatorRandomOptions(g *generatorState) {
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
				ui.Text(locales.GeneratorLength()).Style(dlgLabel)
				ui.Text(locales.GeneratorLengthDesc()).Style(genHint)
			})
			ui.Text(func() string {
				return fmt.Sprintf("%d %s", int(math.Round(g.length.Get())), locales.GeneratorUnitChars())
			}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
		})
		ui.Slider(g.length, crypto.GeneratorMinLength, crypto.GeneratorMaxLength).
			Label(locales.GeneratorLength()).Style(s.Width(s.Fill))
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.Wrap(true)).Children(func() {
			for _, preset := range []int{12, 16, 20, 24, 32, 48} {
				n := preset
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if int(math.Round(g.length.Get())) == n {
						return genChipOn
					}
					return genChip
				})).Role(ui.RoleButton).Label(fmt.Sprint(n)).Focusable().
					OnClick(func() { g.length.Set(float64(n)) }).Children(func() {
					ui.Text(fmt.Sprint(n))
				})
			}
		})
		ui.Text(locales.GeneratorCharsets()).Style(dlgLabel)
		ui.Column().Style(s.Gap(5)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14)).Children(func() {
				ui.Checkbox(g.lower, locales.GeneratorCharsetLower()).Style(genCheck)
				ui.Checkbox(g.upper, locales.GeneratorCharsetUpper()).Style(genCheck)
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14)).Children(func() {
				ui.Checkbox(g.digits, locales.GeneratorCharsetDigits()).Style(genCheck)
				ui.Checkbox(g.symbols, locales.GeneratorCharsetSymbols()).Style(genCheck)
			})
		})
		a.generatorSwitchRow(g.avoidAmbiguous, locales.GeneratorAvoidAmbiguous(), locales.GeneratorAvoidAmbiguousDesc())
		ui.Text(locales.GeneratorGuaranteeNote()).Style(genNote)
		ui.Text(locales.GeneratorRandomNote()).Style(genNote)
	})
}

func (a *app) generatorPassphraseOptions(g *generatorState) {
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
				ui.Text(locales.GeneratorWords()).Style(dlgLabel)
				ui.Text(locales.GeneratorWordsDesc()).Style(genHint)
			})
			ui.Text(func() string {
				return fmt.Sprintf("%d %s", int(math.Round(g.words.Get())), locales.GeneratorUnitWords())
			}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
		})
		ui.Slider(g.words, crypto.GeneratorMinWords, crypto.GeneratorMaxWords).
			Label(locales.GeneratorWords()).Style(s.Width(s.Fill))
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.Wrap(true)).Children(func() {
			for n := crypto.GeneratorMinWords; n <= crypto.GeneratorMaxWords; n++ {
				count := n
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if int(math.Round(g.words.Get())) == count {
						return genChipOn
					}
					return genChip
				})).Role(ui.RoleButton).Label(fmt.Sprint(count)).Focusable().
					OnClick(func() { g.words.Set(float64(count)) }).Children(func() {
					ui.Text(fmt.Sprint(count))
				})
			}
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Text(locales.GeneratorSeparator()).Style(dlgLabel)
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5)).Children(func() {
				sepButton := func(value, label string) {
					v := value
					ui.Row().Style(s.Dynamic(func() s.Attr {
						if g.separator.Get() == v {
							return genChipOn
						}
						return genChip
					})).Role(ui.RoleButton).Label(label).Tooltip(label).Focusable().
						OnClick(func() { g.separator.Set(v) }).Children(func() {
						ui.Text(label)
					})
				}
				sepButton("-", "-")
				sepButton(".", ".")
				sepButton("_", "_")
				sepButton(" ", locales.GeneratorSeparatorSpace())
			})
		})
		a.generatorSwitchRow(g.capitalize, locales.GeneratorCapitalize(), locales.GeneratorCapitalizeDesc())
		a.generatorSwitchRow(g.number, locales.GeneratorIncludeNumber(), locales.GeneratorIncludeNumberDesc())
		ui.Text(locales.GeneratorPassphraseNote()).Style(genNote)
	})
}

// generatorSwitchRow is a labelled switch row whose whole surface toggles the
// signal (the switch itself is the visual track).
func (a *app) generatorSwitchRow(on *ui.Signal[bool], label, desc string) {
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10),
		s.Padding(7, 9), s.Radius(8), s.Background(cCardBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Hover(s.BorderColor(cInputBorderFocus.Alpha(0.5))), uiColorFast,
	).Role(ui.RoleSwitch).Label(label).Focusable().
		OnClick(func() { on.Set(!on.Peek()) }).
		Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
				ui.Text(desc).Style(genNote)
			})
			ui.Switch(on, "")
		})
}

func generatorPendingSummary(g *generatorState) string {
	cfg := crypto.GeneratorConfig{
		Algorithm:      g.algorithm.Get(),
		Length:         int(math.Round(g.length.Get())),
		Lower:          g.lower.Get(),
		Upper:          g.upper.Get(),
		Digits:         g.digits.Get(),
		Symbols:        g.symbols.Get(),
		AvoidAmbiguous: g.avoidAmbiguous.Get(),
		Words:          int(math.Round(g.words.Get())),
		Separator:      g.separator.Get(),
		Capitalize:     g.capitalize.Get(),
		Number:         g.number.Get(),
	}
	if cfg.Algorithm == crypto.GeneratorAlgorithmPassphrase {
		return locales.GeneratorSummaryPassphrase(cfg.Words)
	}
	classes := 0
	for _, on := range []bool{cfg.Lower, cfg.Upper, cfg.Digits, cfg.Symbols} {
		if on {
			classes++
		}
	}
	return locales.GeneratorSummaryRandom(cfg.Length, classes)
}

// generatorHistoryLauncher is the collapsed one-row "Recent generations"
// entry shown by default on the main page and in editor dialogs.
func (a *app) generatorHistoryLauncher(onOpen func(), modal bool) {
	ui.Column().Style(genHistLauncherCard).Children(func() {
		ui.Row().Style(genHistLauncher).Role(ui.RoleButton).
			Label(func() string {
				n := a.generatorHistoryCount()
				if modal {
					return locales.GeneratorHistoryOpenHintModal(n)
				}
				return locales.GeneratorHistoryOpenHint(n)
			}).
			Tooltip(locales.GeneratorHistoryNote()).
			Focusable().
			OnClick(onOpen).
			Children(func() {
				ui.Box().Style(genHistIconBox).Children(func() {
					ui.Icon(generatorClockSVG).Style(s.Width(14), s.Height(14), s.TextColor(cAccent))
				})
				ui.Text(locales.GeneratorHistoryTitle()).Style(
					s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true), s.NoShrink(true))
				ui.Text(func() string { return fmt.Sprint(a.generatorHistoryCount()) }).Style(genHistCountPill)
				ui.Box().Style(s.Grow(1), s.Basis(0))
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
					ui.Icon(lockSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(locales.GeneratorHistoryCollapsedNote()).Style(
						s.FontSize(10), s.TextColor(cTextMuted), s.SingleLine(true))
				})
				ui.Text(locales.GeneratorHistoryExpand()).Style(
					s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cAccent), s.SingleLine(true), s.NoShrink(true))
				ui.Icon(chevronSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.NoShrink(true))
			})
	})
}

// generatorHistoryPanel is the inline collapsible history panel on the main
// standalone generator page.
func (a *app) generatorHistoryPanel() {
	ui.Column().Style(dlgSection).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Icon(generatorClockSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted))
				ui.Text(locales.GeneratorHistoryTitle()).Style(dlgSectionHead)
				ui.Text(func() string {
					n := a.generatorHistoryCount()
					text := locales.GeneratorHistoryCount(n)
					if n >= crypto.GeneratorHistoryMaxEntries {
						text += " · " + locales.GeneratorHistoryLimit()
					}
					return text
				}).Style(genHint)
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Row().Style(genLink).Role(ui.RoleButton).Label(locales.GeneratorHistoryClear()).Focusable().
					Disabled(func() bool { return a.generatorHistoryCount() == 0 }).
					OnClick(func() {
						a.generatorHistoryClear()
						a.toast(locales.GeneratorHistoryClearedToast(), "", "success")
					}).Children(func() {
					ui.Text(locales.GeneratorHistoryClear())
				})
				ui.Box().Style(genIconButton).Role(ui.RoleButton).Label(locales.GeneratorHistoryCollapse()).
					Tooltip(locales.GeneratorHistoryCollapse()).Focusable().
					OnClick(func() { a.toggleMainGeneratorHistory() }).Children(func() {
					ui.Icon(chevronSVG).Style(s.Width(12), s.Height(12))
				})
			})
		})
		a.generatorHistoryRows(false, nil)
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(5)).Children(func() {
			ui.Icon(lockSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true))
			ui.Text(locales.GeneratorHistoryNote()).Style(genNote, s.Grow(1), s.Basis(0))
		})
	})
}

// generatorHistoryRows lists recent entries, newest first, masked by default.
func (a *app) generatorHistoryRows(allowUse bool, onUse func(generatorHistoryEntry)) {
	ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
		ui.Show(func() bool { return a.generatorHistoryCount() == 0 }, func() {
			ui.Column().Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(3), s.Padding(14, 10)).Children(func() {
				ui.Icon(generatorDiceSVG).Style(s.Width(20), s.Height(20), s.TextColor(cTextMuted))
				ui.Text(locales.GeneratorHistoryEmpty()).Style(s.FontSize(12), s.TextColor(cTextSecondary))
				ui.Text(locales.GeneratorHistoryEmptyHint()).Style(genHint)
			})
		})
		ui.For(func() []generatorHistoryEntry { return a.generatorHistorySnapshot() },
			func(e generatorHistoryEntry) string { return e.ID },
			func(e generatorHistoryEntry) {
				a.generatorHistoryRow(e, allowUse, onUse)
			})
	})
}

func (a *app) generatorHistoryRow(e generatorHistoryEntry, allowUse bool, onUse func(generatorHistoryEntry)) {
	ui.Row().Style(genHistRow).Children(func() {
		ui.Box().Style(genHistIconBox).Children(func() {
			if e.Algorithm == crypto.GeneratorAlgorithmPassphrase {
				ui.Text("Aa").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cAccent))
				return
			}
			ui.Icon(generatorDiceSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccent))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(func() string {
				if a.generatorRevealed.Has(e.ID) {
					return e.Value
				}
				return masked(e.Value)
			}).Style(genHistRowValue, s.Dynamic(func() s.Attr {
				if a.generatorRevealed.Has(e.ID) {
					return s.Of(s.TextColor(cTextPrimary))
				}
				return s.Of(s.TextColor(cTextSecondary))
			}))
			ui.Text(generatorEntrySummary(e)+" · "+generatorEntryTime(e.CreatedAt)).Style(
				genHint, s.SingleLine(true))
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(3), s.NoShrink(true)).Children(func() {
			ui.Box().Style(genIconButton).Role(ui.RoleButton).
				Label(func() string {
					if a.generatorRevealed.Has(e.ID) {
						return locales.GeneratorHistoryHide()
					}
					return locales.GeneratorHistoryShow()
				}).
				Tooltip(func() string {
					if a.generatorRevealed.Has(e.ID) {
						return locales.GeneratorHistoryHide()
					}
					return locales.GeneratorHistoryShow()
				}).
				Focusable().
				OnClick(func() { a.toggleGeneratorEntryReveal(e.ID) }).
				Children(func() {
					ui.Icon(func() *ui.SVG {
						if a.generatorRevealed.Has(e.ID) {
							return eyeOffSVG
						}
						return eyeSVG
					}).Style(s.Width(13), s.Height(13))
				})
			ui.Box().Style(genIconButton).Role(ui.RoleButton).Label(locales.GeneratorHistoryCopy()).
				Tooltip(locales.GeneratorHistoryCopy()).Focusable().
				OnClick(func() {
					a.copySecretText(e.Value)
					a.toast(locales.GeneratorCopiedToast(), "", "success")
				}).Children(func() {
				ui.Icon(generatorCopySVG).Style(s.Width(13), s.Height(13))
			})
			if allowUse && onUse != nil {
				ui.Row().Style(genChipOn).Role(ui.RoleButton).Label(locales.GeneratorHistoryUse()).Focusable().
					OnClick(func() { onUse(e) }).Children(func() {
					ui.Text(locales.GeneratorHistoryUse())
				})
			}
			ui.Box().Style(genIconButtonDanger).Role(ui.RoleButton).Label(locales.GeneratorHistoryDelete()).
				Tooltip(locales.GeneratorHistoryDelete()).Focusable().
				OnClick(func() {
					a.generatorHistoryDelete(e.ID)
					a.toast(locales.GeneratorHistoryDeletedToast(), "", "success")
				}).Children(func() {
				ui.Icon(trashSVG).Style(s.Width(12), s.Height(12))
			})
		})
	})
}

// generatorHistoryDialog is the secondary history modal used by the Create
// Login / Send editors. Each open starts fully masked; Use fills the editor's
// password field and closes the dialog.
func (a *app) generatorHistoryDialog() {
	ui.DialogFor(a.generatorHistoryModal, func(req *generatorHistoryModalRequest, panel ui.Element) {
		panel.Label(locales.GeneratorHistoryTitle()).Style(dialogAnim, dlgBody, s.Width(560))
		closeModal := func() { a.closeGeneratorHistoryModal() }
		ui.Row().Style(dlgHead).Children(func() {
			ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
				ui.Icon(generatorClockSVG).Style(s.Width(17), s.Height(17), s.TextColor(cAccent))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Text(locales.GeneratorHistoryTitle()).Style(dlgTitle)
				ui.Text(func() string {
					return locales.GeneratorHistoryCount(a.generatorHistoryCount())
				}).Style(dlgSub)
			})
			ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.GeneratorHistoryClose()).
				Tooltip(locales.GeneratorHistoryClose()).Focusable().OnClick(closeModal).Children(func() {
				ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
			})
		})
		ui.ScrollView().Style(dlgScroll, s.MaxHeight(360)).Children(func() {
			a.generatorHistoryRows(true, func(e generatorHistoryEntry) {
				if req.Use != nil {
					req.Use(e)
				}
				closeModal()
			})
		})
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10),
			s.Padding(10, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(5), s.Grow(1), s.Basis(0)).Children(func() {
				ui.Icon(lockSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.NoShrink(true))
				ui.Text(locales.GeneratorHistoryNote()).Style(genNote, s.Grow(1), s.Basis(0))
			})
			ui.Row().Style(genLink).Role(ui.RoleButton).Label(locales.GeneratorHistoryClear()).Focusable().
				Disabled(func() bool { return a.generatorHistoryCount() == 0 }).
				OnClick(func() {
					a.generatorHistoryClear()
					a.toast(locales.GeneratorHistoryClearedToast(), "", "success")
				}).Children(func() {
				ui.Text(locales.GeneratorHistoryClear())
			})
		})
	})
}

// generatorEditorExtras renders the collapsible options card and the
// collapsed "Recent generations" launcher (which opens the secondary modal)
// used by Create Login and Create Send.
func (a *app) generatorEditorExtras(g *generatorState) {
	ui.Column().Style(dlgSection).Children(func() {
		a.generatorOptions(g, true, false)
	})
}

// generatorEditorFooterRow renders the compact result summary line beneath an
// editor's password field: summary, strength word, copy, and the options
// toggle.
func (a *app) generatorEditorFooterRow(g *generatorState) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
		ui.Show(func() bool { return g.current.Get().Value != "" }, func() {
			ui.Text(func() string {
				res := g.current.Get()
				return generatorSummary(res) + " · " + generatorStrengthLabel(res.Bits) + fmt.Sprintf(" · ≈ %d bit", int(math.Round(res.Bits)))
			}).Style(genHint)
			ui.Text("·").Style(genHint)
		})
		ui.Row().Style(genLink).Role(ui.RoleButton).Label(locales.GeneratorCopy()).Focusable().
			Disabled(func() bool { return g.current.Get().Value == "" }).
			OnClick(func() {
				res := g.current.Peek()
				if res.Value == "" {
					return
				}
				a.copySecretText(res.Value)
				g.draftID.Set("")
				a.toast(locales.GeneratorCopiedToast(), "", "success")
			}).Children(func() {
			ui.Text(locales.GeneratorCopy())
		})
		ui.Row().Style(genLink).Role(ui.RoleButton).Label(func() string {
			if g.optionsOpen.Get() {
				return locales.GeneratorHideOptions()
			}
			return locales.GeneratorShowOptions()
		}).Focusable().OnClick(func() {
			g.optionsOpen.Set(!g.optionsOpen.Peek())
		}).Children(func() {
			ui.Text(func() string {
				if g.optionsOpen.Get() {
					return locales.GeneratorHideOptions()
				}
				return locales.GeneratorShowOptions()
			})
		})
	})
}

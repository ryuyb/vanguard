package app

import (
	"strings"
	"unicode/utf8"

	"vanguard/internal/portability"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type exportFmtPillMatch struct{}

var (
	portExportBody = s.Of(s.Width(480), s.MaxWidth(s.Fill), s.Gap(14))
	portImportBody = s.Of(s.Width(520), s.MaxWidth(s.Fill), s.Gap(14))

	portSegTrack = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(3), s.Width(s.Fill),
		s.Padding(3), s.Radius(10), s.Background(cInputBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	portSegOpt = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(5),
		s.Grow(1), s.Basis(0), s.Height(30), s.Radius(7),
		s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextSecondary),
		s.Hover(s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	portSegOptOn = s.Of(
		portSegOpt,
		s.TextColor(cTextPrimary), s.FontWeight(s.Semibold),
	)
	portSegPill = s.Of(
		s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
		s.Radius(7), s.Background(cCardBg),
		s.BorderWidth(0.5), s.BorderColor(cCardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(15, 23, 42, 0.08)}),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Match: exportFmtPillMatch{}}),
	)

	portBadge = s.Of(
		s.Padding(2, 8), s.Radius(99), s.NoShrink(true),
		s.FontSize(11), s.FontWeight(s.Medium),
	)
	portBanner = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(9),
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(10),
	)
	portBannerText = s.Of(
		s.Grow(1), s.Basis(0), s.FontSize(12), s.LineHeight(1.45),
		s.TextColor(cTextPrimary), s.Wrap(true),
	)

	portFileDrop = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12),
		s.Width(s.Fill), s.Padding(12, 14), s.Radius(10),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cInputBorder),
	)
	portFileIconBox = s.Of(
		s.Width(34), s.Height(34), s.Radius(8), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
	)
	portTypePill = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
		s.Padding(3, 9), s.Radius(99), s.FontSize(11.5), s.FontWeight(s.Medium),
	)
	portProgressTrack = s.Of(
		s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(7), s.Radius(99),
		s.Overflow(s.Clip), s.Background(cHoverBg),
	)
	portProgressFill = s.Of(
		s.Height(s.Fill), s.Radius(99), s.Background(cAccent),
	)
	portWarnBox = s.Of(
		s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Gap(4),
		s.Background(cWarning.Alpha(0.11)),
	)
	portSaveDisabled = s.Of(
		dlgSave, s.Opacity(0.45), s.Hover(s.Background(cAccent)),
	)
)

/* Export Vault Dialog */

func (a *app) exportDialog() {
	ui.Dialog(a.exportOpen, func(panel ui.Element) {
		panel.Label(locales.ExportDialogTitle()).Style(dialogAnim)

		format := ui.NewSignal(portability.FormatBitwardenEncryptedJSON)
		filePwd := ui.NewSignal("")
		filePwdConfirm := ui.NewSignal("")
		masterPwd := ui.NewSignal("")
		showFilePwd := ui.NewSignal(false)
		showFileConfirm := ui.NewSignal(false)
		showMasterPwd := ui.NewSignal(false)
		filePwdErr := ui.NewSignal("")
		fileConfirmErr := ui.NewSignal("")
		masterErr := ui.NewSignal("")
		exportErr := ui.NewSignal("")

		closeDlg := func() {
			if a.exportBusy.Peek() {
				return
			}
			filePwd.Set("")
			filePwdConfirm.Set("")
			masterPwd.Set("")
			a.exportOpen.Set(false)
		}

		var confirmEl, masterEl ui.Element
		submit := func() {
			if a.exportBusy.Peek() {
				return
			}
			f := format.Peek()
			ok := true
			fp := filePwd.Peek()
			fc := filePwdConfirm.Peek()
			mp := masterPwd.Peek()

			if f == portability.FormatBitwardenEncryptedJSON {
				switch {
				case fp == "":
					filePwdErr.Set(locales.ExportErrFilePwdRequired())
					ok = false
				case utf8.RuneCountInString(fp) < 8:
					filePwdErr.Set(locales.ExportErrFilePwdShort())
					ok = false
				default:
					filePwdErr.Set("")
				}
				switch {
				case fc == "":
					fileConfirmErr.Set(locales.ExportErrFilePwdConfirm())
					ok = false
				case fc != fp:
					fileConfirmErr.Set(locales.ExportErrFilePwdMismatch())
					ok = false
				default:
					fileConfirmErr.Set("")
				}
			} else {
				filePwdErr.Set("")
				fileConfirmErr.Set("")
			}

			if mp == "" {
				masterErr.Set(locales.ExportErrMasterRequired())
				ok = false
			} else {
				masterErr.Set("")
			}
			if !ok {
				return
			}

			exportErr.Set("")
			a.performExport(f, fp, mp, func(errMsg string) {
				if errMsg == "" {
					filePwd.Set("")
					filePwdConfirm.Set("")
					masterPwd.Set("")
					return
				}
				if errMsg == locales.AuthErrWrongPassword() {
					masterErr.Set(errMsg)
				} else {
					exportErr.Set(errMsg)
				}
			})
		}

		activeCounts := func() (total, csvSupported, folders, attachments int) {
			v := a.vault.Get()
			folders = len(v.Folders)
			for _, c := range v.Ciphers {
				if c.Deleted() {
					continue
				}
				total++
				attachments += len(c.Attachments)
				if c.Type == vault.TypeLogin || c.Type == vault.TypeNote {
					csvSupported++
				}
			}
			return total, csvSupported, folders, attachments
		}

		ui.Column().Style(portExportBody).Children(func() {
			// Header
			ui.Row().Style(dlgHead).Children(func() {
				ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
					ui.Icon(exportSVG).Style(s.Width(18), s.Height(18), s.TextColor(cAccent))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
					ui.Text(locales.ExportDialogTitle()).Style(dlgTitle)
					ui.Text(func() string {
						total, _, folders, _ := activeCounts()
						return locales.ExportDialogSubtitle(total, folders)
					}).Style(dlgSub)
				})
				ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Focusable().
					OnClick(closeDlg).
					Children(func() { ui.Icon(closeSVG).Style(s.Width(14), s.Height(14)) })
			})

			// Format segmented selector + status badge
			ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(locales.ExportFormatLabel()).Style(dlgLabel)
					ui.Box().Style(portBadge, s.Dynamic(func() s.Attr {
						switch format.Get() {
						case portability.FormatBitwardenJSON, portability.FormatBitwardenZIP:
							return s.Of(s.Background(cDanger.Alpha(0.10)), s.TextColor(cDanger))
						case portability.FormatBitwardenCSV:
							return s.Of(s.Background(cWarning.Alpha(0.12)), s.TextColor(cWarning))
						default:
							return s.Of(s.Background(cSuccessSoft), s.TextColor(cSuccess))
						}
					})).Children(func() {
						ui.Text(func() string {
							switch format.Get() {
							case portability.FormatBitwardenJSON:
								return locales.ExportBadgePlain()
							case portability.FormatBitwardenZIP:
								return locales.ExportBadgeZIP()
							case portability.FormatBitwardenCSV:
								return locales.ExportBadgeCSV()
							default:
								return locales.ExportBadgeEncrypted()
							}
						})
					})
				})

				ui.Row().Style(portSegTrack).Children(func() {
					for _, opt := range []struct {
						val   portability.Format
						label func() string
						icon  *ui.SVG
					}{
						{portability.FormatBitwardenEncryptedJSON, locales.ExportFormatEncJSON, lockSVG},
						{portability.FormatBitwardenJSON, locales.ExportFormatPlainJSON, nil},
						{portability.FormatBitwardenZIP, locales.ExportFormatZIP, nil},
						{portability.FormatBitwardenCSV, locales.ExportFormatCSV, nil},
					} {
						ui.Row().Style(s.Dynamic(func() s.Attr {
							if format.Get() == opt.val {
								return portSegOptOn
							}
							return portSegOpt
						})).Role(ui.RoleButton).Label(opt.label()).Focusable().
							OnClick(func() {
								format.Set(opt.val)
								exportErr.Set("")
							}).
							Children(func() {
								ui.Show(func() bool { return format.Get() == opt.val }, func() {
									ui.Box().Style(portSegPill)
								})
								if opt.icon != nil {
									ui.Icon(opt.icon).Style(s.Width(12), s.Height(12), s.NoShrink(true))
								}
								ui.Text(opt.label)
							})
					}
				})
			})

			// Dynamic info / warning banner
			ui.Row().Style(portBanner, s.Dynamic(func() s.Attr {
				switch format.Get() {
				case portability.FormatBitwardenJSON, portability.FormatBitwardenZIP:
					return s.Background(cDanger.Alpha(0.09))
				case portability.FormatBitwardenCSV:
					return s.Background(cWarning.Alpha(0.11))
				default:
					return s.Background(cAccentSoft)
				}
			})).Children(func() {
				ui.Icon(func() *ui.SVG {
					if format.Get() == portability.FormatBitwardenEncryptedJSON {
						return shieldSVG
					}
					return warnSVG
				}).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.MarginTop(1), s.TextColor(func() s.Color {
					switch format.Get() {
					case portability.FormatBitwardenJSON, portability.FormatBitwardenZIP:
						return cDanger
					case portability.FormatBitwardenCSV:
						return cWarning
					default:
						return cAccent
					}
				}))
				ui.Text(func() string {
					total, sup, _, atts := activeCounts()
					switch format.Get() {
					case portability.FormatBitwardenJSON:
						return locales.ExportBannerPlain()
					case portability.FormatBitwardenZIP:
						return locales.ExportBannerZIP(atts)
					case portability.FormatBitwardenCSV:
						return locales.ExportBannerCSV(sup, total)
					default:
						if atts > 0 {
							return locales.ExportBannerEncryptedWithAttachments(atts)
						}
						return locales.ExportBannerEncrypted()
					}
				}).Style(portBannerText)
			})

			// File encryption password section (Encrypted JSON only)
			ui.Show(func() bool { return format.Get() == portability.FormatBitwardenEncryptedJSON }, func() {
				ui.Column().Style(dlgSection).Children(func() {
					ui.Text(strings.ToUpper(locales.ExportFilePwdSection())).Style(dlgSectionHead)
					a.passwordField(
						locales.ExportFilePwdLabel(),
						filePwd,
						locales.ExportFilePwdPlaceholder(),
						filePwdErr,
						showFilePwd,
						true,
						func() {
							if confirmEl.Valid() {
								confirmEl.Focus()
							}
						},
					)
					confirmEl = a.passwordField(
						locales.ExportFilePwdConfirmLabel(),
						filePwdConfirm,
						locales.ExportFilePwdConfirmPlaceholder(),
						fileConfirmErr,
						showFileConfirm,
						false,
						func() {
							if masterEl.Valid() {
								masterEl.Focus()
							}
						},
					)
					ui.Text(locales.ExportFilePwdHint()).Style(dlgHint, s.Wrap(true))
				})
			})

			// Master password re-authentication section
			ui.Column().Style(dlgSection).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(strings.ToUpper(locales.ExportVerifySection())).Style(dlgSectionHead)
					if email := a.user.Email; email != "" {
						ui.Text(email).Style(s.FontSize(11), s.TextColor(cTextMuted))
					}
				})
				masterEl = a.passwordField(
					locales.ExportMasterPwdLabel(),
					masterPwd,
					locales.ExportMasterPwdPlaceholder(),
					masterErr,
					showMasterPwd,
					false,
					submit,
				)
			})

			ui.Show(func() bool { return exportErr.Get() != "" }, func() {
				ui.Text(func() string { return exportErr.Get() }).Style(dlgError, s.Wrap(true))
			})

			// Footer
			ui.Row().Style(dlgFoot).Children(func() {
				ui.Row().Style(dlgFootNote).Children(func() {
					ui.Icon(lockSVG).Style(s.Width(12), s.Height(12))
					ui.Text(locales.ExportFootNote())
				})
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.CommonCancel()).Focusable().
						OnClick(closeDlg).
						Children(func() { ui.Text(locales.CommonCancel()) })
					ui.Row().Style(s.Dynamic(func() s.Attr {
						if a.exportBusy.Get() {
							return portSaveDisabled
						}
						return dlgSave
					})).Role(ui.RoleButton).Label(locales.ExportDialogTitle()).Focusable().
						OnClick(submit).
						Children(func() {
							ui.Text(func() string {
								if a.exportBusy.Get() {
									return locales.ExportBusy()
								}
								switch format.Get() {
								case portability.FormatBitwardenJSON:
									return locales.ExportSubmitPlain()
								case portability.FormatBitwardenZIP:
									return locales.ExportSubmitZIP()
								case portability.FormatBitwardenCSV:
									return locales.ExportSubmitCSV()
								default:
									return locales.ExportSubmitEncrypted()
								}
							})
						})
				})
			})
		})
	})
}

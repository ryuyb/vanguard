package app

import (
	"maps"
	"strings"
	"vanguard/internal/bitwarden"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// applyTransport checks the restored options are still valid; a header or
// certificate that no longer parses is logged at startup instead of
// silently failing every request.
func (a *app) applyTransport() error {
	return a.transportOptions().Validate()
}

// transportForServer returns the connection options configured for server,
// falling back to a.transport when no server-specific entry exists.
func (a *app) transportForServer(server string) bitwarden.TransportOptions {
	if key := normalizeServerKey(server); key != "" && a.serverTransports != nil {
		if opts, ok := a.serverTransports[key]; ok {
			return bitwarden.TransportOptions{Headers: cloneStringMap(opts.Headers), CACertPEM: opts.CACertPEM}
		}
	}
	return a.transportOptions()
}

// transportOptions are the server connection options as the app holds them
// in memory: extra headers a reverse proxy in front of the server asks for,
// and a private CA certificate it signs with. They belong to the server
// address, not the account, so they apply to whoever signs in there.
func (a *app) transportOptions() bitwarden.TransportOptions {
	return bitwarden.TransportOptions{Headers: cloneStringMap(a.transport.Headers), CACertPEM: a.transport.CACertPEM}
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	maps.Copy(out, in)
	return out
}

// saveTransport validates the server connection options, keeps them in
// state.json, and applies them to the live session's client so the next
// request uses them.
func (a *app) saveTransport(opts bitwarden.TransportOptions) error {
	opts.Headers = cloneStringMap(opts.Headers)
	opts.CACertPEM = strings.TrimSpace(opts.CACertPEM)
	if err := opts.Validate(); err != nil {
		return err
	}
	a.transport = opts
	srvKey := normalizeServerKey(a.serverAddr())
	if a.serverTransports == nil {
		a.serverTransports = map[string]bitwarden.TransportOptions{}
	}
	if opts.IsZero() {
		delete(a.serverTransports, srvKey)
	} else if srvKey != "" {
		a.serverTransports[srvKey] = a.transportOptions()
	}
	if a.transportRev != nil {
		a.transportRev.Set(a.transportRev.Peek() + 1)
	}
	if a.store != nil {
		cp := a.transportOptions()
		trMap := make(map[string]bitwarden.TransportOptions, len(a.serverTransports))
		for k, v := range a.serverTransports {
			trMap[k] = bitwarden.TransportOptions{Headers: cloneStringMap(v.Headers), CACertPEM: v.CACertPEM}
		}
		if err := a.store.updateState(func(st *persistedState) {
			if cp.IsZero() {
				st.Transport = nil
			} else {
				st.Transport = &cp
			}
			if len(trMap) == 0 {
				st.ServerTransports = nil
			} else {
				st.ServerTransports = trMap
			}
		}); err != nil {
			return err
		}
	}
	for _, sl := range a.slots {
		if sl.Session != nil && sl.Session.API != nil && normalizeServerKey(sl.Account.Server) == srvKey {
			if err := sl.Session.API.SetTransport(a.transportOptions()); err != nil {
				return err
			}
		}
	}
	if a.session != nil && a.session.API != nil {
		return a.session.API.SetTransport(a.transportOptions())
	}
	return nil
}

// clearTransport forgets the server connection options: all headers and
// the private CA, back to the plain client.
func (a *app) clearTransport() error {
	return a.saveTransport(bitwarden.TransportOptions{})
}

// transportPreview is the one-line summary the Preferences row shows:
// "2 headers · Private CA" or "None".
func transportPreview(opts bitwarden.TransportOptions) string {
	var parts []string
	if n := len(opts.Headers); n == 1 {
		parts = append(parts, locales.PrefsTransportOneHeader())
	} else if n > 1 {
		parts = append(parts, locales.PrefsTransportHeaders(n))
	}
	if strings.TrimSpace(opts.CACertPEM) != "" {
		parts = append(parts, locales.PrefsTransportPrivateCA())
	}
	if len(parts) == 0 {
		return locales.PrefsTransportNone()
	}
	return strings.Join(parts, " · ")
}

// transportDialog shows the editor: proxy headers as "Name: value" lines
// and a PEM CA certificate.
func (a *app) transportDialog() {
	ui.Dialog(a.transportOpen, func(panel ui.Element) {
		panel.Label(locales.PrefsTransportDialogTitle()).Style(dialogAnim)

		headers := ui.NewSignal(bitwarden.FormatHeaders(a.transport.Headers))
		caPEM := ui.NewSignal(a.transport.CACertPEM)
		errMsg := ui.NewSignal("")

		closeDlg := func() {
			headers.Set("")
			caPEM.Set("")
			errMsg.Set("")
			a.transportOpen.Set(false)
		}

		submit := func() {
			parsed, err := bitwarden.ParseHeaders(headers.Peek())
			if err != nil {
				errMsg.Set(locales.PrefsTransportErrInvalid(err.Error()))
				return
			}
			opts := bitwarden.TransportOptions{Headers: parsed, CACertPEM: strings.TrimSpace(caPEM.Peek())}
			if err := opts.Validate(); err != nil {
				errMsg.Set(locales.PrefsTransportErrInvalid(err.Error()))
				return
			}
			if err := a.saveTransport(opts); err != nil {
				errMsg.Set(locales.PrefsTransportErrInvalid(err.Error()))
				return
			}
			closeDlg()
		}

		ui.Column().Style(s.Width(500), s.MaxWidth(s.Fill), s.Gap(14)).Children(func() {
			ui.Row().Style(dlgHead).Children(func() {
				ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
					ui.Icon(shieldSVG).Style(s.Width(18), s.Height(18), s.TextColor(cAccent))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
					ui.Text(locales.PrefsTransportDialogTitle()).Style(dlgTitle)
					ui.Text(locales.PrefsTransportDialogSubtitle()).Style(dlgSub, s.Wrap(true))
				})
				ui.Box().Style(dlgClose).
					Role(ui.RoleButton).
					Label(locales.CommonClose()).
					Focusable().
					OnClick(closeDlg).
					Children(func() {
						ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
					})
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				ui.Text(locales.PrefsTransportHeadersLabel()).Style(dlgLabel)
				ui.TextArea(headers).
					Placeholder(locales.PrefsTransportHeadersPlaceholder()).
					Label(locales.PrefsTransportHeadersLabel()).
					Style(dlgAreaMono)
				ui.Text(locales.PrefsTransportHeadersHint()).Style(dlgHint, s.Wrap(true))
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				ui.Text(locales.PrefsTransportCALabel()).Style(dlgLabel)
				ui.TextArea(caPEM).
					Placeholder(locales.PrefsTransportCAPlaceholder()).
					Label(locales.PrefsTransportCALabel()).
					Style(dlgAreaMono)
				ui.Text(locales.PrefsTransportCAHint()).Style(dlgHint, s.Wrap(true))
			})

			ui.Show(func() bool { return errMsg.Get() != "" }, func() {
				ui.Text(func() string { return errMsg.Get() }).Style(dlgError, s.Wrap(true))
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Justify(s.End), s.Gap(8), s.Width(s.Fill), s.PaddingTop(14)).Children(func() {
			ui.Row().Style(dlgCancel).
				Role(ui.RoleButton).
				Label(locales.CommonCancel()).
				Focusable().
				OnClick(closeDlg).
				Children(func() { ui.Text(locales.CommonCancel()) })
			ui.Row().Style(dlgSave).
				Role(ui.RoleButton).
				Label(locales.CommonSave()).
				Focusable().
				OnClick(submit).
				Children(func() { ui.Text(locales.CommonSave()) })
		})
	})
}

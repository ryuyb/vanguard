package app

import (
	"context"
	"log"
	"strings"
	"sync"

	"vanguard/internal/sshagent"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// sshAgentRuntime holds the read-only local SSH agent lifecycle, key snapshot,
// and authorization prompt state.
type sshAgentRuntime struct {
	sshAgent                 *sshagent.Server
	sshAgentEndpointOverride string
	sshMu                    sync.RWMutex
	sshUnlocked              bool
	sshMode                  string
	sshKeys                  []sshagent.Identity
	sshPromptReq             *ui.Signal[*sshPromptRequest]
	sshPromptSem             chan struct{}
	prefSSHAgentEnabled      *ui.Signal[bool]
	prefSSHAgentMode         *ui.Signal[string]
	prefSSHAgentEndpoint     *ui.Signal[string]
	prefSSHAgentErr          *ui.Signal[string]
}

func (s *sshAgentRuntime) init() {
	s.sshPromptReq = ui.NewSignal[*sshPromptRequest](nil)
	s.sshPromptSem = make(chan struct{}, 1)
	s.prefSSHAgentEnabled = ui.NewSignal(false)
	s.prefSSHAgentMode = ui.NewSignal(string(sshagent.ModeAsk))
	s.prefSSHAgentEndpoint = ui.NewSignal("")
	s.prefSSHAgentErr = ui.NewSignal("")
}

// sshPromptRequest is one pending sign request shown in the main window's
// modal. The authorization goroutine waits on decision; resolve is
// idempotent so a click, Escape, lock and timeout can all race safely.
type sshPromptRequest struct {
	keyName     string
	account     string
	fingerprint string
	algorithm   string
	digest      string
	dataLen     int

	decision chan bool

	mu        sync.Mutex
	cancelled bool
	resolved  bool
}

func (r *sshPromptRequest) cancel() {
	r.mu.Lock()
	r.cancelled = true
	r.mu.Unlock()
}

func (r *sshPromptRequest) resolve(ok bool) {
	r.mu.Lock()
	if r.cancelled || r.resolved {
		r.mu.Unlock()
		return
	}
	r.resolved = true
	r.mu.Unlock()
	r.decision <- ok
}

// appendSSHKeys collects the SSH key items of one vault. Trashed and archived
// items are skipped; the private key is never copied into logs.
func appendSSHKeys(dst []sshagent.Identity, slotID, accountLabel string, v vault.Vault) []sshagent.Identity {
	for _, c := range v.Ciphers {
		if c.Type != vault.TypeSSHKey || c.SSHKey == nil || c.Deleted() || c.Archived() {
			continue
		}
		if strings.TrimSpace(c.SSHKey.PrivateKey) == "" {
			continue
		}
		id := c.ID
		if slotID != "" {
			id = slotID + "\x00" + c.ID
		}
		dst = append(dst, sshagent.Identity{
			ID:          id,
			Name:        c.Name,
			Account:     accountLabel,
			PrivateKey:  c.SSHKey.PrivateKey,
			PublicKey:   c.SSHKey.PublicKey,
			Fingerprint: c.SSHKey.KeyFingerprint,
		})
	}
	return dst
}

// refreshSSHAgentState rebuilds the agent's vault snapshot from the current
// signals. It runs on the UI thread after vault, screen or lock changes and
// drops the previous private key copies, so locking and signing out clear
// key material from the agent's memory.
func (a *app) refreshSSHAgentState() {
	mode := a.prefs.SSHAgentMode
	if mode != string(sshagent.ModeVaultLock) {
		mode = string(sshagent.ModeAsk)
	}
	if a.sshAgent == nil {
		// No running endpoint: never hold a key snapshot, even if the
		// preference is on but startup failed or retry has not succeeded.
		a.sshMu.Lock()
		for i := range a.sshKeys {
			a.sshKeys[i].PrivateKey = ""
		}
		a.sshKeys = nil
		a.sshUnlocked = false
		a.sshMode = mode
		a.sshMu.Unlock()
		return
	}
	unlocked := a.screen.Peek() == screenVault && a.hasAnyUnlockedAccountPeek()
	var keys []sshagent.Identity
	if unlocked {
		if len(a.slots) == 0 {
			keys = appendSSHKeys(keys, "", "", a.vault.Peek())
		} else {
			for _, sl := range a.slots {
				if sl.Locked.Peek() {
					continue
				}
				keys = appendSSHKeys(keys, sl.ID, sl.displayLabel(), a.slotVaultPeek(sl))
			}
		}
	}
	a.sshMu.Lock()
	for i := range a.sshKeys {
		a.sshKeys[i].PrivateKey = ""
	}
	a.sshUnlocked = unlocked
	a.sshMode = mode
	a.sshKeys = keys
	a.sshMu.Unlock()
}

// sshAgentState is the callback the agent calls from connection goroutines.
func (a *app) sshAgentState() sshagent.State {
	a.sshMu.RLock()
	defer a.sshMu.RUnlock()
	keys := make([]sshagent.Identity, len(a.sshKeys))
	copy(keys, a.sshKeys)
	mode := sshagent.Mode(a.sshMode)
	if mode != sshagent.ModeVaultLock {
		mode = sshagent.ModeAsk
	}
	return sshagent.State{Unlocked: a.sshUnlocked, Mode: mode, Keys: keys}
}

// startSSHAgent creates the local endpoint if it is not running yet.
func (a *app) startSSHAgent() error {
	if a.sshAgent != nil {
		if a.prefSSHAgentEndpoint != nil {
			a.prefSSHAgentEndpoint.Set(a.sshAgent.Endpoint())
		}
		return nil
	}
	srv := sshagent.New(sshagent.Options{
		Endpoint:  a.sshAgentEndpointOverride,
		State:     a.sshAgentState,
		Authorize: a.authorizeSSHSign,
		Logf:      func(format string, args ...any) { log.Printf(format, args...) },
	})
	// Publish the server before refreshing so the snapshot is built for a
	// running endpoint; roll both back if Start fails.
	a.sshAgent = srv
	a.refreshSSHAgentState()
	endpoint, err := srv.Start()
	if err != nil {
		a.sshAgent = nil
		a.clearSSHAgentKeys()
		return err
	}
	if a.prefSSHAgentEndpoint != nil {
		a.prefSSHAgentEndpoint.Set(endpoint)
	}
	if a.prefSSHAgentErr != nil {
		a.prefSSHAgentErr.Set("")
	}
	return nil
}

// reportSSHAgentStartError records a start failure and ensures no key
// snapshot is kept while the endpoint is not running.
func (a *app) reportSSHAgentStartError(err error) {
	a.clearSSHAgentKeys()
	if a.prefSSHAgentErr != nil {
		a.prefSSHAgentErr.Set(locales.PrefsSSHAgentStartErr(err.Error()))
	}
}

// stopSSHAgent closes the listener, removes the endpoint and denies any
// pending prompt.
func (a *app) stopSSHAgent() {
	if a.sshAgent != nil {
		if err := a.sshAgent.Stop(); err != nil {
			log.Printf("stopping ssh agent: %v", err)
		}
		a.sshAgent = nil
	}
	a.clearSSHPrompt()
	a.clearSSHAgentKeys()
	if a.prefSSHAgentEndpoint != nil {
		a.prefSSHAgentEndpoint.Set("")
	}
}

// clearSSHAgentKeys drops the agent's private key copies while the endpoint
// is disabled.
func (a *app) clearSSHAgentKeys() {
	a.sshMu.Lock()
	for i := range a.sshKeys {
		a.sshKeys[i].PrivateKey = ""
	}
	a.sshKeys = nil
	a.sshUnlocked = false
	a.sshMu.Unlock()
}

// cancelSSHAgentPending refuses prompts waiting for a decision without
// closing the endpoint, so locking the vault immediately rejects requests.
func (a *app) cancelSSHAgentPending() {
	if a.sshAgent != nil {
		a.sshAgent.CancelPending()
	}
	a.clearSSHPrompt()
}

func (a *app) clearSSHPrompt() {
	if a.sshPromptReq == nil {
		return
	}
	if p := a.sshPromptReq.Peek(); p != nil {
		p.cancel()
		a.sshPromptReq.Set(nil)
	}
}

// setSSHAgentEnabledPreference starts or stops the endpoint and persists the
// explicit opt-in.
func (a *app) setSSHAgentEnabledPreference(on bool) error {
	if on {
		a.prefs.SSHAgentEnabled = true
		if err := a.startSSHAgent(); err != nil {
			a.prefs.SSHAgentEnabled = false
			a.reportSSHAgentStartError(err)
			if a.prefSSHAgentEnabled != nil {
				a.prefSSHAgentEnabled.Set(false)
			}
			return err
		}
	} else {
		a.prefs.SSHAgentEnabled = false
		a.stopSSHAgent()
	}
	a.prefs.SSHAgentEnabled = on
	if a.prefSSHAgentEnabled != nil {
		a.prefSSHAgentEnabled.Set(on)
	}
	if a.prefSSHAgentErr != nil {
		a.prefSSHAgentErr.Set("")
	}
	a.savePreferences()
	return nil
}

func (a *app) setSSHAgentModePreference(mode string) {
	if mode != string(sshagent.ModeVaultLock) {
		mode = string(sshagent.ModeAsk)
	}
	a.prefs.SSHAgentMode = mode
	if a.prefSSHAgentMode != nil {
		a.prefSSHAgentMode.Set(mode)
	}
	a.refreshSSHAgentState()
	a.savePreferences()
}

// authorizeSSHSign shows at most one prompt at a time and waits for the
// user's answer. The agent's context cancels on timeout, disconnect, vault
// lock or disabling the agent.
func (a *app) authorizeSSHSign(ctx context.Context, req sshagent.PromptRequest) bool {
	if a.sshPromptSem == nil {
		return false
	}
	select {
	case a.sshPromptSem <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	defer func() { <-a.sshPromptSem }()
	if ctx.Err() != nil {
		return false
	}
	p := &sshPromptRequest{
		keyName:     req.KeyName,
		account:     req.Account,
		fingerprint: req.Fingerprint,
		algorithm:   req.Algorithm,
		digest:      req.DataSHA256,
		dataLen:     req.DataLen,
		decision:    make(chan bool, 1),
	}
	clearPrompt := func() {
		a.post(func() {
			if a.sshPromptReq != nil && a.sshPromptReq.Peek() == p {
				a.sshPromptReq.Set(nil)
			}
		})
	}
	a.post(func() {
		p.mu.Lock()
		if p.cancelled || ctx.Err() != nil || a.sshPromptReq == nil {
			p.mu.Unlock()
			return
		}
		// Set while holding p.mu so a concurrent cancel cannot enqueue its
		// clear before this write and leave a stale dialog behind.
		a.sshPromptReq.Set(p)
		p.mu.Unlock()
		if a.win != nil {
			a.show()
		}
	})
	select {
	case ok := <-p.decision:
		clearPrompt()
		return ok
	case <-ctx.Done():
		p.cancel()
		clearPrompt()
		return false
	}
}

func (a *app) sshPromptDialog() {
	if a.sshPromptReq == nil {
		return
	}
	ui.DialogFor(a.sshPromptReq, func(req *sshPromptRequest, panel ui.Element) {
		panel.Label(locales.SshAgentPromptTitle()).Style(dialogAnim, dlgBody, s.Width(460))
		// Any dismissal (Escape, outside click, signal cleared on lock)
		// refuses the request so the waiting client never hangs.
		ui.OnCleanup(func() { req.resolve(false) })

		allow := func() {
			req.resolve(true)
			if a.sshPromptReq.Peek() == req {
				a.sshPromptReq.Set(nil)
			}
		}
		deny := func() {
			req.resolve(false)
			if a.sshPromptReq.Peek() == req {
				a.sshPromptReq.Set(nil)
			}
		}

		ui.Row().Style(dlgHead).Children(func() {
			ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
				ui.Icon(keySVG).Style(s.Width(17), s.Height(17), s.TextColor(cAccent))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Text(locales.SshAgentPromptTitle()).Style(dlgTitle)
				ui.Text(locales.SshAgentPromptSubtitle()).Style(dlgSub, s.Wrap(true))
			})
			ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
				OnClick(deny).Children(func() {
				ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
			})
		})

		ui.Column().Style(dlgSection).Children(func() {
			keyCard := s.Of(
				s.Width(s.Fill), s.Gap(8), s.Padding(12, 14), s.Radius(10),
				s.Background(cInputBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
			)
			ui.Column().Style(keyCard).Children(func() {
				promptRow := func(label, value string, mono bool) {
					ui.Row().Style(s.Width(s.Fill), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
						ui.Text(label).Style(dlgLabel, s.NoShrink(true))
						if mono {
							ui.Text(value).Style(s.FontSize(12), s.Font("SF Mono"), s.TextColor(cTextPrimary), s.Wrap(true))
						} else {
							ui.Text(value).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.Wrap(true))
						}
					})
				}
				promptRow(locales.SshAgentPromptKey(), req.keyName, false)
				if req.account != "" {
					promptRow(locales.SshAgentPromptAccount(), req.account, false)
				}
				promptRow(locales.SshAgentPromptFingerprint(), req.fingerprint, true)
				promptRow(locales.SshAgentPromptRequest(), locales.SshAgentPromptRequestValue(req.algorithm, req.dataLen, req.digest), true)
			})
			ui.Text(locales.SshAgentPromptHint()).Style(dlgHint, s.Wrap(true))
		})

		ui.Row().Style(dlgFoot).Children(func() {
			ui.Box()
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button(locales.SshAgentPromptDeny()).Style(dlgCancel).OnClick(deny)
				ui.PrimaryButton(locales.SshAgentPromptAllow()).Style(dlgSave).OnClick(allow)
			})
		})
	})
}

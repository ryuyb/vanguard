package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vanguard/internal/sshagent"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

type testSSHKey struct {
	pem string
	pub ssh.PublicKey
	fp  string
}

func newTestSSHKey(t *testing.T, comment string) testSSHKey {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, comment)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return testSSHKey{
		pem: string(pem.EncodeToMemory(block)),
		pub: signer.PublicKey(),
		fp:  ssh.FingerprintSHA256(signer.PublicKey()),
	}
}

func shortAgentEndpoint(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "vssa")
	if err != nil {
		dir, err = os.MkdirTemp("", "vssa")
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "agent.sock")
}

type sshTestClient struct {
	conn net.Conn
	ag   agent.ExtendedAgent
}

func dialTestAgent(t *testing.T, endpoint string) sshTestClient {
	t.Helper()
	conn, err := net.Dial("unix", endpoint)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return sshTestClient{conn: conn, ag: agent.NewClient(conn)}
}

// setupSSHAgentApp opens the vault, stores a usable SSH key in item 6 and
// enables the agent at a short test endpoint.
func setupSSHAgentApp(t *testing.T, mode string) (*app, testSSHKey, string) {
	t.Helper()
	a := openVault()
	key := newTestSSHKey(t, "work")
	sl := a.activeSlot()
	if sl == nil {
		t.Fatal("no active slot")
	}
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
		c := v.ByID("6")
		c.Name = "Work SSH key"
		c.SSHKey = &vault.SSHKey{
			PrivateKey:     key.pem,
			PublicKey:      string(ssh.MarshalAuthorizedKey(key.pub)),
			KeyFingerprint: key.fp,
		}
		return v.Put(c)
	})
	endpoint := shortAgentEndpoint(t)
	a.sshAgentEndpointOverride = endpoint
	if mode != "" {
		a.setSSHAgentModePreference(mode)
	}
	if err := a.setSSHAgentEnabledPreference(true); err != nil {
		t.Fatalf("enable SSH agent: %v", err)
	}
	t.Cleanup(func() { a.stopSSHAgent() })
	return a, key, endpoint
}

func waitSSHPrompt(t *testing.T, a *app) *sshPromptRequest {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted()
		if p := a.sshPromptReq.Peek(); p != nil {
			return p
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("SSH authorization prompt did not appear")
	return nil
}

type signResult struct {
	sig *ssh.Signature
	err error
}

func startSign(client sshTestClient, key testSSHKey, data []byte) chan signResult {
	ch := make(chan signResult, 1)
	go func() {
		sig, err := client.ag.Sign(key.pub, data)
		ch <- signResult{sig: sig, err: err}
	}()
	return ch
}

func awaitSign(t *testing.T, ch chan signResult) signResult {
	t.Helper()
	select {
	case res := <-ch:
		return res
	case <-time.After(3 * time.Second):
		t.Fatal("sign request did not finish")
		return signResult{}
	}
}

func TestSSHAgentNotEnabledCreatesNoEndpoint(t *testing.T) {
	a := openVault()
	endpoint := shortAgentEndpoint(t)
	a.sshAgentEndpointOverride = endpoint
	if a.prefs.SSHAgentEnabled {
		t.Fatal("SSH agent enabled by default")
	}
	if _, err := os.Lstat(endpoint); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("endpoint exists before opting in: %v", err)
	}
	// Vault changes must not create an endpoint or keep key snapshots.
	sl := a.activeSlot()
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v })
	if _, err := os.Lstat(endpoint); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("endpoint exists after vault update: %v", err)
	}
	if st := a.sshAgentState(); st.Unlocked || len(st.Keys) != 0 {
		t.Fatalf("agent state populated while disabled: %+v", st)
	}
}

func TestSSHAgentAskModeAllowAndDeny(t *testing.T) {
	a, key, endpoint := setupSSHAgentApp(t, "")
	client := dialTestAgent(t, endpoint)

	keys, err := client.ag.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(keys) != 1 || keys[0].Comment != "Work SSH key" {
		t.Fatalf("List = %+v", keys)
	}

	// Deny: no signature reaches the client.
	denyData := []byte("denied request data")
	denyCh := startSign(client, key, denyData)
	prompt := waitSSHPrompt(t, a)
	if prompt.keyName != "Work SSH key" || prompt.fingerprint != key.fp ||
		prompt.algorithm != ssh.KeyAlgoED25519 || prompt.dataLen != len(denyData) {
		t.Fatalf("prompt = %+v", prompt)
	}
	digest := sha256.Sum256(denyData)
	if prompt.digest != hex.EncodeToString(digest[:8]) {
		t.Fatalf("prompt digest = %q", prompt.digest)
	}
	prompt.resolve(false)
	a.sshPromptReq.Set(nil)
	res := awaitSign(t, denyCh)
	if res.err == nil {
		t.Fatal("sign succeeded after deny")
	}

	// Allow: only this request is signed.
	okData := []byte("allowed request data")
	okCh := startSign(client, key, okData)
	prompt = waitSSHPrompt(t, a)
	prompt.resolve(true)
	a.sshPromptReq.Set(nil)
	res = awaitSign(t, okCh)
	if res.err != nil {
		t.Fatalf("sign after allow: %v", res.err)
	}
	if err := key.pub.Verify(okData, res.sig); err != nil {
		t.Fatalf("signature does not verify: %v", err)
	}
}

func TestSSHAgentFollowVaultLockMode(t *testing.T) {
	a, key, endpoint := setupSSHAgentApp(t, string(sshagent.ModeVaultLock))
	client := dialTestAgent(t, endpoint)
	data := []byte("vault-lock-mode-data")

	// Unlocked: signs without a prompt.
	ch := startSign(client, key, data)
	res := awaitSign(t, ch)
	if res.err != nil {
		t.Fatalf("Sign while unlocked: %v", res.err)
	}
	if err := key.pub.Verify(data, res.sig); err != nil {
		t.Fatalf("signature invalid: %v", err)
	}
	if a.sshPromptReq.Peek() != nil {
		t.Fatal("vault-lock mode opened a prompt")
	}

	// Locked: new requests are refused immediately and keys list empty.
	a.lock()
	drainPosted()
	ch = startSign(client, key, data)
	res = awaitSign(t, ch)
	if res.err == nil {
		t.Fatal("Sign succeeded while locked")
	}
	keys, err := client.ag.List()
	if err != nil {
		t.Fatalf("List while locked: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("List while locked = %d keys", len(keys))
	}
	if st := a.sshAgentState(); st.Unlocked || len(st.Keys) != 0 {
		t.Fatalf("agent state not cleared on lock: %+v", st)
	}

	// Unlock restores the key without restarting the endpoint.
	master := a.activeSlot().Account.MasterPassword
	if !a.unlock(master) {
		t.Fatal("unlock failed")
	}
	drainPosted()
	ch = startSign(client, key, data)
	res = awaitSign(t, ch)
	if res.err != nil {
		t.Fatalf("Sign after unlock: %v", res.err)
	}
	if err := key.pub.Verify(data, res.sig); err != nil {
		t.Fatalf("signature after unlock invalid: %v", err)
	}
}

func TestSSHAgentLockCancelsPendingPromptAndClearsKeys(t *testing.T) {
	a, key, endpoint := setupSSHAgentApp(t, "")
	client := dialTestAgent(t, endpoint)
	ch := startSign(client, key, []byte("pending when locked"))
	prompt := waitSSHPrompt(t, a)

	a.lock()
	drainPosted()
	_ = prompt
	res := awaitSign(t, ch)
	if res.err == nil {
		t.Fatal("pending sign succeeded across lock")
	}
	if a.sshPromptReq.Peek() != nil {
		t.Fatal("prompt stayed open after lock")
	}
	if st := a.sshAgentState(); st.Unlocked || len(st.Keys) != 0 {
		t.Fatalf("agent snapshot not cleared on lock: %+v", st)
	}
	// The snapshot's private keys are gone.
	a.sshMu.RLock()
	for _, id := range a.sshKeys {
		if id.PrivateKey != "" {
			a.sshMu.RUnlock()
			t.Fatal("private key material retained on lock")
		}
	}
	a.sshMu.RUnlock()
	keys, err := client.ag.List()
	if err != nil {
		t.Fatalf("List while locked: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("List while locked = %d keys, want 0", len(keys))
	}
}

func TestSSHAgentDisableRemovesEndpointAndCancelsPending(t *testing.T) {
	a, key, endpoint := setupSSHAgentApp(t, "")
	client := dialTestAgent(t, endpoint)
	ch := startSign(client, key, []byte("pending when disabled"))
	_ = waitSSHPrompt(t, a)

	if err := a.setSSHAgentEnabledPreference(false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	drainPosted()
	res := awaitSign(t, ch)
	if res.err == nil {
		t.Fatal("pending sign succeeded after disabling")
	}
	if a.prefs.SSHAgentEnabled || a.prefSSHAgentEnabled.Peek() {
		t.Fatal("preference still enabled")
	}
	if _, err := os.Lstat(endpoint); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("endpoint still exists after disabling: %v", err)
	}
	if _, err := net.Dial("unix", endpoint); err == nil {
		t.Fatal("disabled endpoint still accepts connections")
	}
	if st := a.sshAgentState(); st.Unlocked || len(st.Keys) != 0 {
		t.Fatalf("keys retained after disabling: %+v", st)
	}
	// Re-enabling creates a fresh endpoint and restores the key list.
	if err := a.setSSHAgentEnabledPreference(true); err != nil {
		t.Fatalf("re-enable: %v", err)
	}
	fresh := dialTestAgent(t, endpoint)
	keys, err := fresh.ag.List()
	if err != nil {
		t.Fatalf("List after re-enable: %v", err)
	}
	if len(keys) != 1 {
		t.Fatalf("List after re-enable = %d keys", len(keys))
	}
}

func TestSSHAgentSignOutClearsKeys(t *testing.T) {
	a, key, endpoint := setupSSHAgentApp(t, "")
	client := dialTestAgent(t, endpoint)
	a.signOut()
	drainPosted()
	keys, err := client.ag.List()
	if err != nil {
		t.Fatalf("List after sign-out: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("List after sign-out = %d keys, want 0", len(keys))
	}
	if _, err := client.ag.Sign(key.pub, []byte("after sign-out")); err == nil {
		t.Fatal("Sign succeeded after sign-out")
	}
	if st := a.sshAgentState(); st.Unlocked || len(st.Keys) != 0 {
		t.Fatalf("agent snapshot not cleared on sign-out: %+v", st)
	}
}

func TestSSHAgentVaultUpdatesRefreshKeys(t *testing.T) {
	a, _, endpoint := setupSSHAgentApp(t, string(sshagent.ModeVaultLock))
	client := dialTestAgent(t, endpoint)
	sl := a.activeSlot()
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
		c := v.ByID("6")
		c.Name = "Renamed key"
		return v.Put(c)
	})
	keys, err := client.ag.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(keys) != 1 || keys[0].Comment != "Renamed key" {
		t.Fatalf("List after rename = %+v", keys)
	}
	// Trashing the item removes it from the endpoint.
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
		return v.Trash("6", true)
	})
	keys, err = client.ag.List()
	if err != nil {
		t.Fatalf("List after trash: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("trashed key still listed: %+v", keys)
	}
	// A synced vault snapshot refreshes the key list too.
	v := a.vault.Peek().Trash("6", false)
	c := v.ByID("6")
	c.Name = "Synced key"
	a.applySyncedVault(v.Put(c))
	keys, err = client.ag.List()
	if err != nil {
		t.Fatalf("List after sync: %v", err)
	}
	if len(keys) != 1 || keys[0].Comment != "Synced key" {
		t.Fatalf("List after sync = %+v", keys)
	}
}

func TestSSHAgentMultiAccountLocksOneKeepsOther(t *testing.T) {
	a := openVault()
	keyA := newTestSSHKey(t, "first")
	slA := a.activeSlot()
	a.updateSlotVault(slA, func(v vault.Vault) vault.Vault {
		c := v.ByID("6")
		c.Name = "First key"
		c.SSHKey = &vault.SSHKey{PrivateKey: keyA.pem, PublicKey: string(ssh.MarshalAuthorizedKey(keyA.pub)), KeyFingerprint: keyA.fp}
		return v.Put(c)
	})
	keyB := newTestSSHKey(t, "second")
	v2 := vault.SeededVault()
	cB := v2.ByID("6")
	cB.Name = "Second key"
	cB.SSHKey = &vault.SSHKey{PrivateKey: keyB.pem, PublicKey: string(ssh.MarshalAuthorizedKey(keyB.pub)), KeyFingerprint: keyB.fp}
	v2 = v2.Put(cB)
	slB := a.registerSlot(account{Name: "Second", Email: "second@example.com"}, nil, v2, false)
	if slA == slB {
		t.Fatal("second account reused the first slot")
	}
	endpoint := shortAgentEndpoint(t)
	a.sshAgentEndpointOverride = endpoint
	a.setSSHAgentModePreference(string(sshagent.ModeVaultLock))
	if err := a.setSSHAgentEnabledPreference(true); err != nil {
		t.Fatalf("enable: %v", err)
	}
	t.Cleanup(func() { a.stopSSHAgent() })
	client := dialTestAgent(t, endpoint)

	comments := func() []string {
		t.Helper()
		keys, err := client.ag.List()
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		out := make([]string, len(keys))
		for i, k := range keys {
			out[i] = k.Comment
		}
		return out
	}
	if got := comments(); len(got) != 2 || got[0] != "First key" || got[1] != "Second key" {
		t.Fatalf("List with two unlocked accounts = %v", got)
	}
	a.lockSlot(slA)
	if got := comments(); len(got) != 1 || got[0] != "Second key" {
		t.Fatalf("List after locking first account = %v", got)
	}
	a.lockSlot(slB)
	if got := comments(); len(got) != 0 {
		t.Fatalf("List after locking both accounts = %v", got)
	}
	if !a.unlockSlot(slA, slA.Account.MasterPassword) {
		t.Fatal("unlock first account failed")
	}
	if got := comments(); len(got) != 1 || got[0] != "First key" {
		t.Fatalf("List after unlocking first account = %v", got)
	}
}

func TestSSHAgentConcurrentPromptsAreQueued(t *testing.T) {
	a, key, endpoint := setupSSHAgentApp(t, "")
	first := dialTestAgent(t, endpoint)
	second := dialTestAgent(t, endpoint)
	dataA := []byte("first concurrent prompt")
	dataB := []byte("second concurrent prompt")
	chA := startSign(first, key, dataA)
	chB := startSign(second, key, dataB)
	chans := map[int]chan signResult{len(dataA): chA, len(dataB): chB}
	dataFor := map[int][]byte{len(dataA): dataA, len(dataB): dataB}

	resolveAndVerify := func(p *sshPromptRequest) {
		t.Helper()
		data, ok := dataFor[p.dataLen]
		if !ok {
			t.Fatalf("unexpected prompt data length %d", p.dataLen)
		}
		p.resolve(true)
		a.sshPromptReq.Set(nil)
		res := awaitSign(t, chans[p.dataLen])
		if res.err != nil {
			t.Fatalf("sign (%d bytes): %v", p.dataLen, res.err)
		}
		if err := key.pub.Verify(data, res.sig); err != nil {
			t.Fatalf("signature (%d bytes) invalid: %v", p.dataLen, err)
		}
	}

	// One prompt is shown at a time; the other request waits its turn.
	p1 := waitSSHPrompt(t, a)
	resolveAndVerify(p1)
	p2 := waitSSHPrompt(t, a)
	if p2 == p1 {
		t.Fatal("second prompt reused the first request")
	}
	if p2.dataLen == p1.dataLen {
		t.Fatal("second prompt repeated the first request")
	}
	resolveAndVerify(p2)
}

func TestSSHAgentPromptDialogAllowDenyEscape(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()

	newPrompt := func() *sshPromptRequest {
		p := &sshPromptRequest{
			keyName:     "Work SSH key",
			account:     "Avery",
			fingerprint: "SHA256:9fK2mQ1xVb7Lp0RtYc3nWz8dEa5hJg4sU1oX",
			algorithm:   "ssh-ed25519",
			digest:      "1a2b3c4d5e6f7081",
			dataLen:     32,
			decision:    make(chan bool, 1),
		}
		a.sshPromptReq.Set(p)
		tt.Frame()
		return p
	}
	expectDecision := func(p *sshPromptRequest, want bool) {
		t.Helper()
		select {
		case got := <-p.decision:
			if got != want {
				t.Fatalf("decision = %v, want %v", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("prompt was not resolved")
		}
	}

	p := newPrompt()
	for _, want := range []string{"SSH signature request", "Work SSH key", "Avery",
		"SHA256:9fK2mQ1xVb7Lp0RtYc3nWz8dEa5hJg4sU1oX", "ssh-ed25519 · 32 bytes · SHA-256 1a2b3c4d5e6f7081"} {
		if !tt.HasText(want) {
			t.Fatalf("prompt dialog missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Allow"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	expectDecision(p, true)
	if a.sshPromptReq.Peek() != nil {
		t.Fatal("prompt signal stayed set after Allow")
	}

	p = newPrompt()
	if err := tt.Click("Deny"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	expectDecision(p, false)
	if a.sshPromptReq.Peek() != nil {
		t.Fatal("prompt signal stayed set after Deny")
	}

	// Escape and the close button both deny.
	p = newPrompt()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	expectDecision(p, false)
	if a.sshPromptReq.Peek() != nil {
		t.Fatal("prompt signal stayed set after Escape")
	}

	p = newPrompt()
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	expectDecision(p, false)
	if a.sshPromptReq.Peek() != nil {
		t.Fatal("prompt signal stayed set after Close")
	}
}

func TestSSHAgentPreferencesUIAndPersistence(t *testing.T) {
	dir := t.TempDir()
	a := openVault()
	a.store = newPersistStore(dir)
	a.sshAgentEndpointOverride = shortAgentEndpoint(t)
	t.Cleanup(func() { a.stopSSHAgent() })
	a.prefsTab.Set(prefsSecurity)
	// The real Preferences window size: the SSH agent section sits below
	// Unlock, Auto-Lock and Clipboard, reached by scrolling like a user would.
	tt := ui.NewTester(a.prefsView, 720, 560)
	tt.Frame()

	for _, want := range []string{"SSH AGENT", "Local SSH agent"} {
		if !tt.HasText(want) {
			t.Fatalf("security preferences missing %q: %q", want, tt.Texts())
		}
	}
	// The switch exists in the preferences tree; turn it on through the
	// same setter the switch uses.
	if err := a.setSSHAgentEnabledPreference(true); err != nil {
		t.Fatalf("enable: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"Ask every time", "Follow vault lock", "Endpoint", "Copy path", a.prefSSHAgentEndpoint.Peek()} {
		if !tt.HasText(want) {
			t.Fatalf("enabled preferences missing %q: %q", want, tt.Texts())
		}
	}
	tt.Scroll(ui.Point{X: 520, Y: 420}, 0, 320)
	if err := tt.Click("Follow vault lock"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if a.prefs.SSHAgentMode != string(sshagent.ModeVaultLock) || a.prefSSHAgentMode.Peek() != string(sshagent.ModeVaultLock) {
		t.Fatalf("mode = %q / %q, want vault", a.prefs.SSHAgentMode, a.prefSSHAgentMode.Peek())
	}
	if !tt.HasText("Signatures are allowed without prompting") {
		t.Fatalf("vault-lock note missing: %q", tt.Texts())
	}
	if err := tt.Click("Ask every time"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.SSHAgentMode != string(sshagent.ModeAsk) {
		t.Fatalf("mode = %q, want ask", a.prefs.SSHAgentMode)
	}
	// Set the mode back to follow-vault for the persistence check.
	a.setSSHAgentModePreference(string(sshagent.ModeVaultLock))

	// Machine preferences survive sign-out and restart.
	a.signOut()
	a2 := newApp()
	a2.store = newPersistStore(dir)
	a2.restorePersisted()
	if !a2.prefs.SSHAgentEnabled || a2.prefs.SSHAgentMode != string(sshagent.ModeVaultLock) {
		t.Fatalf("restored SSH agent prefs = %+v", a2.prefs)
	}
}

func TestSSHAgentEnableErrorShownAndReverted(t *testing.T) {
	a := openVault()
	dir := shortAgentEndpoint(t)
	endpoint := dir
	// A regular file at the endpoint path makes Start fail.
	if err := os.WriteFile(endpoint, []byte("not a socket"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.sshAgentEndpointOverride = endpoint
	if err := a.setSSHAgentEnabledPreference(true); err == nil {
		t.Fatal("enable succeeded over a regular file")
	}
	if a.prefs.SSHAgentEnabled || a.prefSSHAgentEnabled.Peek() {
		t.Fatal("preference stayed on after start failure")
	}
	if !strings.Contains(a.prefSSHAgentErr.Peek(), "SSH agent") {
		t.Fatalf("start error not shown: %q", a.prefSSHAgentErr.Peek())
	}
	if st := a.sshAgentState(); st.Unlocked || len(st.Keys) != 0 {
		t.Fatalf("keys retained after failed start: %+v", st)
	}
	// Even with the preference flag set, no snapshot is held without a
	// running endpoint (covers the startup/preferences retry paths).
	a.prefs.SSHAgentEnabled = true
	a.refreshSSHAgentState()
	if st := a.sshAgentState(); st.Unlocked || len(st.Keys) != 0 {
		t.Fatalf("keys repopulated without a running endpoint: %+v", st)
	}
	a.prefs.SSHAgentEnabled = false
	if b, err := os.ReadFile(endpoint); err != nil || string(b) != "not a socket" {
		t.Fatalf("endpoint file changed: %q, %v", b, err)
	}
}

func TestNormalizePreferencesSSHAgentMode(t *testing.T) {
	p := defaultPreferences()
	if p.SSHAgentEnabled || p.SSHAgentMode != string(sshagent.ModeAsk) {
		t.Fatalf("defaults = %+v", p)
	}
	p.SSHAgentMode = "bogus"
	if got := normalizePreferences(p); got.SSHAgentMode != string(sshagent.ModeAsk) {
		t.Fatalf("normalized mode = %q, want ask", got.SSHAgentMode)
	}
	p.SSHAgentMode = string(sshagent.ModeVaultLock)
	if got := normalizePreferences(p); got.SSHAgentMode != string(sshagent.ModeVaultLock) {
		t.Fatalf("normalized mode = %q, want vault", got.SSHAgentMode)
	}
}

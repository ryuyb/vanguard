package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func newGeneratorTestSession(t *testing.T, email, master string) *bitwarden.Session {
	t.Helper()
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey(master, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	stretchEnc, stretchMac := crypto.StretchMasterKey(mk)
	userKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := crypto.EncryptBytes(userKey, stretchEnc, stretchMac)
	if err != nil {
		t.Fatal(err)
	}
	const server = "https://vault.example.com"
	sess := bitwarden.RestoreSession(bitwarden.RestoreParams{
		Server:           server,
		DeviceID:         "device-generator-test",
		Endpoints:        bitwarden.Endpoints{API: server + "/api", Identity: server + "/identity", Notifications: server + "/notifications"},
		Email:            email,
		UserID:           "user-" + email,
		Name:             "Generator Tester",
		KDF:              kdf,
		EncryptedUserKey: wrapped,
	})
	if err := sess.UnlockWith(master); err != nil {
		t.Fatal(err)
	}
	return sess
}

func TestGeneratorMainPageHistoryAndHandoff(t *testing.T) {
	a := openVault()
	var toasts []string
	a.toastFn = func(title, desc, kind string) {
		toasts = append(toasts, title+":"+desc)
	}
	tt := ui.NewTester(a.view, 1080, 700)

	if err := tt.Click("Password generator"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.generatorOpen.Peek() {
		t.Fatal("generator page did not open from the sidebar")
	}
	if !tt.HasText("Generator options") || !tt.HasText("Recent generations") {
		t.Fatalf("generator page missing sections: %q", tt.Texts())
	}
	if a.generatorHistoryCount() != 1 {
		t.Fatalf("initial generation recorded %d entries, want 1", a.generatorHistoryCount())
	}
	first := a.generatorMain.current.Peek()
	if len(first.Value) != 20 || first.Algorithm != crypto.GeneratorAlgorithmRandom {
		t.Fatalf("initial generated value = %+v", first)
	}
	if strings.ContainsAny(first.Value, "0O1lI") {
		t.Fatalf("initial value contains ambiguous characters: %q", first.Value)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals on generator page: %v", u)
	}

	// Regenerate appends a new entry (every explicit generation is recorded).
	if err := tt.Click("Regenerate"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.generatorHistoryCount() != 2 {
		t.Fatalf("history after regenerate = %d, want 2", a.generatorHistoryCount())
	}
	second := a.generatorMain.current.Peek()
	if second.Value == first.Value {
		t.Fatal("regenerate produced the same value")
	}

	// Adjusting options regenerates the current draft in place instead of
	// flooding the history.
	a.generatorMain.length.Set(24)
	tt.Frame()
	if got := len(a.generatorMain.current.Peek().Value); got != 24 {
		t.Fatalf("length after option change = %d, want 24", got)
	}
	if a.generatorHistoryCount() != 2 {
		t.Fatalf("history after option tweak = %d, want 2", a.generatorHistoryCount())
	}

	// No character set selected cannot generate and keeps the current value.
	g := a.generatorMain
	g.length.Set(20)
	g.lower.Set(false)
	g.upper.Set(false)
	g.digits.Set(false)
	g.symbols.Set(false)
	tt.Frame()
	beforeInvalid := g.current.Peek().Value
	if _, ok := a.generateState(g, true); ok {
		t.Fatal("generated with no character sets selected")
	}
	if g.current.Peek().Value != beforeInvalid {
		t.Fatal("failed generation replaced the current value")
	}
	if len(toasts) == 0 || !strings.Contains(toasts[len(toasts)-1], "Keep at least one character type") {
		t.Fatalf("missing charset toast: %v", toasts)
	}
	g.lower.Set(true)
	g.upper.Set(true)
	g.digits.Set(true)
	g.symbols.Set(true)
	tt.Frame()

	// Open the inline history panel from the collapsed single-row launcher.
	tt.Frame()
	openLabel := fmt.Sprintf("Show recent generations (%d entries, encrypted on this device, press H)", a.generatorHistoryCount())
	if err := tt.Click(openLabel); err != nil {
		t.Fatalf("click history launcher %q: %v", openLabel, err)
	}
	tt.Frame()
	if !a.generatorHistoryOpen.Peek() {
		t.Fatal("history panel did not open")
	}
	if !tt.HasText("Clear") {
		t.Fatalf("history panel missing Clear: %q", tt.Texts())
	}
	snap := a.generatorHistorySnapshot()
	if len(snap) != 2 {
		t.Fatalf("history snapshot = %d entries", len(snap))
	}
	if a.generatorRevealed.Has(snap[0].ID) {
		t.Fatal("history row is revealed by default")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals with history panel open: %v", u)
	}

	// Reveal, copy, and clear.
	if err := tt.Click("Show password"); err != nil {
		t.Fatalf("click reveal history row: %v", err)
	}
	tt.Frame()
	if !a.generatorRevealed.Has(snap[0].ID) {
		t.Fatal("reveal click did not reveal the first history row")
	}
	if err := tt.Click("Copy this password"); err != nil {
		t.Fatalf("click copy history row: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != snap[0].Value {
		t.Fatalf("clipboard = %q, want first history entry %q", got, snap[0].Value)
	}
	if err := tt.Click("Clear"); err != nil {
		t.Fatalf("click clear history: %v", err)
	}
	tt.Frame()
	if a.generatorHistoryCount() != 0 {
		t.Fatalf("history after clear = %d, want 0", a.generatorHistoryCount())
	}
	if !tt.HasText("No generation records yet") {
		t.Fatalf("empty history state missing: %q", tt.Texts())
	}

	// Collapsing closes the panel and re-masks any revealed rows.
	a.generatorRevealed.Add("ghost")
	if err := tt.Click("Collapse history"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.generatorHistoryOpen.Peek() || a.generatorRevealed.Has("ghost") {
		t.Fatal("collapsing history did not reset the panel and reveal state")
	}

	// Hand the generated value to Create Login.
	value := a.generatorMain.current.Peek().Value
	if err := tt.Click("New Login"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.newOpen.Peek() || a.editing.Peek() != nil {
		t.Fatal("New Login handoff did not open the new item dialog")
	}
	if !tt.HasText("New item") || !tt.HasText("Generator options") {
		t.Fatalf("new login dialog missing generator sections: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals in new login dialog: %v", u)
	}
	clickLabel(t, tt, "Name")
	tt.Type("Generated Login")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	created := a.vault.Peek().ByID(a.selected.Peek())
	if created.Login == nil || created.Login.Password != value {
		t.Fatalf("handed-off login password = %+v, want %q", created.Login, value)
	}

	// Hand the current value to Create Send as its optional access password.
	value = a.generatorMain.current.Peek().Value
	if err := tt.Click("New Send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	req := a.sendEditorReq.Peek()
	if req == nil || req.Editing || req.InitialPassword != value {
		t.Fatalf("New Send handoff req = %+v, want initial password %q", req, value)
	}
	if !tt.HasText("Create Send") {
		t.Fatalf("Create Send dialog did not open: %q", tt.Texts())
	}
	tt.Type("Generated Send")
	if err := tt.Click("Create Send"); err != nil {
		t.Fatalf("save handed-off Send: %v", err)
	}
	tt.Frame()
	var savedSend vault.Send
	for _, sd := range a.vault.Peek().Sends {
		if sd.Name == "Generated Send" {
			savedSend = sd
		}
	}
	if savedSend.ID == "" || !savedSend.HasPassword {
		t.Fatalf("handed-off Send not saved with its access password: %+v", savedSend)
	}
}

func TestGeneratorEditorLoginAndSend(t *testing.T) {
	a := openVault()
	var toasts []string
	a.toastFn = func(title, desc, kind string) {
		toasts = append(toasts, title+":"+desc)
	}
	tt := ui.NewTester(a.view, 1080, 720)

	// Create Login: one-click Generate fills the field and records history.
	if err := tt.Click("New item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Generator options") || !tt.HasText("Recent generations") {
		t.Fatalf("login editor missing generator sections: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals in login editor: %v", u)
	}
	before := a.generatorHistoryCount()
	if err := tt.Click("Generate password"); err != nil {
		t.Fatalf("click generate in login editor: %v", err)
	}
	tt.Frame()
	if got := a.generatorHistoryCount(); got != before+1 {
		t.Fatalf("history after editor generate = %d, want %d", got, before+1)
	}
	latest := a.generatorHistorySnapshot()[0]
	if len(latest.Value) != 20 {
		t.Fatalf("login editor generated length = %d, want 20", len(latest.Value))
	}
	if !tt.HasText("Copy password") {
		t.Fatalf("editor generator footer missing copy: %q", tt.Texts())
	}

	// History opens as a secondary modal, masked by default, and Use fills
	// the editor's password field and closes the modal.
	modalLabel := fmt.Sprintf("Open recent generations dialog (%d entries, encrypted on this device, press H)", a.generatorHistoryCount())
	if err := tt.Click(modalLabel); err != nil {
		t.Fatalf("open editor history modal: %v", err)
	}
	tt.Frame()
	if a.generatorHistoryModal.Peek() == nil {
		t.Fatal("history modal did not open")
	}
	if !tt.HasText("Use") {
		t.Fatalf("history modal missing Use action: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals in history modal: %v", u)
	}
	if err := tt.Click("Use"); err != nil {
		t.Fatalf("click Use in history modal: %v", err)
	}
	tt.Frame()
	if a.generatorHistoryModal.Peek() != nil {
		t.Fatal("history modal did not close after Use")
	}
	clickLabel(t, tt, "Password")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("typed-over")

	// Close without saving.
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.newOpen.Peek() || a.editing.Peek() != nil {
		t.Fatal("new item dialog did not close")
	}

	// Create Send: the generator's one-click create uses the 16-char default.
	a.openNewSend()
	tt.Frame()
	if !tt.HasText("Create Send") {
		t.Fatalf("send editor missing: %q", tt.Texts())
	}
	if err := tt.Click("Security & options"); err != nil {
		t.Fatalf("expand send security options: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Generator options") || !tt.HasText("Recent generations") {
		t.Fatalf("send editor missing generator sections: %q", tt.Texts())
	}
	before = a.generatorHistoryCount()
	var clickErr error
	for range 16 {
		if clickErr = tt.Click("Generate password"); clickErr == nil {
			break
		}
		tt.Scroll(ui.Point{X: 540, Y: 420}, 0, 120)
		tt.Frame()
	}
	if clickErr != nil {
		t.Fatalf("click generate in send editor: %v", clickErr)
	}
	tt.Frame()
	if got := a.generatorHistoryCount(); got != before+1 {
		t.Fatalf("history after send generate = %d, want %d", got, before+1)
	}
	sendLatest := a.generatorHistorySnapshot()[0]
	if len(sendLatest.Value) != 16 {
		t.Fatalf("send editor generated length = %d, want 16", len(sendLatest.Value))
	}
	if sendLatest.Config.Length != 16 {
		t.Fatalf("send generated config = %+v", sendLatest.Config)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals in send editor: %v", u)
	}
	a.sendEditorReq.Set(nil)
	tt.Frame()
}

func TestGeneratorHistoryEncryptedPersistenceLifecycle(t *testing.T) {
	dir := t.TempDir()
	a := newApp()
	a.store = newPersistStore(dir)
	a.screen.Set(screenVault)
	s1 := newGeneratorTestSession(t, "one@example.com", "master-one-1")
	sl1 := a.registerSlot(account{Name: "One", Email: "one@example.com", Server: "https://vault.example.com"}, s1, vault.Vault{}, false)
	a.locked.Set(false)
	a.reloadGeneratorHistory()

	if _, ok := a.generateState(a.generatorMain, true); !ok {
		t.Fatal("generate failed")
	}
	firstValue := a.generatorHistorySnapshot()[0].Value
	rootPath := filepath.Join(dir, "generator-history.json")
	info, err := os.Stat(rootPath)
	if err != nil {
		t.Fatalf("generator history file not written: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("history file mode = %o, want 600", info.Mode().Perm())
	}
	raw, err := os.ReadFile(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), firstValue) || strings.Contains(string(raw), "entries") {
		t.Fatal("history file leaks plaintext values")
	}
	var env crypto.GeneratorHistoryEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("history file is not a JSON envelope: %v", err)
	}
	if env.Version != crypto.GeneratorHistoryVersion || env.Algorithm != crypto.GeneratorHistoryAlgorithm || env.KDF != crypto.GeneratorHistoryKDF {
		t.Fatalf("envelope header = %+v", env)
	}
	userKey, err := s1.ExportUserKey()
	if err != nil {
		t.Fatal(err)
	}
	plain, err := crypto.OpenGeneratorHistory(userKey, env, sl1.ID, "user-one@example.com", "https://vault.example.com")
	clear(userKey)
	if err != nil {
		t.Fatalf("envelope did not decrypt with the session key: %v", err)
	}
	var payload generatorHistoryPayload
	if err := json.Unmarshal(plain, &payload); err != nil || len(payload.Entries) != 1 || payload.Entries[0].Value != firstValue {
		t.Fatalf("decrypted history payload = %+v err=%v", payload, err)
	}

	// Lock clears memory and closes UI but keeps the encrypted file.
	a.lockSlot(sl1)
	if len(a.generatorHistory) != 0 {
		t.Fatalf("history not cleared from memory on lock: %d entries", len(a.generatorHistory))
	}
	if _, err := os.Stat(rootPath); err != nil {
		t.Fatalf("encrypted history removed on lock: %v", err)
	}
	if a.generatorOpen.Peek() || a.generatorHistoryModal.Peek() != nil {
		t.Fatal("generator UI stayed open after lock")
	}

	// Unlock reloads it.
	if !a.unlockSlot(sl1, "master-one-1") {
		t.Fatal("unlock failed")
	}
	snap := a.generatorHistorySnapshot()
	if len(snap) != 1 || snap[0].Value != firstValue {
		t.Fatalf("history after unlock = %+v", snap)
	}

	// A corrupt file falls back to an empty history without crashing.
	if err := os.WriteFile(rootPath, []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.reloadGeneratorHistory()
	if len(a.generatorHistory) != 0 {
		t.Fatalf("corrupt history produced entries: %+v", a.generatorHistory)
	}

	// A newer-version envelope is not overwritten by this build.
	future := crypto.GeneratorHistoryEnvelope{Version: crypto.GeneratorHistoryVersion + 1, Algorithm: crypto.GeneratorHistoryAlgorithm, KDF: crypto.GeneratorHistoryKDF}
	futureRaw, _ := json.Marshal(future)
	if err := os.WriteFile(rootPath, futureRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	a.reloadGeneratorHistory()
	if !a.generatorHistoryReadOnly {
		t.Fatal("newer history version did not mark history read-only")
	}
	if _, ok := a.generateState(a.generatorMain, true); !ok {
		t.Fatal("generate failed on read-only history")
	}
	after, err := os.ReadFile(rootPath)
	if err != nil || string(after) != string(futureRaw) {
		t.Fatalf("newer history file was overwritten: %q err=%v", after, err)
	}

	// Explicit clear removes the file even in read-only mode.
	a.generatorHistoryClear()
	if _, err := os.Stat(rootPath); !os.IsNotExist(err) {
		t.Fatalf("clear did not delete history file: %v", err)
	}

	// Sign-out deletes the account's history file.
	if _, ok := a.generateState(a.generatorMain, true); !ok {
		t.Fatal("generate failed before sign out")
	}
	if _, err := os.Stat(rootPath); err != nil {
		t.Fatalf("history missing before sign out: %v", err)
	}
	a.signOutSlot(sl1)
	if _, err := os.Stat(rootPath); !os.IsNotExist(err) {
		t.Fatalf("sign out did not delete history file: %v", err)
	}
	if len(a.generatorHistory) != 0 {
		t.Fatalf("history stayed in memory after sign out: %d", len(a.generatorHistory))
	}
}

func TestGeneratorHistoryPerAccountIsolation(t *testing.T) {
	dir := t.TempDir()
	a := newApp()
	a.store = newPersistStore(dir)
	a.screen.Set(screenVault)
	s1 := newGeneratorTestSession(t, "first@example.com", "master-first-1")
	s2 := newGeneratorTestSession(t, "second@example.com", "master-second-1")
	sl1 := a.registerSlot(account{Name: "First", Email: "first@example.com", Server: "https://vault.example.com"}, s1, vault.Vault{}, false)
	sl2 := a.registerSlot(account{Name: "Second", Email: "second@example.com", Server: "https://vault.example.com"}, s2, vault.Vault{}, false)
	a.locked.Set(false)

	a.switchAccount(sl1.ID)
	if _, ok := a.generateState(a.generatorMain, true); !ok {
		t.Fatal("generate for first account failed")
	}
	firstValue := a.generatorHistorySnapshot()[0].Value

	a.switchAccount(sl2.ID)
	if len(a.generatorHistory) != 0 {
		t.Fatalf("second account saw first account history: %+v", a.generatorHistory)
	}
	if _, ok := a.generateState(a.generatorMain, true); !ok {
		t.Fatal("generate for second account failed")
	}
	secondPath := filepath.Join(dir, "accounts", sl2.ID, "generator-history.json")
	if info, err := os.Stat(secondPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("second account history file = %v, %v", info, err)
	}
	secondRaw, _ := os.ReadFile(secondPath)
	if strings.Contains(string(secondRaw), "entries") {
		t.Fatal("second account history file leaks plaintext")
	}

	a.switchAccount(sl1.ID)
	snap := a.generatorHistorySnapshot()
	if len(snap) != 1 || snap[0].Value != firstValue {
		t.Fatalf("first account history after switching back = %+v", snap)
	}

	// Signing out the second account removes only its file.
	a.signOutSlot(sl2)
	if _, err := os.Stat(secondPath); !os.IsNotExist(err) {
		t.Fatalf("second account file not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "generator-history.json")); err != nil {
		t.Fatalf("first account history removed by second account sign out: %v", err)
	}
}

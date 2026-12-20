package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"vanguard/internal/launcher"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Preferences persist across restarts (including explicit false/0 values) and
// survive signing out of an account.
func TestPreferencesPersistenceAcrossRestartAndSignOut(t *testing.T) {
	dir := t.TempDir()
	a := newApp()
	a.store = newPersistStore(dir)

	var appliedTheme mygo.ThemeSource
	a.setThemeFn = func(src mygo.ThemeSource) { appliedTheme = src }
	a.setShortcutFn = func(bool, string) error { return nil }

	a.setThemePreference("dark")
	a.setStartMinimizedPreference(true)
	a.setAutoLockPreference(0) // Never
	a.setLockOnScreenLockPreference(false)
	a.setLockOnSleepPreference(false)
	a.setClipboardClearPreference(60)
	if err := a.setQuickAccessShortcut(false, "Alt+Space"); err != nil {
		t.Fatalf("setQuickAccessShortcut: %v", err)
	}
	if appliedTheme != mygo.ThemeDark {
		t.Fatalf("appliedTheme = %q, want dark", appliedTheme)
	}

	// Sign out must preserve machine preferences.
	a.signOut()

	// Fresh app restores every saved preference including explicit false/0.
	a2 := newApp()
	a2.store = newPersistStore(dir)
	a2.restorePersisted()
	got := a2.prefs
	if got.Theme != "dark" || !got.StartMinimized || got.AutoLockMinutes != 0 ||
		got.LockOnScreenLock || got.LockOnSleep || got.ClipboardClearSecs != 60 ||
		got.QuickAccessEnabled || got.QuickAccessShortcut != "Alt+Space" {
		t.Fatalf("restored prefs = %+v", got)
	}
}

// Standalone Preferences window renders all tabs, switches theme, records
// shortcuts by key press (validating modifiers, handling conflicts and Reset),
// and clears the offline vault cache.
func TestPreferencesWindowUIAndShortcutRecorder(t *testing.T) {
	dir := t.TempDir()
	a := openVault()
	a.store = newPersistStore(dir)
	_ = os.WriteFile(filepath.Join(dir, "vault-cache.json"), []byte(`{"version":1}`), 0o600)

	var gotTheme mygo.ThemeSource
	a.setThemeFn = func(src mygo.ThemeSource) { gotTheme = src }

	var gotEnabled bool
	var gotAcc string
	var shortcutErr error
	a.setShortcutFn = func(en bool, acc string) error {
		if shortcutErr != nil {
			return shortcutErr
		}
		gotEnabled, gotAcc = en, acc
		return nil
	}

	tt := ui.NewTester(a.prefsView, 720, 520)
	tt.Frame()

	// General tab: switch appearance to Dark.
	if !tt.HasText("APPEARANCE") || !tt.HasText("Launch at login") {
		t.Fatalf("general tab missing controls: %q", tt.Texts())
	}
	if err := tt.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.Theme != "dark" || gotTheme != mygo.ThemeDark {
		t.Fatalf("theme = %q / %q, want dark", a.prefs.Theme, gotTheme)
	}

	// Security tab renders auto-lock and clipboard settings.
	if err := tt.Click("Security"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Lock after inactivity") || !tt.HasText("Clear clipboard after copying") {
		t.Fatalf("security tab missing controls: %q", tt.Texts())
	}

	// Quick Access tab: record a new shortcut directly from key presses.
	if err := tt.Click("Quick Access"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Record Quick Access shortcut"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Press keys…") {
		t.Fatalf("recorder did not enter recording state: %q", tt.Texts())
	}

	// Bare letter without Cmd/Ctrl/Alt is rejected with an inline hint.
	tt.Key(0, ui.KeyP)
	tt.Frame()
	if !a.prefsRecording.Peek() {
		t.Fatal("bare key unexpectedly exited recording")
	}
	if !tt.HasText("in the shortcut.") {
		t.Fatalf("missing modifier validation hint: %q", tt.Texts())
	}

	// Alt+P records cleanly and persists.
	tt.Key(ui.Alt, ui.KeyP)
	tt.Frame()
	if a.prefsRecording.Peek() {
		t.Fatal("recorder stayed active after valid shortcut")
	}
	if !gotEnabled || gotAcc != "Alt+P" || a.prefs.QuickAccessShortcut != "Alt+P" {
		t.Fatalf("recorded shortcut = (%v, %q, pref=%q), want (true, Alt+P)", gotEnabled, gotAcc, a.prefs.QuickAccessShortcut)
	}
	if !tt.HasText("Shortcut updated.") {
		t.Fatalf("missing saved feedback: %q", tt.Texts())
	}

	// Conflict keeps previous shortcut and displays error inline.
	shortcutErr = errors.New("shortcut already in use")
	if err := tt.Click("Record Quick Access shortcut"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Alt, ui.KeyK)
	tt.Frame()
	if a.prefs.QuickAccessShortcut != "Alt+P" {
		t.Fatalf("conflict overwrote shortcut to %q", a.prefs.QuickAccessShortcut)
	}
	if !tt.HasText("shortcut already in use") {
		t.Fatalf("missing conflict error: %q", tt.Texts())
	}

	// Escape cancels recording.
	shortcutErr = nil
	if err := tt.Click("Record Quick Access shortcut"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.prefsRecording.Peek() {
		t.Fatal("Escape did not cancel recording")
	}

	// Reset restores default shortcut.
	if err := tt.Click("Reset shortcut"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.QuickAccessShortcut != launcher.Shortcut {
		t.Fatalf("reset shortcut = %q, want %q", a.prefs.QuickAccessShortcut, launcher.Shortcut)
	}

	// Account tab: shows account summary and clears offline cache.
	if err := tt.Click("Account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Offline vault cache") {
		t.Fatalf("account tab missing cache section: %q", tt.Texts())
	}
	if err := tt.Click("Clear offline cache"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := os.Stat(filepath.Join(dir, "vault-cache.json")); !os.IsNotExist(err) {
		t.Errorf("vault-cache.json still exists after Clear offline cache: %v", err)
	}
	if !tt.HasText("Cleared") {
		t.Errorf("missing Cleared indicator: %q", tt.Texts())
	}

	// About tab: displays version, storage info, shortcuts, and copies version summary.
	if err := tt.Click("About"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("v"+appVersion) || !tt.HasText("AES-256-CBC · HMAC-SHA256") || !tt.HasText("Open data folder") {
		t.Fatalf("about tab missing expected details: %q", tt.Texts())
	}
	if err := tt.Click("Copy version info"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got == "" || got[:len("vanguard "+appVersion)] != "vanguard "+appVersion {
		t.Errorf("copied version info = %q", got)
	}
	if !tt.HasText("Copied") {
		t.Errorf("missing Copied indicator: %q", tt.Texts())
	}

	// Menu's about() selects the About tab directly.
	a.prefsTab.Set(prefsGeneral)
	a.about()
	if a.prefsTab.Peek() != prefsAbout {
		t.Errorf("about() selected tab %v, want prefsAbout", a.prefsTab.Peek())
	}
}

// Smart clipboard auto-clear removes the copied secret when it is still on the
// clipboard, and never wipes newer text the user copied afterwards.
func TestSmartClipboardAutoClear(t *testing.T) {
	a := newApp()
	a.prefs.ClipboardClearSecs = 30
	a.clipDelayOverride = 25 * time.Millisecond

	var mu sync.Mutex
	clip := ""
	cleared := 0
	a.readClipboardFn = func() string {
		mu.Lock()
		defer mu.Unlock()
		return clip
	}
	a.clearClipboardFn = func() {
		mu.Lock()
		defer mu.Unlock()
		clip = ""
		cleared++
	}

	// Case 1: secret is still on clipboard -> gets cleared.
	mu.Lock()
	clip = "secret-password-1"
	mu.Unlock()
	a.scheduleClipboardClear("secret-password-1")
	waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return cleared == 1 && clip == ""
	})

	// Case 2: user copied something else before timeout -> NOT wiped.
	mu.Lock()
	clip = "secret-password-2"
	mu.Unlock()
	a.scheduleClipboardClear("secret-password-2")
	mu.Lock()
	clip = "user-copied-note"
	mu.Unlock()
	time.Sleep(60 * time.Millisecond)
	mu.Lock()
	gotClip, gotCleared := clip, cleared
	mu.Unlock()
	if gotClip != "user-copied-note" || gotCleared != 1 {
		t.Fatalf("clipboard unexpectedly cleared: clip=%q cleared=%d", gotClip, gotCleared)
	}

	// Case 3: ClipboardClearSecs == 0 (Never) -> never clears.
	a.setClipboardClearPreference(0)
	mu.Lock()
	clip = "secret-password-3"
	mu.Unlock()
	a.scheduleClipboardClear("secret-password-3")
	time.Sleep(60 * time.Millisecond)
	mu.Lock()
	gotClip = clip
	mu.Unlock()
	if gotClip != "secret-password-3" {
		t.Fatalf("clipboard cleared when set to Never: %q", gotClip)
	}
}

// Screen lock, sleep, and inactivity idle checks respect the Security toggles.
func TestSecurityAutoLockTriggers(t *testing.T) {
	a := openVault()

	// Screen lock: disabled -> stays unlocked; enabled -> locks.
	a.setLockOnScreenLockPreference(false)
	a.handleScreenLockEvent()
	if a.locked.Peek() {
		t.Fatal("locked on screen lock while disabled")
	}
	a.setLockOnScreenLockPreference(true)
	a.handleScreenLockEvent()
	drainPosted()
	if !a.locked.Peek() {
		t.Fatal("did not lock on screen lock")
	}

	// Sleep: disabled -> stays unlocked; enabled -> locks.
	a.locked.Set(false)
	a.setLockOnSleepPreference(false)
	a.handleSleepEvent()
	if a.locked.Peek() {
		t.Fatal("locked on sleep while disabled")
	}
	a.setLockOnSleepPreference(true)
	a.handleSleepEvent()
	drainPosted()
	if !a.locked.Peek() {
		t.Fatal("did not lock on sleep")
	}

	// Idle: below threshold or Never -> stays unlocked; at/above threshold -> locks.
	a.locked.Set(false)
	a.setAutoLockPreference(5)
	a.checkIdleLock(4 * time.Minute)
	if a.locked.Peek() {
		t.Fatal("locked before idle threshold")
	}
	a.checkIdleLock(5 * time.Minute)
	drainPosted()
	if !a.locked.Peek() {
		t.Fatal("did not lock at idle threshold")
	}
	a.locked.Set(false)
	a.setAutoLockPreference(0)
	a.checkIdleLock(2 * time.Hour)
	if a.locked.Peek() {
		t.Fatal("locked on idle when AutoLockMinutes is Never")
	}
}

// recordKeyEvent maps key combinations to valid MyGo accelerator strings.
func TestRecordKeyEventAndKeycaps(t *testing.T) {
	if _, _, ok := recordKeyEvent(ui.KeyEvent{Key: ui.KeyUnknown, Mods: ui.Cmd}); ok {
		t.Error("bare modifier accepted")
	}
	if _, hint, ok := recordKeyEvent(ui.KeyEvent{Key: ui.KeyA, Mods: ui.Shift}); ok || hint == "" {
		t.Errorf("Shift+A = (ok=%v, hint=%q), want rejected with hint", ok, hint)
	}
	acc, _, ok := recordKeyEvent(ui.KeyEvent{Key: ui.KeyF9})
	if !ok || acc != "F9" {
		t.Errorf("F9 = (%q, %v), want (F9, true)", acc, ok)
	}
	acc, _, ok = recordKeyEvent(ui.KeyEvent{Key: ui.KeySpace, Mods: ui.Alt | ui.Shift})
	if !ok || acc != "Alt+Shift+Space" {
		t.Errorf("Alt+Shift+Space = (%q, %v)", acc, ok)
	}
	caps := acceleratorKeycaps("CmdOrCtrl+Shift+Space")
	if runtime.GOOS == "darwin" {
		if len(caps) != 3 || caps[0] != "⌘" || caps[1] != "⇧" || caps[2] != "Space" {
			t.Errorf("darwin keycaps = %q", caps)
		}
	} else {
		if len(caps) != 3 || caps[0] != "Ctrl" || caps[1] != "Shift" || caps[2] != "Space" {
			t.Errorf("keycaps = %q", caps)
		}
	}
}

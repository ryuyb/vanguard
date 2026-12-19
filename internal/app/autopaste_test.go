package app

import (
	"context"
	"testing"

	"vanguard/internal/autopaste"

	"github.com/egoist/mygo/ui"
)

type fakeAppPaster struct {
	status       autopaste.Status
	requestCalls int
	openCalls    int
}

func (f *fakeAppPaster) Status() autopaste.Status { return f.status }
func (f *fakeAppPaster) RequestPermission() bool {
	f.requestCalls++
	return f.status.HasPermission
}
func (f *fakeAppPaster) OpenPermissionSettings() error {
	f.openCalls++
	return nil
}
func (f *fakeAppPaster) CaptureTarget() bool                         { return true }
func (f *fakeAppPaster) HasTarget() bool                             { return true }
func (f *fakeAppPaster) Paste(context.Context, string, bool) error   { return nil }

// Preferences -> Quick Access shows the macOS Accessibility permission row,
// opens System Settings on click, and updates to Granted after Check again.
func TestPreferencesQuickAccessAccessibilityRow(t *testing.T) {
	a := openVault()
	fp := &fakeAppPaster{
		status: autopaste.Status{Supported: true, NeedsPermission: true, HasPermission: false},
	}
	a.paster = fp
	a.refreshAutoPasteStatus()

	tt := ui.NewTester(a.prefsView, 720, 560)
	tt.Frame()
	if err := tt.Click("Quick Access"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if !tt.HasText("Accessibility permission") || !tt.HasText("Not granted") || !tt.HasText("Open Settings…") {
		t.Fatalf("Quick Access tab missing Accessibility controls: %q", tt.Texts())
	}

	if err := tt.Click("Open Settings…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if fp.requestCalls != 1 || fp.openCalls != 1 {
		t.Fatalf("requestCalls=%d openCalls=%d, want 1/1", fp.requestCalls, fp.openCalls)
	}

	// Simulate user granting permission in System Settings, then clicking Check again.
	fp.status.HasPermission = true
	if err := tt.Click("Check again"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Granted") {
		t.Fatalf("expected Granted status after Check again: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
}

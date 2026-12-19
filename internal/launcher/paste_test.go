package launcher

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"vanguard/internal/autopaste"

	"github.com/egoist/mygo/ui"
)

type pasteCall struct {
	text      string
	concealed bool
}

type fakePaster struct {
	mu           sync.Mutex
	status       autopaste.Status
	hasTarget    bool
	pasteErr     error
	calls        []pasteCall
	requestCalls int
	openCalls    int
}

func (f *fakePaster) Status() autopaste.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *fakePaster) RequestPermission() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requestCalls++
	return f.status.HasPermission
}

func (f *fakePaster) OpenPermissionSettings() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.openCalls++
	return nil
}

func (f *fakePaster) CaptureTarget() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hasTarget
}

func (f *fakePaster) HasTarget() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hasTarget
}

func (f *fakePaster) Paste(_ context.Context, text string, concealed bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, pasteCall{text: text, concealed: concealed})
	return f.pasteErr
}

func (f *fakePaster) pasteCalls() []pasteCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]pasteCall(nil), f.calls...)
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

// On the detail page, Enter pastes Username, Password, and One-time code (no
// spaces) immediately into the previous input field when auto-paste is ready,
// while other fields (like Website) still copy and Cmd+C/Cmd+Shift+C/Cmd+T stay
// copy-only.
func TestDetailEnterPastesCredentialsAndCopiesOthers(t *testing.T) {
	l, tt := newDetailTester(t)
	fp := &fakePaster{
		status:    autopaste.Status{Supported: true, NeedsPermission: true, HasPermission: true},
		hasTarget: true,
	}
	l.Paster = fp
	l.refreshPasteTarget()

	hides := 0
	origHide := l.hide
	l.hide = func() {
		hides++
		origHide()
	}

	tt.Key(0, ui.KeyRight)
	tt.Frame()

	// Username (index 0): footer offers Paste, Enter hides immediately and pastes.
	if !tt.HasText("↵ Paste username") {
		t.Fatalf("footer should offer Paste username: %q", tt.Texts())
	}
	tt.SetLocale("en")
	tt.SetLocale("zh-Hans")
	if !tt.HasText("↵ 粘贴用户名") {
		t.Fatalf("Chinese footer missing Paste username: %q", tt.Texts())
	}
	tt.SetLocale("en")

	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if hides != 1 {
		t.Fatalf("Enter paste should hide immediately, hides = %d", hides)
	}
	waitFor(t, func() bool { return len(fp.pasteCalls()) == 1 })
	if got := fp.pasteCalls()[0]; got.text != "avery" || got.concealed {
		t.Fatalf("username paste = %+v, want text=avery concealed=false", got)
	}

	// Password (index 1): Enter pastes with concealed=true.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.HasText("↵ Paste password") {
		t.Fatalf("footer should offer Paste password: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if hides != 2 {
		t.Fatalf("password paste should hide immediately, hides = %d", hides)
	}
	waitFor(t, func() bool { return len(fp.pasteCalls()) == 2 })
	if got := fp.pasteCalls()[1]; got.text != "s3cret-pass" || !got.concealed {
		t.Fatalf("password paste = %+v, want text=s3cret-pass concealed=true", got)
	}

	// One-time code (index 2): Enter pastes 6 raw digits without space, concealed=true.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.HasText("↵ Paste one-time code") {
		t.Fatalf("footer should offer Paste one-time code: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if hides != 3 {
		t.Fatalf("otp paste should hide immediately, hides = %d", hides)
	}
	waitFor(t, func() bool { return len(fp.pasteCalls()) == 3 })
	if got := fp.pasteCalls()[2]; len(got.text) != 6 || strings.Contains(got.text, " ") || !got.concealed {
		t.Fatalf("otp paste = %+v, want 6 digits without space and concealed=true", got)
	}

	// Website (index 3): Enter still copies, does not call Paste.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.HasText("↵ Copy website") {
		t.Fatalf("website footer should remain Copy: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "https://github.com" {
		t.Fatalf("website Enter clipboard = %q, want https://github.com", got)
	}
	if len(fp.pasteCalls()) != 3 {
		t.Fatalf("website Enter should not call Paste, calls = %d", len(fp.pasteCalls()))
	}
	tt.Advance(detailCopyFlash)
	tt.Frame()

	// Cmd+C / Cmd+Shift+C / Cmd+T stay copy-only and never call Paste.
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if got := tt.Clipboard(); got != "avery" {
		t.Fatalf("Cmd+C clipboard = %q, want avery", got)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	tt.Frame()
	if got := tt.Clipboard(); got != "s3cret-pass" {
		t.Fatalf("Cmd+Shift+C clipboard = %q, want s3cret-pass", got)
	}
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Frame()
	if got := tt.Clipboard(); len(got) != 6 || strings.Contains(got, " ") {
		t.Fatalf("Cmd+T clipboard = %q, want 6 raw digits", got)
	}
	if len(fp.pasteCalls()) != 3 {
		t.Fatalf("copy shortcuts must not invoke Paste, calls = %d", len(fp.pasteCalls()))
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
}

// Missing Accessibility permission degrades Enter gracefully to Copy with an
// explanatory footer note and requests permission at most once; missing target
// keeps Copy mode; a runtime Paste failure falls back to copying to clipboard.
func TestDetailPasteFallbacks(t *testing.T) {
	// 1. Missing Accessibility permission -> request once, copy + notice.
	l, tt := newDetailTester(t)
	fp := &fakePaster{
		status:    autopaste.Status{Supported: true, NeedsPermission: true, HasPermission: false},
		hasTarget: true,
	}
	l.Paster = fp
	l.refreshPasteTarget()

	tt.Key(0, ui.KeyRight)
	tt.Frame()
	tt.Key(0, ui.KeyDown) // password
	tt.Frame()

	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "s3cret-pass" {
		t.Fatalf("missing-permission fallback clipboard = %q, want s3cret-pass", got)
	}
	if !tt.HasText("✓ Copied · grant Accessibility to paste") {
		t.Fatalf("missing accessibility hint in footer: %q", tt.Texts())
	}
	if fp.requestCalls != 1 {
		t.Fatalf("requestCalls = %d, want 1", fp.requestCalls)
	}
	if len(fp.pasteCalls()) != 0 {
		t.Fatalf("should not call Paste without permission")
	}

	// Second Enter still falls back to copy without spamming RequestPermission.
	tt.Advance(detailPermissionNoticeD)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if fp.requestCalls != 1 {
		t.Fatalf("requestCalls = %d on second Enter, want 1 (no prompt spam)", fp.requestCalls)
	}
	tt.Advance(detailPermissionNoticeD)
	tt.Frame()

	// 2. No external target (e.g. summoned from Vanguard itself) -> Copy mode.
	fp.hasTarget = false
	l.refreshPasteTarget()
	tt.Frame()
	if !tt.HasText("↵ Copy password") {
		t.Fatalf("without external target, footer should say Copy: %q", tt.Texts())
	}

	// 3. Runtime Paste failure -> falls back to clipboard + OnCopy callback.
	fp.status.HasPermission = true
	fp.hasTarget = true
	fp.pasteErr = autopaste.ErrPasteFailed
	var copiedByFallback string
	l.OnCopy = func(text string) { copiedByFallback = text }
	l.refreshPasteTarget()
	tt.SetClipboard("")
	tt.Frame()

	tt.Key(0, ui.KeyEnter)
	waitFor(t, func() bool {
		tt.Frame()
		return tt.Clipboard() == "s3cret-pass"
	})
	if copiedByFallback != "s3cret-pass" {
		t.Fatalf("OnCopy fallback = %q, want s3cret-pass", copiedByFallback)
	}
}

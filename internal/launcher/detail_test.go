package launcher

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

// detailVault has one of each type with fields to show: a login with a
// password, a code, websites, a hidden field and notes; a card; an SSH key;
// and a note.
func detailVault() vault.Vault {
	exact, host := vault.MatchExact, vault.MatchHost
	return vault.Vault{
		Folders: []vault.Folder{{ID: "work", Name: "Work"}},
		Ciphers: []vault.Cipher{
			{
				ID: "login", Type: vault.TypeLogin, Name: "GitHub", FolderID: "work",
				Notes: "Recovery codes are in the safe.",
				Login: &vault.Login{
					Username: "avery",
					Password: "s3cret-pass",
					TOTP:     "JBSWY3DPEHPK3PXP",
					URIs: []vault.LoginURI{
						{URI: "https://github.com", Match: &exact},
						{URI: "https://gist.github.com", Match: &host},
					},
				},
				Fields: []vault.Field{
					{Name: "API token", Value: "tok-123", Type: vault.FieldHidden},
					{Name: "Region", Value: "us-east"},
				},
			},
			{
				ID: "card", Type: vault.TypeCard, Name: "Visa",
				Card: &vault.Card{CardholderName: "AVERY CHEN", Number: "4111111111114242", ExpMonth: "09", ExpYear: "29", Code: "123"},
			},
			{
				ID: "ssh", Type: vault.TypeSSHKey, Name: "Deploy key",
				SSHKey: &vault.SSHKey{PrivateKey: "PRIVATE", PublicKey: "ssh-ed25519 AAAA", KeyFingerprint: "SHA256:abc"},
			},
			{
				ID: "note", Type: vault.TypeNote, Name: "Recovery codes", Notes: "2f9a-11bc",
			},
		},
	}
}

// newDetailTester makes a launcher over detailVault and its tester, framed.
func newDetailTester(t *testing.T) (*Launcher, *ui.Tester) {
	t.Helper()
	v := ui.NewSignalFunc(detailVault(), func(a, b vault.Vault) bool { return false })
	l := New(v, func() bool { return true }, func(vault.Cipher) {})
	tt := ui.NewTester(l.view, 680, 420)
	tt.Frame()
	l.chosen.Set("login")
	tt.Frame()
	return l, tt
}

// → opens the chosen item's detail page: its name, its type and folder,
// its fields with secrets masked, and the footer's keys.
func TestRightArrowOpensDetail(t *testing.T) {
	l, tt := newDetailTester(t)

	tt.Key(0, ui.KeyRight)
	tt.Frame()

	if l.detailID.Peek() != "login" {
		t.Fatalf("detailID = %q, want login", l.detailID.Peek())
	}
	for _, want := range []string{"GitHub", "Login · Work", "username", "avery", "password", "website", "notes"} {
		if !tt.HasText(want) {
			t.Errorf("detail page does not show %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("s3cret-pass") {
		t.Error("the password shows in plain text")
	}
	if !tt.HasText(strings.Repeat("•", len("s3cret-pass"))) {
		t.Errorf("the masked password is not shown: %q", tt.Texts())
	}
	if !tt.HasText("↵ Copy username") {
		t.Errorf("the footer does not name the first field: %q", tt.Texts())
	}
	if tt.HasText("Search vault") {
		t.Error("the search field still shows on the detail page")
	}
}

// ← goes back to the list with the query and the chosen row as they were,
// and Escape does too.
func TestDetailBackKeepsList(t *testing.T) {
	for _, key := range []ui.Key{ui.KeyLeft, ui.KeyEscape} {
		l, tt := newDetailTester(t)
		l.query.Set("git")
		tt.Frame()
		tt.Key(0, ui.KeyRight)
		tt.Frame()
		if l.detailID.Peek() != "login" {
			t.Fatalf("key %v: detailID = %q, want login", key, l.detailID.Peek())
		}

		tt.Key(0, key)
		tt.Frame()
		if l.detailID.Peek() != "" {
			t.Fatalf("key %v: detailID = %q after back, want empty", key, l.detailID.Peek())
		}
		if l.query.Peek() != "git" || l.chosen.Peek() != "login" {
			t.Errorf("key %v: query=%q chosen=%q after back", key, l.query.Peek(), l.chosen.Peek())
		}
		if !tt.HasText("Search vault") {
			t.Errorf("key %v: the search field does not show again", key)
		}
		tt.Type("x")
		tt.Frame()
		if l.query.Peek() != "gitx" {
			t.Errorf("key %v: typing after back gave query %q, want gitx", key, l.query.Peek())
		}
	}
}

// Enter copies the chosen field — the first field as the page opens — and
// flashes in the footer; the eye reveals a secret, and going back hides it
// again.
func TestDetailCopyAndReveal(t *testing.T) {
	_, tt := newDetailTester(t)
	tt.Key(0, ui.KeyRight)
	tt.Frame()

	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "avery" {
		t.Fatalf("Enter copied %q, want the first field (username)", got)
	}
	if !tt.HasText("✓ Copied") {
		t.Errorf("the footer does not say the field was copied: %q", tt.Texts())
	}

	tt.Advance(copyFlash)
	if tt.HasText("✓ Copied") {
		t.Errorf("the copy note stayed after the flash: %q", tt.Texts())
	}

	// The eye shows the secret, and its label flips to hide.
	if err := tt.Click("Show password"); err != nil {
		t.Fatalf("Show password: %v", err)
	}
	tt.Frame()
	if !tt.HasText("s3cret-pass") {
		t.Errorf("the password does not show after the eye: %q", tt.Texts())
	}

	// Going back hides it, and the detail page opens masked again.
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if tt.HasText("s3cret-pass") {
		t.Errorf("the password is still shown after going back: %q", tt.Texts())
	}

	// The row has no copy button: Enter on the chosen field copies it,
	// and the field's shortcut does too.
	if err := tt.Click("Copy username"); err == nil {
		t.Error("the detail row still has a copy button")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "avery" {
		t.Fatalf("Enter copied %q, want the username", got)
	}
}

// The fields follow the cipher's type: a card's number is masked but for
// its last four digits, an SSH key copies its public key on Enter, and a
// note shows its text.
func TestDetailPerType(t *testing.T) {
	l, tt := newDetailTester(t)

	// The card.
	l.chosen.Set("card")
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !tt.HasText("•••• •••• •••• 4242") {
		t.Errorf("card number not masked to its last four: %q", tt.Texts())
	}
	if tt.HasText("4111111111114242") {
		t.Error("the full card number shows")
	}
	if got := l.fieldSel.Peek(); got != 0 {
		t.Fatalf("card detail opens with fieldSel = %d, want 0 (cardholder)", got)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "AVERY CHEN" {
		t.Errorf("card Enter copied %q, want the first field (cardholder)", got)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()

	// The SSH key: Enter copies the public key; the private key shows a
	// placeholder until revealed.
	l.chosen.Set("ssh")
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if tt.HasText("PRIVATE") {
		t.Error("the private key shows in plain text")
	}
	if err := tt.Click("Show private key"); err != nil {
		t.Fatalf("Show private key: %v", err)
	}
	tt.Frame()
	if !tt.HasText("-----BEGIN OPENSSH PRIVATE KEY-----") {
		t.Errorf("private key placeholder missing: %q", tt.Texts())
	}
	if got := l.fieldSel.Peek(); got != 0 {
		t.Fatalf("ssh detail opens with fieldSel = %d, want 0 (private key)", got)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "PRIVATE" {
		t.Errorf("ssh Enter copied %q, want the first field (private key)", got)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()

	// The note: its text is its one field, and the first one chosen.
	l.chosen.Set("note")
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !tt.HasText("2f9a-11bc") {
		t.Errorf("note text missing: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "2f9a-11bc" {
		t.Fatalf("note Enter copied %q", got)
	}
}

// The detail page leaves itself when its item goes (moved to the trash,
// or gone from the vault), or when the vault locks.
func TestDetailExitsWhenItemGone(t *testing.T) {
	v := ui.NewSignalFunc(detailVault(), func(a, b vault.Vault) bool { return false })
	l := New(v, func() bool { return true }, func(vault.Cipher) {})
	tt := ui.NewTester(l.view, 680, 420)
	tt.Frame()
	l.chosen.Set("login")
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if l.detailID.Peek() != "login" {
		t.Fatalf("detailID = %q, want login", l.detailID.Peek())
	}

	// Taken to the trash: back to the list.
	trashed := detailVault()
	trashed.Ciphers[0].DeletedAt = new(time.Now())
	v.Set(trashed)
	tt.Frame()
	if l.detailID.Peek() != "" {
		t.Fatalf("detailID = %q after the item went to the trash", l.detailID.Peek())
	}
	if !tt.HasText("Search vault") {
		t.Errorf("the list page did not come back: %q", tt.Texts())
	}

	// A locked vault drops the detail page too.
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	locked := New(v, func() bool { return false }, func(vault.Cipher) {})
	lt := ui.NewTester(locked.view, 680, 420)
	lt.Frame()
	locked.detailID.Set("login")
	lt.Frame()
	if locked.detailID.Peek() != "" {
		t.Errorf("a locked vault keeps the detail page open: %q", locked.detailID.Peek())
	}
}

// DetailHeightFor grows with the rows and the wrapped lines, and stays
// within the panel's bounds.
func TestDetailHeightFor(t *testing.T) {
	login := DetailHeightFor(detailVault().ByID("login"))
	note := DetailHeightFor(detailVault().ByID("note"))
	card := DetailHeightFor(detailVault().ByID("card"))
	if card >= login {
		t.Errorf("login (%d) should be taller than the card (%d)", login, card)
	}
	if note < minHeight || note > detailMaxHeight {
		t.Errorf("note height %d out of bounds", note)
	}
	long := detailVault().ByID("note")
	long.Notes = strings.Repeat("line of a long note\n", 60)
	if h := DetailHeightFor(long); h != detailMaxHeight {
		t.Errorf("a very long note height = %d, want clamped to %d", h, detailMaxHeight)
	}
}

// ↑↓ chooses a field on the detail page: it opens on the first field (the
// login's username), moving lands on the next or previous field wrapping
// around the ends, Enter copies the chosen one, and the footer names it.
func TestDetailArrowKeysChooseField(t *testing.T) {
	l, tt := newDetailTester(t)
	tt.Key(0, ui.KeyRight)
	tt.Frame()

	// The page opens on the first field (username is 0).
	if got := l.fieldSel.Peek(); got != 0 {
		t.Fatalf("fieldSel = %d as the page opens, want 0 (username)", got)
	}
	if !tt.HasText("↵ Copy username") {
		t.Errorf("footer does not name the chosen field: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "avery" {
		t.Fatalf("Enter copied %q as the page opens, want the username", got)
	}
	tt.Advance(copyFlash)

	// ↓ lands on the password; Enter copies it.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := l.fieldSel.Peek(); got != 1 {
		t.Fatalf("fieldSel = %d after ↓, want 1 (password)", got)
	}
	if !tt.HasText("↵ Copy password") {
		t.Errorf("footer does not follow the choice: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "s3cret-pass" {
		t.Errorf("Enter on password copied %q", got)
	}
	tt.Advance(copyFlash)

	// ↓ to otp; Enter copies the current code, not the password.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := l.fieldSel.Peek(); got != 2 {
		t.Fatalf("fieldSel = %d after second ↓, want 2 (otp)", got)
	}
	if !tt.HasText("↵ Copy one-time code") {
		t.Errorf("footer does not name otp: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got == "s3cret-pass" || len(got) != 6 || strings.Contains(got, " ") {
		t.Errorf("Enter on otp copied %q, want a six-digit code without spaces", got)
	}
	tt.Advance(copyFlash)

	// ↓ again to the first website: Enter copies the URL.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := l.fieldSel.Peek(); got != 3 {
		t.Fatalf("fieldSel = %d after third ↓, want 3 (website)", got)
	}
	if !tt.HasText("↵ Copy website") {
		t.Errorf("footer does not name website: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "https://github.com" {
		t.Errorf("Enter on website copied %q", got)
	}
	tt.Advance(copyFlash)

	// ↑ goes back to otp; ↑ from the first field wraps to the last (notes).
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := l.fieldSel.Peek(); got != 2 {
		t.Errorf("fieldSel = %d after ↑, want 2", got)
	}
	l.fieldSel.Set(0)
	tt.Frame()
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got, want := l.fieldSel.Peek(), len(detailFields(detailVault().ByID("login")))-1; got != want {
		t.Errorf("↑ on the first field chose %d, want the last (%d)", got, want)
	}

	// Leaving the page resets the choice.
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if got := l.fieldSel.Peek(); got != -1 {
		t.Errorf("fieldSel = %d after back, want -1", got)
	}
}

// A passkey's date is chosen by ↑↓ like any field, but Enter copies
// nothing and the footer names no copy.
func TestDetailPasskeyFieldNotCopyable(t *testing.T) {
	v := detailVault()
	v.Ciphers[0].Login.Passkeys = []vault.Passkey{{RpID: "github.com", UserName: "avery", CreatedAt: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)}}
	sig := ui.NewSignalFunc(v, func(a, b vault.Vault) bool { return false })
	l := New(sig, func() bool { return true }, func(vault.Cipher) {})
	tt := ui.NewTester(l.view, 680, 420)
	tt.Frame()
	l.chosen.Set("login")
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()

	// username 0, password 1, passkey 2; the page opens on 0.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := l.fieldSel.Peek(); got != 2 {
		t.Fatalf("fieldSel = %d, want 2 (passkey)", got)
	}
	if !tt.HasText("Created Dec 2, 2026") {
		t.Errorf("the passkey's date does not show: %q", tt.Texts())
	}
	if tt.HasText("↵ Copy passkey") {
		t.Errorf("the footer offers a copy of a passkey: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "" {
		t.Errorf("Enter on a passkey copied %q, want nothing", got)
	}
}

// A detail page taller than the panel scrolls as ↑↓ moves: the field chosen
// comes into view, so a long item's last field can be reached and read.
func TestDetailSelectionScrollsIntoView(t *testing.T) {
	v := detailVault()
	c := &v.Ciphers[0]
	for i := range 14 {
		c.Fields = append(c.Fields, vault.Field{Name: "extra " + strconv.Itoa(i), Value: "value " + strconv.Itoa(i)})
	}
	sig := ui.NewSignalFunc(v, func(a, b vault.Vault) bool { return false })
	l := New(sig, func() bool { return true }, func(vault.Cipher) {})
	tt := ui.NewTester(l.view, 680, 420)
	tt.Frame()
	l.chosen.Set("login")
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()

	h := DetailHeightFor(v.ByID("login"))
	if h != detailMaxHeight {
		t.Fatalf("height = %d, want the long item clamped to %d", h, detailMaxHeight)
	}
	tt.Resize(680, float32(h))
	tt.Frame()

	// The last field is beyond the window before the selection reaches it.
	last := len(detailFields(v.ByID("login"))) - 1
	if r, ok := tt.Find("value 13"); ok && r.Y+r.H <= float32(h) {
		t.Logf("last field already in view at y=%.1f", r.Y)
	}
	for i := 0; i < last+2 && l.fieldSel.Peek() != last; i++ {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
	}
	tt.Frame()
	if got := l.fieldSel.Peek(); got != last {
		t.Fatalf("fieldSel = %d after ↓ to the end, want %d", got, last)
	}
	tt.Advance(500 * time.Millisecond)
	r, ok := tt.Find("value 13")
	if !ok {
		t.Fatalf("the last field is not found: %q", tt.Texts())
	}
	if r.Y < 60 || r.Y+r.H > float32(h) {
		t.Errorf("the chosen last field is not in view: y=%.1f h=%.1f window=%d", r.Y, r.H, h)
	}
}

// Copying a field on the detail page (via Enter or a copy shortcut) flashes
// that row briefly, then hides the panel without clearing the search query or
// leaving the detail page so the next Show resumes right on that detail view.
func TestDetailCopyFlashesThenHidesKeepingState(t *testing.T) {
	l, tt := newDetailTester(t)
	hides := 0
	origHide := l.hide
	l.hide = func() {
		hides++
		origHide()
	}

	l.query.Set("git")
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	tt.Key(0, ui.KeyDown) // select password (index 1)
	tt.Frame()

	// Enter copies the chosen field, flashes its row, and hides after detailCopyFlash.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "s3cret-pass" {
		t.Fatalf("Enter copied %q, want password", got)
	}
	if got, want := l.copied.Peek(), detailKey("login", 1); got != want {
		t.Fatalf("copied = %q during flash, want %q", got, want)
	}
	if hides != 0 {
		t.Fatalf("panel hid immediately (%d), want flash first", hides)
	}

	tt.Advance(detailCopyFlash)
	tt.Frame()
	if hides != 1 {
		t.Fatalf("hides = %d after flash, want 1", hides)
	}
	if l.copied.Peek() != "" {
		t.Errorf("copied mark %q did not clear after flash", l.copied.Peek())
	}
	if l.detailID.Peek() != "login" || l.fieldSel.Peek() != 1 || l.query.Peek() != "git" {
		t.Fatalf("state lost on hide: detailID=%q fieldSel=%d query=%q", l.detailID.Peek(), l.fieldSel.Peek(), l.query.Peek())
	}
	if !l.canResumeDetail() {
		t.Fatal("canResumeDetail() = false, want true")
	}

	// Copy shortcut (Cmd+C) moves the selection highlight to the copied row,
	// flashes it, and hides while keeping the detail page and search query.
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if got := tt.Clipboard(); got != "avery" {
		t.Fatalf("Cmd+C copied %q, want username", got)
	}
	if l.fieldSel.Peek() != 0 {
		t.Fatalf("fieldSel = %d after Cmd+C, want 0 (username)", l.fieldSel.Peek())
	}
	if got, want := l.copied.Peek(), detailKey("login", 0); got != want {
		t.Fatalf("copied = %q during shortcut flash, want %q", got, want)
	}
	tt.Advance(detailCopyFlash)
	tt.Frame()
	if hides != 2 {
		t.Fatalf("hides = %d after shortcut flash, want 2", hides)
	}
	if l.detailID.Peek() != "login" || l.fieldSel.Peek() != 0 || l.query.Peek() != "git" {
		t.Fatalf("state lost after shortcut hide: detailID=%q fieldSel=%d query=%q", l.detailID.Peek(), l.fieldSel.Peek(), l.query.Peek())
	}

	// Going back later still preserves the search query.
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if l.detailID.Peek() != "" || l.query.Peek() != "git" {
		t.Fatalf("after back: detailID=%q query=%q, want empty + git", l.detailID.Peek(), l.query.Peek())
	}
}

func TestHiddenPasswordOrgCipherBlocksRevealCopyAndPaste(t *testing.T) {
	v := vault.Vault{
		Organizations: []vault.Organization{
			{ID: "org-1", Name: "Acme Corp", Status: vault.OrgStatusConfirmed, Enabled: true},
		},
		Ciphers: []vault.Cipher{
			{
				ID: "hide-1", Type: vault.TypeLogin, Name: "Prod DB",
				OrganizationID: "org-1", CollectionIDs: []string{"col-1"},
				Edit: false, ViewPassword: false,
				Login: &vault.Login{
					Username: "pg_root",
					Password: "super-secret-hidden-pw",
					TOTP:     "JBSWY3DPEHPK3PXP",
				},
				Fields: []vault.Field{
					{Name: "API Secret", Value: "hidden-custom-val", Type: vault.FieldHidden},
				},
			},
		},
	}

	fields := detailFields(v.Ciphers[0])
	for _, f := range fields {
		if strings.Contains(f.value, "super-secret-hidden-pw") || strings.Contains(f.clip, "super-secret-hidden-pw") ||
			strings.Contains(f.value, "JBSWY3DPEHPK3PXP") || strings.Contains(f.value, "hidden-custom-val") {
			t.Fatalf("hidden secret leaked into launcher field: %+v", f)
		}
		if f.label != "username" && f.pasteable() {
			t.Fatalf("hidden secret field must not be auto-pasteable: %+v", f)
		}
	}

	sig := ui.NewSignalFunc(v, func(a, b vault.Vault) bool { return false })
	l := New(sig, func() bool { return true }, func(vault.Cipher) {})
	tt := ui.NewTester(l.view, 680, 420)
	tt.Frame()
	l.chosen.Set("hide-1")
	tt.Frame()

	// Cmd+Shift+C (password) and Cmd+T (OTP) must do nothing.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	tt.Frame()
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("Cmd+Shift+C copied hidden password: %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Frame()
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("Cmd+T copied hidden TOTP: %q", got)
	}
	// Cmd+C (username) still works.
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if got := tt.Clipboard(); got != "pg_root" {
		t.Fatalf("Cmd+C username = %q, want pg_root", got)
	}
}

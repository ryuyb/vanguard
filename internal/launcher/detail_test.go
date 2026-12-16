package launcher

import (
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
					Username: "ryuyb",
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
				Card: &vault.Card{CardholderName: "RYUYB CHEN", Number: "4111111111114242", ExpMonth: "09", ExpYear: "29", Code: "123"},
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
	for _, want := range []string{"GitHub", "Login · Work", "username", "ryuyb", "password", "website", "notes"} {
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
	if !tt.HasText("Copy password") {
		t.Errorf("the footer does not name the primary field: %q", tt.Texts())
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

// Enter copies the primary field, which flashes in the footer; the eye
// reveals a secret, and going back hides it again.
func TestDetailCopyAndReveal(t *testing.T) {
	_, tt := newDetailTester(t)
	tt.Key(0, ui.KeyRight)
	tt.Frame()

	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "s3cret-pass" {
		t.Fatalf("Enter copied %q, want the password", got)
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

	// The per-row copy button copies that row's value.
	if err := tt.Click("Copy username"); err != nil {
		t.Fatalf("Copy username: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "ryuyb" {
		t.Fatalf("Copy username copied %q", got)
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
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "4111111111114242" {
		t.Errorf("card Enter copied %q", got)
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
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tt.Clipboard(); got != "ssh-ed25519 AAAA" {
		t.Errorf("ssh Enter copied %q, want the public key", got)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()

	// The note: its text is the field and the primary copy.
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
	trashed.Ciphers[0].DeletedAt = ptrTime(time.Now())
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
	if !(card < login) {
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

// primaryField picks the field Enter copies for each type.
func TestPrimaryField(t *testing.T) {
	v := detailVault()
	cases := map[string]string{
		"login": "s3cret-pass",
		"card":  "4111111111114242",
		"ssh":   "ssh-ed25519 AAAA",
		"note":  "2f9a-11bc",
	}
	for id, want := range cases {
		if _, got := primaryField(v.ByID(id)); got != want {
			t.Errorf("primaryField(%s) = %q, want %q", id, got, want)
		}
	}
}

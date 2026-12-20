package launcher

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Every copy through the panel records whether the content was marked
// concealed: a password, a one-time code, a card number, a security code,
// a hidden field and a private key are secret; a username, a website, an
// expiry date and a non-hidden field are not.
func TestClipboardConcealedMarksSecrets(t *testing.T) {
	type write struct {
		text      string
		concealed bool
	}
	var writes []write
	old := clipboardWrite
	clipboardWrite = func(_ *ui.Context, text string, concealed bool) {
		writes = append(writes, write{text, concealed})
	}
	t.Cleanup(func() { clipboardWrite = old })

	last := func() write { return writes[len(writes)-1] }

	// Detail page: login fields. The vault has a login (username, password,
	// TOTP, websites, hidden field, notes), a card, an SSH key and a note.
	_, tt := newDetailTester(t)
	tt.Key(0, ui.KeyRight)
	tt.Frame()

	// Username: not a secret.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := last(); got.text != "avery" || got.concealed {
		t.Fatalf("username copy = %+v, want plain avery", got)
	}

	// Password: concealed.
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := last(); got.text != "s3cret-pass" || !got.concealed {
		t.Fatalf("password copy = %+v, want concealed s3cret-pass", got)
	}

	// Quick Access shortcuts on the list page: Cmd+C username plain, Cmd+Shift+C
	// password concealed, Cmd+T one-time code concealed.
	_, tt = newDetailTester(t)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if got := last(); got.text != "avery" || got.concealed {
		t.Fatalf("list Cmd+C = %+v, want plain username", got)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	tt.Frame()
	if got := last(); got.text != "s3cret-pass" || !got.concealed {
		t.Fatalf("list Cmd+Shift+C = %+v, want concealed password", got)
	}
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Frame()
	if got := last(); got.concealed != true || len(got.text) != 6 {
		t.Fatalf("list Cmd+T = %+v, want concealed 6-digit code", got)
	}
}

// isSecret classifies the field kinds, so a copy of a masked or one-time
// field is concealed and a copy of a plain or open field is not.
func TestDetailFieldIsSecret(t *testing.T) {
	cases := []struct {
		kind fieldKind
		want bool
	}{
		{fieldPlain, false},
		{fieldSecret, true},
		{fieldOpen, false},
		{fieldOTP, true},
		{fieldInfo, false},
	}
	for _, c := range cases {
		if got := (detailField{kind: c.kind}).isSecret(); got != c.want {
			t.Errorf("kind %v isSecret = %v, want %v", c.kind, got, c.want)
		}
	}
}

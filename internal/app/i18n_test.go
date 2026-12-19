package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Switching the interface language to Simplified Chinese says the window's
// text in Chinese, and back to English in English, without remaking signals.
func TestZhHansRendering(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()

	if !tt.HasText("All items") || !tt.HasText("Choose an item to see its fields") {
		t.Fatalf("English screen missing texts: %q", tt.Texts())
	}

	tt.SetLocale("zh-Hans")
	if !tt.HasText("所有项目") || !tt.HasText("选择一个项目以查看其字段") {
		t.Fatalf("Chinese screen missing texts: %q", tt.Texts())
	}
	if tt.HasText("All items") {
		t.Fatalf("English text remains after SetLocale zh-Hans: %q", tt.Texts())
	}

	tt.SetLocale("en")
	if !tt.HasText("All items") {
		t.Fatalf("English text not restored: %q", tt.Texts())
	}
}

// The log-in form's headings and buttons follow the interface language too.
func TestZhHansLoginScreen(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)
	tt.SetLocale("zh-Hans")

	if !tt.HasText("登录 vanguard") {
		t.Fatalf("no localized log-in heading: %q", tt.Texts())
	}
	if !tt.HasText("登录") {
		t.Fatalf("no localized log-in button: %q", tt.Texts())
	}
}

// Preferences lists the app's languages in the Language row, named in
// themselves, with System first.
func TestPreferencesLanguageRow(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.prefsView, 720, 520)
	tt.Frame()

	for _, want := range []string{"Language", "System", "English", "简体中文"} {
		if !tt.HasText(want) {
			t.Errorf("English preferences missing %q: %q", want, tt.Texts())
		}
	}

	tt.SetLocale("zh-Hans")
	if !tt.HasText("语言") || !tt.HasText("跟随系统") {
		t.Errorf("Chinese preferences missing language row texts: %q", tt.Texts())
	}
	// The language names stay in themselves.
	if !tt.HasText("English") || !tt.HasText("简体中文") {
		t.Errorf("language names not shown in themselves: %q", tt.Texts())
	}
}

// languageOptions offers System plus every catalog language, and the
// autonym of each tag.
func TestLanguageOptions(t *testing.T) {
	opts := languageOptions()
	if len(opts) < 3 {
		t.Fatalf("languageOptions = %+v", opts)
	}
	if opts[0].tag != "" {
		t.Errorf("first option tag = %q, want \"\" for System", opts[0].tag)
	}
	got := map[string]string{}
	for _, o := range opts {
		got[o.tag] = o.label
	}
	if got["en"] != "English" {
		t.Errorf("en label = %q, want English", got["en"])
	}
	if got["zh-Hans"] != "简体中文" {
		t.Errorf("zh-Hans label = %q, want 简体中文", got["zh-Hans"])
	}
}

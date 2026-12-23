package app

import (
	"sync"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
)

// useUpdaterOnce registers the updater plugin once for this test binary:
// mygo.Use panics when a plugin is used twice, as in separate tests of the
// same package.
var useUpdaterOnce sync.Once

func useUpdater(t *testing.T) {
	t.Helper()
	useUpdaterOnce.Do(func() { mygo.Use(updater.Plugin) })
}

// syncAppVersion takes the version `mygo build` links from mygo.json, and
// leaves the fallback when the app was not built from one (a test binary).
func TestSyncAppVersionKeepsFallbackWhenUnversioned(t *testing.T) {
	old := appVersion
	t.Cleanup(func() { appVersion = old })

	appVersion = old
	syncAppVersion()
	if appVersion == "" {
		t.Fatal("appVersion is empty after syncAppVersion")
	}
}

// The app menu holds "Check for Updates…" after About. The item is built from
// the updater plugin, so the plugin has to be in use; it is what Run installs
// with mygo.Use.
func TestAppMenuHasUpdateItem(t *testing.T) {
	useUpdater(t)
	a := newApp()
	a.setUpAppMenu()
	t.Cleanup(func() { mygo.App.SetMenu(nil) })

	menu := mygo.App.Menu()
	if menu == nil {
		t.Fatal("SetMenu left no menu")
	}
	var appMenu *mygo.MenuItem
	for _, it := range menu.Items() {
		if it.Role == mygo.RoleAppMenu {
			appMenu = it
		}
	}
	if appMenu == nil {
		t.Fatalf("app menu has no RoleAppMenu among %d items", len(menu.Items()))
	}
	labels := make([]string, 0, len(appMenu.Submenu))
	found := false
	for i, it := range appMenu.Submenu {
		labels = append(labels, it.Label)
		if it == a.updateItem && it.Click != nil {
			found = true
			if i == 0 {
				t.Error("the update item is the first item, want it after About")
			}
		}
	}
	if !found {
		t.Fatalf("update item %q not in app menu: %v", a.updateItem.Label, labels)
	}
	if a.updateItem.Label == "" {
		t.Error("update item has no label")
	}
	if want := updater.MenuItem().Label; a.updateItem.Label != want {
		t.Errorf("update item label = %q, want %q", a.updateItem.Label, want)
	}
}

// relabelUpdateItem replaces the label with the one of the current language;
// with no locale change it keeps the same label.
func TestRelabelUpdateItem(t *testing.T) {
	useUpdater(t)
	a := newApp()
	a.setUpAppMenu()
	t.Cleanup(func() { mygo.App.SetMenu(nil) })

	before := a.updateItem.Label
	a.relabelUpdateItem()
	if got := a.updateItem.Label; got != before {
		t.Errorf("label changed without a language change: %q -> %q", before, got)
	}
	if got, want := a.updateItem.Label, updater.MenuItem().Label; got != want {
		t.Errorf("relabelled item = %q, want %q", got, want)
	}
}

// The About tab has a "Check for updates" button that starts the updater's
// check, the same one the app menu's item starts.
func TestAboutTabCheckUpdatesButton(t *testing.T) {
	a := newApp()
	checked := 0
	a.checkUpdatesFn = func() { checked++ }
	a.prefsTab.Set(prefsAbout)

	tt := ui.NewTester(a.prefsView, 720, 520)
	tt.Frame()
	if !tt.HasText("Check for updates") {
		t.Fatalf("about tab has no check-for-updates button: %q", tt.Texts())
	}
	if err := tt.Click("Check for updates"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if checked != 1 {
		t.Fatalf("check for updates ran %d times, want 1", checked)
	}

	// At the minimum window width the buttons move below the header and stay
	// clickable, including while the "Copied" indicator is shown.
	tt.Resize(640, 520)
	tt.Frame()
	if err := tt.Click("Copy version info"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Copied") {
		t.Fatalf("about tab missing Copied indicator: %q", tt.Texts())
	}
	if err := tt.Click("Check for updates"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if checked != 2 {
		t.Fatalf("check for updates ran %d times, want 2", checked)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

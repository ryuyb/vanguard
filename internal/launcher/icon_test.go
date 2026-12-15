package launcher

import (
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

// where shortens a path, and a folder that merely starts with the home
// directory is not under it.
func TestWhere(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory:", err)
	}
	for _, c := range []struct{ path, want string }{
		{home + "/Applications/Safari.app", "~/Applications"},
		{home + "2/Applications/X.app", strings.TrimPrefix(home+"2/Applications", "/")},
		{"/System/Applications/Mail.app", "System"},
		{"/System/Applications/Utilities/Terminal.app", "System/Utilities"},
		{"/Applications/Zed.app", "Applications"},
		{"/System/ApplicationsExtra/X.app", "System/ApplicationsExtra"},
	} {
		if got := where(mygo.InstalledApp{Path: c.path}); got != c.want {
			t.Errorf("where(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

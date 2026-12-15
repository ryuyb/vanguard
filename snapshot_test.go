package main

import (
	"fmt"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSnapshot writes a frame of the window to a file, so the layout can be
// looked at without running the app.
//
//	SNAPSHOT=out.png SNAPSHOT_ITEM=1 SNAPSHOT_HEIGHT=680 go test -run TestSnapshot
func TestSnapshot(t *testing.T) {
	dir := os.Getenv("SNAPSHOT")
	if dir == "" {
		t.Skip("set SNAPSHOT to a directory to write frames into")
	}
	height := 680
	if v := os.Getenv("SNAPSHOT_HEIGHT"); v != "" {
		if _, err := fmt.Sscan(v, &height); err != nil {
			t.Fatalf("SNAPSHOT_HEIGHT %q: %v", v, err)
		}
	}
	items := []string{"1", "2", "3", "6", "7"}
	if one := os.Getenv("SNAPSHOT_ITEM"); one != "" {
		items = []string{one}
	}
	for _, id := range items {
		a := openVault()
		if id != "" {
			a.selected.Set(id)
		}
		img := ui.Render(a.view, 1080, height, 2)
		path := fmt.Sprintf("%s/window-%s.png", dir, id)
		if id == "" {
			path = fmt.Sprintf("%s/window.png", dir)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
		t.Log("wrote", path)
	}
}

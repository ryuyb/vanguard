package app

import (
	_ "embed"
	"runtime"
)

// The menu bar icon is the V mark from the app icon, on a 36px canvas for
// 18pt at 2x. On macOS it is a black template silhouette that the system
// tints to match the menu bar. Elsewhere the blue gradient mark shows on
// light taskbars, and MyGo's template handling turns it into a white
// silhouette on dark ones (IconIsTemplate).
//
//go:embed assets/tray-color.png
var trayColorIcon []byte

//go:embed assets/tray-template.png
var trayTemplateIcon []byte

func trayIcon() []byte {
	if runtime.GOOS == "darwin" {
		return trayTemplateIcon
	}
	return trayColorIcon
}

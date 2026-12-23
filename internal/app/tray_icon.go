package app

import (
	_ "embed"
	"runtime"
)

// The menu bar icon is the V mark from the app icon, 36 pixels tall for
// 18pt at 2x. On macOS it is a black template silhouette that the system
// tints to match the menu bar (IconIsTemplate); elsewhere the blue gradient
// mark stays visible on light and dark taskbars.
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

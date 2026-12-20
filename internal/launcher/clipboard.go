package launcher

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// writeClipboard puts text on the system clipboard. When concealed is true
// the write carries the platform's confidential-content mark so clipboard
// managers keep it out of their history: macOS's
// org.nspasteboard.ConcealedType (written for this host only, off Universal
// Clipboard), Windows' ExcludeClipboardContentFromMonitorProcessing, and
// KDE's x-kde-passwordManagerHint. Without a running app — the headless UI
// tests — the text goes to the window's clipboard, which the Tester reads.
var clipboardWrite = writeClipboard

func writeClipboard(ctx *ui.Context, text string, concealed bool) {
	if mygo.App.IsReady() {
		if err := mygo.Clipboard.Write(transfer.TextData(text), mygo.ClipboardOptions{Concealed: concealed}); err == nil {
			return
		}
	}
	if ctx == nil {
		ctx = ui.Current()
	}
	ctx.WriteClipboard(text)
}

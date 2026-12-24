package launcher

import (
	"vanguard/internal/uikit"
)

// clipboardWrite writes to the system clipboard (or the headless test window).
// It is a variable so tests can observe concealed writes.
var clipboardWrite = uikit.WriteClipboard

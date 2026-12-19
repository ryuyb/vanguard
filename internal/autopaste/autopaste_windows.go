//go:build windows

package autopaste

import (
	"context"
	"os"
	"sync"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"golang.org/x/sys/windows"
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procIsWindow                 = user32.NewProc("IsWindow")
	procSendInput                = user32.NewProc("SendInput")
)

const (
	inputKeyboard   = 1
	keyeventfKeyUp  = 0x0002
	vkControl       = 0x11
	vkV             = 0x56
	restoreDelayWin = 350 * time.Millisecond
)

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type winInput struct {
	typ uint32
	ki  keybdInput
	pad [8]byte
}

// New returns the Windows Win32 SendInput-backed Paster.
func New() Paster {
	return &windowsPaster{selfPID: uint32(os.Getpid())}
}

type windowsPaster struct {
	mu                 sync.Mutex
	selfPID            uint32
	targetHWND         uintptr
	restoreGen         uint64
	hasPendingSnapshot bool
	savedClipboardText string
}

func (w *windowsPaster) Status() Status {
	return Status{
		Supported:       true,
		NeedsPermission: false,
		HasPermission:   true,
	}
}

func (w *windowsPaster) RequestPermission() bool       { return true }
func (w *windowsPaster) OpenPermissionSettings() error { return nil }

func (w *windowsPaster) CaptureTarget() bool {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		w.mu.Lock()
		w.targetHWND = 0
		w.mu.Unlock()
		return false
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == w.selfPID {
		w.mu.Lock()
		w.targetHWND = 0
		w.mu.Unlock()
		return false
	}
	w.mu.Lock()
	w.targetHWND = hwnd
	w.mu.Unlock()
	return true
}

func (w *windowsPaster) HasTarget() bool {
	w.mu.Lock()
	hwnd := w.targetHWND
	w.mu.Unlock()
	if hwnd == 0 {
		return false
	}
	ok, _, _ := procIsWindow.Call(hwnd)
	return ok != 0
}

func (w *windowsPaster) Paste(ctx context.Context, text string, concealed bool) error {
	w.mu.Lock()
	hwnd := w.targetHWND
	if hwnd == 0 {
		w.mu.Unlock()
		return ErrNoTarget
	}
	if ok, _, _ := procIsWindow.Call(hwnd); ok == 0 {
		w.targetHWND = 0
		w.mu.Unlock()
		return ErrNoTarget
	}
	if !w.hasPendingSnapshot {
		w.savedClipboardText = mygo.Clipboard.ReadText()
		w.hasPendingSnapshot = true
	}
	w.restoreGen++
	gen := w.restoreGen
	w.mu.Unlock()

	if err := mygo.Clipboard.Write(transfer.TextData(text), mygo.ClipboardOptions{Concealed: concealed}); err != nil {
		return ErrPasteFailed
	}

	_, _, _ = procSetForegroundWindow.Call(hwnd)
	select {
	case <-time.After(60 * time.Millisecond):
	case <-ctx.Done():
		return ctx.Err()
	}

	inputs := [4]winInput{
		{typ: inputKeyboard, ki: keybdInput{wVk: vkControl}},
		{typ: inputKeyboard, ki: keybdInput{wVk: vkV}},
		{typ: inputKeyboard, ki: keybdInput{wVk: vkV, dwFlags: keyeventfKeyUp}},
		{typ: inputKeyboard, ki: keybdInput{wVk: vkControl, dwFlags: keyeventfKeyUp}},
	}
	sent, _, _ := procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		unsafe.Sizeof(inputs[0]),
	)
	if sent != uintptr(len(inputs)) {
		return ErrPasteFailed
	}

	time.AfterFunc(restoreDelayWin, func() {
		w.mu.Lock()
		if w.restoreGen != gen {
			w.mu.Unlock()
			return
		}
		prev := w.savedClipboardText
		w.savedClipboardText = ""
		w.hasPendingSnapshot = false
		w.mu.Unlock()

		if mygo.Clipboard.ReadText() != text {
			return
		}
		if prev == "" {
			mygo.Clipboard.Clear()
		} else {
			mygo.Clipboard.WriteText(prev)
		}
	})
	return nil
}

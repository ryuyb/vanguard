// Package autopaste pastes text into the previously focused application's
// active text field by capturing the foreground target before Quick Access
// opens, writing concealed/transient clipboard data, synthesizing Cmd+V /
// Ctrl+V, and restoring the user's previous clipboard shortly after.
package autopaste

import (
	"context"
	"errors"

	"github.com/egoist/mygo/native"
)

var (
	// ErrPermissionDenied reports that OS accessibility permission is required
	// (macOS) before synthetic paste events can be posted.
	ErrPermissionDenied = native.NewError("permission_denied")
	// ErrNoTarget reports that no external application was captured as the
	// paste target (e.g. Quick Access was opened from Vanguard itself).
	ErrNoTarget = native.NewError("no_target")
	// ErrPasteFailed reports that posting the synthetic paste keystroke failed.
	ErrPasteFailed = native.NewError("paste_failed")
	// ErrUnsupported reports that automatic pasting is not supported on this platform.
	ErrUnsupported = errors.ErrUnsupported
)

// Status describes auto-paste availability and permission state on this machine.
type Status struct {
	Supported       bool
	NeedsPermission bool
	HasPermission   bool
}

// Paster is the cross-platform interface used by Quick Access and Preferences.
type Paster interface {
	Status() Status
	RequestPermission() bool
	OpenPermissionSettings() error
	CaptureTarget() bool
	HasTarget() bool
	Paste(ctx context.Context, text string, concealed bool) error
}

// NativePaster is the MyGo native module contract implemented in Swift on macOS.
//
//mygo:native
type NativePaster interface {
	Status() (Status, error)
	RequestPermission() (bool, error)
	OpenPermissionSettings() error
	//mygo:mainthread
	CaptureTarget() (bool, error)
	//mygo:mainthread
	HasTarget() (bool, error)
	Paste(ctx context.Context, text string, concealed bool) error
}

type unsupportedPaster struct{}

func (unsupportedPaster) Status() Status                { return Status{} }
func (unsupportedPaster) RequestPermission() bool       { return false }
func (unsupportedPaster) OpenPermissionSettings() error { return ErrUnsupported }
func (unsupportedPaster) CaptureTarget() bool           { return false }
func (unsupportedPaster) HasTarget() bool               { return false }
func (unsupportedPaster) Paste(context.Context, string, bool) error {
	return ErrUnsupported
}

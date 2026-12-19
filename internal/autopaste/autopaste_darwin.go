//go:build darwin

package autopaste

import (
	"context"
	"errors"
	"log"
)

// New returns the macOS Swift-backed Paster, falling back to an unsupported
// stub if the native module cannot be loaded.
func New() Paster {
	n, err := NewNativePaster()
	if err != nil {
		if !errors.Is(err, errors.ErrUnsupported) {
			log.Printf("initializing autopaste: %v", err)
		}
		return unsupportedPaster{}
	}
	return &darwinPaster{n: n}
}

type darwinPaster struct {
	n NativePaster
}

func (d *darwinPaster) Status() Status {
	st, err := d.n.Status()
	if err != nil {
		log.Printf("autopaste status: %v", err)
		return Status{}
	}
	return st
}

func (d *darwinPaster) RequestPermission() bool {
	ok, err := d.n.RequestPermission()
	if err != nil {
		log.Printf("autopaste request permission: %v", err)
		return false
	}
	return ok
}

func (d *darwinPaster) OpenPermissionSettings() error {
	return d.n.OpenPermissionSettings()
}

func (d *darwinPaster) CaptureTarget() bool {
	ok, err := d.n.CaptureTarget()
	if err != nil {
		log.Printf("autopaste capture target: %v", err)
		return false
	}
	return ok
}

func (d *darwinPaster) HasTarget() bool {
	ok, err := d.n.HasTarget()
	if err != nil {
		return false
	}
	return ok
}

func (d *darwinPaster) Paste(ctx context.Context, text string, concealed bool) error {
	return d.n.Paste(ctx, text, concealed)
}

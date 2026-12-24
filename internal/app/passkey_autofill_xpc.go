package app

import (
	"log"
	"sync"
	"vanguard/internal/passkey/autofill"
	"vanguard/internal/passkey/autofill/xpc"
)

// passkeyAutoFillRuntime holds the XPC host the PasskeyAutoFill.appex
// extension connects to. listener is nil on platforms without the AutoFill
// extension (the native module returns errors.ErrUnsupported there).
type passkeyAutoFillRuntime struct {
	passkeyAutoFillListener xpc.Listener
	passkeyAutoFillSvcOnce  sync.Once
	passkeyAutoFillSvc      *autofill.Service
}

func (r *passkeyAutoFillRuntime) init() {}

// passkeyAutoFillService builds the AutoFill policy service over the app's
// active account. One service lives as long as the app: its per-site
// authorization grace window is what keeps listIdentities and the assertion
// that follows from prompting Touch ID twice.
func (a *app) passkeyAutoFillService() *autofill.Service {
	a.passkeyAutoFillSvcOnce.Do(func() {
		a.passkeyAutoFillSvc = autofill.NewService(a.passkeyAutoFillEnv())
	})
	return a.passkeyAutoFillSvc
}

// startPasskeyAutoFillXPC starts the Mach service the PasskeyAutoFill.appex
// extension connects to, if the platform has one. It runs on the window
// thread in ready(); the listener hands each request to a goroutine of its
// own, which is where the autofill.Service authorization runs.
func (a *app) startPasskeyAutoFillXPC() {
	if a.passkeyAutoFillListener != nil {
		return
	}
	listener, err := xpc.Start(xpc.Handler(a.passkeyAutoFillService()))
	if err != nil {
		log.Printf("starting passkey AutoFill XPC listener: %v", err)
		return
	}
	a.passkeyAutoFillListener = listener
}

func (a *app) stopPasskeyAutoFillXPC() {
	l := a.passkeyAutoFillListener
	a.passkeyAutoFillListener = nil
	if l != nil {
		if err := l.Stop(); err != nil {
			log.Printf("stopping passkey AutoFill XPC listener: %v", err)
		}
	}
}

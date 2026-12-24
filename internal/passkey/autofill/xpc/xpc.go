// Package xpc is the macOS side of the passkey AutoFill bridge: it runs the
// XPC Mach service the PasskeyAutoFill.appex extension connects to
// (com.ryuyb.vanguard.passkey-autofill) and forwards each request to the
// handler the app installs.
//
// The extension is a sandboxed app extension: it never decrypts the vault.
// It sends relying-party, client-data hash and credential IDs over XPC and
// receives only assertion or attestation material. The Go handler is the
// only path to the app's vault, so authorization and the locked-vault rules
// stay in internal/passkey/autofill.Service and internal/app.
package xpc

import "github.com/egoist/mygo/native"

// ErrClosed reports that the listener has already been stopped.
var ErrClosed = native.NewError("closed")

// Request is one operation the extension asked the main app for.
type Request struct {
	// Op is "listIdentities", "register", "assert" or "assertWithoutUI".
	Op string
	// Payload is the JSON-encoded request: a JSON string for
	// listIdentities, PasskeyRegistrationRequest or PasskeyAssertionRequest
	// otherwise.
	Payload []byte
}

// Response is what the handler hands back to the extension.
type Response struct {
	// Data is the JSON-encoded response, on success.
	Data []byte
	// ErrorCode is the AutoFill error name (autofill.SystemErrorCode) on
	// failure, empty on success.
	ErrorCode string
}

// Listener is the main app's XPC host for the AutoFill extension.
//
// The extension talks to the app over the Mach service; the handler gets
// the operation name and its JSON-encoded request and returns the
// JSON-encoded response, or a passkey AutoFill error code
// (autofill.SystemErrorCode) when it fails. The handler runs off the main
// thread, so it may block on Touch ID authorization.
//
//mygo:native
type Listener interface {
	// Start listens on the Mach service and answers each connection from
	// the signed extension. It returns once listening, then calls respond
	// for every request on its own goroutine.
	Start(respond func(req Request) Response) error
	// Stop closes the listener; later connections fail.
	Stop() error
}

// Start runs the listener with handler, which sees the requests. A nil
// handler turns every request down with "failed".
func Start(handler func(req Request) Response) (Listener, error) {
	l, err := NewListener()
	if err != nil {
		return nil, err
	}
	if err := l.Start(handler); err != nil {
		return nil, err
	}
	return l, nil
}

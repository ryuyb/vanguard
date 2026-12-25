package bitwarden

import (
	"context"
	"errors"
	"testing"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// TestRemoteDeviceTrustCapabilitiesAndKnownDevice runs against both CI
// Vaultwarden containers (1.38.0 / API 2026.6.0 and 1.30.5 / API 2023.9.1)
// to verify /api/config capability detection, known-device checks, device
// listing fallback, new-device OTP resend refusal, and ClearDeviceToken.
func TestRemoteDeviceTrustCapabilitiesAndKnownDevice(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()

	sess, password := e2eAccount(t, server)
	caps := sess.ServerCapabilities(ctx)
	t.Logf("server=%s apiVersion=%q caps=%+v", server, caps.APIVersion, caps)
	if !caps.AuthRequestsSupported {
		t.Fatalf("expected AuthRequestsSupported on Vaultwarden %q", caps.APIVersion)
	}

	known, err := sess.API.CheckKnownDevice(ctx, sess.Email)
	if err != nil || !known {
		t.Fatalf("CheckKnownDevice(signed-in) = (%v, %v), want true", known, err)
	}
	unknownDev := crypto.RandomID()
	unknown, err := CheckKnownDevice(ctx, server, sess.Email, unknownDev, TransportOptions{})
	if err != nil || unknown {
		t.Fatalf("CheckKnownDevice(unknown) = (%v, %v), want false", unknown, err)
	}

	devs, err := sess.ListDevices(ctx)
	if caps.DevicesListSupported {
		if err != nil || len(devs) == 0 {
			t.Fatalf("ListDevices on %s = (%d, %v), want >= 1 device", caps.APIVersion, len(devs), err)
		}
	} else if !errors.Is(err, ErrDevicesListUnsupported) {
		t.Fatalf("ListDevices on legacy %s err = %v, want ErrDevicesListUnsupported", caps.APIVersion, err)
	}

	// Vaultwarden 1.30.5 and 1.38.0 do not mount /accounts/resend-new-device-otp;
	// client must report ErrNewDeviceResendUnsupported without bypassing.
	if err := ResendNewDeviceOTP(ctx, server, sess.Email, password, unknownDev, TransportOptions{}); !errors.Is(err, ErrNewDeviceResendUnsupported) {
		t.Fatalf("ResendNewDeviceOTP err = %v, want ErrNewDeviceResendUnsupported", err)
	}

	// ClearDeviceToken works on both 1.30.5 and 1.38.0.
	if err := sess.ClearDeviceToken(ctx); err != nil {
		t.Fatalf("ClearDeviceToken: %v", err)
	}
}

// TestRemoteLoginWithDeviceApproveAndDeny exercises the full passwordless
// Login-with-Device lifecycle (matching code parity, lock refusal, explicit
// approval, vault decryption, client anti-replay, unknown-device handling on
// 1.38.0, and explicit denial) against both Vaultwarden 1.38.0 and 1.30.5.
func TestRemoteLoginWithDeviceApproveAndDeny(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()

	approver, password := e2eAccount(t, server)
	caps := approver.ServerCapabilities(ctx)

	// Seed a real encrypted cipher on the approving device so the newly
	// passwordless-logged-in session proves end-to-end decryption works.
	stored, err := approver.CreateCipher(ctx, vault.Cipher{
		Type:  vault.TypeNote,
		Name:  "E2E Login-with-Device Note",
		Notes: "decrypted-after-device-approval",
	})
	if err != nil {
		t.Fatalf("CreateCipher: %v", err)
	}
	defer func() { _ = approver.DeleteCipher(ctx, stored.ID) }()

	// On Vaultwarden 1.38.0 (API 2026.6.0), POST /api/auth-requests requires
	// the requesting device to already be known; verify unknown devices receive
	// ErrAuthRequestDeviceUnknown rather than a raw opaque error.
	if caps.AuthRequestsRequireKnownDevice {
		if _, err := StartDeviceLogin(ctx, server, approver.Email, crypto.RandomID(), TransportOptions{}); !errors.Is(err, ErrAuthRequestDeviceUnknown) {
			t.Fatalf("StartDeviceLogin(unknown on %s) err = %v, want ErrAuthRequestDeviceUnknown", caps.APIVersion, err)
		}
	}

	// Reuse the account's already-known device ID so this test works on both
	// Vaultwarden 1.38.0 (which requires a known device for POST /api/auth-requests)
	// and 1.30.5 without spending an extra password login against Vaultwarden's
	// default per-IP login rate limit in CI.
	requesterDevID := approver.DeviceID()

	// 1) Approve flow.
	pending, err := StartDeviceLogin(ctx, server, approver.Email, requesterDevID, TransportOptions{})
	if err != nil {
		t.Fatalf("StartDeviceLogin: %v", err)
	}
	defer pending.Cancel()

	reqs, err := approver.PendingAuthRequests(ctx)
	if err != nil {
		t.Fatalf("PendingAuthRequests: %v", err)
	}
	var matched *AuthRequest
	for i := range reqs {
		if reqs[i].ID == pending.ID {
			matched = &reqs[i]
			break
		}
	}
	if matched == nil {
		t.Fatalf("approver did not see pending request %q in %+v", pending.ID, reqs)
	}
	if matched.FingerprintPhrase != pending.FingerprintPhrase {
		t.Fatalf("matching code mismatch: approver=%q requester=%q", matched.FingerprintPhrase, pending.FingerprintPhrase)
	}

	// Locked approver cannot approve.
	approver.DropKeys()
	if err := approver.ApproveAuthRequest(ctx, *matched); !errors.Is(err, ErrAuthRequestApprovalLocked) {
		t.Fatalf("locked ApproveAuthRequest err = %v, want ErrAuthRequestApprovalLocked", err)
	}
	if err := approver.UnlockWith(password); err != nil {
		t.Fatalf("UnlockWith approver: %v", err)
	}

	// Approver explicitly approves.
	if err := approver.ApproveAuthRequest(ctx, *matched); err != nil {
		t.Fatalf("ApproveAuthRequest: %v", err)
	}

	// Requester polls and completes login without master password.
	st, resp, err := pending.Poll(ctx)
	if err != nil || st != AuthRequestApproved || resp == nil {
		t.Fatalf("Poll approved = (%v, %v, %v)", st, resp, err)
	}
	newSess, err := pending.Complete(ctx, resp)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	defer newSess.ForgetSecrets()

	v, err := newSess.Sync(ctx)
	if err != nil {
		t.Fatalf("newSess.Sync: %v", err)
	}
	got := v.ByID(stored.ID)
	if got.ID == "" || got.Notes != "decrypted-after-device-approval" {
		t.Fatalf("passwordless session decrypted cipher = %+v", got)
	}

	// Anti-replay: second Complete on same request must fail with ErrAuthRequestConsumed.
	if s2, err := pending.Complete(ctx, resp); s2 != nil || !errors.Is(err, ErrAuthRequestConsumed) {
		t.Fatalf("replayed Complete = (%v, %v), want ErrAuthRequestConsumed", s2, err)
	}

	// 2) Deny flow.
	pendingDeny, err := StartDeviceLogin(ctx, server, approver.Email, requesterDevID, TransportOptions{})
	if err != nil {
		t.Fatalf("StartDeviceLogin (deny): %v", err)
	}
	defer pendingDeny.Cancel()

	if err := approver.DenyAuthRequest(ctx, pendingDeny.ID); err != nil {
		t.Fatalf("DenyAuthRequest: %v", err)
	}
	// Poll briefly to observe denial on both 1.38.0 (400 deleted) and 1.30.5 (200 requestApproved:false).
	deadline := time.Now().Add(3 * time.Second)
	for {
		stDeny, _, derr := pendingDeny.Poll(ctx)
		if stDeny == AuthRequestDenied && errors.Is(derr, ErrAuthRequestDenied) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected AuthRequestDenied, got status=%v err=%v", stDeny, derr)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

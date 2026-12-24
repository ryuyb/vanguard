//go:build !windows

package sshagent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

type testKey struct {
	identity Identity
	signer   ssh.Signer
	pub      ssh.PublicKey
	blob     []byte
	fp       string
}

func newEd25519Key(t *testing.T, name string) testKey {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, name)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := string(pem.EncodeToMemory(block))
	return testKey{
		identity: Identity{
			ID:          "key-" + name,
			Name:        name,
			PrivateKey:  keyPEM,
			PublicKey:   string(ssh.MarshalAuthorizedKey(signer.PublicKey())),
			Fingerprint: ssh.FingerprintSHA256(signer.PublicKey()),
		},
		signer: signer,
		pub:    signer.PublicKey(),
		blob:   signer.PublicKey().Marshal(),
		fp:     ssh.FingerprintSHA256(signer.PublicKey()),
	}
}

func newRSAKey(t *testing.T, name string) testKey {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, name)
	if err != nil {
		t.Fatal(err)
	}
	return testKey{
		identity: Identity{
			ID:         "rsa-" + name,
			Name:       name,
			PrivateKey: string(pem.EncodeToMemory(block)),
		},
		signer: signer,
		pub:    signer.PublicKey(),
		blob:   signer.PublicKey().Marshal(),
		fp:     ssh.FingerprintSHA256(signer.PublicKey()),
	}
}

func shortSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "vssha")
	if err != nil {
		dir, err = os.MkdirTemp("", "vssha")
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
			// Close listeners before cleanup runs; anything left is a test bug.
			for _, e := range entries {
				_ = os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
		_ = os.RemoveAll(dir)
	})
	return filepath.Join(dir, "agent.sock")
}

func dialAgent(t *testing.T, endpoint string) (net.Conn, agent.ExtendedAgent) {
	t.Helper()
	conn, err := net.Dial("unix", endpoint)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn, agent.NewClient(conn)
}

func TestListAndSignAskModeAllow(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	var promptsMu sync.Mutex
	var prompts []PromptRequest
	srv := New(Options{
		Endpoint: shortSocket(t),
		State: func() State {
			return State{Unlocked: true, Mode: ModeAsk, Keys: []Identity{key.identity}}
		},
		Authorize: func(ctx context.Context, req PromptRequest) bool {
			promptsMu.Lock()
			prompts = append(prompts, req)
			promptsMu.Unlock()
			return true
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := srv.Stop(); err != nil {
			t.Errorf("stop: %v", err)
		}
		if _, err := os.Lstat(endpoint); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("endpoint still exists after Stop: %v", err)
		}
		if _, err := net.Dial("unix", endpoint); err == nil {
			t.Error("agent still accepts connections after Stop")
		}
	}()

	_, client := dialAgent(t, endpoint)
	keys, err := client.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(keys) != 1 {
		t.Fatalf("List = %d keys, want 1", len(keys))
	}
	if keys[0].Comment != "Work key" || !bytes.Equal(keys[0].Blob, key.blob) {
		t.Fatalf("List key = %+v", keys[0])
	}

	data := []byte("authentication challenge payload 0123456789abcdef")
	sig, err := client.Sign(key.pub, data)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := key.pub.Verify(data, sig); err != nil {
		t.Fatalf("signature does not verify: %v", err)
	}
	if sig.Format != ssh.KeyAlgoED25519 {
		t.Fatalf("signature format = %q", sig.Format)
	}
	promptsMu.Lock()
	gotPrompts := append([]PromptRequest(nil), prompts...)
	promptsMu.Unlock()
	if len(gotPrompts) != 1 {
		t.Fatalf("prompts = %d, want 1", len(gotPrompts))
	}
	p := gotPrompts[0]
	digest := sha256.Sum256(data)
	if p.KeyName != "Work key" || p.Fingerprint != key.fp || p.Algorithm != ssh.KeyAlgoED25519 ||
		p.DataLen != len(data) || p.DataSHA256 != hex.EncodeToString(digest[:8]) {
		t.Fatalf("prompt = %+v", p)
	}
	if strings.Contains(p.DataSHA256, string(data)) {
		t.Fatal("prompt leaked raw data")
	}
}

func TestAskModeDenyProducesNoSignature(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	var called atomic.Int32
	srv := New(Options{
		Endpoint: shortSocket(t),
		State: func() State {
			return State{Unlocked: true, Mode: ModeAsk, Keys: []Identity{key.identity}}
		},
		Authorize: func(ctx context.Context, req PromptRequest) bool {
			called.Add(1)
			return false
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	_, client := dialAgent(t, endpoint)
	if _, err := client.Sign(key.pub, []byte("data")); err == nil {
		t.Fatal("Sign succeeded after denial")
	}
	if got := called.Load(); got != 1 {
		t.Fatalf("Authorize called %d times, want 1", got)
	}
}

func TestAskModeTimeoutRejects(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	ctxDone := false
	var mu sync.Mutex
	srv := New(Options{
		Endpoint:      shortSocket(t),
		PromptTimeout: 60 * time.Millisecond,
		State: func() State {
			return State{Unlocked: true, Mode: ModeAsk, Keys: []Identity{key.identity}}
		},
		Authorize: func(ctx context.Context, req PromptRequest) bool {
			<-ctx.Done()
			mu.Lock()
			ctxDone = true
			mu.Unlock()
			return true // even if a slow prompter says yes late, ctx is done
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	_, client := dialAgent(t, endpoint)
	start := time.Now()
	if _, err := client.Sign(key.pub, []byte("data")); err == nil {
		t.Fatal("Sign succeeded after prompt timeout")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("timeout took too long: %v", time.Since(start))
	}
	mu.Lock()
	defer mu.Unlock()
	if !ctxDone {
		t.Fatal("Authorize context was not cancelled on timeout")
	}
}

func TestClientDisconnectCancelsPendingPrompt(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	var once sync.Once
	srv := New(Options{
		Endpoint:      shortSocket(t),
		PromptTimeout: 10 * time.Second,
		State: func() State {
			return State{Unlocked: true, Mode: ModeAsk, Keys: []Identity{key.identity}}
		},
		Authorize: func(ctx context.Context, req PromptRequest) bool {
			once.Do(func() { close(entered) })
			<-ctx.Done()
			close(cancelled)
			return false
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	conn, err := net.Dial("unix", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	req := append([]byte{msgSignRequest}, ssh.Marshal(signRequest{KeyBlob: key.blob, Data: []byte("disconnect me")})...)
	if err := writeFrame(conn, req); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("prompt was not opened")
	}
	_ = conn.Close()
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("client disconnect did not cancel the prompt")
	}

	// The server keeps serving other clients.
	_, client := dialAgent(t, endpoint)
	if _, err := client.List(); err != nil {
		t.Fatalf("List after disconnect: %v", err)
	}
}

func TestVaultLockModeFollowsLockState(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	var mu sync.Mutex
	unlocked := true
	var prompts atomic.Int32
	srv := New(Options{
		Endpoint: shortSocket(t),
		State: func() State {
			mu.Lock()
			defer mu.Unlock()
			if !unlocked {
				return State{Unlocked: false, Mode: ModeVaultLock}
			}
			return State{Unlocked: true, Mode: ModeVaultLock, Keys: []Identity{key.identity}}
		},
		Authorize: func(ctx context.Context, req PromptRequest) bool {
			prompts.Add(1)
			return true
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	_, client := dialAgent(t, endpoint)
	data := []byte("vault-mode-data")

	sig, err := client.Sign(key.pub, data)
	if err != nil {
		t.Fatalf("Sign while unlocked: %v", err)
	}
	if err := key.pub.Verify(data, sig); err != nil {
		t.Fatalf("signature invalid: %v", err)
	}
	if got := prompts.Load(); got != 0 {
		t.Fatalf("vault mode prompted %d times, want 0", got)
	}

	mu.Lock()
	unlocked = false
	mu.Unlock()
	if _, err := client.Sign(key.pub, data); err == nil {
		t.Fatal("Sign succeeded while locked")
	}
	keys, err := client.List()
	if err != nil {
		t.Fatalf("List while locked: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("List while locked = %d keys, want 0", len(keys))
	}

	mu.Lock()
	unlocked = true
	mu.Unlock()
	if _, err := client.Sign(key.pub, data); err != nil {
		t.Fatalf("Sign after unlock: %v", err)
	}
}

func TestAskModeRefusesWhenLockedWithoutPrompt(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	var prompts atomic.Int32
	srv := New(Options{
		Endpoint: shortSocket(t),
		State: func() State {
			return State{Unlocked: false, Mode: ModeAsk, Keys: []Identity{key.identity}}
		},
		Authorize: func(ctx context.Context, req PromptRequest) bool {
			prompts.Add(1)
			return true
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	_, client := dialAgent(t, endpoint)
	if _, err := client.Sign(key.pub, []byte("data")); err == nil {
		t.Fatal("Sign succeeded while locked")
	}
	if got := prompts.Load(); got != 0 {
		t.Fatalf("prompted %d times while locked", got)
	}
}

func TestCancelPendingRejectsWaitingPromptAndKeepsServing(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	entered := make(chan struct{}, 1)
	var allow atomic.Bool
	var mu sync.Mutex
	srv := New(Options{
		Endpoint:      shortSocket(t),
		PromptTimeout: 10 * time.Second,
		State: func() State {
			return State{Unlocked: true, Mode: ModeAsk, Keys: []Identity{key.identity}}
		},
		Authorize: func(ctx context.Context, req PromptRequest) bool {
			if allow.Load() {
				return true
			}
			mu.Lock()
			select {
			case entered <- struct{}{}:
			default:
			}
			mu.Unlock()
			<-ctx.Done()
			return false
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	conn, err := net.Dial("unix", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	done := make(chan error, 1)
	go func() {
		_, err := agent.NewClient(conn).Sign(key.pub, []byte("blocked"))
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("prompt was not opened")
	}
	srv.CancelPending()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Sign succeeded after CancelPending")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("CancelPending did not reject the waiting request")
	}

	allow.Store(true)
	_, client := dialAgent(t, endpoint)
	if _, err := client.Sign(key.pub, []byte("after")); err != nil {
		t.Fatalf("Sign after CancelPending: %v", err)
	}
}

func TestConcurrentSignRequests(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	gate := make(chan struct{})
	srv := New(Options{
		Endpoint:      shortSocket(t),
		PromptTimeout: 5 * time.Second,
		State: func() State {
			return State{Unlocked: true, Mode: ModeAsk, Keys: []Identity{key.identity}}
		},
		Authorize: func(ctx context.Context, req PromptRequest) bool {
			n := inFlight.Add(1)
			for {
				old := maxInFlight.Load()
				if n <= old || maxInFlight.CompareAndSwap(old, n) {
					break
				}
			}
			select {
			case <-gate:
			case <-ctx.Done():
				inFlight.Add(-1)
				return false
			}
			inFlight.Add(-1)
			return true
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	const n = 4
	errs := make(chan error, n)
	for i := range n {
		go func(i int) {
			conn, err := net.Dial("unix", endpoint)
			if err != nil {
				errs <- err
				return
			}
			defer conn.Close()
			client := agent.NewClient(conn)
			data := []byte(fmt.Sprintf("concurrent request %d", i))
			sig, err := client.Sign(key.pub, data)
			if err == nil {
				err = key.pub.Verify(data, sig)
			}
			errs <- err
		}(i)
	}
	deadline := time.Now().Add(3 * time.Second)
	for maxInFlight.Load() < n && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	close(gate)
	if got := maxInFlight.Load(); got < 2 {
		t.Fatalf("concurrent prompts never overlapped: max %d", got)
	}
	for range n {
		if err := <-errs; err != nil {
			t.Errorf("concurrent Sign: %v", err)
		}
	}
}

func TestRSAFlagsSelectSHA2Algorithm(t *testing.T) {
	key := newRSAKey(t, "RSA key")
	srv := New(Options{
		Endpoint: shortSocket(t),
		State: func() State {
			return State{Unlocked: true, Mode: ModeVaultLock, Keys: []Identity{key.identity}}
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	_, client := dialAgent(t, endpoint)
	data := []byte("rsa-sign-data")

	sig256, err := client.SignWithFlags(key.pub, data, agent.SignatureFlags(flagRSASHA256))
	if err != nil {
		t.Fatalf("Sign SHA-256: %v", err)
	}
	if sig256.Format != ssh.KeyAlgoRSASHA256 {
		t.Fatalf("SHA-256 format = %q", sig256.Format)
	}
	if err := key.pub.Verify(data, sig256); err != nil {
		t.Fatalf("SHA-256 signature invalid: %v", err)
	}
	sig512, err := client.SignWithFlags(key.pub, data, agent.SignatureFlags(flagRSASHA512))
	if err != nil {
		t.Fatalf("Sign SHA-512: %v", err)
	}
	if sig512.Format != ssh.KeyAlgoRSASHA512 {
		t.Fatalf("SHA-512 format = %q", sig512.Format)
	}
	if err := key.pub.Verify(data, sig512); err != nil {
		t.Fatalf("SHA-512 signature invalid: %v", err)
	}
}

func TestAgentIsReadOnly(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	other := newEd25519Key(t, "Other")
	srv := New(Options{
		Endpoint: shortSocket(t),
		State: func() State {
			return State{Unlocked: true, Mode: ModeVaultLock, Keys: []Identity{key.identity}}
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	conn, err := net.Dial("unix", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	requests := [][]byte{
		{17, 0, 0, 0, 1, 'x'}, // SSH_AGENTC_ADD_IDENTITY
		{19, 0, 0, 0, 1, 'x'}, // SSH_AGENTC_REMOVE_IDENTITY
		{18, 0, 0, 0, 1, 'x'}, // SSH_AGENTC_ADD_SMARTCARD_KEY
		{20, 0, 0, 0, 1, 'x'}, // SSH_AGENTC_REMOVE_SMARTCARD_KEY
		{22},                  // SSH_AGENTC_REMOVE_ALL_IDENTITIES
		{23, 0, 0, 0, 0},      // SSH_AGENTC_LOCK
		{25, 0, 0, 0, 0},      // SSH_AGENTC_UNLOCK
		append([]byte{27}, ssh.Marshal(struct{ Name string }{"session-bind@openssh.com"})...),
	}
	for _, req := range requests {
		if err := writeFrame(conn, req); err != nil {
			t.Fatal(err)
		}
		resp, err := readFrame(conn, defaultMaxRequestBytes)
		if err != nil {
			t.Fatalf("read reply for %v: %v", req[0], err)
		}
		if len(resp) != 1 || resp[0] != msgFailure {
			t.Fatalf("type %d reply = %v, want failure", req[0], resp)
		}
	}

	// Signing with a key that is not in the vault is refused.
	if err := writeFrame(conn, append([]byte{msgSignRequest}, ssh.Marshal(signRequest{KeyBlob: other.blob, Data: []byte("x")})...)); err != nil {
		t.Fatal(err)
	}
	resp, err := readFrame(conn, defaultMaxRequestBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp) != 1 || resp[0] != msgFailure {
		t.Fatalf("unknown key reply = %v, want failure", resp)
	}

	// The connection still lists the one vault key after the refusals.
	if err := writeFrame(conn, []byte{msgRequestIdentities}); err != nil {
		t.Fatal(err)
	}
	resp, err = readFrame(conn, defaultMaxRequestBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp) == 0 || resp[0] != msgIdentitiesAnswer {
		t.Fatalf("list reply = %v", resp)
	}
}

func TestMalformedRequestsAreRefused(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	srv := New(Options{
		Endpoint: shortSocket(t),
		State: func() State {
			return State{Unlocked: true, Mode: ModeVaultLock, Keys: []Identity{key.identity}}
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	conn, err := net.Dial("unix", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	// Truncated sign request is refused and the connection stays usable.
	if err := writeFrame(conn, []byte{msgSignRequest, 0, 1}); err != nil {
		t.Fatal(err)
	}
	resp, err := readFrame(conn, defaultMaxRequestBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp) != 1 || resp[0] != msgFailure {
		t.Fatalf("truncated sign reply = %v", resp)
	}
	if err := writeFrame(conn, []byte{msgRequestIdentities}); err != nil {
		t.Fatal(err)
	}
	if _, err := readFrame(conn, defaultMaxRequestBytes); err != nil {
		t.Fatalf("connection unusable after malformed request: %v", err)
	}

	// A valid sign request with trailing garbage bytes is refused.
	trailing := ssh.Marshal(signRequest{KeyBlob: key.blob, Data: []byte("trailing")})
	trailing = append(trailing, 0x00)
	if err := writeFrame(conn, append([]byte{msgSignRequest}, trailing...)); err != nil {
		t.Fatal(err)
	}
	resp, err = readFrame(conn, defaultMaxRequestBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp) != 1 || resp[0] != msgFailure {
		t.Fatalf("trailing-garbage sign reply = %v, want failure", resp)
	}

	// An oversized length closes the connection rather than allocating.
	conn2, err := net.Dial("unix", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	if _, err := conn2.Write([]byte{0xff, 0xff, 0xff, 0xff}); err != nil {
		t.Fatal(err)
	}
	_ = conn2.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := readFrame(conn2, defaultMaxRequestBytes); err == nil {
		t.Fatal("oversized frame was accepted")
	}
}

func TestListSkipsUnreadableDuplicateAndEncryptedKeys(t *testing.T) {
	good := newEd25519Key(t, "Good")
	dup := good
	dup.identity.ID = "duplicate"
	bad := Identity{ID: "bad", Name: "Bad", PrivateKey: "not a private key"}
	_, encPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKeyWithPassphrase(encPriv, "enc", []byte("passphrase"))
	if err != nil {
		t.Fatal(err)
	}
	encrypted := Identity{ID: "enc", Name: "Encrypted", PrivateKey: string(pem.EncodeToMemory(block))}

	srv := New(Options{
		Endpoint: shortSocket(t),
		State: func() State {
			return State{Unlocked: true, Mode: ModeVaultLock, Keys: []Identity{bad, encrypted, good.identity, dup.identity}}
		},
		Logf: func(string, ...any) {},
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	_, client := dialAgent(t, endpoint)
	keys, err := client.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0].Comment != "Good" {
		t.Fatalf("List = %+v, want only the good key once", keys)
	}
}

func TestLogsNeverContainSecrets(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	var mu sync.Mutex
	var logs strings.Builder
	logf := func(format string, args ...any) {
		mu.Lock()
		fmt.Fprintf(&logs, format+"\n", args...)
		mu.Unlock()
	}
	bad := Identity{ID: "bad", Name: "Bad", PrivateKey: "top-secret-private-material"}
	srv := New(Options{
		Endpoint: shortSocket(t),
		State: func() State {
			return State{Unlocked: true, Mode: ModeAsk, Keys: []Identity{bad, key.identity}}
		},
		Authorize: func(ctx context.Context, req PromptRequest) bool { return true },
		Logf:      logf,
	})
	endpoint, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	_, client := dialAgent(t, endpoint)
	if _, err := client.List(); err != nil {
		t.Fatal(err)
	}
	secretData := []byte("very sensitive signing data")
	sig, err := client.Sign(key.pub, secretData)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	out := logs.String()
	mu.Unlock()
	for _, secret := range []string{"PRIVATE KEY", key.identity.PrivateKey, "top-secret-private-material", string(secretData), string(sig.Blob)} {
		if secret != "" && strings.Contains(out, secret) {
			t.Fatalf("log output leaked secret %q: %s", secret, out)
		}
	}
}

func TestConcurrentStartStopIsSerialized(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	endpoint := shortSocket(t)
	srv := New(Options{
		Endpoint: endpoint,
		State: func() State {
			return State{Unlocked: true, Mode: ModeVaultLock, Keys: []Identity{key.identity}}
		},
		Logf: func(string, ...any) {},
	})
	const workers = 6
	errs := make(chan error, workers)
	for range workers {
		go func() {
			for range 5 {
				if _, err := srv.Start(); err != nil {
					errs <- err
					return
				}
				if err := srv.Stop(); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	for range workers {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent Start/Stop: %v", err)
		}
	}
	if srv.Endpoint() != "" {
		t.Fatalf("Endpoint after all stops = %q", srv.Endpoint())
	}
	if _, err := os.Lstat(endpoint); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("endpoint left behind: %v", err)
	}
}

func TestServerRestartRecreatesEndpoint(t *testing.T) {
	key := newEd25519Key(t, "Work key")
	endpoint := shortSocket(t)
	srv := New(Options{
		Endpoint: endpoint,
		State: func() State {
			return State{Unlocked: true, Mode: ModeVaultLock, Keys: []Identity{key.identity}}
		},
		Logf: func(string, ...any) {},
	})
	if _, err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	if err := srv.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(endpoint); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("endpoint left behind after stop: %v", err)
	}
	if _, err := srv.Start(); err != nil {
		t.Fatalf("restart: %v", err)
	}
	defer srv.Stop()
	_, client := dialAgent(t, endpoint)
	keys, err := client.List()
	if err != nil {
		t.Fatalf("List after restart: %v", err)
	}
	if len(keys) != 1 {
		t.Fatalf("List after restart = %d keys", len(keys))
	}
}

func TestStartRejectsLiveEndpoint(t *testing.T) {
	endpoint := shortSocket(t)
	mk := func() *Server {
		return New(Options{
			Endpoint: endpoint,
			State:    func() State { return State{} },
			Logf:     func(string, ...any) {},
		})
	}
	one := mk()
	if _, err := one.Start(); err != nil {
		t.Fatal(err)
	}
	defer one.Stop()
	two := mk()
	if _, err := two.Start(); err == nil {
		two.Stop()
		t.Fatal("second server started on a live endpoint")
	}
}

//go:build !windows

package sshagent

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shortDir makes a directory with a short path so the Unix socket fits in
// sun_path even when the test runner's TMPDIR is long.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "vss")
	if err != nil {
		dir, err = os.MkdirTemp("", "vss")
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestDefaultEndpointPermissionsAndCleanup(t *testing.T) {
	runtimeDir := shortDir(t)
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	endpoint, err := DefaultEndpoint()
	if err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(runtimeDir, "vanguard")
	if endpoint != filepath.Join(wantDir, "ssh-agent.sock") {
		t.Fatalf("DefaultEndpoint = %q, want inside %q", endpoint, wantDir)
	}
	srv := New(Options{
		State: func() State { return State{} },
		Logf:  func(string, ...any) {},
	})
	got, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	if got != endpoint || srv.Endpoint() != endpoint {
		t.Fatalf("Start endpoint = %q / %q, want %q", got, srv.Endpoint(), endpoint)
	}

	dirInfo, err := os.Lstat(wantDir)
	if err != nil {
		t.Fatal(err)
	}
	if !dirInfo.IsDir() || dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("agent dir mode = %v, want directory 0700", dirInfo.Mode())
	}
	sockInfo, err := os.Lstat(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if sockInfo.Mode()&os.ModeSocket == 0 {
		t.Fatalf("endpoint mode = %v, want socket", sockInfo.Mode())
	}
	if sockInfo.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %04o, want 0600", sockInfo.Mode().Perm())
	}

	if err := srv.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(endpoint); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket still exists after Stop: %v", err)
	}
	if _, err := os.Lstat(wantDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("managed dir still exists after Stop: %v", err)
	}
	if srv.Endpoint() != "" {
		t.Fatalf("Endpoint after Stop = %q", srv.Endpoint())
	}
	// Stop is idempotent.
	if err := srv.Stop(); err != nil {
		t.Fatal(err)
	}
}

func TestExplicitEndpointIsRestrictedAndStaleSocketReplaced(t *testing.T) {
	dir := shortDir(t)
	endpoint := filepath.Join(dir, "agent.sock")

	// Leave a stale socket file behind as a crashed agent would.
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: endpoint, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(endpoint); err != nil {
		t.Fatalf("stale socket not created: %v", err)
	}

	srv := New(Options{
		Endpoint: endpoint,
		State:    func() State { return State{} },
		Logf:     func(string, ...any) {},
	})
	if _, err := srv.Start(); err != nil {
		t.Fatalf("Start over stale socket: %v", err)
	}
	defer srv.Stop()
	info, err := os.Lstat(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %04o, want 0600", info.Mode().Perm())
	}
	// An explicit endpoint's directory is not removed by Stop.
	if err := srv.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); err != nil {
		t.Fatalf("explicit endpoint directory was removed: %v", err)
	}
}

func TestEndpointRejectsNonSocketFile(t *testing.T) {
	dir := shortDir(t)
	endpoint := filepath.Join(dir, "agent.sock")
	if err := os.WriteFile(endpoint, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := New(Options{
		Endpoint: endpoint,
		State:    func() State { return State{} },
		Logf:     func(string, ...any) {},
	})
	if _, err := srv.Start(); err == nil {
		srv.Stop()
		t.Fatal("Start replaced a regular file")
	}
	if b, err := os.ReadFile(endpoint); err != nil || string(b) != "keep me" {
		t.Fatalf("regular file was changed: %q, %v", b, err)
	}
}

func TestDefaultEndpointFallbackUsesUIDAndTempDir(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	endpoint, err := DefaultEndpoint()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(endpoint, "vanguard-ssh-agent-") {
		t.Fatalf("fallback endpoint %q does not look per-user", endpoint)
	}
	if !filepath.IsAbs(endpoint) {
		t.Fatalf("fallback endpoint %q is not absolute", endpoint)
	}
}

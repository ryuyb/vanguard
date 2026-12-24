//go:build !windows

package sshagent

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// DefaultEndpoint returns the Unix socket path the agent listens on. It
// lives in a per-user directory so no other local user can reach it:
// $XDG_RUNTIME_DIR/vanguard/ssh-agent.sock when the runtime directory is set,
// otherwise a 0700 directory under the user's temporary directory.
func DefaultEndpoint() (string, error) {
	return filepath.Join(defaultDir(), "ssh-agent.sock"), nil
}

// maxSocketPath leaves room under the 104-byte sun_path limit macOS uses.
const maxSocketPath = 100

// defaultDir is the directory created and removed with the endpoint. Both
// candidates keep the socket inside the sun_path limit; a long TMPDIR falls
// back to /tmp so the endpoint still fits.
func defaultDir() string {
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		dir := filepath.Join(xdg, "vanguard")
		if len(filepath.Join(dir, "ssh-agent.sock")) <= maxSocketPath {
			return dir
		}
	}
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("vanguard-ssh-agent-%d", os.Getuid()))
	if len(filepath.Join(dir, "ssh-agent.sock")) <= maxSocketPath {
		return dir
	}
	return filepath.Join("/tmp", fmt.Sprintf("vanguard-ssh-agent-%d", os.Getuid()))
}

// listen creates the Unix socket at endpoint with 0600 permissions. It
// returns the directory to remove on Stop when the endpoint lives in the
// agent's own managed directory.
func listen(endpoint string) (net.Listener, string, error) {
	path := filepath.Clean(endpoint)
	if path == "" || path == "." {
		return nil, "", errors.New("ssh agent: empty endpoint")
	}
	dir := filepath.Dir(path)
	managed := filepath.Clean(dir) == filepath.Clean(defaultDir())
	createdDir := false
	if managed {
		if err := ensurePrivateDir(dir); err != nil {
			return nil, "", err
		}
		createdDir = true
	} else {
		st, err := os.Stat(dir)
		if err != nil {
			return nil, "", fmt.Errorf("ssh agent: endpoint directory: %w", err)
		}
		if !st.IsDir() {
			return nil, "", fmt.Errorf("ssh agent: endpoint directory %q is not a directory", dir)
		}
	}

	// Remove a stale socket left by a crash, but never follow a symlink or
	// remove something that is not a socket owned by this user. A socket
	// that still accepts connections belongs to another running instance.
	if st, err := os.Lstat(path); err == nil {
		if st.Mode()&os.ModeSocket == 0 {
			if createdDir {
				removeManagedDir(dir)
			}
			return nil, "", fmt.Errorf("ssh agent: endpoint %q exists and is not a socket", path)
		}
		if !ownedByCurrentUser(st) {
			if createdDir {
				removeManagedDir(dir)
			}
			return nil, "", fmt.Errorf("ssh agent: endpoint %q is owned by another user", path)
		}
		if conn, derr := net.DialTimeout("unix", path, 150*time.Millisecond); derr == nil {
			_ = conn.Close()
			if createdDir {
				removeManagedDir(dir)
			}
			return nil, "", fmt.Errorf("ssh agent: endpoint %q is already in use", path)
		}
		_ = os.Remove(path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		if createdDir {
			removeManagedDir(dir)
		}
		return nil, "", fmt.Errorf("ssh agent: endpoint: %w", err)
	}

	ln, err := net.Listen("unix", path)
	if err != nil {
		if createdDir {
			removeManagedDir(dir)
		}
		return nil, "", fmt.Errorf("ssh agent: listen: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		if createdDir {
			removeManagedDir(dir)
		}
		return nil, "", fmt.Errorf("ssh agent: socket permissions: %w", err)
	}
	if st, err := os.Lstat(path); err != nil || st.Mode()&os.ModeSocket == 0 || !ownedByCurrentUser(st) {
		_ = ln.Close()
		if createdDir {
			removeManagedDir(dir)
		}
		return nil, "", errors.New("ssh agent: socket failed its ownership check")
	}
	if createdDir {
		return ln, dir, nil
	}
	return ln, "", nil
}

func ensurePrivateDir(dir string) error {
	if st, err := os.Lstat(dir); err == nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
			return fmt.Errorf("ssh agent: %q is not a directory", dir)
		}
		if !ownedByCurrentUser(st) {
			return fmt.Errorf("ssh agent: directory %q is owned by another user", dir)
		}
		if st.Mode().Perm() != 0o700 {
			//nolint:gosec // G302: a 0700 directory is required so only the current user can create/reach the socket.
			if err := os.Chmod(dir, 0o700); err != nil {
				return fmt.Errorf("ssh agent: protecting directory: %w", err)
			}
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("ssh agent: endpoint directory: %w", err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fmt.Errorf("ssh agent: creating endpoint directory: %w", err)
	}
	//nolint:gosec // G302: a 0700 directory is required so only the current user can create/reach the socket.
	_ = os.Chmod(dir, 0o700)
	return nil
}

func ownedByCurrentUser(st os.FileInfo) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(sys.Uid) == os.Getuid()
}

func removeManagedDir(dir string) {
	if dir == "" {
		return
	}
	// Only removes an empty directory; if something else uses it, it stays.
	_ = os.Remove(dir)
}

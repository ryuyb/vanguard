//go:build windows

package sshagent

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DefaultEndpoint returns the current user's named pipe endpoint. Windows
// OpenSSH clients accept a named pipe in SSH_AUTH_SOCK (Win32-OpenSSH 8.9+
// and recent PowerShell releases), so the agent replaces the system agent
// without a TCP port. The pipe's security descriptor allows only the current
// user and SYSTEM.
func DefaultEndpoint() (string, error) {
	sid, err := currentUserSID()
	if err != nil {
		return "", err
	}
	return `\\.\pipe\vanguard-ssh-agent-` + sid, nil
}

// currentUserSID returns the SID the pipe name and security descriptor are
// bound to. It fails closed when the token has no user SID rather than
// falling back to a predictable name or a broad ACL.
func currentUserSID() (string, error) {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", fmt.Errorf("ssh agent: current user SID: %w", err)
	}
	if tu == nil || tu.User.Sid == nil {
		return "", errors.New("ssh agent: current user SID is unavailable")
	}
	sid := tu.User.Sid.String()
	if sid == "" {
		return "", errors.New("ssh agent: current user SID is empty")
	}
	return sid, nil
}

func listen(endpoint string) (net.Listener, string, error) {
	if !strings.HasPrefix(strings.ToLower(endpoint), `\\.\pipe\`) {
		return nil, "", fmt.Errorf("ssh agent: Windows endpoint %q must be a named pipe", endpoint)
	}
	user, err := currentUserSID()
	if err != nil {
		return nil, "", err
	}
	sddl := "D:P(A;;GA;;;SY)(A;;GA;;;" + user + ")"
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, "", fmt.Errorf("ssh agent: pipe security descriptor: %w", err)
	}
	l := &pipeListener{
		name: endpoint,
		sa: windows.SecurityAttributes{
			Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
			SecurityDescriptor: sd,
		},
		conns:   make(chan net.Conn, 8),
		errs:    make(chan error, 1),
		done:    make(chan struct{}),
		handles: make(map[windows.Handle]struct{}),
	}
	h, err := createPipeInstance(endpoint, &l.sa, true)
	if err != nil {
		return nil, "", fmt.Errorf("ssh agent: create pipe: %w", err)
	}
	l.handles[h] = struct{}{}
	go l.acceptInstance(h)
	return l, "", nil
}

func removeManagedDir(string) {}

func createPipeInstance(name string, sa *windows.SecurityAttributes, first bool) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return windows.InvalidHandle, err
	}
	flags := uint32(windows.PIPE_ACCESS_DUPLEX)
	if first {
		flags |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	mode := uint32(windows.PIPE_TYPE_BYTE | windows.PIPE_READMODE_BYTE | windows.PIPE_WAIT)
	return windows.CreateNamedPipe(p, flags, mode, windows.PIPE_UNLIMITED_INSTANCES, 4096, 4096, 0, sa)
}

type pipeListener struct {
	name string
	sa   windows.SecurityAttributes

	conns chan net.Conn
	errs  chan error
	done  chan struct{}

	once    sync.Once
	mu      sync.Mutex
	closed  bool
	handles map[windows.Handle]struct{}
}

func (l *pipeListener) acceptInstance(h windows.Handle) {
	err := windows.ConnectNamedPipe(h, nil)
	if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		l.mu.Lock()
		delete(l.handles, h)
		closed := l.closed
		l.mu.Unlock()
		_ = windows.CloseHandle(h)
		if !closed {
			select {
			case l.errs <- err:
			default:
			}
		}
		return
	}

	// Keep one pipe instance listening before handing this one to the
	// client, so a second client can connect while the first is served.
	next, nextErr := createPipeInstance(l.name, &l.sa, false)

	l.mu.Lock()
	delete(l.handles, h)
	closed := l.closed
	if nextErr == nil && !closed {
		l.handles[next] = struct{}{}
	}
	l.mu.Unlock()
	if nextErr == nil && !closed {
		go l.acceptInstance(next)
	} else if nextErr == nil {
		_ = windows.CloseHandle(next)
	} else if !closed {
		select {
		case l.errs <- nextErr:
		default:
		}
	}

	conn := newPipeConn(h, l.name)
	select {
	case l.conns <- conn:
	case <-l.done:
		_ = conn.Close()
	}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	for {
		select {
		case conn := <-l.conns:
			select {
			case <-l.done:
				_ = conn.Close()
				return nil, net.ErrClosed
			default:
				return conn, nil
			}
		case err := <-l.errs:
			return nil, err
		case <-l.done:
			return nil, net.ErrClosed
		}
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() {
		l.mu.Lock()
		l.closed = true
		handles := make([]windows.Handle, 0, len(l.handles))
		for h := range l.handles {
			handles = append(handles, h)
		}
		l.handles = map[windows.Handle]struct{}{}
		l.mu.Unlock()
		close(l.done)
		for _, h := range handles {
			_ = windows.CloseHandle(h)
		}
	})
	return nil
}

func (l *pipeListener) Addr() net.Addr { return pipeAddr(l.name) }

type pipeConn struct {
	file *os.File
	name string
}

func newPipeConn(h windows.Handle, name string) *pipeConn {
	return &pipeConn{file: os.NewFile(uintptr(h), name), name: name}
}

func (c *pipeConn) Read(p []byte) (int, error)       { return c.file.Read(p) }
func (c *pipeConn) Write(p []byte) (int, error)      { return c.file.Write(p) }
func (c *pipeConn) Close() error                     { return c.file.Close() }
func (c *pipeConn) LocalAddr() net.Addr              { return pipeAddr(c.name) }
func (c *pipeConn) RemoteAddr() net.Addr             { return pipeAddr(c.name) }
func (c *pipeConn) SetDeadline(time.Time) error      { return nil }
func (c *pipeConn) SetReadDeadline(time.Time) error  { return nil }
func (c *pipeConn) SetWriteDeadline(time.Time) error { return nil }

type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }

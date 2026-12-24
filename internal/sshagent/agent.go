// Package sshagent serves a read-only OpenSSH agent endpoint backed by the
// vault's SSH key items. It only lists existing keys and signs with them;
// adding, removing, locking or unlocking agent keys is refused.
//
// The package has no UI: the caller supplies the current vault state and an
// authorization callback, so the protocol layer can be tested on its own and
// the app can show its own prompt.
package sshagent

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Mode is how sign requests are authorized.
type Mode string

const (
	// ModeAsk asks the user for every signature.
	ModeAsk Mode = "ask"
	// ModeVaultLock signs without a prompt while the vault is unlocked, and
	// refuses every request while it is locked.
	ModeVaultLock Mode = "vault"
)

// Agent protocol message types (PROTOCOL.agent).
const (
	msgRequestIdentities = 11
	msgIdentitiesAnswer  = 12
	msgSignRequest       = 13
	msgSignResponse      = 14
	msgFailure           = 5

	// SSH_AGENT_RSA_SHA2_256 and SSH_AGENT_RSA_SHA2_512 sign request flags.
	flagRSASHA256 = 2
	flagRSASHA512 = 4
)

const (
	defaultPromptTimeout   = 60 * time.Second
	defaultMaxRequestBytes = 1 << 20
	maxQueuedFrames        = 64
)

// Identity is one vault SSH key the agent may offer.
type Identity struct {
	// ID identifies the vault item (and account, when several are unlocked).
	ID string
	// Name is the item's name, shown in the key list and the prompt.
	Name string
	// Account is the account label when more than one account is open.
	Account string
	// PrivateKey is the item's SSH private key in OpenSSH or PEM format.
	// It is only held in memory and never logged.
	PrivateKey string
	// PublicKey and Fingerprint are the item's stored values; the agent
	// derives the key material and fingerprint from PrivateKey.
	PublicKey   string
	Fingerprint string
}

// State is a snapshot of the vault as the agent sees it. State must be safe
// to call from connection goroutines.
type State struct {
	Unlocked bool
	Mode     Mode
	// Keys are the SSH keys of unlocked accounts; it is empty while locked.
	Keys []Identity
}

// PromptRequest describes one sign request to the user. It carries no
// private key material and no raw data bytes: only a digest prefix of the
// data.
type PromptRequest struct {
	KeyName     string
	Account     string
	Fingerprint string
	Algorithm   string
	DataLen     int
	DataSHA256  string
}

// Options configures a Server.
type Options struct {
	// Endpoint overrides the platform endpoint (a Unix socket path, or a
	// Windows named pipe path). Empty uses DefaultEndpoint.
	Endpoint string
	// State returns the current vault state.
	State func() State
	// Authorize decides one ask-mode sign request. It returns true to sign.
	// ctx is cancelled on timeout, client disconnect, Stop and CancelPending.
	Authorize func(ctx context.Context, req PromptRequest) bool
	// PromptTimeout bounds how long an ask-mode request waits for a
	// decision. Zero uses 60 seconds.
	PromptTimeout time.Duration
	// MaxRequestBytes bounds one agent request frame. Zero uses 1 MiB.
	MaxRequestBytes int
	// Logf receives operational messages only; never key material, request
	// data or signatures.
	Logf func(format string, args ...any)
}

// Server is a read-only OpenSSH agent endpoint.
type Server struct {
	opts Options

	// lifeMu serializes Start and Stop so a concurrent restart cannot race
	// with a stop that is waiting for connections to finish.
	lifeMu sync.Mutex

	mu         sync.Mutex
	ln         net.Listener
	endpoint   string
	dir        string
	stopped    bool
	conns      map[net.Conn]struct{}
	acceptDone chan struct{}
	baseCtx    context.Context
	baseCancel context.CancelFunc
	wg         sync.WaitGroup

	pendingMu sync.Mutex
	pending   map[*pendingAuth]struct{}
}

type pendingAuth struct {
	cancel context.CancelFunc
}

// New builds a server. Call Start to create the endpoint.
func New(opts Options) *Server {
	if opts.PromptTimeout <= 0 {
		opts.PromptTimeout = defaultPromptTimeout
	}
	if opts.MaxRequestBytes <= 0 {
		opts.MaxRequestBytes = defaultMaxRequestBytes
	}
	if opts.Logf == nil {
		opts.Logf = func(format string, args ...any) { log.Printf(format, args...) }
	}
	return &Server{opts: opts}
}

func (s *Server) logf(format string, args ...any) {
	s.opts.Logf(format, args...)
}

// Start creates the endpoint and begins accepting clients. It returns the
// endpoint clients pass as SSH_AUTH_SOCK.
func (s *Server) Start() (string, error) {
	s.lifeMu.Lock()
	defer s.lifeMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln != nil {
		return s.endpoint, nil
	}
	endpoint := s.opts.Endpoint
	if endpoint == "" {
		ep, err := DefaultEndpoint()
		if err != nil {
			return "", err
		}
		endpoint = ep
	}
	ln, dir, err := listen(endpoint)
	if err != nil {
		return "", err
	}
	s.ln = ln
	s.endpoint = endpoint
	s.dir = dir
	s.stopped = false
	s.conns = make(map[net.Conn]struct{})
	s.pending = make(map[*pendingAuth]struct{})
	s.baseCtx, s.baseCancel = context.WithCancel(context.Background())
	s.acceptDone = make(chan struct{})
	go s.acceptLoop(ln)
	return endpoint, nil
}

// Endpoint returns the endpoint while the server is running, or "".
func (s *Server) Endpoint() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.endpoint
}

// Stop closes the endpoint, cancels pending prompts, and removes the
// endpoint file. It is safe to call more than once.
func (s *Server) Stop() error {
	s.lifeMu.Lock()
	defer s.lifeMu.Unlock()
	s.mu.Lock()
	if s.ln == nil {
		s.mu.Unlock()
		return nil
	}
	s.stopped = true
	s.baseCancel()
	ln := s.ln
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	acceptDone := s.acceptDone
	dir := s.dir
	s.mu.Unlock()

	s.cancelPending()
	err := ln.Close()
	for _, c := range conns {
		_ = c.Close()
	}
	<-acceptDone
	s.wg.Wait()

	s.mu.Lock()
	s.ln = nil
	s.endpoint = ""
	s.dir = ""
	s.mu.Unlock()
	removeManagedDir(dir)
	if err != nil && !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

// CancelPending cancels every authorization currently waiting for a user
// decision, so pending requests are refused immediately (for example when
// the vault locks). The listener keeps serving new requests.
func (s *Server) CancelPending() {
	s.cancelPending()
}

func (s *Server) cancelPending() {
	s.pendingMu.Lock()
	list := make([]*pendingAuth, 0, len(s.pending))
	for p := range s.pending {
		list = append(list, p)
	}
	s.pendingMu.Unlock()
	for _, p := range list {
		p.cancel()
	}
}

func (s *Server) acceptLoop(ln net.Listener) {
	defer close(s.acceptDone)
	for {
		conn, err := ln.Accept()
		if err != nil {
			s.mu.Lock()
			stopped := s.stopped
			s.mu.Unlock()
			if stopped || errors.Is(err, net.ErrClosed) {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			s.logf("ssh agent: accept: %v", err)
			return
		}
		s.mu.Lock()
		if s.stopped {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = struct{}{}
		s.wg.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.wg.Done()
			defer func() {
				s.mu.Lock()
				delete(s.conns, conn)
				s.mu.Unlock()
				_ = conn.Close()
			}()
			s.serveConn(conn)
		}()
	}
}

// connReader reads request frames on its own goroutine so a client that
// disconnects while a prompt is open is noticed at once, and pipelined
// requests are queued in order without blocking the read side.
type connReader struct {
	mu      sync.Mutex
	cond    *sync.Cond
	frames  [][]byte
	err     error
	done    chan struct{}
	overrun bool
}

func newConnReader(r io.Reader, maxBytes int) *connReader {
	cr := &connReader{done: make(chan struct{})}
	cr.cond = sync.NewCond(&cr.mu)
	go cr.run(r, maxBytes)
	return cr
}

func (cr *connReader) run(r io.Reader, maxBytes int) {
	for {
		payload, err := readFrame(r, maxBytes)
		cr.mu.Lock()
		if err != nil {
			cr.err = err
			cr.mu.Unlock()
			cr.cond.Broadcast()
			close(cr.done)
			return
		}
		if len(cr.frames) >= maxQueuedFrames {
			// A client pipelining more than this is not an OpenSSH client.
			cr.overrun = true
			cr.err = errors.New("too many queued requests")
			cr.mu.Unlock()
			cr.cond.Broadcast()
			close(cr.done)
			return
		}
		cr.frames = append(cr.frames, payload)
		cr.mu.Unlock()
		cr.cond.Broadcast()
	}
}

func (cr *connReader) next() ([]byte, error) {
	cr.mu.Lock()
	defer cr.mu.Unlock()
	for len(cr.frames) == 0 && cr.err == nil {
		cr.cond.Wait()
	}
	if len(cr.frames) > 0 {
		payload := cr.frames[0]
		cr.frames = cr.frames[1:]
		return payload, nil
	}
	return nil, cr.err
}

func readFrame(r io.Reader, maxBytes int) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || int(n) > maxBytes {
		return nil, fmt.Errorf("invalid agent frame length %d", n)
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func writeFrame(w io.Writer, payload []byte) error {
	var hdr [4]byte
	//nolint:gosec // G115: response frames are bounded by the request/response limits.
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func failure() []byte { return []byte{msgFailure} }

func (s *Server) serveConn(conn net.Conn) {
	cr := newConnReader(conn, s.opts.MaxRequestBytes)
	for {
		payload, err := cr.next()
		if err != nil {
			return
		}
		resp := s.handleRequest(cr.done, payload)
		if err := writeFrame(conn, resp); err != nil {
			return
		}
	}
}

func (s *Server) handleRequest(connClosed <-chan struct{}, payload []byte) []byte {
	if len(payload) == 0 {
		return failure()
	}
	switch payload[0] {
	case msgRequestIdentities:
		return s.identitiesAnswer()
	case msgSignRequest:
		return s.signRequest(connClosed, payload[1:])
	default:
		// Read-only agent: add/remove/lock/unlock/extension requests are
		// refused. OpenSSH clients fall back cleanly when session-bind or
		// other optional extensions are unsupported.
		return failure()
	}
}

func (s *Server) currentState() State {
	if s.opts.State == nil {
		return State{}
	}
	st := s.opts.State()
	if st.Mode != ModeVaultLock {
		st.Mode = ModeAsk
	}
	return st
}

func (s *Server) identitiesAnswer() []byte {
	st := s.currentState()
	if !st.Unlocked {
		return emptyIdentitiesAnswer()
	}
	seen := make(map[string]struct{}, len(st.Keys))
	type listed struct {
		blob    []byte
		comment string
	}
	var keys []listed
	for _, id := range st.Keys {
		pk, err := parseIdentity(id)
		if err != nil {
			s.logf("ssh agent: skipping an unreadable SSH key item")
			continue
		}
		blob := pk.pub.Marshal()
		if _, dup := seen[string(blob)]; dup {
			continue
		}
		seen[string(blob)] = struct{}{}
		comment := strings.TrimSpace(id.Name)
		if comment == "" {
			comment = ssh.FingerprintSHA256(pk.pub)
		}
		keys = append(keys, listed{blob: blob, comment: comment})
	}
	size := 5
	for _, k := range keys {
		size += 4 + len(k.blob) + 4 + len(k.comment)
	}
	out := make([]byte, 0, size)
	out = append(out, msgIdentitiesAnswer)
	//nolint:gosec // G115: the key count is bounded by the unlocked vault's item count.
	out = append(out, ssh.Marshal(struct{ NumKeys uint32 }{uint32(len(keys))})...)
	for _, k := range keys {
		out = append(out, ssh.Marshal(struct {
			Blob    []byte
			Comment string
		}{k.blob, k.comment})...)
	}
	return out
}

func emptyIdentitiesAnswer() []byte {
	out := make([]byte, 0, 5)
	out = append(out, msgIdentitiesAnswer)
	out = append(out, ssh.Marshal(struct{ NumKeys uint32 }{0})...)
	return out
}

type signRequest struct {
	KeyBlob []byte
	Data    []byte
	Flags   uint32
}

func (s *Server) signRequest(connClosed <-chan struct{}, body []byte) []byte {
	var req signRequest
	// ssh.Unmarshal rejects both short payloads and trailing bytes, so a
	// malformed sign request is refused before any key lookup or prompt.
	if err := ssh.Unmarshal(body, &req); err != nil {
		return failure()
	}
	st := s.currentState()
	if !st.Unlocked || len(req.KeyBlob) == 0 {
		return failure()
	}
	var match *Identity
	var pk *parsedKey
	for i := range st.Keys {
		candidate, err := parseIdentity(st.Keys[i])
		if err != nil {
			continue
		}
		if bytes.Equal(candidate.pub.Marshal(), req.KeyBlob) {
			id := st.Keys[i]
			match = &id
			pk = candidate
			break
		}
	}
	if match == nil || pk == nil {
		return failure()
	}

	alg := requestedAlgorithm(pk.pub.Type(), req.Flags)
	if st.Mode == ModeAsk {
		if s.opts.Authorize == nil {
			return failure()
		}
		digest := sha256.Sum256(req.Data)
		prompt := PromptRequest{
			KeyName:     strings.TrimSpace(match.Name),
			Account:     strings.TrimSpace(match.Account),
			Fingerprint: ssh.FingerprintSHA256(pk.pub),
			Algorithm:   alg,
			DataLen:     len(req.Data),
			DataSHA256:  hex.EncodeToString(digest[:8]),
		}
		if !s.authorize(connClosed, prompt) {
			return failure()
		}
	}
	// The vault may have locked while the prompt was open, or right before
	// signing in follow-vault-lock mode; refuse instead of signing with a
	// stale snapshot.
	if !s.stillUnlocked(*match, req.KeyBlob) {
		return failure()
	}

	sig, err := signWith(pk.signer, req.Data, alg)
	if err != nil {
		s.logf("ssh agent: signing failed: %v", err)
		return failure()
	}
	// Re-check after signing too: a lock that completed while the signature
	// was being computed must not release that signature to the client.
	if !s.stillUnlocked(*match, req.KeyBlob) {
		clear(sig.Blob)
		return failure()
	}
	sigBlob := ssh.Marshal(sig)
	out := make([]byte, 0, len(sigBlob)+5)
	out = append(out, msgSignResponse)
	out = append(out, ssh.Marshal(struct{ SigBlob []byte }{sigBlob})...)
	return out
}

// stillUnlocked reports whether want is still present in an unlocked vault
// snapshot.
func (s *Server) stillUnlocked(want Identity, blob []byte) bool {
	st := s.currentState()
	return st.Unlocked && hasIdentity(st.Keys, want, blob)
}

// authorize runs the user prompt with timeout, client-disconnect and server
// cancellation bound to one context.
func (s *Server) authorize(connClosed <-chan struct{}, prompt PromptRequest) bool {
	ctx, cancel := context.WithCancel(s.baseCtx)
	defer cancel()
	if s.opts.PromptTimeout > 0 {
		var timeoutCancel context.CancelFunc
		ctx, timeoutCancel = context.WithTimeout(ctx, s.opts.PromptTimeout)
		defer timeoutCancel()
	}
	p := &pendingAuth{cancel: cancel}
	s.pendingMu.Lock()
	s.pending[p] = struct{}{}
	s.pendingMu.Unlock()
	defer func() {
		s.pendingMu.Lock()
		delete(s.pending, p)
		s.pendingMu.Unlock()
	}()

	// Cancel the prompt when the client goes away mid-request.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-connClosed:
			cancel()
		case <-stop:
		case <-ctx.Done():
		}
	}()

	allowed := s.opts.Authorize(ctx, prompt)
	if ctx.Err() != nil {
		// A late "allow" after a timeout, disconnect or lock is still a
		// refusal: the request is no longer authorized.
		return false
	}
	return allowed
}

func hasIdentity(keys []Identity, want Identity, blob []byte) bool {
	for _, id := range keys {
		if id.ID != want.ID || id.PrivateKey != want.PrivateKey {
			continue
		}
		pk, err := parseIdentity(id)
		if err == nil && bytes.Equal(pk.pub.Marshal(), blob) {
			return true
		}
	}
	return false
}

// parsedKey holds a signer parsed for one request or listing; it is never
// cached, so private key material is only in memory for the request.
type parsedKey struct {
	signer ssh.Signer
	pub    ssh.PublicKey
}

func parseIdentity(id Identity) (*parsedKey, error) {
	raw := []byte(strings.TrimSpace(id.PrivateKey))
	defer clear(raw)
	if len(raw) == 0 {
		return nil, errors.New("empty private key")
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return nil, err
	}
	return &parsedKey{signer: signer, pub: signer.PublicKey()}, nil
}

// requestedAlgorithm names the signature algorithm the client asked for.
// OpenSSH clients set the RSA SHA-2 flags; other key types have one
// algorithm.
func requestedAlgorithm(keyType string, flags uint32) string {
	switch keyType {
	case ssh.KeyAlgoRSA:
		if flags&flagRSASHA512 != 0 {
			return ssh.KeyAlgoRSASHA512
		}
		if flags&flagRSASHA256 != 0 {
			return ssh.KeyAlgoRSASHA256
		}
		return ssh.KeyAlgoRSA
	case ssh.KeyAlgoED25519:
		return ssh.KeyAlgoED25519
	case ssh.KeyAlgoECDSA256:
		return ssh.KeyAlgoECDSA256
	case ssh.KeyAlgoECDSA384:
		return ssh.KeyAlgoECDSA384
	case ssh.KeyAlgoECDSA521:
		return ssh.KeyAlgoECDSA521
	default:
		return keyType
	}
}

func signWith(signer ssh.Signer, data []byte, alg string) (*ssh.Signature, error) {
	if alg != "" && alg != signer.PublicKey().Type() {
		if as, ok := signer.(ssh.AlgorithmSigner); ok {
			return as.SignWithAlgorithm(rand.Reader, data, alg)
		}
	}
	return signer.Sign(rand.Reader, data)
}

package bitwarden

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/vmihailenco/msgpack/v5"
)

// Vaultwarden pushes changes to open clients over a WebSocket on
// {notifications}/hub?access_token=<jwt>: SignalR's MessagePack protocol,
// with the initial handshake {"protocol":"messagepack","version":1}
// followed by records separated by 0x1e. Each record is a SignalR
// invocation:
//
//	[1, {}, null, "ReceiveMessage", [{"ContextId":..,"Type":<UpdateType>,"Payload":{...}}]]
//
// A Type names what changed (a cipher, a folder, a vault-wide sync, a
// logout), and the client answers by syncing the vault again.
//
// See src/api/notifications.rs of Vaultwarden.

// UpdateType values, as Vaultwarden's src/api/mod.rs numbers them.
const (
	updateSyncCipherUpdate                = 0
	UpdateSyncCipherCreate                = 1
	updateSyncLoginDelete                 = 2
	updateSyncFolderDelete                = 3
	updateSyncCiphers                     = 4
	updateSyncVault                       = 5
	updateSyncOrgKeys                     = 6
	updateSyncFolderCreate                = 7
	updateSyncFolderUpdate                = 8
	updateSyncSettings                    = 10
	UpdateLogOut                          = 11
	updateSyncSendCreate                  = 12
	updateSyncSendUpdate                  = 13
	updateSyncSendDelete                  = 14
	UpdateAuthRequest                     = 15
	UpdateAuthRequestResponse             = 16
	updateSyncOrgCollectionCreate         = 17
	updateSyncOrgStatusChanged            = 18
	updateSyncOrgCollectionSettingChanged = 19
)

const recordSeparator = 0x1e

// PushEvent is one change notification from the server: its type and the
// payload, whose IDs are enough to tell whether another device changed
// something.
type PushEvent struct {
	Type    int
	Payload map[string]any
}

// ID is the cipher or folder the event names, empty for a vault-wide one.
func (e PushEvent) ID() string {
	for _, key := range []string{"Id", "id"} {
		if v, ok := e.Payload[key]; ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}

// IsCipher and isFolder say what kind of change the event names.
func (e PushEvent) IsCipher() bool {
	switch e.Type {
	case UpdateSyncCipherCreate, updateSyncCipherUpdate, updateSyncLoginDelete:
		return true
	}
	return false
}

func (e PushEvent) isFolder() bool {
	switch e.Type {
	case updateSyncFolderCreate, updateSyncFolderUpdate, updateSyncFolderDelete:
		return true
	}
	return false
}

// IsSend reports whether the push event signals a Send create, update, or delete.
func (e PushEvent) IsSend() bool {
	switch e.Type {
	case updateSyncSendCreate, updateSyncSendUpdate, updateSyncSendDelete:
		return true
	}
	return false
}

// NeedsSync reports whether the event asks for the vault to be fetched
// again: any change to what the vault holds, organization keys, or a
// vault-wide sync.
func (e PushEvent) NeedsSync() bool {
	switch e.Type {
	case UpdateLogOut, updateSyncSettings, UpdateAuthRequest, UpdateAuthRequestResponse:
		return false
	}
	return true
}

// parseRecord decodes one SignalR MessagePack record: its bytes have a
// varint length prefix, then the msgpack array. A record that is not an
// invocation with a ReceiveMessage target returns nil, nil.
func parseRecord(data []byte) ([]PushEvent, error) {
	if len(data) == 0 {
		return nil, nil
	}
	data = trimVarint(data)
	if len(data) == 0 || data[0] != 0x92 && data[0] != 0x93 && data[0] != 0x94 && data[0] != 0x95 {
		return nil, nil
	}
	var parts []any
	dec := msgpack.NewDecoder(strings.NewReader(string(data)))
	dec.SetCustomStructTag("json")
	if err := dec.Decode(&parts); err != nil {
		return nil, err
	}
	if len(parts) < 5 {
		return nil, nil
	}
	if target, ok := parts[3].(string); !ok || target != "ReceiveMessage" {
		return nil, nil
	}
	args, ok := parts[4].([]any)
	if !ok {
		return nil, nil
	}
	var events []PushEvent
	for _, arg := range args {
		m, ok := arg.(map[string]any)
		if !ok {
			continue
		}
		ev := PushEvent{}
		if n, ok := m["Type"]; ok {
			ev.Type = int(asInt(n))
		}
		if p, ok := m["Payload"].(map[string]any); ok {
			ev.Payload = p
		} else {
			ev.Payload = map[string]any{}
		}
		events = append(events, ev)
	}
	return events, nil
}

// trimVarint drops the length prefix SignalR's BinaryMessageFormat puts
// before each record.
func trimVarint(data []byte) []byte {
	for i := 0; i < len(data) && i < 5; i++ {
		if data[i]&0x80 == 0 {
			return data[i+1:]
		}
	}
	return data
}

func asInt(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int8:
		return int64(n)
	case int16:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	case uint8:
		return int64(n)
	case uint16:
		return int64(n)
	case uint32:
		return int64(n)
	case uint64:
		//nolint:gosec // G115: SignalR message types and IDs are small positive integers
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

// The payload's RevisionDate is a msgpack timestamp ext (id -1). The
// decoder registers msgpack's time ext by default, so it decodes to a
// time.Time; this app only uses the event's type and ID and syncs for
// the content.

// Notifier keeps one account's WebSocket connected: it connects, sends the
// SignalR handshake, reads updates, and reconnects with backoff until it is
// stopped. Every update is handed to onEvent on its own goroutine.
type Notifier struct {
	// url builds the hub address from the access token: the token can be
	// refreshed while the notifier runs, so each dial asks again.
	url     func(token string) string
	token   func() string
	onEvent func(PushEvent)

	mu      sync.Mutex
	conn    *websocket.Conn
	stopCh  chan struct{}
	stopped bool

	// httpClient, when set, dials the hub through the API client's
	// transport (a private CA; proxy headers for the server's host).
	httpClient *http.Client

	// connected is the state the app shows: true while the socket is up.
	connected func(bool)
}

// notificationsURL builds the WebSocket address of the server's hub from
// the base notifications URL and the access token. http becomes ws and
// https becomes wss.
func notificationsURL(base, accessToken string) string {
	u := base
	switch {
	case strings.HasPrefix(u, "https://"):
		u = "wss://" + strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		u = "ws://" + strings.TrimPrefix(u, "http://")
	}
	u = strings.TrimRight(u, "/")
	return u + "/hub?access_token=" + accessToken
}

// StartNotifier connects and keeps the connection up until stop is called
// or the context ends. token returns the session's current access token,
// so a reconnect after a refresh uses the new one.
func StartNotifier(ctx context.Context, base string, token func() string, onEvent func(PushEvent), connected func(bool)) *Notifier {
	n := &Notifier{
		url:       func(t string) string { return notificationsURL(base, t) },
		token:     token,
		onEvent:   onEvent,
		connected: connected,
		stopCh:    make(chan struct{}),
	}
	go n.run(ctx)
	return n
}

// StartNotifierWithTransport is StartNotifier dialling through httpClient:
// the API client's, so the hub is reached through the same private CA and
// proxy headers as the API calls.
func StartNotifierWithTransport(ctx context.Context, base string, token func() string, httpClient *http.Client, onEvent func(PushEvent), connected func(bool)) *Notifier {
	n := &Notifier{
		url:        func(t string) string { return notificationsURL(base, t) },
		token:      token,
		onEvent:    onEvent,
		connected:  connected,
		stopCh:     make(chan struct{}),
		httpClient: httpClient,
	}
	go n.run(ctx)
	return n
}

// Stop closes the socket and stops reconnecting.
func (n *Notifier) Stop() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.stopped {
		return
	}
	n.stopped = true
	close(n.stopCh)
	if n.conn != nil {
		_ = n.conn.CloseNow()
	}
}

// run is the reconnect loop: dial, read, and when the connection drops wait
// and dial again, up to a cap.
func (n *Notifier) run(ctx context.Context) {
	wait := 2 * time.Second
	for {
		select {
		case <-n.stopCh:
			return
		case <-ctx.Done():
			return
		default:
		}
		connCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		opts := &websocket.DialOptions{
			HTTPHeader: http.Header{"Bitwarden-Client-Version": {clientVersion}},
			HTTPClient: n.httpClient,
		}
		conn, resp, err := websocket.Dial(connCtx, n.url(n.token()), opts)
		cancel()
		if err != nil {
			if resp != nil && resp.Body != nil {
				_ = resp.Body.Close()
			}
			n.mu.Lock()
			stopped := n.stopped
			n.mu.Unlock()
			if stopped {
				return
			}
			n.setState(false)
			n.sleep(wait)
			wait = min(wait*2, 30*time.Second)
			continue
		}
		wait = 2 * time.Second
		n.mu.Lock()
		if n.stopped {
			n.mu.Unlock()
			_ = conn.Close(websocket.StatusNormalClosure, "")
			return
		}
		n.conn = conn
		n.mu.Unlock()
		n.setState(true)

		// The SignalR handshake: one text message, then the server's
		// response record.
		handshake := `{"protocol":"messagepack","version":1}` + string(rune(recordSeparator))
		if err := conn.Write(ctx, websocket.MessageText, []byte(handshake)); err != nil {
			_ = conn.CloseNow()
			n.setState(false)
			continue
		}
		n.readLoop(ctx, conn)
		n.setState(false)
		_ = conn.CloseNow()
	}
}

// sleep waits for d or until the notifier stops.
func (n *Notifier) sleep(d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-n.stopCh:
	case <-t.C:
	}
}

// readLoop reads messages from the socket until it closes: a binary message
// is a SignalR record, and a ping frame (the server sends them every 15s to
// keep the connection alive) is answered by the websocket library itself.
func (n *Notifier) readLoop(ctx context.Context, conn *websocket.Conn) {
	conn.SetReadLimit(8 << 20)
	// The server expects the client to answer, or at least send something,
	// within 30 seconds; its own pings are answered by the library, and an
	// application-level ping {{PING}} keeps the "last received" clock fresh
	// as Vaultwarden counts any message including a pong.
	pingCtx, cancelPing := context.WithCancel(ctx)
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-pingCtx.Done():
				return
			case <-n.stopCh:
				return
			case <-t.C:
				// SignalR ping: an invocation of type 6 with no target.
				if err := conn.Write(pingCtx, websocket.MessageBinary, []byte{0x02, 0x91, 0x06}); err != nil {
					return
				}
			}
		}
	}()
	defer cancelPing()

	for {
		msgCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		typ, data, err := conn.Read(msgCtx)
		cancel()
		if err != nil {
			return
		}
		if typ != websocket.MessageBinary {
			continue
		}
		events, err := parseRecord(data)
		if err != nil || len(events) == 0 {
			continue
		}
		for _, ev := range events {
			if n.onEvent != nil {
				n.onEvent(ev)
			}
		}
	}
}

func (n *Notifier) setState(up bool) {
	if n.connected != nil {
		n.connected(up)
	}
}

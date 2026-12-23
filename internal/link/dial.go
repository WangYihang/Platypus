package link

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
)

// Subprotocol is the WebSocket Sec-WebSocket-Protocol header value
// both sides negotiate. Bumping this string means "incompatible
// wire format" — readers on the current code path refuse to speak
// to peers that didn't offer it, so old/new agents don't silently
// talk past each other. v3 runs a Noise handshake inside the
// WebSocket before yamux.
const Subprotocol = "ptps-link-v3"

// DialOptions configures a single Dial attempt.
//
// TLSConfig only governs the outer HTTPS hop, which may end at any
// proxy; it is not what authenticates the server. That is ServerKey:
// the server's Noise static key pinned at install. HTTPClient is an
// optional override for tests; production callers leave it nil and
// get a fresh client with TLSConfig applied to the transport.
type DialOptions struct {
	URL        string
	TLSConfig  *tls.Config
	HTTPClient *http.Client

	// ServerKey is the pinned server static public key. Required.
	ServerKey []byte
	// Host is the server hostname bound into the handshake. Empty
	// means the host of URL.
	Host string
	// Static is the agent's Noise static keypair, derived from its
	// Ed25519 identity key (StaticKeyFromEd25519).
	Static StaticKey
	// Cert is the agent's leaf certificate (DER), sent inside the
	// encrypted handshake.
	Cert []byte
	// OnWelcome, when set, receives the server's welcome (it carries
	// the server keys to pin) before Dial returns.
	OnWelcome func(*Welcome)
	// Relay, when set, returns Hello.Relay. It is called once the server is
	// reached, so that it can say by which way.
	Relay func() *HelloRelay
}

// connectTimeout bounds connecting to the server up to the WebSocket
// upgrade; the handshake after it has a limit of its own. A variable for
// the test only.
var connectTimeout = 20 * time.Second

// ErrPendingApproval signals the server accepted the agent's identity
// but the host is waiting for an admin to click Approve. Agent retry
// loops should keep going on a long backoff and surface a friendly
// status message instead of dumping the raw error.
var ErrPendingApproval = errors.New("link: agent awaiting admin approval")

// ErrApprovalRejected signals the administrator explicitly denied
// this host. The cert is dead from the server's perspective; the
// agent should exit rather than retry forever.
var ErrApprovalRejected = errors.New("link: agent enrollment rejected by administrator")

// Dial performs the agent-side link bring-up: WebSocket Upgrade to
// opts.URL (with the link subprotocol), the Noise XK handshake against
// the pinned server key, then a yamux client Session over the
// encrypted channel. On any step's failure the connection is closed
// before returning.
//
// The server's verdict arrives inside the encrypted channel:
// ErrPendingApproval, ErrApprovalRejected and ErrLinkDenied classify
// the refusals so the agent retry loop can decide between "wait
// quietly" and "exit loudly".
//
// Each Dial reports its result and the resulting link state to the
// observer installed with SetClientObserver; closing the returned
// Session reports StateDisconnected.
func Dial(ctx context.Context, opts DialOptions) (*Session, error) {
	notifyState(StateConnecting)
	sess, err := dial(ctx, opts)
	notifyAttempt(err)
	if err != nil {
		notifyState(StateDisconnected)
		return nil, err
	}
	sess.client = true
	notifyState(StateConnected)
	return sess, nil
}

func dial(ctx context.Context, opts DialOptions) (*Session, error) {
	if opts.URL == "" {
		return nil, errors.New("link: Dial: URL required")
	}
	host := opts.Host
	if host == "" {
		u, err := url.Parse(opts.URL)
		if err != nil {
			return nil, fmt.Errorf("link: Dial: parse URL: %w", err)
		}
		host = u.Host
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{
			Transport: &http.Transport{
				Proxy:           http.ProxyFromEnvironment,
				TLSClientConfig: opts.TLSConfig,
			},
		}
	}

	// A server that was replaced can leave an address that answers
	// nothing. The system gives up on it only after minutes, and on one
	// that connects and then stays silent never. The limit ends with Dial.
	upgradeCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	c, _, err := websocket.Dial(upgradeCtx, opts.URL, &websocket.DialOptions{
		HTTPClient:   httpClient,
		Subprotocols: []string{Subprotocol},
	})
	if err != nil {
		return nil, fmt.Errorf("link: Dial %s: %w", opts.URL, err)
	}
	// websocket.NetConn owns the websocket from this point — closing
	// the returned net.Conn cleanly closes the WS. The background
	// context is intentional: yamux will drive its own deadlines on
	// top of this connection.
	nc := websocket.NetConn(context.Background(), c, websocket.MessageBinary)

	hello := Hello{Cert: opts.Cert}
	if opts.Relay != nil {
		hello.Relay = opts.Relay()
	}
	sc, welcome, err := ClientHandshake(nc, ClientHandshakeConfig{
		ServerKey: opts.ServerKey,
		Host:      host,
		Static:    opts.Static,
		Hello:     hello,
	})
	if err != nil {
		return nil, err
	}
	if opts.OnWelcome != nil {
		opts.OnWelcome(welcome)
	}

	sess, err := NewClientSession(sc)
	if err != nil {
		_ = sc.Close()
		return nil, err
	}
	return sess, nil
}

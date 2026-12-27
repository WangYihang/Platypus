package link

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/flynn/noise"
)

// HandshakeTimeout bounds the whole link handshake (three Noise
// messages plus the welcome) on both sides, so a peer that opens the
// WebSocket and goes quiet cannot pin a goroutine.
const HandshakeTimeout = 20 * time.Second

// Hello is the agent's handshake payload, sent encrypted in the third
// XK message. JSON so fields can be added without a wire bump.
type Hello struct {
	// Cert is the agent's project-CA-issued leaf certificate (DER).
	// Its Ed25519 key must map to the Noise static key the agent
	// authenticated with.
	Cert []byte `json:"cert"`
	// Budget says that this side limits what it has under way on the whole
	// link (budgetStream), so that the other may offer each stream a larger
	// window. ClientHandshake sets it. If either side does not have it, both
	// send as before.
	Budget bool `json:"budget,omitempty"`
	// Relay is set by an agent that takes STREAM_TYPE_RELAY_HOSTS.
	Relay *HelloRelay `json:"relay,omitempty"`
	// Addresses is set by an agent that takes STREAM_TYPE_SERVER_ADDRESSES.
	Addresses bool `json:"addresses,omitempty"`
}

// HelloRelay is what an agent says about how it reaches the server (#595).
type HelloRelay struct {
	// Addrs is where it carries others, or would: host:port.
	Addrs []string `json:"addrs,omitempty"`
	// Next is the agent id of the host this link goes through, proven by its
	// certificate; "" if it goes to the server directly.
	Next string `json:"next,omitempty"`
	// Refuses: it was started so that it carries nobody.
	Refuses bool `json:"refuses,omitempty"`
	// Why its last link ended, one of the Left constants.
	Why string `json:"why,omitempty"`
	// QuietMS is for how long the server has not been heard, since that link.
	// A duration, as the clocks may differ.
	QuietMS int64 `json:"quiet_ms,omitempty"`
	// Better is set if that link worked, but there was a better way.
	Better *Better `json:"better,omitempty"`
}

// Better is what an agent measured of the way it left and of the new one, by
// which it chose. RTTs are from the agent to the server and back.
type Better struct {
	WasRTTMS int64 `json:"was_rtt_ms"`
	RTTMS    int64 `json:"rtt_ms"`
	// How many connections the busiest host on the way carried, 0 without one.
	WasLoad int64 `json:"was_load"`
	Load    int64 `json:"load"`
}

// Lefts are the words for HelloRelay.Why.
var Lefts = []string{LeftStarted, LeftEnded, LeftSilent, LeftFaster, LeftSlow, LeftShorter, LeftLighter, LeftFollow, LeftDirect}

// Why an agent makes a new link.
const (
	LeftStarted = "started" // the agent has just started
	LeftEnded   = "ended"   // the old link ended
	LeftSilent  = "silent"  // the server did not answer on it
	// The old link worked, but there was a better way.
	LeftFaster  = "faster"
	LeftSlow    = "slow" // the old one had become slow
	LeftShorter = "shorter"
	LeftLighter = "lighter" // carries fewer others
	LeftFollow  = "follow"  // the next host had changed its way
	LeftDirect  = "direct"  // no other host is needed any more
)

// Welcome statuses.
const (
	WelcomeOK       = "ok"
	WelcomePending  = "pending"  // enrolled, waiting for admin approval
	WelcomeRejected = "rejected" // administrator rejected this host
	WelcomeDenied   = "denied"   // certificate refused (revoked, wrong project, ...)
	WelcomeError    = "error"    // server-side failure; retry later
)

// Welcome is the server's first transport message after the
// handshake: the verdict on the agent's identity, plus the server
// static keys the agent should pin from now on (primary first). It
// travels inside the encrypted channel, so a proxy can neither forge
// a rejection nor slip the agent a key.
type Welcome struct {
	Status     string   `json:"status"`
	Message    string   `json:"message,omitempty"`
	ServerKeys []string `json:"server_keys,omitempty"`
	// Budget is like Hello.Budget. Respond sets it.
	Budget bool `json:"budget,omitempty"`
}

// ErrLinkDenied is returned to the agent when the server refused its
// certificate. The wrapped message says why.
var ErrLinkDenied = errors.New("link: server refused agent certificate")

// ClientHandshakeConfig is the agent side of the link handshake.
type ClientHandshakeConfig struct {
	// ServerKey is the pinned server static public key.
	ServerKey []byte
	// Host is the server hostname the agent dialled; bound into the
	// prologue.
	Host string
	// Static is the agent's Noise static keypair (see
	// StaticKeyFromEd25519).
	Static StaticKey
	// Hello is sent in the final handshake message.
	Hello Hello
}

// ClientHandshake runs the initiator side of Noise XK over conn,
// reads the server's Welcome, and returns the encrypted connection.
// A non-OK welcome maps to ErrPendingApproval, ErrApprovalRejected or
// ErrLinkDenied; conn is closed on every error.
func ClientHandshake(conn net.Conn, cfg ClientHandshakeConfig) (net.Conn, *Welcome, error) {
	_ = conn.SetDeadline(time.Now().Add(HandshakeTimeout))
	sc, welcome, err := clientHandshake(conn, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return sc, welcome, nil
}

func clientHandshake(conn net.Conn, cfg ClientHandshakeConfig) (net.Conn, *Welcome, error) {
	pre, err := newPreamble(cfg.ServerKey, cfg.Host)
	if err != nil {
		return nil, nil, err
	}
	cfg.Hello.Budget = true
	hello, err := json.Marshal(cfg.Hello)
	if err != nil {
		return nil, nil, fmt.Errorf("link: marshal hello: %w", err)
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   cipherSuite,
		Random:        rand.Reader,
		Pattern:       noise.HandshakeXK,
		Initiator:     true,
		Prologue:      prologue(purposeLink, pre.host),
		StaticKeypair: cfg.Static,
		PeerStatic:    cfg.ServerKey,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("link: noise init: %w", err)
	}
	send, recv, err := runInitiatorXK(conn, hs, pre, hello)
	if err != nil {
		return nil, nil, err
	}
	sc := newSecureConn(conn, send, recv)
	welcome, err := readWelcome(sc)
	if err != nil {
		return nil, nil, err
	}
	sc.budget = welcome.Budget
	return sc, welcome, nil
}

// runInitiatorXK exchanges the three XK messages.
func runInitiatorXK(conn net.Conn, hs *noise.HandshakeState, pre preamble, hello []byte) (send, recv *noise.CipherState, err error) {
	msg1, _, _, err := hs.WriteMessage(pre.marshal(), nil)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: write message 1: %v", ErrHandshake, err)
	}
	if err := writeMsg(conn, msg1); err != nil {
		return nil, nil, fmt.Errorf("link: send handshake: %w", err)
	}
	msg2, err := readMsg(conn)
	if err != nil {
		return nil, nil, fmt.Errorf("link: read handshake: %w", err)
	}
	if _, _, _, err := hs.ReadMessage(nil, msg2); err != nil {
		// Wrong pinned server key, or a man in the middle.
		return nil, nil, fmt.Errorf("%w: server did not prove the pinned key: %v", ErrHandshake, err)
	}
	msg3, cs1, cs2, err := hs.WriteMessage(nil, hello)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: write message 3: %v", ErrHandshake, err)
	}
	if err := writeMsg(conn, msg3); err != nil {
		return nil, nil, fmt.Errorf("link: send handshake: %w", err)
	}
	return cs1, cs2, nil
}

func readWelcome(sc net.Conn) (*Welcome, error) {
	raw, err := readMsg(sc)
	if err != nil {
		return nil, fmt.Errorf("link: read welcome: %w", err)
	}
	var w Welcome
	if err := json.Unmarshal(raw, &w); err != nil {
		return nil, fmt.Errorf("link: parse welcome: %w", err)
	}
	switch w.Status {
	case WelcomeOK:
		return &w, nil
	case WelcomePending:
		return nil, ErrPendingApproval
	case WelcomeRejected:
		return nil, ErrApprovalRejected
	case WelcomeDenied:
		return nil, fmt.Errorf("%w: %s", ErrLinkDenied, w.Message)
	default:
		return nil, fmt.Errorf("link: server error: %s %s", w.Status, w.Message)
	}
}

// Peer is an agent whose handshake completed on the server side. Its
// static key is proven; whether its certificate is acceptable is for
// the caller to decide, followed by exactly one Respond call.
type Peer struct {
	conn *secureConn
	// Static is the agent's proven Noise static public key.
	Static []byte
	// Hello is the agent's decrypted handshake payload.
	Hello Hello
	// Host is the normalized hostname the agent dialled.
	Host string
	// KeyID names the server key the agent pinned.
	KeyID KeyID
}

// Respond sends the welcome. On WelcomeOK it returns the encrypted
// connection for yamux; on any other status it closes the connection
// and returns nil.
func (p *Peer) Respond(w Welcome) (net.Conn, error) {
	w.Budget = true
	p.conn.budget = p.Hello.Budget
	raw, err := json.Marshal(w)
	if err != nil {
		_ = p.conn.Close()
		return nil, fmt.Errorf("link: marshal welcome: %w", err)
	}
	if err := writeMsg(p.conn, raw); err != nil {
		_ = p.conn.Close()
		return nil, fmt.Errorf("link: send welcome: %w", err)
	}
	if w.Status != WelcomeOK {
		_ = p.conn.Close()
		return nil, nil
	}
	_ = p.conn.SetDeadline(time.Time{})
	return p.conn, nil
}

// Close drops the connection without a welcome.
func (p *Peer) Close() error { return p.conn.Close() }

// ServerHandshake runs the responder side of Noise XK over conn and
// returns the authenticated peer. The connection deadline stays set
// until Respond, so the caller's certificate checks are bounded too.
// conn is closed on every error.
func ServerHandshake(conn net.Conn, cfg ServerConfig) (*Peer, error) {
	_ = conn.SetDeadline(time.Now().Add(HandshakeTimeout))
	p, err := serverHandshake(conn, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return p, nil
}

func serverHandshake(conn net.Conn, cfg ServerConfig) (*Peer, error) {
	first, err := readMsg(conn)
	if err != nil {
		return nil, fmt.Errorf("link: read handshake: %w", err)
	}
	pre, msg1, err := parsePreamble(first)
	if err != nil {
		return nil, err
	}
	key, pro, err := resolveResponder(cfg, pre, purposeLink)
	if err != nil {
		return nil, err
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   cipherSuite,
		Random:        rand.Reader,
		Pattern:       noise.HandshakeXK,
		Prologue:      pro,
		StaticKeypair: key,
	})
	if err != nil {
		return nil, fmt.Errorf("link: noise init: %w", err)
	}
	payload, send, recv, err := runResponderXK(conn, hs, msg1)
	if err != nil {
		return nil, err
	}
	var hello Hello
	if err := json.Unmarshal(payload, &hello); err != nil {
		return nil, fmt.Errorf("link: parse hello: %w", err)
	}
	return &Peer{
		conn:   newSecureConn(conn, send, recv),
		Static: hs.PeerStatic(),
		Hello:  hello,
		Host:   pre.host,
		KeyID:  pre.keyID,
	}, nil
}

// runResponderXK reads message 1, answers with message 2 and reads
// message 3, returning its payload and the transport cipher states.
func runResponderXK(conn net.Conn, hs *noise.HandshakeState, msg1 []byte) (payload []byte, send, recv *noise.CipherState, err error) {
	if _, _, _, err := hs.ReadMessage(nil, msg1); err != nil {
		return nil, nil, nil, fmt.Errorf("%w: message 1: %v", ErrHandshake, err)
	}
	msg2, _, _, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: write message 2: %v", ErrHandshake, err)
	}
	if err := writeMsg(conn, msg2); err != nil {
		return nil, nil, nil, fmt.Errorf("link: send handshake: %w", err)
	}
	msg3, err := readMsg(conn)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("link: read handshake: %w", err)
	}
	payload, cs1, cs2, err := hs.ReadMessage(nil, msg3)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: message 3: %v", ErrHandshake, err)
	}
	// cs1 carries initiator → responder traffic.
	return payload, cs2, cs1, nil
}

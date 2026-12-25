package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"
)

// message is a line of JSON between a machine and the relay.
type message struct {
	T       string           `json:"t"`
	Proof   string           `json:"proof,omitempty"`
	ID      string           `json:"id,omitempty"`      // of the session, or of a relayed copy
	Token   []byte           `json:"token,omitempty"`   // signs the small packets of one session
	Key     []byte           `json:"key,omitempty"`     // public key of the other side for this session
	Cands   []netip.AddrPort `json:"cands,omitempty"`   // where it may be reached
	Mapping string           `json:"mapping,omitempty"` // easy, hard or none
	Off     int64            `json:"off,omitempty"`
	N       int64            `json:"n,omitempty"`
	Why     string           `json:"why,omitempty"`
}

// ctl is a connection to the relay.
type ctl struct {
	net.Conn
	r  *bufio.Reader
	mu sync.Mutex
}

func newCtl(c net.Conn) *ctl { return &ctl{Conn: c, r: bufio.NewReaderSize(c, 16<<10)} }

func (c *ctl) send(m message) error {
	b, _ := json.Marshal(m)
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := c.Write(append(b, '\n'))
	_ = c.SetWriteDeadline(time.Time{})
	return err
}

func (c *ctl) recv() (m message, err error) {
	line, err := c.r.ReadSlice('\n')
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(line, &m)
}

// Read has what recv left behind.
func (c *ctl) Read(p []byte) (int, error) { return c.r.Read(p) }

func proof(secret, nonce string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(nonce))
	return hex.EncodeToString(h.Sum(nil))
}

// dialRelay connects and proves the secret.
func dialRelay(o options) (*ctl, error) {
	conn, err := net.DialTimeout("tcp", o.addr, 3*time.Second)
	if err != nil {
		return nil, err
	}
	c := newCtl(conn)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	m, err := c.recv()
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	_ = c.SetReadDeadline(time.Time{})
	return c, c.send(message{T: "auth", Proof: proof(o.secret, m.ID)})
}

// The small packets. The first two bits are 0, so QUIC leaves them alone.
const (
	ping  = 1 // are you there?
	pong  = 2 // yes
	use   = 3 // the client: we take this path
	useOK = 4 // the host: it listens here
	where = 5 // to the relay: what is my address?
	here  = 6 // the answer

	packetSize = 64 // of all of them, so that no answer is larger than its question
)

// packet: kind, side of the sender, session (8), payload (18), MAC (16), zeros.
func packet(kind, side byte, id, token []byte, payload []byte) []byte {
	b := make([]byte, packetSize)
	b[0], b[1] = kind, side
	copy(b[2:10], id)
	copy(b[10:28], payload)
	h := hmac.New(sha256.New, token)
	h.Write(b[:28])
	copy(b[28:44], h.Sum(nil))
	return b
}

func valid(b, token []byte) bool {
	if len(b) != packetSize {
		return false
	}
	h := hmac.New(sha256.New, token)
	h.Write(b[:28])
	return hmac.Equal(b[28:44], h.Sum(nil)[:16])
}

func addrBytes(a netip.AddrPort) []byte {
	ip := a.Addr().As16()
	return append(ip[:], byte(a.Port()>>8), byte(a.Port()))
}

func addrFrom(b []byte) netip.AddrPort {
	return netip.AddrPortFrom(netip.AddrFrom16([16]byte(b[:16])).Unmap(), uint16(b[16])<<8|uint16(b[17]))
}

func random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

// The bytes that are copied: a block whose length is no power of two, again
// and again, so that a wrong offset is noticed.
var block = func() []byte {
	b := make([]byte, 0, 1<<20)
	for s := sha256.Sum256([]byte("646")); len(b) < 1<<20-7; s = sha256.Sum256(s[:]) {
		b = append(b, s[:]...)
	}
	return b[:1<<20-7]
}()

func pattern(off int64, max int) []byte {
	at := int(off % int64(len(block)))
	return block[at:min(at+max, len(block))]
}

var (
	errWrong  = errors.New("wrong bytes")
	errSecret = errors.New("the secret is wrong")
)

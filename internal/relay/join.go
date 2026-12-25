package relay

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"math/big"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/joinkey"
)

// A new host with a join key (#680) has no certificate and no ticket. Both
// ends prove that they know the key's door, and then this host passes one
// sealed request to its own server and the answer back: nothing else.
// See docs/design/join-key.md.
const (
	mostDoors     = 32
	mostJoins     = 16 // at once
	mostJoinsFrom = 4  // of these, from one address
	joinsAMinute  = 120
	joinTime      = 30 * time.Second // for all of it
	joinAskMost   = 64<<10 + 512     // the sealed request and what is around it
	joinSayMost   = 128 << 10

	joinAnswersASec = 50
	joinChecksASec  = 500
	joinAsksFrom    = 4 // a second, from one address
)

// Door is what the server says of a join key.
type Door struct {
	Key  []byte // see joinkey.Key
	Left time.Duration
}

type door struct {
	key   []byte
	until time.Time
}

// joins is the state for new hosts with a key.
type joins struct {
	mu     sync.Mutex
	open   int
	from   map[string]int
	minute time.Time
	passed int // in this minute

	cert func() (*tls.Config, error)
}

func newJoins() *joins {
	return &joins{from: map[string]int{}, cert: sync.OnceValues(joinTLS)}
}

// takeDoors replaces the doors. r.mu is held.
func (r *Relay) takeDoors(l []Door) {
	r.doors = nil
	for _, d := range l[:min(len(l), mostDoors)] {
		if len(d.Key) > 0 && d.Left > 0 {
			r.doors = append(r.doors, door{d.Key, time.Now().Add(d.Left)})
		}
	}
}

// openDoors are the keys that new hosts may have now, none while this host
// could not pass anything on.
func (r *Relay) openDoors() (keys [][]byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now == nil || r.doubt || !r.carry || r.cfg.Enroll == nil {
		return nil
	}
	for _, d := range r.doors {
		if time.Now().Before(d.until) {
			keys = append(keys, d.key)
		}
	}
	return keys
}

// joinTLS shows a certificate that says nothing: the real one has the names
// of the host and the project, and the new host could not check it.
func joinTLS() (*tls.Config, error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Unix(0, 0), NotAfter: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC),
	}, &x509.Certificate{SerialNumber: big.NewInt(1)}, pub, key)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true, NextProtos: []string{joinkey.ALPN},
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	}, nil
}

// joinConfig is the TLS configuration for a new host with a key, nil if this
// is none or it would not be answered.
func (r *Relay) joinConfig(hello *tls.ClientHelloInfo) (*tls.Config, error) {
	if !slices.Contains(hello.SupportedProtos, joinkey.ALPN) || len(r.openDoors()) == 0 {
		return nil, nil
	}
	return r.joins.cert()
}

// doorOf is the door that the new host proved to know, nil for none.
func (r *Relay) doorOf(req *http.Request, state *tls.ConnectionState) (key []byte) {
	for _, k := range r.openDoors() {
		if joinkey.Proves(req.Header.Get(joinkey.HeaderProof), k, joinkey.NewHost, state) {
			key = k
		}
	}
	return key
}

// join answers a new host with a key.
func (r *Relay) join(in *tls.Conn, leave func()) {
	state := in.ConnectionState()
	lim := &io.LimitedReader{R: in, N: requestMost}
	buf := bufio.NewReader(lim)
	req, err := http.ReadRequest(buf)
	if err != nil {
		return
	}
	key := r.doorOf(req, &state)
	if key == nil || req.Method != http.MethodGet || req.URL.Path != joinkey.Path {
		refuse(in, http.StatusForbidden)
		return
	}
	from, _, err := net.SplitHostPort(in.RemoteAddr().String())
	if err != nil {
		from = in.RemoteAddr().String()
	}
	if !r.joins.enter(from) {
		refuse(in, http.StatusServiceUnavailable)
		return
	}
	defer r.joins.leave(from)
	leave()
	_ = in.SetDeadline(time.Now().Add(joinTime))
	proof, err := joinkey.Proof(key, joinkey.Host, &state)
	if err != nil {
		return
	}
	if reply(in, http.StatusOK, http.Header{joinkey.HeaderProof: {proof}, joinkey.HeaderServer: {r.cfg.Server()}}, nil) != nil {
		return
	}
	lim.N = joinAskMost
	if req, err = http.ReadRequest(buf); err != nil {
		return
	}
	if req.Method != http.MethodPost || req.URL.Path != joinkey.Path || len(req.TransferEncoding) > 0 || req.ContentLength <= 0 {
		refuse(in, http.StatusBadRequest)
		return
	}
	sealed, err := io.ReadAll(req.Body)
	if err != nil {
		return // more than allowed, too
	}
	r.passOn(in, from, sealed)
}

// passOn sends the sealed request to the server.
func (r *Relay) passOn(in net.Conn, from string, sealed []byte) {
	if !r.joins.pass() {
		refuse(in, http.StatusTooManyRequests)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), joinTime)
	defer cancel()
	status, body, err := r.cfg.Enroll(ctx, sealed)
	if err != nil || len(body) > joinSayMost {
		r.log.Warn("relay: a new host could not join by this one", "from", from, "error", err)
		refuse(in, http.StatusBadGateway)
		return
	}
	r.log.Info("relay: a new host asked to join by this one", "from", from, "status", status)
	_ = reply(in, status, http.Header{}, body)
}

func reply(c net.Conn, status int, h http.Header, body []byte) error {
	h.Set("Content-Length", strconv.Itoa(len(body)))
	if _, err := io.WriteString(c, "HTTP/1.1 "+strconv.Itoa(status)+" "+http.StatusText(status)+"\r\n"); err != nil {
		return err
	}
	if err := h.Write(c); err != nil {
		return err
	}
	_, err := c.Write(append([]byte("\r\n"), body...))
	return err
}

func (j *joins) enter(from string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.open >= mostJoins || j.from[from] >= mostJoinsFrom {
		return false
	}
	j.open++
	j.from[from]++
	return true
}

func (j *joins) leave(from string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.open--
	if j.from[from]--; j.from[from] == 0 {
		delete(j.from, from)
	}
}

// pass counts a request to the server, and tells whether it may go.
func (j *joins) pass() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if time.Since(j.minute) >= time.Minute {
		j.minute, j.passed = time.Now(), 0
	}
	j.passed++
	return j.passed <= joinsAMinute
}

// questions limits the answers to new hosts in the search, for each second.
type questions struct {
	checks, answers int
	from            map[string]int
}

// answer returns what to say to the packet that ip sent, nil for nothing.
func (q *questions) answer(r *Relay, ip net.IP, packet []byte, port int) []byte {
	if q.from == nil {
		q.from = map[string]int{}
	}
	if q.checks >= joinChecksASec || q.answers >= joinAnswersASec || q.from[ip.String()] >= joinAsksFrom {
		return nil
	}
	q.checks++
	q.from[ip.String()]++
	for _, key := range r.openDoors() {
		if say := joinkey.Answer(key, packet, uint16(port)); say != nil { //nolint:gosec // G115: a port
			q.answers++
			return say
		}
	}
	return nil
}

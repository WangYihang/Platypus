package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/direct"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	probeJudge = 1500 * time.Millisecond // then it has to be faster than the server's way
	probeSure  = 3 * time.Second
	probeBytes = 16 << 20
	directLook = 100 * time.Millisecond
	directSync = 30 * time.Second // for the host to have a part on its disk
)

// directUpload is an upload that may go directly. The parts go through the
// server until a direct connection has shown that it is faster; the host
// takes a part from one way only.
type directUpload struct {
	way    *directWay
	id     string
	stun   []string
	like   *http.Request
	size   int64
	ctx    context.Context
	stop   context.CancelFunc
	seeker sync.WaitGroup

	sent  atomic.Int64 // by the server's way
	clock direct.Clock // stands still while that waits for the file
	at    atomic.Int64 // where the part that goes now begins

	mu     sync.Mutex
	rate   float64 // of the server's way, bytes a second
	link   *directLink
	failed chan struct{} // link is of no use any more
}

func (d *directWay) startUpload(req *http.Request) (*http.Response, error) {
	res, stun, err := d.ask(req)
	if err != nil || stun == nil {
		return res, err
	}
	b, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		return nil, err
	}
	res.Body = io.NopCloser(bytes.NewReader(b))
	var st struct {
		ID   string `json:"transfer_id"`
		Size int64  `json:"size"`
	}
	if json.Unmarshal(b, &st) != nil || st.ID == "" {
		return res, nil
	}
	u := &directUpload{way: d, id: st.ID, stun: stun, size: st.Size, like: req, failed: make(chan struct{}, 1)}
	u.ctx, u.stop = context.WithCancel(context.WithoutCancel(req.Context())) // until endUpload
	u.seeker.Go(u.seek)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.uploads[u.id] = u
	return res, nil
}

func (d *directWay) upload(id string) *directUpload {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.uploads[id]
}

// endUpload ends its connection. done: all parts are on the host.
func (d *directWay) endUpload(id string, done bool) {
	d.mu.Lock()
	u := d.uploads[id]
	delete(d.uploads, id)
	d.mu.Unlock()
	if u == nil {
		return
	}
	u.stop()
	u.seeker.Wait()
	if l := u.take(); l != nil {
		l.Close(done)
	}
}

func (u *directUpload) take() *directLink {
	u.mu.Lock()
	defer u.mu.Unlock()
	l := u.link
	u.link = nil
	return l
}

// seek looks for a faster way while the parts go through the server.
func (u *directUpload) seek() {
	for tries := 0; ; tries++ {
		rate, ok := u.worth()
		if !ok {
			return
		}
		l, err := u.way.connect(u.ctx, u.like, u.like.URL.Path+"/"+u.id+"/direct", nil, u.stun)
		if err == nil && !u.probe(l, rate) {
			l.Close(false)
			err = errors.New("not faster")
			tries++ // that cost more
		}
		if err == nil {
			u.mu.Lock()
			u.link, u.rate = l, rate
			u.mu.Unlock()
			select {
			case <-u.failed:
				tries++
			case <-u.ctx.Done():
				return
			}
		}
		select {
		case <-time.After(direct.Pause(tries)):
		case <-u.ctx.Done():
			return
		}
	}
}

// worth waits until the rest takes long by the server's way, and returns the
// speed of that. A slow source is not the server's fault, and no other way would
// be faster then.
func (u *directUpload) worth() (rate float64, ok bool) {
	for {
		began, before := u.clock.Now(), u.sent.Load()
		select {
		case <-time.After(direct.Enough):
		case <-u.ctx.Done():
			return 0, false
		}
		sent, took := u.sent.Load(), u.clock.Now().Sub(began)
		if took < direct.Enough/4 {
			continue
		}
		rate := float64(sent-before) / took.Seconds()
		rest := u.size - max(u.at.Load(), sent)
		if rate > 0 && float64(rest)/rate >= u.way.worth.Seconds() {
			return rate, true
		}
	}
}

// probe sends zeros that the host throws away, to see if l is faster than rate.
func (u *directUpload) probe(l *directLink, rate float64) bool {
	s, err := l.open(u.ctx, &v2pb.DirectOpen{Probe: true})
	if err != nil {
		return false
	}
	defer func() { _ = s.Close() }()
	var sent atomic.Int64
	go sendZeros(s, &sent)
	began, m := time.Now(), meter{}
	for t := time.NewTicker(directLook); ; {
		select {
		case <-t.C:
		case <-u.ctx.Done():
			return false
		}
		n, age := sent.Load(), time.Since(began)
		m.add(time.Now(), n)
		if n >= probeBytes {
			return float64(n)/age.Seconds() >= direct.Faster*rate
		}
		if age < probeJudge {
			continue
		}
		switch speed := m.speed(time.Second); {
		case speed < direct.Faster*rate:
			return false
		case speed >= 2*direct.Faster*rate || age >= probeSure:
			return true
		}
	}
}

// sendZeros writes probeBytes to w and counts them.
func sendZeros(w io.Writer, sent *atomic.Int64) {
	zeros := make([]byte, directChunk)
	for sent.Load() < probeBytes {
		if n, err := w.Write(zeros); err != nil || n == 0 {
			return
		}
		sent.Add(directChunk)
	}
}

// part sends one part, over the way that is the faster one now.
func (u *directUpload) part(req *http.Request) (*http.Response, error) {
	at, err := strconv.ParseInt(req.URL.Query().Get("offset"), 10, 64)
	if err != nil || req.GetBody == nil {
		return u.way.next.RoundTrip(req)
	}
	u.at.Store(at)
	u.mu.Lock()
	l, rate := u.link, u.rate
	u.mu.Unlock()
	if l != nil {
		if err := u.direct(req, l, at, rate); err == nil {
			u.way.bytes.Add(req.ContentLength)
			_ = req.Body.Close()
			arrived := req.Clone(req.Context())
			arrived.Header.Set(directPartHeader, "1")
			arrived.Body, arrived.GetBody, arrived.ContentLength = http.NoBody, nil, 0
			return u.way.next.RoundTrip(arrived)
		}
		if l = u.take(); l != nil {
			l.Close(false)
			u.failed <- struct{}{}
		}
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
	}
	counted := req.Clone(req.Context())
	counted.Body = &countedBody{req.Body, &u.sent, &u.clock}
	return u.way.next.RoundTrip(counted)
}

// countedBody counts what is read of it. The clock does not count the reading.
type countedBody struct {
	io.ReadCloser
	n     *atomic.Int64
	clock *direct.Clock
}

func (c *countedBody) Read(p []byte) (int, error) {
	c.clock.Stop()
	n, err := c.ReadCloser.Read(p)
	c.clock.Go()
	c.n.Add(int64(n))
	return n, err
}

var errSlow = errors.New("the direct way is slow now")

// direct sends the part at the offset at over l. It gives up when that is no
// longer faster than rate, the speed of the server's way.
func (u *directUpload) direct(req *http.Request, l *directLink, at int64, rate float64) error {
	ctx, cancel := context.WithCancelCause(req.Context())
	defer cancel(nil)
	body, err := req.GetBody()
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	s, err := l.open(ctx, &v2pb.DirectOpen{Offset: at})
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	w := &watch{rate: rate, all: make(chan struct{}), healthy: func() bool { return healthy(ctx, l, rate) }}
	go w.run(ctx, cancel)

	b := make([]byte, directChunk)
	for done := false; !done; {
		w.clock.Stop()
		n, err := io.ReadFull(body, b)
		w.clock.Go()
		if done = err != nil; done && err != io.EOF && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		if err := link.WriteFrame(s, &v2pb.FileChunk{Data: b[:n], Eof: done}); err != nil {
			return err
		}
		w.sent.Add(int64(n))
	}
	close(w.all)
	_ = s.SetReadDeadline(time.Now().Add(directSync))
	var reply v2pb.FileUploadReply
	if err := link.ReadFrame(s, &reply); err != nil {
		return err
	}
	if reply.GetError() != "" || reply.GetReceivedBytes() != at+req.ContentLength {
		return errors.New("the host did not take the part: " + reply.GetMessage())
	}
	return nil
}

// healthy sends zeros beside a part that stands still, which the host throws
// away at once and then says so. If they arrive about as fast as by the server's
// way, it is the disk of the host that is slow, and that is slow for both ways.
func healthy(ctx context.Context, l *directLink, rate float64) bool {
	ctx, cancel := context.WithTimeout(ctx, direct.Quiet)
	defer cancel()
	s, err := l.open(ctx, &v2pb.DirectOpen{Probe: true})
	if err != nil {
		return false
	}
	defer func() { _ = s.Close() }()
	zeros := make([]byte, directChunk)
	for rest := min(int64(rate*direct.Quiet.Seconds()*3/4), probeBytes); rest > 0; rest -= directChunk {
		if _, err := s.Write(zeros[:min(rest, directChunk)]); err != nil {
			return false
		}
	}
	if s.Stream.Close() != nil {
		return false
	}
	_, err = s.Read(zeros)
	return err == io.EOF
}

// watch looks after a part that goes directly.
type watch struct {
	rate    float64       // of the server's way
	healthy func() bool   // whether the way itself is as fast as that
	all     chan struct{} // closed when all is sent
	sent    atomic.Int64
	clock   direct.Clock // stands still while the part waits for the file
}

// run cancels when the way stands still or is slower than the server's, until
// all is sent.
func (w *watch) run(ctx context.Context, cancel context.CancelCauseFunc) {
	t := time.NewTicker(directLook)
	defer t.Stop()
	m, last, moved := meter{}, int64(0), w.clock.Now()
	for {
		select {
		case <-w.all:
			return
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now, n := w.clock.Now(), w.sent.Load()
		if m.add(now, n); n != last {
			last, moved = n, now
		}
		if s := m.speed(direct.Window); now.Sub(moved) <= direct.Quiet && (s == 0 || s >= w.rate) {
			continue
		}
		ok := w.healthy()
		select {
		case <-w.all:
			return
		default:
		}
		if !ok {
			cancel(errSlow)
			return
		}
		m, moved = meter{}, w.clock.Now()
	}
}

// meter knows the speed of the last seconds.
type meter struct {
	at []time.Time
	n  []int64
}

func (m *meter) add(now time.Time, n int64) { m.at, m.n = append(m.at, now), append(m.n, n) }

// speed over the last d in bytes a second, 0 if it does not know yet.
func (m *meter) speed(d time.Duration) float64 {
	last := len(m.at) - 1
	for len(m.at) > 1 && m.at[last].Sub(m.at[1]) >= d {
		m.at, m.n, last = m.at[1:], m.n[1:], last-1
	}
	if last < 0 || m.at[last].Sub(m.at[0]) < d {
		return 0
	}
	return float64(m.n[last]-m.n[0]) / m.at[last].Sub(m.at[0]).Seconds()
}

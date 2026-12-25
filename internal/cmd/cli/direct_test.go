package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/WangYihang/Platypus/internal/direct"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const testPart = 1 << 20

// slowServer passes a megabyte a second on, and introduces the host, which is
// this process. It keeps what is uploaded.
type slowServer struct {
	*httptest.Server
	t       *testing.T
	content []byte
	reading atomic.Bool  // the host sends content, and gets nothing
	breaks  atomic.Int32 // so many direct parts break in the middle
	stalls  atomic.Int32 // for so many, the disk of the host stands still for 3 s
	met     atomic.Int32 // so many times the two connected

	mu     sync.Mutex
	got    []byte
	direct int // parts that came directly
	done   chan bool
}

func newSlowServer(t *testing.T, size int) *slowServer {
	t.Helper()
	s := &slowServer{t: t, content: make([]byte, size), got: make([]byte, size), done: make(chan bool, 10)}
	_, _ = rand.Read(s.content)
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(s.serve))
	s.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		_ = c.(*net.TCPConn).SetReadBuffer(64 << 10)
		return ctx
	}
	s.Start()
	t.Cleanup(s.Close)
	return s
}

// way is a client whose kernel does not take more than the server.
func (s *slowServer) way() (*directWay, *http.Client) {
	d := newDirectWay(&http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err == nil {
			_ = c.(*net.TCPConn).SetWriteBuffer(64 << 10)
		}
		return c, err
	}})
	return d, &http.Client{Transport: d}
}

func slowly(ctx context.Context, w io.Writer, r io.Reader) {
	for ctx.Err() == nil {
		if _, err := io.CopyN(w, r, 10<<10); err != nil {
			return
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (s *slowServer) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasSuffix(r.URL.Path, "/direct"):
		s.introduce(w, r)
	case r.URL.Path == "/fs/read":
		w.Header().Set(directHeader, "none")
		w.Header().Set(transferIDHeader, "d")
		w.Header().Set("Content-Length", strconv.Itoa(len(s.content)))
		slowly(r.Context(), w, bytes.NewReader(s.content))
	case r.URL.Path == "/fs/uploads":
		w.Header().Set(directHeader, "none")
		_, _ = fmt.Fprintf(w, `{"transfer_id":"u","size":%d}`, len(s.content))
	case r.Method == http.MethodPut && r.Header.Get(directPartHeader) != "":
		s.mu.Lock()
		s.direct++
		s.mu.Unlock()
	case r.Method == http.MethodPut:
		var b bytes.Buffer
		slowly(r.Context(), &b, r.Body)
		at, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		s.mu.Lock()
		copy(s.got[at:], b.Bytes())
		s.mu.Unlock()
	}
}

func (s *slowServer) introduce(w http.ResponseWriter, r *http.Request) {
	var client struct {
		Key       []byte
		Seen, Own []string
	}
	host, err := direct.New()
	if err = errors.Join(err, json.NewDecoder(r.Body).Decode(&client)); err != nil {
		s.t.Error(err)
		return
	}
	defer host.Close()
	if len(client.Own) == 0 {
		http.Error(w, "no", http.StatusConflict)
		return
	}
	a := directAnswer{Key: host.Key(), Secret: make([]byte, direct.SecretSize)}
	a.Seen, a.Own = host.Addresses(r.Context(), nil).Strings()
	_ = json.NewEncoder(w).Encode(a)
	w.(http.Flusher).Flush()
	m := direct.Meeting{Secret: a.Secret, Key: client.Key}
	m.Peer, _ = direct.ParseAddresses(client.Seen, client.Own)
	conn, err := host.Connect(r.Context(), direct.Host, m)
	if err != nil {
		s.t.Error(err)
		return
	}
	defer conn.Close(false)
	s.met.Add(1)
	for {
		st, err := conn.AcceptStream(r.Context())
		if err != nil {
			s.done <- direct.Done(err)
			_ = json.NewEncoder(w).Encode(directAnswer{Ended: "it is over"})
			return
		}
		go s.host(conn, st)
	}
}

func (s *slowServer) host(conn *direct.Conn, st *quic.Stream) {
	defer func() { st.CancelRead(0); _ = st.Close() }()
	var open v2pb.DirectOpen
	if link.ReadFrame(st, &open) != nil {
		return
	}
	if open.GetProbe() {
		_, _ = io.Copy(io.Discard, st)
		return
	}
	at := open.GetOffset()
	if s.reading.Load() {
		_ = link.WriteFrame(st, &v2pb.FileReadResponse{Size: int64(len(s.content))})
		for rest := s.content[at:]; len(rest) > 0; {
			n := min(len(rest), 256<<10)
			_ = link.WriteFrame(st, &v2pb.FileChunk{Data: rest[:n], Eof: n == len(rest)})
			rest = rest[n:]
		}
		return
	}
	for c := new(v2pb.FileChunk); !c.GetEof(); {
		if link.ReadFrame(st, c) != nil {
			return
		}
		if s.breaks.Load() > 0 {
			s.breaks.Add(-1)
			conn.Close(false)
			return
		}
		if s.stalls.Load() > 0 {
			s.stalls.Add(-1)
			time.Sleep(3 * time.Second)
		}
		s.mu.Lock()
		at += int64(copy(s.got[at:], c.GetData()))
		s.mu.Unlock()
	}
	_ = link.WriteFrame(st, &v2pb.FileUploadReply{ReceivedBytes: at})
}

func TestDirectDownload(t *testing.T) {
	t.Parallel()
	s := newSlowServer(t, 30<<20)
	s.reading.Store(true)
	way, client := s.way()
	res, err := client.Get(s.URL + "/fs/read") //nolint:noctx // a test
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil || !bytes.Equal(got, s.content) {
		t.Fatalf("%d bytes, %v", len(got), err)
	}
	if n := way.bytes.Load(); n < 20<<20 {
		t.Errorf("only %d bytes came directly", n)
	}
	if !<-s.done {
		t.Error("the host does not know that all arrived")
	}
}

// upload sends s.content in parts, as the SDK does.
func (s *slowServer) upload() (way *directWay) {
	s.t.Helper()
	way, client := s.way()
	way.worth = 3 * time.Second
	res, err := client.Post(s.URL+"/fs/uploads", "application/json", nil) //nolint:noctx // a test
	if err != nil {
		s.t.Fatal(err)
	}
	if b, err := io.ReadAll(res.Body); err != nil || !json.Valid(b) {
		s.t.Fatalf("%q, %v", b, err)
	}
	_ = res.Body.Close()
	for at := 0; at < len(s.content); at += testPart {
		req, err := http.NewRequestWithContext(s.t.Context(), http.MethodPut, fmt.Sprintf("%s/fs/uploads/u?offset=%d", s.URL, at),
			bytes.NewReader(s.content[at:min(at+testPart, len(s.content))]))
		if err != nil {
			s.t.Fatal(err)
		}
		if res, err = client.Do(req); err != nil || res.StatusCode != http.StatusOK {
			s.t.Fatal(res, err)
		}
		_ = res.Body.Close()
	}
	if res, err = client.Post(s.URL+"/fs/uploads/u/finish", "", nil); err != nil { //nolint:noctx // a test
		s.t.Fatal(err)
	}
	_ = res.Body.Close()
	if !bytes.Equal(s.got, s.content) {
		s.t.Error("the host has other bytes")
	}
	return way
}

func TestDirectUpload(t *testing.T) {
	t.Parallel()
	s := newSlowServer(t, 30<<20)
	way := s.upload()
	if n := way.bytes.Load(); s.direct < 20 || n != int64(s.direct)*testPart {
		t.Errorf("%d parts went directly, %d bytes", s.direct, n)
	}
	if !<-s.done {
		t.Error("not a good end for the host")
	}
}

// The server's way takes over what the direct one leaves.
func TestDirectUploadBreaks(t *testing.T) {
	t.Parallel()
	s := newSlowServer(t, 6<<20)
	s.breaks.Store(1)
	if s.upload(); s.direct != 0 {
		t.Errorf("%d parts went directly", s.direct)
	}
}

// The disk of the host stands still, not the way: a part waits for it.
func TestDirectUploadHostStalls(t *testing.T) {
	t.Parallel()
	s := newSlowServer(t, 12<<20)
	s.stalls.Store(1)
	if s.upload(); s.direct < 5 || s.met.Load() != 1 {
		t.Errorf("%d parts went directly, over %d connections", s.direct, s.met.Load())
	}
}

func TestWatch(t *testing.T) {
	const rate = 1 << 20
	for _, c := range []struct {
		name    string
		healthy bool
		source  time.Duration // the file stands still for so long, and then nothing is sent any more
		pace    int64         // sent in 100 ms before
		least   time.Duration // until it cancels; 0: it does not
		most    time.Duration
	}{
		{name: "fast", pace: rate / 5},
		{name: "slow", pace: rate / 20, least: 2 * time.Second, most: 2200 * time.Millisecond},
		{name: "slow, and the disk of the host is it", pace: rate / 20, healthy: true},
		{name: "a slow file, then the way is dead", source: 20 * time.Second, least: 21 * time.Second, most: 22 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancelCause(t.Context())
				w := &watch{rate: rate, all: make(chan struct{}), healthy: func() bool { return c.healthy }}
				began := time.Now()
				if c.source > 0 {
					w.clock.Stop()
					time.AfterFunc(c.source, func() { w.clock.Go() })
				}
				go w.run(ctx, cancel)
				for ctx.Err() == nil && time.Since(began) < 30*time.Second {
					w.sent.Add(c.pace)
					select {
					case <-ctx.Done():
					case <-time.After(100 * time.Millisecond):
					}
				}
				took := time.Since(began)
				if canceled := ctx.Err() != nil; canceled != (c.least > 0) || canceled && (took < c.least || took > c.most) {
					t.Errorf("canceled: %v, after %s", canceled, took)
				}
				cancel(nil)
			})
		})
	}
}

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/WangYihang/Platypus/internal/direct"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// Copies of large files that go directly between this computer and the host,
// if the server allows it and that is faster (#646,
// docs/design/direct-connection.md). The SDK asks the server as always;
// directWay stands between, and brings the bytes the other way.

const (
	directHeader     = "X-Direct"
	directPartHeader = "X-Direct-Part"
	transferIDHeader = "X-Transfer-Id"

	directEndWait = 3 * time.Second // for the server to write down that all is there
	directChunk   = 64 << 10
)

// directWay is the transport of cp.
type directWay struct {
	next  http.RoundTripper
	worth time.Duration // the least that an upload still takes for a try
	bytes atomic.Int64  // that went directly

	mu      sync.Mutex
	uploads map[string]*directUpload
}

func newDirectWay(next http.RoundTripper) *directWay {
	return &directWay{next: next, worth: direct.Worth, uploads: map[string]*directUpload{}}
}

// option puts it between.
func (d *directWay) option() api.Option { return api.WithTransport(d) }

func (d *directWay) RoundTrip(req *http.Request) (*http.Response, error) {
	_, step, _ := strings.Cut(req.URL.Path, "/fs/")
	id, last, _ := strings.Cut(strings.TrimPrefix(step, "uploads/"), "/")
	switch {
	case req.Method == http.MethodGet && step == "read":
		return d.download(req)
	case req.Method == http.MethodPost && step == "uploads":
		return d.startUpload(req)
	case req.Method == http.MethodPut && strings.HasPrefix(step, "uploads/") && last == "":
		if u := d.upload(id); u != nil {
			return u.part(req)
		}
	case req.Method == http.MethodPost && last == "finish":
		d.endUpload(id, true)
	case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/cancel"):
		_, id, _ = strings.Cut(strings.TrimSuffix(req.URL.Path, "/cancel"), "/transfers/")
		d.endUpload(id, false)
	}
	return d.next.RoundTrip(req)
}

// ask sends req and says that this client knows direct connections.
func (d *directWay) ask(req *http.Request) (res *http.Response, stun []string, err error) {
	req = req.Clone(req.Context())
	req.Header.Set(directHeader, "1")
	if res, err = d.next.RoundTrip(req); err != nil {
		return nil, nil, err
	}
	if offer := res.Header.Get(directHeader); offer != "" {
		stun = strings.Split(offer, ", ")
	}
	return res, stun, nil
}

func (d *directWay) download(req *http.Request) (*http.Response, error) {
	res, stun, err := d.ask(req)
	if err != nil || stun == nil || res.ContentLength <= 0 {
		return res, err
	}
	id := res.Header.Get(transferIDHeader)
	at, size := int64(0), res.ContentLength
	if res.StatusCode == http.StatusPartialContent {
		if _, err := fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-", &at); err != nil {
			return res, nil
		}
		size += at
	}
	race := &direct.Race{Server: res.Body, At: at, Size: size}
	race.Again = func(ctx context.Context, at int64) (io.ReadCloser, error) {
		again := req.Clone(ctx)
		again.Header.Set(transferIDHeader, id)
		again.Header.Set("Range", fmt.Sprintf("bytes=%d-", at))
		res, err := d.next.RoundTrip(again)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusPartialContent {
			_ = res.Body.Close()
			return nil, fmt.Errorf("the server does not go on: %s", res.Status)
		}
		return res.Body, nil
	}
	race.Connect = func(ctx context.Context) (direct.Way, error) {
		c, err := d.connect(ctx, req, req.URL.Path+"/direct", url.Values{"path": {req.URL.Query().Get("path")}, "transfer": {id}}, stun)
		if err != nil {
			return nil, err
		}
		return &directDownload{c, size}, nil
	}
	res.Body = &racing{race, d}
	return res, nil
}

// racing counts what came directly.
type racing struct {
	*direct.Race
	way *directWay
}

func (r *racing) Close() error {
	r.way.bytes.Add(r.Direct())
	return r.Race.Close()
}

// directLink is a connection to a host. It lasts as long as the request to the
// server that made it.
type directLink struct {
	*direct.Conn
	hangUp context.CancelFunc
	ended  chan struct{} // the server said that it is over
}

// directAnswer is a line of the server.
type directAnswer struct {
	Key    []byte   `json:"key"`
	Secret []byte   `json:"secret"`
	Seen   []string `json:"seen"`
	Own    []string `json:"own"`
	Ended  string   `json:"ended"`
}

// connect has the server introduce this computer to the host, as the user who
// sent like. ctx limits only that.
func (d *directWay) connect(ctx context.Context, like *http.Request, path string, query url.Values, stun []string) (*directLink, error) {
	end, err := direct.New()
	if err != nil {
		return nil, err
	}
	defer end.Close()
	u := *like.URL
	u.Path, u.RawPath, u.RawQuery = path, "", query.Encode()
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	me := map[string]any{"key": end.Key()}
	me["seen"], me["own"] = end.Addresses(ctx, direct.Servers(stun, net.JoinHostPort(u.Hostname(), port))).Strings()
	body, err := json.Marshal(me)
	if err != nil {
		return nil, err
	}
	life, hangUp := context.WithCancel(context.WithoutCancel(ctx))
	defer context.AfterFunc(ctx, hangUp)()
	l, err := d.introduced(ctx, life, like, u.String(), end, body)
	if err != nil {
		hangUp()
		return nil, err
	}
	l.hangUp = hangUp
	return l, nil
}

// introduced sends body to the server at to and connects to the host that the
// answer names. life is how long the request may last.
func (d *directWay) introduced(ctx, life context.Context, like *http.Request, to string, end *direct.End, body []byte) (*directLink, error) {
	req, err := http.NewRequestWithContext(life, http.MethodPost, to, bytes.NewReader(body)) //nolint:gosec // G704: the server of the copy itself
	if err != nil {
		return nil, err
	}
	for _, h := range []string{"Authorization", "User-Agent"} {
		req.Header[h] = like.Header[h]
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := d.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	l := &directLink{ended: make(chan struct{})}
	defer func() {
		if l.Conn == nil {
			_ = res.Body.Close()
		}
	}()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server does not introduce us: %s", res.Status)
	}
	lines := json.NewDecoder(res.Body)
	var a directAnswer
	if err := lines.Decode(&a); err != nil {
		return nil, err
	}
	m := direct.Meeting{Secret: a.Secret, Key: a.Key}
	if m.Peer, err = direct.ParseAddresses(a.Seen, a.Own); err != nil {
		return nil, err
	}
	trying, stop := context.WithTimeout(ctx, direct.Patience)
	defer stop()
	conn, err := end.Connect(trying, direct.Client, m)
	if err != nil {
		return nil, err
	}
	l.Conn = conn
	go func() {
		defer close(l.ended)
		defer func() { _ = res.Body.Close() }()
		for a.Ended == "" && lines.Decode(&a) == nil { //nolint:revive // the server says nothing else
		}
		conn.Close(false)
	}()
	return l, nil
}

// Close ends the connection. With done the server has to hear it from the host
// before the request to it ends, or it would write down a copy that broke.
func (l *directLink) Close(done bool) {
	l.Conn.Close(done)
	if done {
		select {
		case <-l.ended:
		case <-time.After(directEndWait):
		}
	}
	l.hangUp()
}

// open begins a stream. Close it to be rid of it; the end of ctx does so too.
func (l *directLink) open(ctx context.Context, what *v2pb.DirectOpen) (*directStream, error) {
	opening, stop := context.WithTimeout(ctx, direct.Quiet)
	defer stop()
	s, err := l.OpenStreamSync(opening)
	if err != nil {
		return nil, err
	}
	stream := &directStream{Stream: s}
	stream.unhook = context.AfterFunc(ctx, stream.reset)
	if err := link.WriteFrame(s, what); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return stream, nil
}

type directStream struct {
	*quic.Stream
	unhook func() bool
}

func (s *directStream) reset() {
	s.CancelRead(0)
	s.CancelWrite(0)
}

func (s *directStream) Close() error {
	s.unhook()
	s.reset()
	return nil
}

// directDownload brings the rest of one file.
type directDownload struct {
	*directLink
	size int64
}

// Open implements direct.Way.
func (d *directDownload) Open(ctx context.Context, at int64) (io.ReadCloser, error) {
	s, err := d.open(ctx, &v2pb.DirectOpen{Offset: at})
	if err != nil {
		return nil, err
	}
	var head v2pb.FileReadResponse
	err = link.ReadFrame(s, &head)
	if err == nil && (head.GetError() != "" || head.GetSize() != d.size) {
		err = errors.New("the host does not send the same file: " + head.GetError())
	}
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return &chunkReader{directStream: s}, nil
}

// chunkReader reads what is in the frames of a file.
type chunkReader struct {
	*directStream
	rest []byte
	end  bool
}

func (r *chunkReader) Read(p []byte) (int, error) {
	for len(r.rest) == 0 {
		if r.end {
			return 0, io.EOF
		}
		var c v2pb.FileChunk
		if err := link.ReadFrame(r.Stream, &c); err != nil {
			return 0, err
		}
		if c.GetError() != "" {
			return 0, errors.New(c.GetError())
		}
		r.rest, r.end = c.GetData(), c.GetEof()
	}
	n := copy(p, r.rest)
	r.rest = r.rest[n:]
	return n, nil
}

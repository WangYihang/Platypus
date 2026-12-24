package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Downloads and archives arrive whole or are seen to fail.

const readFrame = 256 << 10

// readServer serves the routes over TLS, with HTTP/2 when h2 is set, for
// an agent that answers a file or archive stream with onRead.
func readServer(t *testing.T, h2 bool, onRead func(v2pb.StreamType, *v2pb.FileReadRequest, io.ReadWriteCloser)) (*archiveTestAgent, *httptest.Server) {
	t.Helper()
	a := readAgent(t, onRead)
	return a, tlsServer(t, h2, a.registerArchiveRoutes)
}

// readAgent answers a file or archive stream with onRead, and a stat with
// a.mtime.
func readAgent(t *testing.T, onRead func(v2pb.StreamType, *v2pb.FileReadRequest, io.ReadWriteCloser)) *archiveTestAgent {
	t.Helper()
	a := setupArchiveAgentWithRead(t, "agent-r", nil)
	agentConn, serverConn := net.Pipe()
	sess, err := link.NewServerSession(serverConn)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := link.NewClientSession(agentConn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Close(); agent.Close() })
	a.svc.Register("agent-r", sess)
	go func() {
		for {
			hdr, s, err := agent.Accept()
			if err != nil {
				return
			}
			if hdr.Type == v2pb.StreamType_STREAM_TYPE_RPC {
				go a.answerStat(s)
				continue
			}
			var req v2pb.FileReadRequest
			if hdr.Type == v2pb.StreamType_STREAM_TYPE_FILE_READ {
				_ = proto.Unmarshal(hdr.Metadata, &req)
			}
			go func() {
				defer s.Close()
				onRead(hdr.Type, &req, s)
			}()
		}
	}()
	return a
}

func (a *archiveTestAgent) answerStat(s io.ReadWriteCloser) {
	defer s.Close()
	if err := link.ReadFrame(s, &v2pb.RpcRequest{}); err != nil {
		return
	}
	_ = link.WriteFrame(s, &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Stat{Stat: &v2pb.StatResponse{
		Entry: &v2pb.FileEntry{MtimeUnixNano: a.mtime.Load()},
	}}})
}

func tlsServer(t *testing.T, h2 bool, routes func(*gin.Engine)) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(gin.Recovery())
	routes(r)
	srv := httptest.NewUnstartedServer(r)
	srv.EnableHTTP2 = h2
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func get(ctx context.Context, t *testing.T, a *archiveTestAgent, srv *httptest.Server, route, rng string) *http.Response {
	t.Helper()
	method, body := http.MethodGet, ""
	if route == "/fs/archive" {
		method, body = http.MethodPost, `{"paths":["/big"],"format":"tar"}`
	} else {
		route += "?path=/big"
	}
	req, _ := http.NewRequestWithContext(ctx, method, srv.URL+a.fixture.URL(route), strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
	req.Header.Set("Content-Type", "application/json")
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// sendFile answers a read of a file with this content as sys-files-read
// does, but breaks off without the last chunk after limit bytes.
func sendFile(s io.Writer, req *v2pb.FileReadRequest, content []byte, limit int64) error {
	size := int64(len(content))
	if err := link.WriteFrame(s, &v2pb.FileReadResponse{Size: size}); err != nil {
		return err
	}
	end := size
	if req.Length > 0 {
		end = min(end, req.Offset+req.Length)
	}
	for pos := req.Offset; ; {
		n := min(readFrame, end-pos)
		if pos-req.Offset+n > limit {
			return nil
		}
		if err := link.WriteFrame(s, &v2pb.FileChunk{Data: content[pos : pos+n], Eof: pos+n == end}); err != nil {
			return err
		}
		if pos += n; pos == end {
			return nil
		}
	}
}

// Agents of today end a stream after 60 to 95 MiB; a larger file is read
// in several.
func TestFileRead_LargerThanOneStream(t *testing.T) {
	content := bytes.Repeat([]byte("0123456789abcde"), (70<<20)/15)
	a, srv := readServer(t, true, func(_ v2pb.StreamType, req *v2pb.FileReadRequest, s io.ReadWriteCloser) {
		_ = sendFile(s, req, content, 60<<20)
	})
	for _, c := range []struct {
		rng  string
		want []byte
	}{{"", content}, {"bytes=5-", content[5:]}, {"bytes=-41000000", content[len(content)-41000000:]}} {
		got, err := io.ReadAll(get(context.Background(), t, a, srv, "/fs/read", c.rng).Body)
		if err != nil || sha256.Sum256(got) != sha256.Sum256(c.want) {
			t.Errorf("range %q: %d bytes, %v; want %d with the same checksum", c.rng, len(got), err, len(c.want))
		}
	}
	if f := a.recorder.waitFinals(t, 1); f[0].Status != storage.TransferStatusDone {
		t.Errorf("transfer: %+v", f[0])
	}
}

func TestFileRead_NoCleanEndForCutData(t *testing.T) {
	content := make([]byte, 4*readFrame)
	head := func(typ v2pb.StreamType, s io.Writer) {
		if typ == v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE {
			_ = link.WriteFrame(s, &v2pb.FileArchiveResponse{})
		} else {
			_ = link.WriteFrame(s, &v2pb.FileReadResponse{Size: int64(len(content))})
		}
		_ = link.WriteFrame(s, &v2pb.FileChunk{Data: content[:readFrame]})
	}
	cases := []struct {
		name, route, rng string
		last             *v2pb.FileChunk
	}{
		{"file, no last chunk", "/fs/read", "", nil},
		{"file, agent error", "/fs/read", "", &v2pb.FileChunk{Eof: true, Error: "input/output error"}},
		{"file got shorter", "/fs/read", "", &v2pb.FileChunk{Eof: true}},
		{"archive, no last chunk", "/fs/archive", "", nil},
		{"archive, agent error", "/fs/archive", "", &v2pb.FileChunk{Eof: true, Error: "input/output error"}},
		{"range, no last chunk", "/fs/read", "bytes=0-", nil}, // makes no transfer row
	}
	for version, h2 := range map[string]bool{"http1": false, "http2": true} {
		last := make(chan *v2pb.FileChunk, 1)
		a, srv := readServer(t, h2, func(typ v2pb.StreamType, _ *v2pb.FileReadRequest, s io.ReadWriteCloser) {
			head(typ, s)
			if ch := <-last; ch != nil {
				_ = link.WriteFrame(s, ch)
			}
		})
		rows := 0
		for _, c := range cases {
			t.Run(version+"/"+c.name, func(t *testing.T) {
				last <- c.last
				resp := get(context.Background(), t, a, srv, c.route, c.rng)
				if n, err := io.Copy(io.Discard, resp.Body); err == nil {
					t.Errorf("clean end after %d bytes, status %d", n, resp.StatusCode)
				}
				if c.rng != "" {
					return
				}
				rows++
				if f := a.recorder.waitFinals(t, rows)[rows-1]; f.Status != storage.TransferStatusFailed || f.Error == "" {
					t.Errorf("transfer: %+v", f)
				}
			})
		}
	}
}

// A client that goes away must not leave the agent waiting for the server
// to read on: each such stream holds an instance of the plugin.
func TestFileRead_AbortFreesTheAgent(t *testing.T) {
	for name, features := range map[string][]string{
		"old agent": nil,
		"new agent": {plugincompat.FeatureFileReadStops},
	} {
		t.Run(name, func(t *testing.T) {
			content := make([]byte, 24<<20)
			done := make(chan error, 1)
			a, srv := readServer(t, true, func(_ v2pb.StreamType, req *v2pb.FileReadRequest, s io.ReadWriteCloser) {
				if features != nil { // what the agent's closeWithPeer does
					go func() { _, _ = io.Copy(io.Discard, s); _ = s.Close() }()
				}
				done <- sendFile(s, req, content, 1<<40)
			})
			if err := a.fixture.DB.Hosts().SetAgentSupport(context.Background(), "agent-r",
				&plugincompat.Advertisement{Features: features}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			resp := get(ctx, t, a, srv, "/fs/read", "")
			_, _ = io.CopyN(io.Discard, resp.Body, readFrame)
			cancel()
			select {
			case <-done:
			case <-time.After(15 * time.Second):
				t.Fatal("the agent still waits")
			}
			if f := a.recorder.waitFinals(t, 1); f[0].Status != storage.TransferStatusCanceled {
				t.Errorf("transfer: %+v", f[0])
			}
		})
	}
}

// An agent that sends more than was asked for: nothing of it is passed on.
func TestFileRead_MoreThanAskedFor(t *testing.T) {
	a, srv := readServer(t, true, func(_ v2pb.StreamType, _ *v2pb.FileReadRequest, s io.ReadWriteCloser) {
		_ = link.WriteFrame(s, &v2pb.FileReadResponse{Size: 4 * readFrame})
		_ = link.WriteFrame(s, &v2pb.FileChunk{Data: make([]byte, readFrame)})
	})
	req, _ := http.NewRequest(http.MethodGet, srv.URL+a.fixture.URL("/fs/read?path=/big"), nil)
	req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
	req.Header.Set("Range", "bytes=0-9")
	resp, err := srv.Client().Do(req)
	if err != nil {
		return // cut before its first byte
	}
	defer func() { _ = resp.Body.Close() }()
	if b, err := io.ReadAll(resp.Body); err == nil || len(b) != 0 {
		t.Errorf("%d with %d bytes, %v; want no data and no clean end", resp.StatusCode, len(b), err)
	}
}

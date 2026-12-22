package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What /fs/write and /fs/upload refuse, and that neither reports a
// write that did not arrive whole (#567).

var writeRoutes = []string{"/fs/write?path=/dst", "/fs/upload?path=/dst"}

// writeServer serves both routes for an agent that answers with onWrite;
// opened counts the write streams it got.
func writeServer(t *testing.T, onWrite func(io.ReadWriteCloser)) (a *uploadTestAgent, url string, opened *int) {
	t.Helper()
	opened = new(int)
	a = setupUploadAgent(t, "agent-w", func(_ *v2pb.FileWriteRequest, s io.ReadWriteCloser) {
		*opened++
		defer s.Close()
		onWrite(s)
	})
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerRoutes(r)
	RegisterV2FileRoutes(r, a.svc, a.fixture.RBAC)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return a, srv.URL, opened
}

// put sends body (its size unknown when it is a plain io.Reader).
func put(t *testing.T, a *uploadTestAgent, url string, body io.Reader) (status int, text string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, url, body)
	req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// takeAll answers a write as a working agent does.
func takeAll(s io.ReadWriteCloser) {
	_ = link.WriteFrame(s, &v2pb.FileWriteResponse{})
	var n int64
	for {
		var ch v2pb.FileChunk
		if link.ReadFrame(s, &ch) != nil {
			return
		}
		n += int64(len(ch.Data))
		if ch.Eof {
			break
		}
	}
	_ = link.WriteFrame(s, &v2pb.FileWriteResult{BytesWritten: n})
}

func TestFileWrite_RefusesWhatTheHostWouldDoWrong(t *testing.T) {
	large := make([]byte, operations.MaxWriteOldAgent+1)
	type req struct {
		name  string
		query string
		body  func() io.Reader
		want  int
		text  string
	}
	fits := req{"up to the limit", "", func() io.Reader { return bytes.NewReader(large[:operations.MaxWriteOldAgent]) }, 200, ""}
	big := func(want int, text string) req {
		return req{"over the limit", "", func() io.Reader { return bytes.NewReader(large) }, want, text}
	}
	unknown := func(want int, text string) req {
		return req{"unknown size", "", func() io.Reader { return io.MultiReader(bytes.NewReader(large)) }, want, text}
	}
	appends := func(want int, text string) req {
		return req{"append", "&append=true", func() io.Reader { return strings.NewReader("x") }, want, text}
	}

	for _, host := range []struct {
		name     string
		features []string
		plugin   string
		reqs     []req
	}{
		{"old agent, old plugin", nil, "1.0.1", []req{
			fits, big(413, "upgrade the agent"), unknown(400, "Content-Length"), appends(501, "upgrade the agent"),
		}},
		{"old agent, new plugin", nil, "1.0.2", []req{
			fits, big(200, ""), unknown(200, ""), appends(501, "upgrade the agent"),
		}},
		{"new agent, old plugin", []string{plugincompat.FeatureStreamResultsFreed, plugincompat.FeatureFileWriteAppend}, "1.0.1", []req{
			fits, big(200, ""), unknown(200, ""), appends(200, ""),
		}},
	} {
		t.Run(host.name, func(t *testing.T) {
			a, srv, opened := writeServer(t, takeAll)
			ctx := context.Background()
			if host.features != nil {
				adv := &plugincompat.Advertisement{Features: host.features}
				if err := a.fixture.DB.Hosts().SetAgentSupport(ctx, "agent-w", adv); err != nil {
					t.Fatal(err)
				}
			}
			reported := []storage.ReportedPlugin{{PluginID: "com.platypus.sys-files-write", Version: host.plugin, Enabled: true}}
			if err := a.fixture.DB.HostPlugins().ReplaceReported(ctx, a.fixture.HostID(t), reported, time.Now()); err != nil {
				t.Fatal(err)
			}
			for _, route := range writeRoutes {
				for _, r := range host.reqs {
					before := *opened
					status, text := put(t, a, srv+a.fixture.URL(route+r.query), r.body())
					if status != r.want || !strings.Contains(text, r.text) {
						t.Errorf("%s, %s: %d %s; want %d with %q", route, r.name, status, text, r.want, r.text)
					}
					// Opening the stream already empties the file.
					if r.want != 200 && *opened != before {
						t.Errorf("%s, %s: refused, but the agent had opened the file", route, r.name)
					}
				}
			}
		})
	}
}

func TestFileWrite_NoSuccessForAnIncompleteFile(t *testing.T) {
	for _, agent := range []struct {
		name string
		do   func(io.ReadWriteCloser)
		want string
	}{
		{"wrote less", func(s io.ReadWriteCloser) {
			_ = link.WriteFrame(s, &v2pb.FileWriteResponse{})
			for {
				var ch v2pb.FileChunk
				if link.ReadFrame(s, &ch) != nil || ch.Eof {
					break
				}
			}
			_ = link.WriteFrame(s, &v2pb.FileWriteResult{BytesWritten: 7})
		}, "7 of 5242880 bytes"},
		// Stops reading: the server must not wait on the full window.
		{"gave up early", func(s io.ReadWriteCloser) {
			_ = link.WriteFrame(s, &v2pb.FileWriteResponse{})
			_ = link.WriteFrame(s, &v2pb.FileWriteResult{Error: "no space left on device"})
		}, "no space left on device; the file on the host is incomplete"},
		{"crashed", func(s io.ReadWriteCloser) {
			_ = link.WriteFrame(s, &v2pb.FileWriteResponse{})
		}, "the file on the host is incomplete"},
	} {
		t.Run(agent.name, func(t *testing.T) {
			a, srv, _ := writeServer(t, agent.do)
			for _, route := range writeRoutes {
				status, text := put(t, a, srv+a.fixture.URL(route), bytes.NewReader(make([]byte, 5<<20)))
				var body struct{ Error string }
				_ = json.Unmarshal([]byte(text), &body)
				if status != http.StatusBadGateway || !strings.Contains(body.Error, agent.want) {
					t.Errorf("%s: %d %s; want 502 with %q", route, status, text, agent.want)
				}
			}
			if f := a.recorder.finals; len(f) != 1 || f[0].Status != storage.TransferStatusFailed {
				t.Errorf("transfer ended as %+v, want one failed", f)
			}
		})
	}
}

// A body that breaks off must not reach the agent as a finished file.
func TestFileWrite_BrokenOffBodyIsNotFinished(t *testing.T) {
	for _, route := range writeRoutes {
		eof := make(chan bool, 1)
		a, srv, _ := writeServer(t, func(s io.ReadWriteCloser) {
			_ = link.WriteFrame(s, &v2pb.FileWriteResponse{})
			for {
				var ch v2pb.FileChunk
				if link.ReadFrame(s, &ch) != nil {
					eof <- false
					return
				}
				if ch.Eof {
					eof <- true
					return
				}
			}
		})
		req, _ := http.NewRequest(http.MethodPut, srv+a.fixture.URL(route),
			io.MultiReader(strings.NewReader("half"), brokenReader{}))
		req.ContentLength = 8
		req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
			t.Errorf("%s: want the request to break off", route)
		}
		select {
		case finished := <-eof:
			if finished {
				t.Errorf("%s: the agent was told that the cut file is complete", route)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: the agent's stream stayed open", route)
		}
	}
}

// Small pieces of the body go to the agent as full frames.
func TestReadUploadChunk(t *testing.T) {
	buf := make([]byte, 8)
	body := iotest.OneByteReader(strings.NewReader("0123456789"))
	if n, err := readUploadChunk(body, buf); n != 8 || err != nil {
		t.Errorf("first chunk: %d, %v", n, err)
	}
	if n, err := readUploadChunk(body, buf); n != 2 || !errors.Is(err, io.EOF) {
		t.Errorf("last chunk: %d, %v; want 2, EOF", n, err)
	}
	if n, err := readUploadChunk(io.MultiReader(strings.NewReader("half"), brokenReader{}), buf); n != 4 || errors.Is(err, io.EOF) {
		t.Errorf("broken body: %d, %v; want 4 and not EOF", n, err)
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

package api

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// endless is a body without a declared length that counts what is read.
type endless struct{ read int64 }

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	if e.read == 0 {
		copy(p, `{"username":"`)
	}
	e.read += int64(len(p))
	return len(p), nil
}

// bodyServer serves limitBodies in front of a route that ignores a body
// it cannot parse, one that reads it all, and an upload.
func bodyServer(t *testing.T, timeout time.Duration, h2 bool) (*httptest.Server, *int) {
	t.Helper()
	ran := 0
	engine := gin.New()
	engine.Use(gin.Recovery(), limitBodies(timeout))
	engine.POST("/optional", func(c *gin.Context) {
		var body struct{ Username string }
		_ = c.ShouldBindJSON(&body)
		ran++
		c.JSON(http.StatusOK, gin.H{"username": body.Username})
	})
	engine.POST("/long", func(c *gin.Context) {
		n, err := io.Copy(io.Discard, c.Request.Body)
		if err != nil {
			t.Error(err)
		}
		for range 4 { // well past the deadline of the body
			time.Sleep(timeout / 2)
			_, _ = fmt.Fprintf(c.Writer, "%d\n", n)
			c.Writer.Flush()
		}
		if err := c.Request.Context().Err(); err != nil {
			t.Errorf("the request ended while it was answered: %v", err)
		}
	})
	whole := func(c *gin.Context) {
		n, err := io.Copy(io.Discard, c.Request.Body)
		c.String(http.StatusOK, "%d %v", n, err)
	}
	engine.PUT("/api/v1/projects/:pid/agents/:agent_id/fs/write", whole)
	engine.PUT("/api/v1/projects/:pid/agents/:agent_id/fs/upload", func(c *gin.Context) { c.Status(http.StatusForbidden) })
	engine.POST("/api/v1/projects/:pid/agents/:agent_id/plugins", whole)
	srv := httptest.NewUnstartedServer(engine)
	srv.EnableHTTP2 = h2
	if h2 {
		srv.StartTLS()
	} else {
		srv.Start()
	}
	t.Cleanup(srv.Close)
	return srv, &ran
}

func send(t *testing.T, srv *httptest.Server, method, path string, body io.Reader) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, strings.TrimSpace(string(b))
}

const tooLargeAnswer = `{"error":"request body too large: this server takes 1 MiB (--max-request-size)","code":"too_large"}`

func TestLimitBodies(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("h2=%v", h2), func(t *testing.T) {
			srv, ran := bodyServer(t, time.Minute, h2)
			if code, body := send(t, srv, "POST", "/optional", strings.NewReader(`{"username":"a"}`)); code != 200 || body != `{"username":"a"}` {
				t.Errorf("small body: %d %s", code, body)
			}
			*ran = 0
			big := `{"username":"` + strings.Repeat("a", defaultBodyLimit) + `"}`
			if code, body := send(t, srv, "POST", "/optional", strings.NewReader(big)); code != 413 || body != tooLargeAnswer {
				t.Errorf("declared: %d %s", code, body)
			}
			// Without a length the limit shows while the handler reads, and
			// the handler does not go on.
			if code, body := send(t, srv, "POST", "/optional", io.LimitReader(&endless{}, 2*defaultBodyLimit)); code != 413 || body != tooLargeAnswer {
				t.Errorf("undeclared: %d %s", code, body)
			}
			if *ran != 0 {
				t.Errorf("the handler went on %d times", *ran)
			}
			const file = 5 << 20
			for _, r := range []struct{ method, path string }{
				{"PUT", "/api/v1/projects/p/agents/a/fs/write"}, {"POST", "/api/v1/projects/p/agents/a/plugins"},
			} {
				if code, body := send(t, srv, r.method, r.path, bytes.NewReader(make([]byte, file))); code != 200 || body != fmt.Sprintf("%d <nil>", file) {
					t.Errorf("%s: %d %s", r.path, code, body)
				}
			}
		})
	}
}

// --max-request-size sets the limit of the routes without one of their own.
func TestMaxRequestSize(t *testing.T) {
	SetMaxRequestSize(3 << 20)
	defer SetMaxRequestSize(0)
	srv, _ := bodyServer(t, time.Minute, false)
	body := func(size int) io.Reader { return strings.NewReader(strings.Repeat(" ", size-2) + "{}") }
	if code, got := send(t, srv, "POST", "/optional", body(3<<20)); code != 200 {
		t.Errorf("at the limit: %d %s", code, got)
	}
	if code, got := send(t, srv, "POST", "/optional", body(3<<20+1)); code != 413 || !strings.Contains(got, "3 MiB (--max-request-size)") {
		t.Errorf("over the limit: %d %s", code, got)
	}
	const file = 5 << 20
	if code, got := send(t, srv, "PUT", "/api/v1/projects/p/agents/a/fs/write", body(file)); code != 200 || got != fmt.Sprintf("%d <nil>", file) {
		t.Errorf("a file for a host: %d %s", code, got)
	}
}

func TestLimitBodiesReadsNoMoreThanTheLimit(t *testing.T) {
	engine := gin.New()
	engine.Use(limitBodies(time.Minute))
	engine.POST("/api/v1/auth/login", func(c *gin.Context) {
		var body struct{ Username string }
		_ = c.ShouldBindJSON(&body)
		t.Error("the handler went on")
	})
	body := &endless{}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/auth/login", body))
	if w.Code != 413 || body.read > 2*signInBodyLimit {
		t.Errorf("%d after %d bytes", w.Code, body.read)
	}
}

// A body that comes a byte at a time is cut off.
func TestSlowBodyIsCutOff(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("h2=%v", h2), func(t *testing.T) {
			srv, ran := bodyServer(t, 200*time.Millisecond, h2)
			pr, pw := io.Pipe()
			stop := make(chan struct{})
			defer close(stop)
			go func() {
				_, _ = pw.Write([]byte(`{"username":"`))
				for {
					select {
					case <-stop:
						_ = pw.Close()
						return
					case <-time.After(20 * time.Millisecond):
						_, _ = pw.Write([]byte("a"))
					}
				}
			}()
			start := time.Now()
			if code, body := send(t, srv, "POST", "/optional", pr); code != 408 || body != `{"error":"request body took too long","code":"request_timeout"}` {
				t.Errorf("%d %s", code, body)
			}
			if took := time.Since(start); took > 5*time.Second || *ran != 0 {
				t.Errorf("took %v, handler went on %d times", took, *ran)
			}
		})
	}
}

// A refused upload is answered even if the rest of it never comes.
func TestRefusedUploadIsAnswered(t *testing.T) {
	srv, _ := bodyServer(t, 100*time.Millisecond, false)
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _ = fmt.Fprint(conn, "PUT /api/v1/projects/p/agents/a/fs/upload HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\nstart")
	if resp, err := http.ReadResponse(bufio.NewReader(conn), nil); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("%v, %v", resp, err)
	}
}

// The deadline is that of the body: an answer may take longer, and the
// connection serves the next request.
func TestBodyDeadlineEndsWithTheBody(t *testing.T) {
	const timeout = 200 * time.Millisecond
	for _, h2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("h2=%v", h2), func(t *testing.T) {
			srv, _ := bodyServer(t, timeout, h2)
			for name, body := range map[string]io.Reader{
				"declared": strings.NewReader("abc"), "undeclared": io.LimitReader(&endless{}, 3), "none": nil,
			} {
				code, got := send(t, srv, "POST", "/long", body)
				if code != 200 || strings.Count(got, "\n") != 3 {
					t.Errorf("%s: %d %q", name, code, got)
				}
			}
		})
	}
	srv, _ := bodyServer(t, timeout, false)
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	for i := range 2 {
		_, _ = fmt.Fprintf(conn, "POST /optional HTTP/1.1\r\nHost: x\r\nContent-Length: 16\r\n\r\n{\"username\":\"a\"}")
		resp, err := http.ReadResponse(r, nil)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("request %d on the connection: %v", i, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		time.Sleep(2 * timeout)
	}
}

package api

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
)

type readerFunc func(p []byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func setUploadIdle(t *testing.T, d time.Duration) {
	old := uploadIdle
	uploadIdle = d
	t.Cleanup(func() { uploadIdle = old })
}

// The server cancels a request whose body reached its deadline, which
// calls Stop before Read is back: it was silence nevertheless.
func TestUploadBody_SilenceIsNoCancel(t *testing.T) {
	setUploadIdle(t, 20*time.Millisecond)
	read := func(wait time.Duration) error {
		b := &uploadBody{conn: http.NewResponseController(httptest.NewRecorder())}
		b.r = readerFunc(func([]byte) (int, error) {
			time.Sleep(wait)
			b.Stop()
			return 0, os.ErrDeadlineExceeded
		})
		_, err := b.Read(make([]byte, 1))
		return err
	}
	if err := read(2 * uploadIdle); operations.KindOf(err) != apierror.CodeTimeout {
		t.Fatalf("after the deadline: %v", err)
	}
	if err := read(0); operations.KindOf(err) == apierror.CodeTimeout {
		t.Fatalf("stopped before the deadline: %v", err)
	}
}

// Only waiting for the client counts, not the time in which the server
// does not read because the host is slow.
func TestUploadBody_SlowHostIsNoSilence(t *testing.T) {
	setUploadIdle(t, 300*time.Millisecond)
	for _, http2 := range []bool{false, true} {
		paused := make(chan struct{})
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b := &uploadBody{r: r.Body, conn: http.NewResponseController(w)}
			_, err := io.ReadFull(b, make([]byte, 5))
			time.Sleep(2 * uploadIdle)
			close(paused)
			if err == nil {
				_, err = io.ReadFull(b, make([]byte, 5))
			}
			if err != nil || (r.ProtoMajor == 2) != http2 {
				http.Error(w, fmt.Sprintf("%s: %v", r.Proto, err), http.StatusTeapot)
			}
		}))
		srv.EnableHTTP2 = http2
		srv.StartTLS()
		pr, pw := io.Pipe()
		go func() {
			_, _ = pw.Write([]byte("first"))
			<-paused
			_, _ = pw.Write([]byte("other"))
			_ = pw.Close()
		}()
		req, _ := http.NewRequest(http.MethodPut, srv.URL, pr)
		req.ContentLength = 10
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		msg, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		srv.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("http2 %v: %s", http2, msg)
		}
	}
}

// A read that was broken off ends the context of its connection, so the next
// request must not come on it: it would be canceled from the start.
func TestUploadBody_BrokenReadIsTheLastOfItsConnection(t *testing.T) {
	const route = "/api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id" // streamed, see bodyRules
	for name, c := range map[string]struct {
		first string // of ten bytes; the rest comes after the read has failed
		idle  time.Duration
		read  func(b *uploadBody, r io.Reader, p []byte) (int, error)
	}{
		"stopped as the last byte was read": {"0123456789", time.Minute, func(b *uploadBody, r io.Reader, p []byte) (int, error) {
			n, err := r.Read(p)
			if err == io.EOF {
				b.Stop()
			}
			return n, err
		}},
		"stopped before the last byte came": {"01234", time.Minute, func(b *uploadBody, r io.Reader, p []byte) (int, error) {
			if len(p) == 5 {
				b.Stop()
			}
			return r.Read(p)
		}},
		"silence": {"01234", 20 * time.Millisecond, func(_ *uploadBody, r io.Reader, p []byte) (int, error) { return r.Read(p) }},
	} {
		t.Run(name, func(t *testing.T) {
			setUploadIdle(t, c.idle)
			failed := make(chan struct{})
			e := gin.New()
			e.Use(limitBodies(time.Minute))
			e.PUT(route, func(g *gin.Context) {
				b := newUploadBody(g)
				r := b.r
				b.r = readerFunc(func(p []byte) (int, error) { return c.read(b, r, p) })
				_, _ = io.ReadFull(b, make([]byte, 10))
				<-g.Request.Context().Done()
				close(failed)
				g.Status(http.StatusGone)
			})
			e.GET("/next", func(g *gin.Context) {
				if g.Request.Context().Err() != nil {
					g.Status(http.StatusInternalServerError)
				}
			})
			srv := httptest.NewServer(e)
			defer srv.Close()

			var conn net.Conn
			var answers *bufio.Reader
			dial := func() {
				var err error
				if conn, err = net.Dial("tcp", srv.Listener.Addr().String()); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = conn.Close() })
				answers = bufio.NewReader(conn)
			}
			answer := func(want int) *http.Response {
				t.Helper()
				resp, err := http.ReadResponse(answers, nil)
				if err != nil {
					t.Fatal(err)
				}
				_ = resp.Body.Close()
				if resp.StatusCode != want {
					t.Errorf("%d, want %d", resp.StatusCode, want)
				}
				return resp
			}
			dial()
			_, _ = fmt.Fprintf(conn, "PUT /api/v1/projects/p/agents/a/fs/uploads/u HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\n%s", c.first)
			<-failed
			_, _ = io.WriteString(conn, "0123456789"[len(c.first):])
			if answer(http.StatusGone).Close {
				dial() // as every client does
			}
			_, _ = io.WriteString(conn, "GET /next HTTP/1.1\r\nHost: x\r\n\r\n")
			answer(http.StatusOK)
		})
	}
}

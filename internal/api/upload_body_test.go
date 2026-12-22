package api

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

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

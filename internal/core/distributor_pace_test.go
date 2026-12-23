package core

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/iotest"
	"time"
)

// zeros is a body without an end of its own, so that no buffer takes all.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func paced(t *testing.T, body io.Reader, size int64, pace downloadPace) (addr string, ended chan error) {
	t.Helper()
	ended = make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		ended <- sendArtifact(w, body, size, false, pace)
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String(), ended
}

// A client that takes nothing, or too little, does not keep the download.
func TestSlowDownloadEnds(t *testing.T) {
	const size = 1 << 40
	for name, tc := range map[string]struct {
		pace  downloadPace
		reads bool
	}{
		"takes nothing":   {pace: downloadPace{stall: 200 * time.Millisecond, start: time.Hour, bytesPerSecond: 1 << 20}},
		"takes too long":  {pace: downloadPace{stall: time.Hour, start: 300 * time.Millisecond, bytesPerSecond: size}, reads: true},
		"stalls for good": {pace: downloadPace{stall: time.Hour, start: 300 * time.Millisecond, bytesPerSecond: size}},
	} {
		t.Run(name, func(t *testing.T) {
			addr, ended := paced(t, io.LimitReader(zeros{}, size), size, tc.pace)
			conn, err := net.Dial("tcp", addr)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			if tc.reads {
				go func() { _, _ = io.Copy(io.Discard, conn) }()
			}
			select {
			case err := <-ended:
				if err == nil {
					t.Error("it was sent whole")
				}
			case <-time.After(10 * time.Second):
				t.Error("it goes on")
			}
		})
	}
}

// One that takes longer than a piece may take is not cut, and the connection
// serves the next request after the deadlines of the first.
func TestSteadyDownloadIsWhole(t *testing.T) {
	want := bytes.Repeat([]byte("0123456789abcdef"), 6<<10)
	pace := downloadPace{stall: 300 * time.Millisecond, start: time.Hour, bytesPerSecond: 1 << 20}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = sendArtifact(w, &slowReader{r: bytes.NewReader(want), wait: 100 * time.Millisecond}, int64(len(want)), false, pace)
	}))
	defer srv.Close()
	for range 2 {
		start := time.Now()
		resp, err := srv.Client().Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%d bytes, %v", len(got), err)
		}
		if took := time.Since(start); took < pace.stall {
			t.Fatalf("took %s, too short to test anything", took)
		}
		time.Sleep(2 * pace.stall)
	}
}

type slowReader struct {
	r    io.Reader
	wait time.Duration
}

func (s *slowReader) Read(p []byte) (int, error) {
	time.Sleep(s.wait)
	return s.r.Read(p[:min(len(p), 16<<10)])
}

// Of a download that breaks in the store, the client sees that it broke, also
// when it is compressed and nobody knows its length.
func TestBrokenDownloadIsAnError(t *testing.T) {
	broken := io.MultiReader(io.LimitReader(rand.Reader, 200<<10), iotest.ErrReader(errors.New("the store is gone")))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		if err := sendArtifact(w, broken, 1<<20, true, defaultDownloadPace); err == nil {
			t.Error("sendArtifact says it was sent")
		}
	}))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip") // so that Go does not unpack it
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return // broken before the first piece left
	}
	defer func() { _ = resp.Body.Close() }()
	if n, err := io.Copy(io.Discard, resp.Body); err == nil {
		t.Errorf("the client got %d bytes and takes them for all", n)
	}
}

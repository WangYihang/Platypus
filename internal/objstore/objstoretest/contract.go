package objstoretest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/objstore"
)

// Contract runs the behaviour every Store must have. s must be empty.
func Contract(t *testing.T, s objstore.Store) {
	t.Run("RoundTrip", func(t *testing.T) { testRoundTrip(t, s) })
	t.Run("Missing", func(t *testing.T) { testMissing(t, s) })
	t.Run("Overwrite", func(t *testing.T) { testOverwrite(t, s) })
	t.Run("UnknownSize", func(t *testing.T) { testUnknownSize(t, s) })
	t.Run("ShortContent", func(t *testing.T) { testShortContent(t, s) })
	t.Run("Ranges", func(t *testing.T) { testRanges(t, s) })
	t.Run("Delete", func(t *testing.T) { testDelete(t, s) })
	t.Run("List", func(t *testing.T) { testList(t, s) })
	t.Run("InvalidKeys", func(t *testing.T) { testInvalidKeys(t, s) })
	t.Run("CancelledPut", func(t *testing.T) { testCancelledPut(t, s) })
	t.Run("ConcurrentPuts", func(t *testing.T) { testConcurrentPuts(t, s) })
	t.Run("ServeContent", func(t *testing.T) { testServeContent(t, s) })
	t.Run("Metadata", func(t *testing.T) { testMetadata(t, s) })
}

func put(t *testing.T, s objstore.Store, key, body string) {
	t.Helper()
	if _, err := s.Put(context.Background(), key, strings.NewReader(body), int64(len(body)), objstore.PutOptions{}); err != nil {
		t.Fatalf("put %s: %v", key, err)
	}
}

func get(t *testing.T, s objstore.Store, key string, rng *objstore.Range) string {
	t.Helper()
	r, _, err := s.Get(context.Background(), key, rng)
	if err != nil {
		t.Fatalf("get %s: %v", key, err)
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read %s: %v", key, err)
	}
	return string(b)
}

func testRoundTrip(t *testing.T, s objstore.Store) {
	ctx := context.Background()
	info, err := s.Put(ctx, "rt/a/b.txt", strings.NewReader("hello"), 5, objstore.PutOptions{ContentType: "text/plain"})
	if err != nil || info.Size != 5 || info.Key != "rt/a/b.txt" {
		t.Fatalf("put = %+v, %v", info, err)
	}
	if got := get(t, s, "rt/a/b.txt", nil); got != "hello" {
		t.Fatalf("get = %q", got)
	}
	st, err := s.Stat(ctx, "rt/a/b.txt")
	if err != nil || st.Size != 5 || st.ModTime.IsZero() {
		t.Fatalf("stat = %+v, %v", st, err)
	}
	if _, err := s.Put(ctx, "rt/empty", strings.NewReader(""), 0, objstore.PutOptions{}); err != nil {
		t.Fatalf("put empty: %v", err)
	}
	if got := get(t, s, "rt/empty", nil); got != "" {
		t.Fatalf("empty = %q", got)
	}
}

func testMissing(t *testing.T, s objstore.Store) {
	ctx := context.Background()
	if _, _, err := s.Get(ctx, "missing/x", nil); !errors.Is(err, objstore.ErrNotExist) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("get missing: %v", err)
	}
	if _, err := s.Stat(ctx, "missing/x"); !errors.Is(err, objstore.ErrNotExist) {
		t.Errorf("stat missing: %v", err)
	}
	put(t, s, "missing/dir/file", "x")
	if _, err := s.Stat(ctx, "missing/dir"); !errors.Is(err, objstore.ErrNotExist) {
		t.Errorf("a key's parent is not an object: %v", err)
	}
}

func testOverwrite(t *testing.T, s objstore.Store) {
	put(t, s, "ow/k", "first version")
	put(t, s, "ow/k", "v2")
	if got := get(t, s, "ow/k", nil); got != "v2" {
		t.Fatalf("after overwrite = %q", got)
	}
}

func testUnknownSize(t *testing.T, s objstore.Store) {
	body := strings.Repeat("0123456789", 1000)
	info, err := s.Put(context.Background(), "us/k", io.MultiReader(strings.NewReader(body)), -1, objstore.PutOptions{})
	if err != nil || info.Size != int64(len(body)) {
		t.Fatalf("put = %+v, %v", info, err)
	}
	if got := get(t, s, "us/k", nil); got != body {
		t.Fatal("content differs")
	}
}

func testShortContent(t *testing.T, s objstore.Store) {
	_, err := s.Put(context.Background(), "short/k", strings.NewReader("abc"), 10, objstore.PutOptions{})
	if err == nil {
		t.Fatal("put with less content than size succeeded")
	}
	if _, err := s.Stat(context.Background(), "short/k"); !errors.Is(err, objstore.ErrNotExist) {
		t.Fatalf("partial object visible: %v", err)
	}
}

func testRanges(t *testing.T, s objstore.Store) {
	put(t, s, "rg/k", "0123456789")
	cases := []struct {
		off, n int64
		want   string
	}{
		{0, -1, "0123456789"}, {3, 4, "3456"}, {7, -1, "789"}, {0, 1, "0"},
		{9, 100, "9"}, {10, -1, ""}, {4, 0, ""},
	}
	for _, c := range cases {
		if got := get(t, s, "rg/k", &objstore.Range{Offset: c.off, Length: c.n}); got != c.want {
			t.Errorf("range %d+%d = %q, want %q", c.off, c.n, got, c.want)
		}
	}
	_, info, err := s.Get(context.Background(), "rg/k", &objstore.Range{Offset: 3, Length: 2})
	if err != nil || info.Size != 10 {
		t.Errorf("ranged get info = %+v, %v; want the whole object's size", info, err)
	}
	if _, _, err := s.Get(context.Background(), "rg/k", &objstore.Range{Offset: 11, Length: -1}); err == nil {
		t.Error("range past the end accepted")
	}
}

func testDelete(t *testing.T, s objstore.Store) {
	ctx := context.Background()
	put(t, s, "del/k", "x")
	if err := s.Delete(ctx, "del/k"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stat(ctx, "del/k"); !errors.Is(err, objstore.ErrNotExist) {
		t.Fatalf("deleted object still there: %v", err)
	}
	if err := s.Delete(ctx, "del/k"); err != nil {
		t.Fatalf("deleting a missing key: %v", err)
	}
}

func listKeys(t *testing.T, s objstore.Store, prefix string) []string {
	t.Helper()
	var keys []string
	if err := s.List(context.Background(), prefix, func(i objstore.Info) error {
		keys = append(keys, fmt.Sprintf("%s:%d", i.Key, i.Size))
		return nil
	}); err != nil {
		t.Fatalf("list %q: %v", prefix, err)
	}
	sort.Strings(keys)
	return keys
}

func testList(t *testing.T, s objstore.Store) {
	for _, k := range []string{"ls/a", "ls/b/c", "ls/b/d/e", "lsx/f", "ls-g"} {
		put(t, s, k, k)
	}
	check := func(prefix string, want ...string) {
		t.Helper()
		if got := listKeys(t, s, prefix); strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("list %q = %v, want %v", prefix, got, want)
		}
	}
	check("ls/", "ls/a:4", "ls/b/c:6", "ls/b/d/e:8")
	check("ls/b", "ls/b/c:6", "ls/b/d/e:8")
	check("ls", "ls-g:4", "ls/a:4", "ls/b/c:6", "ls/b/d/e:8", "lsx/f:5")
	check("nothing/")
	stop := errors.New("stop")
	n := 0
	err := s.List(context.Background(), "ls/", func(objstore.Info) error { n++; return stop })
	if !errors.Is(err, stop) || n != 1 {
		t.Errorf("list did not stop on fn error: n=%d err=%v", n, err)
	}
}

func testInvalidKeys(t *testing.T, s objstore.Store) {
	for _, k := range []string{"", "/abs", "../up", "a/../b", "a//b", "a/./b", ".hidden", "a/.tmp-x", `a\b`, "a/"} {
		if _, err := s.Put(context.Background(), k, strings.NewReader("x"), 1, objstore.PutOptions{}); !errors.Is(err, objstore.ErrInvalidKey) {
			t.Errorf("put %q: %v, want ErrInvalidKey", k, err)
		}
		if _, _, err := s.Get(context.Background(), k, nil); !errors.Is(err, objstore.ErrInvalidKey) {
			t.Errorf("get %q: %v, want ErrInvalidKey", k, err)
		}
	}
}

func testCancelledPut(t *testing.T, s objstore.Store) {
	ctx, cancel := context.WithCancel(context.Background())
	r := &cancelAfter{n: 1 << 20, cancel: cancel}
	if _, err := s.Put(ctx, "cancel/k", r, -1, objstore.PutOptions{}); err == nil {
		t.Fatal("put survived a cancelled context")
	}
	if _, err := s.Stat(context.Background(), "cancel/k"); !errors.Is(err, objstore.ErrNotExist) {
		t.Fatalf("cancelled object visible: %v", err)
	}
}

// cancelAfter yields n zero bytes, then cancels and blocks on reads
// until the reader sees the error.
type cancelAfter struct {
	n      int
	cancel func()
}

func (c *cancelAfter) Read(p []byte) (int, error) {
	if c.n <= 0 {
		c.cancel()
		return 0, context.Canceled
	}
	if len(p) > c.n {
		p = p[:c.n]
	}
	clear(p)
	c.n -= len(p)
	return len(p), nil
}

func testConcurrentPuts(t *testing.T, s objstore.Store) {
	const writers = 6
	bodies := make([]string, writers)
	var wg sync.WaitGroup
	for i := range writers {
		bodies[i] = strings.Repeat(string(rune('a'+i)), 64<<10)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Put(context.Background(), "conc/k", strings.NewReader(bodies[i]), int64(len(bodies[i])), objstore.PutOptions{}); err != nil {
				t.Errorf("put: %v", err)
			}
		}()
	}
	wg.Wait()
	got := get(t, s, "conc/k", nil)
	for _, b := range bodies {
		if got == b {
			return
		}
	}
	t.Fatalf("object is a mix of concurrent writes (len %d)", len(got))
}

func testServeContent(t *testing.T, s objstore.Store) {
	body := strings.Repeat("abcdefghij", 100)
	put(t, s, "sc/k", body)
	var gets atomic.Int32
	counted := getCounter{Store: s, n: &gets}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rs := objstore.NewReadSeeker(r.Context(), counted, "sc/k", int64(len(body)))
		defer func() { _ = rs.Close() }()
		// Without a Content-Type ServeContent sniffs the first 512
		// bytes, which costs a second read.
		w.Header().Set("Content-Type", "text/plain")
		http.ServeContent(w, r, "k", time.Time{}, rs)
	}))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Range", "bytes=995-")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(b) != "fghij" {
		t.Fatalf("range response %d %q", resp.StatusCode, b)
	}
	if gets.Load() != 1 {
		t.Errorf("store gets = %d, want one ranged get", gets.Load())
	}
}

type getCounter struct {
	objstore.Store
	n *atomic.Int32
}

func (g getCounter) Get(ctx context.Context, key string, rng *objstore.Range) (io.ReadCloser, objstore.Info, error) {
	g.n.Add(1)
	return g.Store.Get(ctx, key, rng)
}

func testMetadata(t *testing.T, s objstore.Store) {
	sum := sha256.Sum256([]byte("meta"))
	hexSum := hex.EncodeToString(sum[:])
	if _, err := s.Put(context.Background(), "meta/k", bytes.NewReader([]byte("meta")), 4, objstore.PutOptions{SHA256: hexSum}); err != nil {
		t.Fatal(err)
	}
	st, err := s.Stat(context.Background(), "meta/k")
	if err != nil {
		t.Fatal(err)
	}
	if st.SHA256 != "" && st.SHA256 != hexSum {
		t.Errorf("sha256 metadata = %q, want %q or none", st.SHA256, hexSum)
	}
	if s.Backend() == objstore.BackendS3 && st.SHA256 != hexSum {
		t.Errorf("s3 dropped the sha256 metadata: %q", st.SHA256)
	}
}

// MemoryBounded streams size bytes through Put (unknown length, the
// worst case for buffering) and back through Get, and fails when the
// heap grows by more than bound at any point.
func MemoryBounded(t *testing.T, s objstore.Store, size, bound int64) {
	ctx := context.Background()
	runtime.GC()
	peak := watchHeap()
	src := &patternReader{left: size}
	h := sha256.New()
	if _, err := s.Put(ctx, "mem/big", io.TeeReader(src, h), -1, objstore.PutOptions{}); err != nil {
		t.Fatalf("put: %v", err)
	}
	want := hex.EncodeToString(h.Sum(nil))
	r, info, err := s.Get(ctx, "mem/big", nil)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	h.Reset()
	n, err := io.Copy(h, r)
	_ = r.Close()
	grown := peak()
	if err != nil || n != size || info.Size != size || hex.EncodeToString(h.Sum(nil)) != want {
		t.Fatalf("round trip: n=%d size=%d err=%v", n, info.Size, err)
	}
	t.Logf("%s: streamed %d MiB each way, peak heap growth %.1f MiB (bound %d MiB)",
		s.Backend(), size>>20, float64(grown)/(1<<20), bound>>20)
	if grown > bound {
		t.Fatalf("heap grew by %d MiB streaming %d MiB; bound %d MiB", grown>>20, size>>20, bound>>20)
	}
	_ = s.Delete(ctx, "mem/big")
}

// watchHeap samples HeapAlloc until the returned func is called, which
// reports the peak growth over the starting value.
func watchHeap() func() int64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	base := int64(ms.HeapAlloc)
	var peak atomic.Int64
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			if g := int64(m.HeapAlloc) - base; g > peak.Load() {
				peak.Store(g)
			}
			select {
			case <-done:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	return func() int64 {
		close(done)
		<-stopped
		return peak.Load()
	}
}

// patternReader yields left pseudo-random bytes.
type patternReader struct {
	left  int64
	state uint64
}

func (p *patternReader) Read(b []byte) (int, error) {
	if p.left <= 0 {
		return 0, io.EOF
	}
	if int64(len(b)) > p.left {
		b = b[:p.left]
	}
	for i := range b {
		p.state = p.state*6364136223846793005 + 1442695040888963407
		b[i] = byte(p.state >> 56)
	}
	p.left -= int64(len(b))
	return len(b), nil
}

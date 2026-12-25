package objstore_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
)

func TestMain(m *testing.M) { objstoretest.Main(m) }

func newLocal(t *testing.T) *objstore.Local {
	t.Helper()
	l, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestLocalContract(t *testing.T) { objstoretest.Contract(t, newLocal(t)) }

func TestS3Contract(t *testing.T) { objstoretest.Contract(t, objstoretest.S3(t)) }

func TestInstrumentedContract(t *testing.T) {
	objstoretest.Contract(t, objstore.Instrument(newLocal(t)))
}

func TestLocalMemoryBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("streams 128 MiB")
	}
	objstoretest.MemoryBounded(t, objstore.Instrument(newLocal(t)), 128<<20, 16<<20)
}

func TestS3MemoryBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("streams 128 MiB")
	}
	// One 16 MiB multipart chunk is buffered for an upload of unknown
	// length; the bound leaves room for the client's own buffers but
	// is far below the object size.
	objstoretest.MemoryBounded(t, objstore.Instrument(objstoretest.S3(t)), 128<<20, 48<<20)
}

// TestLocalLayout pins the on-disk layout: key a/b is <root>/a/b, so
// data written before the object store existed is read in place.
func TestLocalLayout(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "recordings"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "recordings", "old.cast"), []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Files that are not objects stay invisible.
	fresh, old := filepath.Join(root, "recordings", ".tmp-123"), filepath.Join(root, "recordings", ".tmp-old")
	for _, f := range []string{fresh, old} {
		_ = os.WriteFile(f, []byte("partial"), 0o600)
	}
	past := time.Now().Add(-25 * time.Hour)
	_ = os.Chtimes(old, past, past)
	l, err := objstore.NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	data, err := objstore.ReadAll(context.Background(), l, "recordings/old.cast", 100)
	if err != nil || string(data) != "legacy" {
		t.Fatalf("legacy file = %q, %v", data, err)
	}
	var keys []string
	_ = l.List(context.Background(), "recordings/", func(i objstore.Info) error { keys = append(keys, i.Key); return nil })
	if strings.Join(keys, ",") != "recordings/old.cast" {
		t.Fatalf("list = %v", keys)
	}
	// Only what no Put can still be writing is deleted.
	if _, err := os.Stat(fresh); err != nil {
		t.Error("a file being written was deleted")
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("what a stopped server left is still there")
	}
	if err := objstore.PutBytes(context.Background(), l, "release-cache/v1/x", []byte("y"), objstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "release-cache", "v1", "x")); string(b) != "y" {
		t.Fatalf("put did not land at <root>/release-cache/v1/x: %q", b)
	}
	st, _ := os.Stat(filepath.Join(root, "release-cache", "v1", "x"))
	if st.Mode().Perm() != 0o600 {
		t.Errorf("object mode = %v, want 0600", st.Mode().Perm())
	}
}

func copyFixture(t *testing.T) *objstore.Local {
	src := newLocal(t)
	for k, v := range map[string]string{
		"recordings/a.cast": "aaaa", "recordings/b.cast": strings.Repeat("b", 70000),
		"release-cache/v1/agent-manifest.json": "{}", "other/x": "not copied",
	} {
		if err := objstore.PutBytes(context.Background(), src, k, []byte(v), objstore.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	return src
}

func testCopy(t *testing.T, dst objstore.Store) {
	ctx := context.Background()
	src := copyFixture(t)
	prefixes := []string{"recordings/", "release-cache/"}
	stats, err := objstore.Copy(ctx, src, dst, prefixes, objstore.CopyOptions{DryRun: true})
	if err != nil || stats.Copied != 3 {
		t.Fatalf("dry run = %+v, %v", stats, err)
	}
	if _, err := dst.Stat(ctx, "recordings/a.cast"); !errors.Is(err, objstore.ErrNotExist) {
		t.Fatal("dry run wrote")
	}
	stats, err = objstore.Copy(ctx, src, dst, prefixes, objstore.CopyOptions{Verify: true})
	if err != nil || stats.Copied != 3 || stats.Skipped != 0 || stats.Bytes != 70006 {
		t.Fatalf("copy = %+v, %v", stats, err)
	}
	// Idempotent: a second run copies nothing.
	stats, err = objstore.Copy(ctx, src, dst, prefixes, objstore.CopyOptions{})
	if err != nil || stats.Copied != 0 || stats.Skipped != 3 {
		t.Fatalf("second copy = %+v, %v", stats, err)
	}
	// A changed source object is copied again.
	_ = objstore.PutBytes(ctx, src, "recordings/a.cast", []byte("AAAA"), objstore.PutOptions{})
	stats, err = objstore.Copy(ctx, src, dst, prefixes, objstore.CopyOptions{})
	if err != nil || stats.Copied != 1 {
		t.Fatalf("copy after change = %+v, %v", stats, err)
	}
	got, _ := objstore.ReadAll(ctx, dst, "recordings/a.cast", 10)
	if !bytes.Equal(got, []byte("AAAA")) {
		t.Fatalf("dst = %q", got)
	}
	if _, err := dst.Stat(ctx, "other/x"); !errors.Is(err, objstore.ErrNotExist) {
		t.Fatal("copied outside the prefixes")
	}
}

func TestCopyLocalToLocal(t *testing.T) { testCopy(t, newLocal(t)) }

func TestCopyLocalToS3(t *testing.T) { testCopy(t, objstoretest.S3(t)) }

func TestInstrumentMetrics(t *testing.T) {
	s := objstore.Instrument(newLocal(t))
	reg := prometheus.NewRegistry()
	reg.MustRegister(objstore.Collectors()...)
	ctx := context.Background()
	before := testutil.ToFloat64(counter(t, reg, "platypus_objects_bytes_total", "put"))
	_ = objstore.PutBytes(ctx, s, "m/k", []byte("12345"), objstore.PutOptions{})
	_, _ = objstore.ReadAll(ctx, s, "m/k", 10)
	_, _ = s.Stat(ctx, "m/none")
	if got := testutil.ToFloat64(counter(t, reg, "platypus_objects_bytes_total", "put")) - before; got != 5 {
		t.Errorf("put bytes = %v", got)
	}
	n, err := testutil.GatherAndCount(reg, "platypus_objects_operations_total")
	if err != nil || n == 0 {
		t.Fatalf("operations series = %d, %v", n, err)
	}
	if objstore.Unwrap(s) == s || objstore.Instrument(s) != s {
		t.Error("Instrument is not idempotent / unwrappable")
	}
}

func counter(t *testing.T, reg *prometheus.Registry, name, op string) prometheus.Collector {
	t.Helper()
	return &labelled{reg: reg, name: name, op: op}
}

// labelled gathers one series (backend=local, op) of a family.
type labelled struct {
	reg      *prometheus.Registry
	name, op string
}

func (l *labelled) Describe(chan<- *prometheus.Desc) {}

func (l *labelled) Collect(ch chan<- prometheus.Metric) {
	mfs, _ := l.reg.Gather()
	for _, mf := range mfs {
		if mf.GetName() != l.name {
			continue
		}
		for _, m := range mf.GetMetric() {
			var op, backend string
			for _, lp := range m.GetLabel() {
				switch lp.GetName() {
				case "op":
					op = lp.GetValue()
				case "backend":
					backend = lp.GetValue()
				}
			}
			if op == l.op && backend == "local" {
				ch <- prometheus.MustNewConstMetric(prometheus.NewDesc(l.name, "", nil, nil), prometheus.CounterValue, m.GetCounter().GetValue())
			}
		}
	}
}

package plugin_test

import (
	"bytes"
	"context"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const filesReadID = "com.platypus.sys-files-read"

// stallFileRead opens a FILE_READ stream on a pipe nobody reads yet:
// the plugin blocks on its first write, holding one instance for as
// long as the test likes. drain reads the stream to its end and
// returns the dispatch error.
func stallFileRead(t *testing.T, reg *plugin.Registry) (drain func() error) {
	t.Helper()
	target := filepath.Join(t.TempDir(), "big.bin")
	mustWrite(t, target, bytes.Repeat([]byte("z"), 512*1024))
	meta, err := proto.Marshal(&v2pb.FileReadRequest{Path: target})
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	done := make(chan error, 1)
	go func() {
		_, err := reg.DispatchStream(context.Background(), v2pb.StreamType_STREAM_TYPE_FILE_READ, a, meta)
		done <- err
	}()
	waitInUse(t, reg, 1)
	return func() error {
		var hdr v2pb.FileReadResponse
		if err := link.ReadFrame(b, &hdr); err != nil {
			return err
		}
		for {
			var c v2pb.FileChunk
			if err := link.ReadFrame(b, &c); err != nil {
				return err
			}
			if c.GetEof() {
				break
			}
		}
		select {
		case err := <-done:
			return err
		case <-time.After(10 * time.Second):
			t.Fatal("FILE_READ dispatch did not return")
			return nil
		}
	}
}

func poolOf(reg *plugin.Registry, id string) (plugin.PoolStats, bool) {
	for _, s := range reg.PoolStats() {
		if s.PluginID == id {
			return s, true
		}
	}
	return plugin.PoolStats{}, false
}

func waitInUse(t *testing.T, reg *plugin.Registry, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		// In use counts from before the instance is made.
		if st, _ := poolOf(reg, filesReadID); st.InUse >= n && st.Instances >= n {
			return
		}
		if time.Now().After(deadline) {
			st, _ := poolOf(reg, filesReadID)
			t.Fatalf("pool never reached %d in use: %+v", n, st)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func statOK(t *testing.T, reg *plugin.Registry, path string, timeout time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	resp := bridge.Stat(reg)(ctx, &v2pb.StatRequest{Path: path})
	if resp.GetError() != "" {
		t.Fatalf("stat error: %s", resp.GetError())
	}
}

// The issue's acceptance test: a long stream holds one instance and a
// stat on the same plugin still completes, on another instance.
func TestPool_StatCompletesWhileStreamHoldsInstance(t *testing.T) {
	reg := installSysFilesRead(t)
	drain := stallFileRead(t, reg)

	statOK(t, reg, t.TempDir(), 5*time.Second)
	if st, _ := poolOf(reg, filesReadID); st.Instances < 2 || st.InUse != 1 {
		t.Errorf("pool = %+v; want a second instance for the stat", st)
	}

	if err := drain(); err != nil {
		t.Fatalf("stalled stream failed: %v", err)
	}
}

// max_instances: 1 keeps the old behaviour: the stat waits for the
// stream, and runs once it ends.
func TestPool_MaxInstancesOneSerialises(t *testing.T) {
	version := stagedVersion(t, filesReadID)
	wasm := stagedWasmBytes(t, filesReadID, version, "sys_files_read.wasm")
	manifest := string(stagedManifestBytes(t, filesReadID, version))
	if !strings.Contains(manifest, "\nresources:\n") {
		t.Fatal("staged manifest has no resources block")
	}
	manifest = strings.Replace(manifest, "\nresources:\n", "\nresources:\n  max_instances: 1\n", 1)
	reg := installSysFilesReadBytes(t, version, wasm, []byte(manifest))
	if st, _ := poolOf(reg, filesReadID); st.Max != 1 {
		t.Fatalf("pool max = %d; want 1", st.Max)
	}
	drain := stallFileRead(t, reg)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	resp := bridge.Stat(reg)(ctx, &v2pb.StatRequest{Path: t.TempDir()})
	cancel()
	if !strings.Contains(resp.GetError(), "wait for instance") {
		t.Fatalf("stat during the stream = %q; want it to wait for the only instance", resp.GetError())
	}

	statDone := make(chan string, 1)
	go func() {
		statDone <- bridge.Stat(reg)(context.Background(), &v2pb.StatRequest{Path: t.TempDir()}).GetError()
	}()
	if err := drain(); err != nil {
		t.Fatalf("stream: %v", err)
	}
	select {
	case e := <-statDone:
		if e != "" {
			t.Errorf("stat after the stream: %s", e)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stat never ran after the stream ended")
	}
}

// Many concurrent calls stay within the pool's cap (memory bound) and
// all succeed; run under -race this also covers the shared host state.
func TestPool_ConcurrentCallsBounded(t *testing.T) {
	reg := installSysFilesRead(t)
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "a.txt"), []byte("a"))
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var e string
			if i%2 == 0 {
				e = bridge.Stat(reg)(context.Background(), &v2pb.StatRequest{Path: dir}).GetError()
			} else {
				e = bridge.ListDir(reg)(context.Background(), &v2pb.ListDirRequest{Path: dir}).GetError()
			}
			if e != "" {
				errs <- e
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Errorf("call failed: %s", e)
	}
	st, _ := poolOf(reg, filesReadID)
	if st.Instances > st.Max || st.InUse != 0 || st.WaitCount < 32 {
		t.Errorf("pool = %+v; want ≤ max instances, none in use, every call counted", st)
	}
}

// Uninstall closes every instance: it waits for a busy stream to end
// (which completes normally), new calls see the plugin gone, and the
// pool disappears from the stats.
func TestPool_RemoveDrainsAndClosesAll(t *testing.T) {
	reg := installSysFilesRead(t)
	statOK(t, reg, t.TempDir(), 5*time.Second)
	drain := stallFileRead(t, reg)

	removed := make(chan error, 1)
	go func() { removed <- reg.Remove(context.Background(), filesReadID, false) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := poolOf(reg, filesReadID); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("plugin still registered after Remove started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	resp := bridge.Stat(reg)(context.Background(), &v2pb.StatRequest{Path: t.TempDir()})
	if !strings.Contains(resp.GetError(), "plugin_not_installed") {
		t.Errorf("stat after Remove = %q; want plugin_not_installed", resp.GetError())
	}
	select {
	case err := <-removed:
		t.Fatalf("Remove returned (%v) while a stream was still running", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := drain(); err != nil {
		t.Errorf("stream during Remove: %v", err)
	}
	select {
	case err := <-removed:
		if err != nil {
			t.Fatalf("Remove: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Remove did not return after the stream ended")
	}
}

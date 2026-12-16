package plugin_test

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"net"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const sysFilesReadID = "com.platypus.sys-files-read"

// scanTree runs a FILE_SCAN stream and returns the response.
func scanTree(t *testing.T, reg *plugin.Registry, root string) *v2pb.FileScanResponse {
	t.Helper()
	streamA, streamB := net.Pipe()
	defer streamA.Close()
	defer streamB.Close()
	meta, err := proto.Marshal(&v2pb.FileScanRequest{Paths: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := reg.DispatchStream(context.Background(), v2pb.StreamType_STREAM_TYPE_FILE_SCAN, streamA, meta)
		done <- err
	}()
	var resp v2pb.FileScanResponse
	if err := link.ReadFrame(streamB, &resp); err != nil {
		t.Fatalf("read scan resp: %v", err)
	}
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("DispatchStream did not return")
	}
	return &resp
}

// The source sys-files-read walks in filesystem order: a scan of a
// directory larger than its page size counts every file exactly once,
// and the agent holds no listing once the call is over.
func TestListdirStream_SourceScanLargeTree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	if testing.Short() {
		t.Skip("creates >10k files")
	}
	reg := sourceSysFilesRead(t)
	root := t.TempDir()
	big := filepath.Join(root, "big")
	mustMkdir(t, big)
	n := listdirHardMax + 321
	for i := 0; i < n; i++ {
		mustWrite(t, filepath.Join(big, fmt.Sprintf("f%05d", i)), []byte("x"))
	}
	mustWrite(t, filepath.Join(root, "top.txt"), []byte("12345"))

	resp := scanTree(t, reg, root)
	if resp.GetError() != "" {
		t.Fatalf("scan error: %s", resp.GetError())
	}
	if resp.GetFileCount() != int64(n+1) || resp.GetTotalBytes() != int64(n+5) {
		t.Fatalf("files=%d bytes=%d, want %d and %d", resp.GetFileCount(), resp.GetTotalBytes(), n+1, n+5)
	}
	if c := reg.OpenDirStreams(sysFilesReadID); c != 0 {
		t.Fatalf("%d listings open after the call", c)
	}
}

// Archive (filesystem-order walk) still contains every file.
func TestListdirStream_SourceArchiveTree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	reg := sourceSysFilesRead(t)
	root := t.TempDir()
	want := map[string][]byte{}
	for d := 0; d < 3; d++ {
		for f := 0; f < 20; f++ {
			rel := fmt.Sprintf("d%d/f%02d.txt", d, f)
			full := filepath.Join(root, rel)
			mustMkdir(t, filepath.Dir(full))
			body := []byte(rel)
			mustWrite(t, full, body)
			want[filepath.Join(filepath.Base(root), rel)] = body
		}
	}
	got := drainArchive(t, reg, &v2pb.FileArchiveRequest{Paths: []string{root}, Format: v2pb.ArchiveFormat_ARCHIVE_FORMAT_TAR})
	tr := tar.NewReader(bytes.NewReader(got))
	seen := map[string][]byte{}
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(tr); err != nil {
			t.Fatal(err)
		}
		if _, dup := seen[hdr.Name]; dup {
			t.Fatalf("%s archived twice", hdr.Name)
		}
		seen[hdr.Name] = buf.Bytes()
	}
	if len(seen) != len(want) {
		t.Fatalf("archived %d files, want %d", len(seen), len(want))
	}
	for name, body := range want {
		if !bytes.Equal(seen[name], body) {
			t.Fatalf("%s: got %q", name, seen[name])
		}
	}
	if c := reg.OpenDirStreams(sysFilesReadID); c != 0 {
		t.Fatalf("%d listings open after the call", c)
	}
}

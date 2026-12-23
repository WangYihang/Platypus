package plugin_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Files larger than a plugin's memory limit, through the shipped
// plugins (#567). The Rust PDK never frees what a host function returned,
// so without the agent freeing it (streamCtx.freeLastResult) a stream
// dies once the results add up to max_memory_mb.

const (
	kib = 1 << 10
	mib = 1 << 20
)

// randomBytes is size reproducible bytes, so a block written at the
// wrong offset changes the checksum.
func randomBytes(seed, size int64) io.Reader {
	return io.LimitReader(rand.New(rand.NewSource(seed)), size) //nolint:gosec // G404: test data
}

func sumOf(t *testing.T, r io.Reader) string {
	t.Helper()
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func sumOfFile(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return sumOf(t, f)
}

// dispatch runs one typed stream against reg and returns the server's
// end of it.
func dispatch(t *testing.T, reg *plugin.Registry, typ v2pb.StreamType, req proto.Message) net.Conn {
	t.Helper()
	meta, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	agentEnd, serverEnd := net.Pipe()
	t.Cleanup(func() { _ = serverEnd.Close() })
	go func() { _, _ = reg.DispatchStream(context.Background(), typ, agentEnd, meta) }()
	return serverEnd
}

// writeFile sends body as the server does, in frames of frame bytes,
// and returns the byte count the plugin reports.
func writeFile(t *testing.T, reg *plugin.Registry, req *v2pb.FileWriteRequest, body io.Reader, frame int) (int64, error) {
	t.Helper()
	stream := dispatch(t, reg, v2pb.StreamType_STREAM_TYPE_FILE_WRITE, req)
	var ack v2pb.FileWriteResponse
	if err := link.ReadFrame(stream, &ack); err != nil {
		return 0, err
	}
	buf := make([]byte, frame)
	for {
		n, rerr := io.ReadFull(body, buf)
		if n > 0 {
			if err := link.WriteFrame(stream, &v2pb.FileChunk{Data: buf[:n]}); err != nil {
				return 0, err
			}
		}
		if rerr != nil {
			break
		}
	}
	if err := link.WriteFrame(stream, &v2pb.FileChunk{Eof: true}); err != nil {
		return 0, err
	}
	var res v2pb.FileWriteResult
	if err := link.ReadFrame(stream, &res); err != nil {
		return 0, err
	}
	if res.GetError() != "" {
		t.Fatalf("write result: %s", res.GetError())
	}
	return res.GetBytesWritten(), nil
}

func TestFilesWrite_LargerThanPluginMemory(t *testing.T) {
	t.Parallel()
	reg := installSysFilesWrite(t)
	for _, tc := range []struct {
		name  string
		size  int64
		frame int
	}{
		{"300KiB", 300 * kib, 256 * kib},
		{"20MiB", 20 * mib, 256 * kib},
		{"20MiB in small frames", 20 * mib, 16 * kib},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "out.bin")
			n, err := writeFile(t, reg, &v2pb.FileWriteRequest{Path: target}, randomBytes(1, tc.size), tc.frame)
			if err != nil {
				st, _ := os.Stat(target)
				t.Fatalf("write failed: %v; %d of %d bytes on disk", err, st.Size(), tc.size)
			}
			if n != tc.size {
				t.Errorf("bytes_written = %d, want %d", n, tc.size)
			}
			if sumOfFile(t, target) != sumOf(t, randomBytes(1, tc.size)) {
				t.Error("the file on disk is not what was sent")
			}
		})
	}
}

func TestFilesWrite_AppendAddsToTheEnd(t *testing.T) {
	reg := installSysFilesWrite(t)
	target := filepath.Join(t.TempDir(), "out.bin")
	const total, piece = 1 * mib, 256 * kib
	body := randomBytes(2, total)
	for off := 0; off < total; off += piece {
		req := &v2pb.FileWriteRequest{Path: target, Append: off > 0}
		if _, err := writeFile(t, reg, req, io.LimitReader(body, piece), 100*kib); err != nil {
			t.Fatal(err)
		}
	}
	if sumOfFile(t, target) != sumOf(t, randomBytes(2, total)) {
		st, _ := os.Stat(target)
		t.Errorf("four appended pieces of %d bytes left %d bytes, want %d in order", piece, st.Size(), total)
	}
}

func TestFilesRead_LargerThanPluginMemory(t *testing.T) {
	t.Parallel()
	// 16 MiB instead of the shipped 128 keeps the file small.
	const id, shipped = "com.platypus.sys-files-read", "max_memory_mb: 128"
	version := stagedVersion(t, id)
	manifest := string(stagedManifestBytes(t, id, version))
	if !strings.Contains(manifest, shipped) {
		t.Fatalf("no %q in the manifest", shipped)
	}
	reg := installSysFilesReadBytes(t, version, stagedWasmBytes(t, id, version, "sys_files_read.wasm"),
		[]byte(strings.Replace(manifest, shipped, "max_memory_mb: 16", 1)))
	const size = 20 * mib
	target := filepath.Join(t.TempDir(), "in.bin")
	f, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(f, randomBytes(3, size)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	t.Run("read", func(t *testing.T) {
		stream := dispatch(t, reg, v2pb.StreamType_STREAM_TYPE_FILE_READ, &v2pb.FileReadRequest{Path: target})
		var hdr v2pb.FileReadResponse
		if err := link.ReadFrame(stream, &hdr); err != nil {
			t.Fatal(err)
		}
		h, n := sha256.New(), 0
		for {
			var c v2pb.FileChunk
			if err := link.ReadFrame(stream, &c); err != nil {
				t.Fatalf("after %d bytes: %v", n, err)
			}
			h.Write(c.GetData())
			n += len(c.GetData())
			if c.GetEof() {
				break
			}
		}
		if hex.EncodeToString(h.Sum(nil)) != sumOf(t, randomBytes(3, size)) {
			t.Errorf("read %d bytes that differ from the file", n)
		}
	})
	t.Run("archive", func(t *testing.T) {
		stream := dispatch(t, reg, v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE,
			&v2pb.FileArchiveRequest{Paths: []string{target}, Format: v2pb.ArchiveFormat_ARCHIVE_FORMAT_TAR})
		var hdr v2pb.FileArchiveResponse
		if err := link.ReadFrame(stream, &hdr); err != nil {
			t.Fatal(err)
		}
		n := 0
		for {
			var c v2pb.FileChunk
			if err := link.ReadFrame(stream, &c); err != nil {
				t.Fatalf("after %d bytes: %v", n, err)
			}
			n += len(c.GetData())
			if c.GetEof() {
				break
			}
		}
		if n < size {
			t.Errorf("archive has %d bytes, want over %d", n, size)
		}
	})
}

// The server closes a download it no longer wants. The plugin must stop
// then, not wait for the server to read on: it holds an instance.
func TestFilesRead_EndsWhenTheServerCloses(t *testing.T) {
	reg := installSysFilesRead(t)
	path := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(path, make([]byte, 4*mib), 0o600); err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	server, err := link.NewServerSession(a)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	agentSess, err := link.NewClientSession(b)
	if err != nil {
		t.Fatal(err)
	}
	defer agentSess.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		hdr, stream, err := agentSess.Accept()
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		_, _ = reg.DispatchStream(context.Background(), hdr.Type, stream, hdr.Metadata)
	}()
	meta, _ := proto.Marshal(&v2pb.FileReadRequest{Path: path})
	stream, err := server.Open(v2pb.StreamType_STREAM_TYPE_FILE_READ, meta, "")
	if err != nil {
		t.Fatal(err)
	}
	var hdr v2pb.FileReadResponse
	if err := link.ReadFrame(stream, &hdr); err != nil || hdr.Error != "" {
		t.Fatal(err, hdr.Error)
	}
	_ = stream.Close()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the plugin still holds its instance")
	}
}

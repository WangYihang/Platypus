package plugin_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// max_invocation_ms is the limit of one RPC call. A stream lives in one
// wasm call too, and must outlive it: testLimit is the limit of the
// plugins here, and pastLimit is longer. Under -race on a busy machine the
// plugins compute for some 100 ms per chunk, so it cannot be much shorter.
const (
	testLimit = "1500"
	pastLimit = 1800 * time.Millisecond
)

// installLimited installs a staged system plugin with testLimit.
func installLimited(t *testing.T, id, entry string, granted ...pluginbundle.CapabilityID) *plugin.Registry {
	t.Helper()
	version := stagedVersion(t, id)
	manifest := regexp.MustCompile(`max_invocation_ms: \d+`).
		ReplaceAll(stagedManifestBytes(t, id, version), []byte("max_invocation_ms: "+testLimit))
	return installInventoryPluginBytes(t, id, version, entry, stagedWasmBytes(t, id, version, entry), manifest, granted)
}

// testStream is a stream of a plugin, seen from the server.
type testStream struct {
	net.Conn
	done chan error // what the dispatcher returned
}

func openStream(ctx context.Context, t *testing.T, reg *plugin.Registry, typ v2pb.StreamType, req proto.Message) *testStream {
	t.Helper()
	meta, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return openRaw(ctx, t, reg, typ, meta)
}

func openRaw(ctx context.Context, t *testing.T, reg *plugin.Registry, typ v2pb.StreamType, meta []byte) *testStream {
	t.Helper()
	agent, server := net.Pipe()
	t.Cleanup(func() { _ = server.Close() })
	_ = server.SetDeadline(time.Now().Add(20 * time.Second))
	s := &testStream{Conn: server, done: make(chan error, 1)}
	go func() {
		_, err := reg.DispatchStream(ctx, typ, agent, meta)
		s.done <- err
	}()
	return s
}

func (s *testStream) read(t *testing.T, m proto.Message) {
	t.Helper()
	if err := link.ReadFrame(s, m); err != nil {
		t.Fatalf("read %T: %v", m, err)
	}
}

func (s *testStream) write(t *testing.T, m proto.Message) {
	t.Helper()
	if err := link.WriteFrame(s, m); err != nil {
		t.Fatalf("write %T: %v", m, err)
	}
}

// ended waits for the dispatcher, and checks that no instance is in use.
func (s *testStream) ended(t *testing.T, reg *plugin.Registry) error {
	t.Helper()
	select {
	case err := <-s.done:
		for _, p := range reg.PoolStats() {
			if p.InUse != 0 {
				t.Errorf("%d instances of %s are still in use", p.InUse, p.PluginID)
			}
		}
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end")
		return nil
	}
}

// openCat starts cat, in a terminal or on pipes, and returns its pid.
func openCat(ctx context.Context, t *testing.T, reg *plugin.Registry, pty bool) (*testStream, int) {
	t.Helper()
	s := openStream(ctx, t, reg, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN,
		&v2pb.ProcessOpenRequest{Command: "cat", Pty: pty, Cols: 80, Rows: 24})
	var opened v2pb.ProcessOpenResponse
	s.read(t, &opened)
	if opened.GetError() != "" || opened.GetPid() == 0 {
		t.Fatalf("open: %v", &opened)
	}
	return s, int(opened.GetPid())
}

// typed sends line and waits until cat has sent it back.
func (s *testStream) typed(t *testing.T, line string) {
	t.Helper()
	s.write(t, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdin{Stdin: []byte(line + "\n")}})
	var out bytes.Buffer
	for !strings.Contains(out.String(), line) {
		var f v2pb.ProcessFrame
		s.read(t, &f)
		if f.GetExit() != nil {
			t.Fatalf("the shell ended: %v", &f)
		}
		out.Write(f.GetStdout())
	}
}

func assertGone(t *testing.T, pid int) {
	t.Helper()
	p, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	defer func() { _ = p.Release() }()
	for end := time.Now().Add(5 * time.Second); p.Signal(syscall.Signal(0)) == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("process %d still runs, or is a zombie", pid)
		}
	}
}

func TestStream_TerminalOutlivesCallLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs cat")
	}
	t.Parallel()
	for name, pause := range map[string]time.Duration{"quiet": pastLimit, "typing": 100 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reg := installLimited(t, "com.platypus.sys-process", "sys_process.wasm", "process")
			s, pid := openCat(t.Context(), t, reg, true)
			for end := time.Now().Add(pastLimit); time.Now().Before(end); {
				time.Sleep(pause)
				s.typed(t, "still-here")
			}
			_ = s.Close() // the user closes the tab
			_ = s.ended(t, reg)
			assertGone(t, pid)
		})
	}
}

// The end of the stream's context leaves no process and no instance.
func TestStream_ProcessEndsWithContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs cat")
	}
	t.Parallel()
	for name, pty := range map[string]bool{"terminal": true, "pipes": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reg := installLimited(t, "com.platypus.sys-process", "sys_process.wasm", "process")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s, pid := openCat(ctx, t, reg, pty)
			cancel()
			_ = s.ended(t, reg)
			assertGone(t, pid)
		})
	}
}

func TestStream_DownloadOutlivesCallLimit(t *testing.T) {
	t.Parallel()
	want := bytes.Repeat([]byte("0123456789abcdef"), 1<<20/16)
	path := filepath.Join(t.TempDir(), "big")
	mustWrite(t, path, want)
	for name, pauses := range map[string][]time.Duration{
		"slow":    slices.Repeat([]time.Duration{pastLimit / 4}, 4),
		"stalled": {pastLimit},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reg := installLimited(t, filesReadID, "sys_files_read.wasm", "fs.read")
			s := openStream(t.Context(), t, reg, v2pb.StreamType_STREAM_TYPE_FILE_READ, &v2pb.FileReadRequest{Path: path})
			s.read(t, &v2pb.FileReadResponse{})
			var got []byte
			for i := 0; ; i++ {
				if i < len(pauses) {
					time.Sleep(pauses[i])
				}
				var c v2pb.FileChunk
				s.read(t, &c)
				got = append(got, c.GetData()...)
				if c.GetEof() {
					break
				}
			}
			if !bytes.Equal(got, want) {
				t.Errorf("got %d bytes, want %d", len(got), len(want))
			}
			if err := s.ended(t, reg); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestStream_UploadOutlivesCallLimit(t *testing.T) {
	t.Parallel()
	for name, pause := range map[string]time.Duration{"slow": 200 * time.Millisecond, "stalled": pastLimit} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reg := installLimited(t, "com.platypus.sys-files-write", "sys_files_write.wasm", "fs.write")
			path := filepath.Join(t.TempDir(), "up")
			s := openStream(t.Context(), t, reg, v2pb.StreamType_STREAM_TYPE_FILE_WRITE, &v2pb.FileWriteRequest{Path: path})
			s.read(t, &v2pb.FileWriteResponse{})
			var want []byte
			for end := time.Now().Add(pastLimit); time.Now().Before(end); {
				time.Sleep(pause)
				s.write(t, &v2pb.FileChunk{Data: []byte("part")})
				want = append(want, "part"...)
			}
			s.write(t, &v2pb.FileChunk{Eof: true})
			var res v2pb.FileWriteResult
			s.read(t, &res)
			if got, _ := os.ReadFile(path); res.GetError() != "" || !bytes.Equal(got, want) {
				t.Errorf("result %v, file %q, want %q", &res, got, want)
			}
			if err := s.ended(t, reg); err != nil {
				t.Error(err)
			}
		})
	}
}

// An upload whose server falls silent ends with its context.
func TestStream_StalledUploadEndsWithContext(t *testing.T) {
	t.Parallel()
	reg := installLimited(t, "com.platypus.sys-files-write", "sys_files_write.wasm", "fs.write")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := openStream(ctx, t, reg, v2pb.StreamType_STREAM_TYPE_FILE_WRITE,
		&v2pb.FileWriteRequest{Path: filepath.Join(t.TempDir(), "up")})
	s.read(t, &v2pb.FileWriteResponse{})
	cancel()
	_ = s.ended(t, reg)
}

// loops is a module with two stream methods that never return: spin only
// computes, and flood writes empty frames and ignores every error.
const loops = "\x00asm\x01\x00\x00\x00" + // header
	"\x01\x09\x02\x60\x01\x7e\x01\x7e\x60\x00\x00" + // types (i64) -> (i64), () -> ()
	"\x02\x1e\x01\x08platypus\x11host_stream_write\x00\x00" + // function 0
	"\x03\x03\x02\x01\x01" + // functions 1 and 2
	"\x07\x10\x02\x04spin\x00\x01\x05flood\x00\x02" +
	"\x0a\x16\x02" +
	"\x07\x00\x03\x40\x0c\x00\x0b\x0b" + // loop br 0 end
	"\x0c\x00\x03\x40\x42\x00\x10\x00\x1a\x0c\x00\x0b\x0b" // loop write(0) drop br 0 end

func installLoops(t *testing.T) *plugin.Registry {
	t.Helper()
	const id = "com.platypus.loops"
	return installInventoryPluginBytes(t, id, "1.0.0", "loops.wasm", []byte(loops), []byte(`api_version: 1
id: com.platypus.loops
name: Loops
version: 1.0.0
author: {name: Test, email: test@example.com}
license: Apache-2.0
description: Never returns.
runtime: {type: wasm, entry: loops.wasm, abi: extism/1}
rpc: [{name: spin}]
streams:
  - {name: spin, stream_type: STREAM_TYPE_PLUGIN_STREAM, host_handler: "wasm:spin"}
  - {name: flood, stream_type: STREAM_TYPE_PLUGIN_STREAM, host_handler: "wasm:flood"}
  - {name: scan, stream_type: STREAM_TYPE_FILE_SCAN, host_handler: "wasm:flood"}
resources: {max_memory_mb: 16, max_invocation_ms: `+testLimit+`}
signature:
  algo: minisign-ed25519
  key_id: X
  sig_file: loops.wasm.minisig
`), nil)
}

// A method that computes and moves nothing still ends at the limit.
func TestStream_ComputingForeverEndsAtLimit(t *testing.T) {
	t.Parallel()
	reg := installLoops(t)
	s := openStream(t.Context(), t, reg, v2pb.StreamType_STREAM_TYPE_PLUGIN_STREAM,
		&v2pb.PluginStreamRequest{PluginId: "com.platypus.loops", StreamName: "spin"})
	go func() { _, _ = io.Copy(io.Discard, s) }()
	if err := s.ended(t, reg); err == nil || !strings.Contains(err.Error(), "max_invocation_ms") {
		t.Errorf("got %v, want the limit", err)
	}
	// The same for a call, whose limit is as it was.
	resp := reg.Invoke(t.Context(), &v2pb.PluginCallRequest{PluginId: "com.platypus.loops", Method: "spin"})
	if !strings.Contains(resp.GetError(), "deadline") {
		t.Errorf("call: got %q, want the limit", resp.GetError())
	}
}

// A method that keeps writing lives while somebody reads, and not longer,
// also when it ignores that its writes fail.
func TestStream_WritingEndsWithPeer(t *testing.T) {
	t.Parallel()
	for name, req := range map[v2pb.StreamType]proto.Message{
		v2pb.StreamType_STREAM_TYPE_PLUGIN_STREAM: &v2pb.PluginStreamRequest{PluginId: "com.platypus.loops", StreamName: "flood"},
		v2pb.StreamType_STREAM_TYPE_FILE_SCAN:     &v2pb.FileScanRequest{},
	} {
		t.Run(name.String(), func(t *testing.T) {
			t.Parallel()
			reg := installLoops(t)
			s := openStream(t.Context(), t, reg, name, req)
			for end := time.Now().Add(pastLimit); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				if err := link.ReadFrame(s, &v2pb.PluginStreamFrame{}); err != nil {
					t.Fatalf("ended while somebody reads: %v", err)
				}
			}
			_ = s.Close()
			if err := s.ended(t, reg); err == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("got %v", err)
			}
		})
	}
}

package plugin_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func wasmSection(id byte, body string) string {
	return string(append([]byte{id}, binary.AppendUvarint(nil, uint64(len(body)))...)) + body
}

// ranger is a module that calls host_fs_read_range with the metadata of its
// stream, and then writes the answer to the stream.
var ranger = "\x00asm\x01\x00\x00\x00" +
	wasmSection(1, "\x03\x60\x01\x7e\x01\x7e\x60\x00\x01\x7e\x60\x00\x00") + // (i64) -> i64, () -> i64, () -> ()
	wasmSection(2, "\x03\x08platypus\x12host_fs_read_range\x00\x00"+
		"\x08platypus\x11host_stream_write\x00\x00"+
		"\x0fextism:host/env\x0cinput_offset\x00\x01") +
	wasmSection(3, "\x01\x02") +
	wasmSection(7, "\x01\x03run\x00\x03") +
	wasmSection(10, "\x01\x09\x00\x10\x02\x10\x00\x10\x01\x1a\x0b") // write(read_range(input)) drop

func installRanger(t *testing.T, allowed string) *plugin.Registry {
	t.Helper()
	const id = "com.platypus.ranger"
	quoted, _ := json.Marshal(allowed)
	return installInventoryPluginBytes(t, id, "1.0.0", "ranger.wasm", []byte(ranger), []byte(`api_version: 1
id: com.platypus.ranger
name: Ranger
version: 1.0.0
author: {name: Test, email: test@example.com}
license: Apache-2.0
description: Asks for one range.
runtime: {type: wasm, entry: ranger.wasm, abi: extism/1}
streams:
  - {name: read, stream_type: STREAM_TYPE_FILE_READ, host_handler: "wasm:run"}
  - {name: archive, stream_type: STREAM_TYPE_FILE_ARCHIVE, host_handler: "wasm:run"}
capabilities: {fs.read: {paths: [`+string(quoted)+`]}}
resources: {max_memory_mb: 16, max_invocation_ms: `+testLimit+`}
signature:
  algo: minisign-ed25519
  key_id: X
  sig_file: ranger.wasm.minisig
`), []pluginbundle.CapabilityID{"fs.read"})
}

type rangeArgs struct {
	Path     string `json:"path"`
	Offset   int64  `json:"offset"`
	Length   int64  `json:"length"`
	ToStream bool   `json:"to_stream"`
}

type rangeAnswer struct {
	Ok    bool   `json:"ok"`
	Error string `json:"error"`
	Data  struct {
		Sent *int64 `json:"sent"`
		Data []byte `json:"data"`
	} `json:"data"`
}

// askRange returns what came over the stream, whether its last chunk had eof,
// and what the plugin got as the answer. size is that of the header, -1
// without one.
func askRange(t *testing.T, reg *plugin.Registry, typ v2pb.StreamType, args rangeArgs) (size int64, got []byte, eof bool, a rangeAnswer) {
	t.Helper()
	meta, _ := json.Marshal(args)
	s := openRaw(t.Context(), t, reg, typ, meta)
	size = -1
	for {
		var n uint32
		if err := binary.Read(s, binary.BigEndian, &n); err != nil {
			t.Fatal(err)
		}
		frame := make([]byte, n)
		if _, err := io.ReadFull(s, frame); err != nil {
			t.Fatal(err)
		}
		if json.Unmarshal(frame, &a) == nil {
			break
		}
		if size < 0 {
			var h v2pb.FileReadResponse
			if err := proto.Unmarshal(frame, &h); err != nil || h.GetMode() == 0 {
				t.Fatalf("header %v, %v", &h, err)
			}
			size = h.GetSize()
			continue
		}
		var c v2pb.FileChunk
		if err := proto.Unmarshal(frame, &c); err != nil || eof {
			t.Fatalf("a chunk after the last one, or none: %v", err)
		}
		got, eof = append(got, c.GetData()...), c.GetEof()
		if c.GetSourceBytesSoFar() != min(args.Offset, size)+int64(len(got)) {
			t.Errorf("source_bytes_so_far = %d after %d bytes from %d", c.GetSourceBytesSoFar(), len(got), args.Offset)
		}
	}
	if err := s.ended(t, reg); err != nil {
		t.Error(err)
	}
	return size, got, eof, a
}

func TestReadRange_ToStream(t *testing.T) {
	t.Parallel()
	dir := evalSymlinks(t, t.TempDir())
	content, err := io.ReadAll(randomBytes(4, 600*kib))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "file")
	mustWrite(t, path, content)
	sparse := filepath.Join(dir, "sparse")
	mustWrite(t, sparse, nil)
	if err := os.Truncate(sparse, 600*kib); err != nil {
		t.Fatal(err)
	}
	reg := installRanger(t, dir)
	for name, tc := range map[string]struct {
		path           string
		offset, length int64
		want           []byte
	}{
		"all":                {path, 0, 600 * kib, content},
		"part":               {path, 100, 300 * kib, content[100 : 100+300*kib]},
		"a whole chunk":      {path, 0, 256 * kib, content[:256*kib]},
		"more than there is": {path, 500 * kib, 1 << 40, content[500*kib:]},
		"ends at a chunk":    {path, 600*kib - 256*kib, 1 << 40, content[600*kib-256*kib:]},
		"no length":          {path, 500 * kib, 0, content[500*kib:]},
		"behind the end":     {path, 1 << 40, 10, nil},
		"sparse":             {sparse, 0, 600 * kib, make([]byte, 600*kib)},
	} {
		size, got, eof, a := askRange(t, reg, v2pb.StreamType_STREAM_TYPE_FILE_READ, rangeArgs{tc.path, tc.offset, tc.length, true})
		if size != 600*kib || !bytes.Equal(got, tc.want) || !eof {
			t.Errorf("%s: size %d, %d bytes, eof %v; want %d", name, size, len(got), eof, len(tc.want))
		}
		if !a.Ok || a.Data.Sent == nil || *a.Data.Sent != int64(len(tc.want)) {
			t.Errorf("%s: answer %+v", name, a)
		}
	}
	// As before without the field.
	size, got, _, a := askRange(t, reg, v2pb.StreamType_STREAM_TYPE_FILE_READ, rangeArgs{path, 0, 1 << 40, false})
	if size != -1 || len(got) != 0 || a.Data.Sent != nil || !bytes.Equal(a.Data.Data, content[:256*kib]) {
		t.Errorf("without to_stream: %d bytes on the stream, %d returned", len(got), len(a.Data.Data))
	}
}

// Nothing of a file that the plugin may not read reaches the stream.
func TestReadRange_ToStreamRefusals(t *testing.T) {
	t.Parallel()
	root := evalSymlinks(t, t.TempDir())
	dir, secret := filepath.Join(root, "granted"), filepath.Join(root, "secret")
	mustMkdir(t, dir)
	mustWrite(t, secret, []byte("secret"))
	mustWrite(t, filepath.Join(dir, "file"), []byte("content"))
	reg := installRanger(t, dir)
	type refusal struct {
		typ  v2pb.StreamType
		args rangeArgs
		want string
	}
	const read = v2pb.StreamType_STREAM_TYPE_FILE_READ
	cases := map[string]refusal{
		"not granted":     {read, rangeArgs{secret, 0, 6, true}, "path_not_in_allowlist"},
		"dots":            {read, rangeArgs{dir + "/../secret", 0, 6, true}, "path_not_in_allowlist"},
		"directory":       {read, rangeArgs{dir, 0, 6, true}, "is_directory"},
		"missing":         {read, rangeArgs{filepath.Join(dir, "none"), 0, 6, true}, "open"},
		"negative offset": {read, rangeArgs{filepath.Join(dir, "file"), -1, 6, true}, "invalid_range"},
		"negative length": {read, rangeArgs{filepath.Join(dir, "file"), 0, -1, true}, "invalid_range"},
		"other stream": {
			v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE, rangeArgs{filepath.Join(dir, "file"), 0, 6, true}, "stream_not_file_read",
		},
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link")
		if err := os.Symlink(secret, link); err != nil {
			t.Fatal(err)
		}
		cases["link"] = refusal{read, rangeArgs{link, 0, 6, true}, "path_not_in_allowlist"}
	}
	for name, tc := range cases {
		size, got, eof, a := askRange(t, reg, tc.typ, tc.args)
		if size != -1 || len(got) != 0 || eof || a.Ok || a.Data.Sent != nil || !strings.Contains(a.Error, tc.want) {
			t.Errorf("%s: sent %q, eof %v, answer %+v; want %s", name, got, eof, a, tc.want)
		}
	}
}

// Sending waits for a server that does not read, longer than a call may
// compute, and ends with the stream.
func TestReadRange_ToStreamEnds(t *testing.T) {
	t.Parallel()
	dir := evalSymlinks(t, t.TempDir())
	path := filepath.Join(dir, "file")
	mustWrite(t, path, make([]byte, mib))
	reg := installRanger(t, dir)
	for _, how := range []string{"server closes", "canceled"} {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		meta, _ := json.Marshal(rangeArgs{path, 0, mib, true})
		s := openRaw(ctx, t, reg, v2pb.StreamType_STREAM_TYPE_FILE_READ, meta)
		if err := link.ReadFrame(s, &v2pb.FileReadResponse{}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(pastLimit)
		if err := link.ReadFrame(s, &v2pb.FileChunk{}); err != nil {
			t.Errorf("%s: ended while the server is slow: %v", how, err)
		}
		if how == "canceled" {
			cancel()
		} else {
			_ = s.Close()
		}
		_ = s.ended(t, reg)
	}
}

func evalSymlinks(t *testing.T, p string) string {
	t.Helper()
	got, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

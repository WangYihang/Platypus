package plugin

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The real Rust plugin of examples/plugins/echo-stream reads, writes and
// closes a stream; the end arrives as KIND_EOF. Skipped while its .wasm is not
// built.
func TestEchoStream_RustExamplePluginRoundTrip(t *testing.T) {
	wasmPath := echoStreamWasmPath(t)
	wasm, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Skipf("echo_stream.wasm not built (%v) — run `cargo build --release --target wasm32-unknown-unknown` in examples/plugins/echo-stream/", err)
	}
	manifestBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "echo-stream", "plugin.yaml"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}

	root := t.TempDir()
	paths := NewPaths(root)
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatalf("mkdir publishers: %v", err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)),
		[]byte(pluginbundle.EncodePublicKey(pk, "")), 0o600); err != nil {
		t.Fatalf("write pubkey: %v", err)
	}

	manifestStr := strings.Replace(string(manifestBytes), "REPLACE_WITH_YOUR_KEY_ID", pluginbundle.HumanKeyID(pk), 1)

	sig, err := pluginbundle.SignPackage(sk, []byte(manifestStr), wasm)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	reg, err := New(Options{Paths: paths, SystemPublisherKey: []byte(pluginbundle.EncodePublicKey(pk, ""))})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	defer reg.Close(context.Background())

	parsed, err := pluginbundle.ParseManifest([]byte(manifestStr))
	if err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if err := reg.InstallFromBytes(context.Background(), InstallParams{
		PluginID:        "com.platypus.example-echo-stream",
		Version:         parsed.Version,
		PublisherPubkey: []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:        []byte(manifestStr),
		Wasm:            wasm,
		Signature:       sig,
		Actor:           "test",
	}, nil); err != nil {
		t.Fatalf("install: %v", err)
	}

	// Wire up the synchronous in-memory pipe. streamA is the agent
	// side (handed to DispatchPluginStream); streamB is the wire-peer
	// side (the test plays server).
	streamA, streamB := net.Pipe()
	defer streamA.Close()
	defer streamB.Close()

	meta, err := proto.Marshal(&v2pb.PluginStreamRequest{
		PluginId:   "com.platypus.example-echo-stream",
		StreamName: "echo",
	})
	if err != nil {
		t.Fatalf("marshal meta: %v", err)
	}

	// Run the dispatcher in a goroutine; the test goroutine plays the
	// peer (writes inbound, reads outbound).
	dispatchDone := make(chan error, 1)
	go func() {
		dispatchDone <- reg.DispatchPluginStream(context.Background(), streamA, meta)
	}()

	want := "hello wasm-streaming world"

	// Push one inbound DATA frame + a terminal INBOUND EOF.
	if err := link.WriteFrame(streamB, &v2pb.PluginStreamFrame{
		Source: v2pb.PluginStreamFrame_SOURCE_INBOUND,
		Kind:   v2pb.PluginStreamFrame_KIND_DATA,
		Data:   []byte(want),
	}); err != nil {
		t.Fatalf("write inbound DATA: %v", err)
	}
	if err := link.WriteFrame(streamB, &v2pb.PluginStreamFrame{
		Source: v2pb.PluginStreamFrame_SOURCE_INBOUND,
		Kind:   v2pb.PluginStreamFrame_KIND_EOF,
	}); err != nil {
		t.Fatalf("write inbound EOF: %v", err)
	}

	// Read frames until we see OUTBOUND DATA matching the input + a
	// terminal OUTBOUND EOF. Tolerate frame splitting (the plugin may
	// chunk differently than the input).
	var got []byte
	deadline := time.Now().Add(15 * time.Second)
	sawEOF := false
	for time.Now().Before(deadline) {
		var frame v2pb.PluginStreamFrame
		if err := link.ReadFrame(streamB, &frame); err != nil {
			t.Fatalf("read outbound frame: %v", err)
		}
		if frame.GetSource() != v2pb.PluginStreamFrame_SOURCE_OUTBOUND {
			t.Errorf("unexpected source: %s", frame.GetSource())
			continue
		}
		switch frame.GetKind() {
		case v2pb.PluginStreamFrame_KIND_DATA:
			got = append(got, frame.GetData()...)
		case v2pb.PluginStreamFrame_KIND_EOF:
			sawEOF = true
		case v2pb.PluginStreamFrame_KIND_ERROR:
			t.Fatalf("error frame: %s: %s", frame.GetErrorCode(), frame.GetErrorMessage())
		}
		if sawEOF {
			break
		}
	}
	if !sawEOF {
		t.Fatalf("never saw OUTBOUND EOF; got so far = %q", got)
	}
	if string(got) != want {
		t.Errorf("echoed bytes = %q, want %q", got, want)
	}

	// Wasm method should have returned cleanly.
	select {
	case err := <-dispatchDone:
		if err != nil {
			t.Errorf("dispatch err: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("DispatchPluginStream did not return")
	}
}

func echoStreamWasmPath(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "..", "examples", "plugins", "echo-stream",
		"target", "wasm32-unknown-unknown", "release", "echo_stream.wasm")
}

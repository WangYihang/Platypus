package plugin_test

import (
	"context"
	"net"
	"os"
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

// TestProcessOpen_RustPluginNonPty drives sys-process through
// the legacy-wasm bridge against a fixed `/bin/echo hello` invocation.
// Asserts the ProcessOpenResponse carries a non-zero pid, that we
// receive `hello\n` on stdout, and that the final ProcessFrame.exit
// arrives with code 0. PTY mode is exercised by the legacy
// process_stream tests already + needs creack/pty + a real terminal,
// which jsdom-style test environments don't always have.
func TestProcessOpen_RustPluginNonPty(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/bin/echo not available on windows")
	}
	if _, err := os.Stat("/bin/echo"); err != nil {
		t.Skipf("/bin/echo not present: %v", err)
	}

	wasm := stagedWasmBytes(t, "com.platypus.sys-process", stagedVersion(t, "com.platypus.sys-process"), "sys_process.wasm")
	manifestBytes := stagedManifestBytes(t, "com.platypus.sys-process", stagedVersion(t, "com.platypus.sys-process"))

	pluginRoot := t.TempDir()
	paths := plugin.NewPaths(pluginRoot)
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)),
		[]byte(pluginbundle.EncodePublicKey(pk, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestStr := rewriteManifestKeyID(string(manifestBytes), pluginbundle.HumanKeyID(pk))
	sig, err := pluginbundle.SignPackage(sk, []byte(manifestStr), wasm)
	if err != nil {
		t.Fatal(err)
	}

	reg, err := plugin.New(plugin.Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(context.Background())

	if err := reg.InstallFromBytes(context.Background(), plugin.InstallParams{
		PluginID:            "com.platypus.sys-process",
		Version:             stagedVersion(t, "com.platypus.sys-process"),
		PublisherPubkey:     []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:            []byte(manifestStr),
		Wasm:                wasm,
		Signature:           sig,
		Actor:               "test",
		GrantedCapabilities: []pluginbundle.CapabilityID{"process"},
	}, nil); err != nil {
		t.Fatal(err)
	}

	streamA, streamB := net.Pipe()
	defer streamA.Close()
	defer streamB.Close()

	meta, err := proto.Marshal(&v2pb.ProcessOpenRequest{
		Command: "/bin/echo",
		Args:    []string{"hello"},
		Pty:     false,
	})
	if err != nil {
		t.Fatal(err)
	}

	dispatchDone := make(chan error, 1)
	go func() {
		_, err := reg.DispatchStream(context.Background(),
			v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, streamA, meta)
		dispatchDone <- err
	}()

	// First frame: ProcessOpenResponse with pid + no error.
	var openResp v2pb.ProcessOpenResponse
	if err := link.ReadFrame(streamB, &openResp); err != nil {
		t.Fatalf("read open response: %v", err)
	}
	if openResp.GetError() != "" {
		t.Fatalf("open error: %s", openResp.GetError())
	}
	if openResp.GetPid() == 0 {
		t.Errorf("pid = 0, want non-zero")
	}

	// Subsequent frames: ProcessFrame.stdout (one or more) then a
	// terminal ProcessFrame.exit.
	var stdout []byte
	deadline := time.Now().Add(10 * time.Second)
	sawExit := false
	for time.Now().Before(deadline) && !sawExit {
		var f v2pb.ProcessFrame
		if err := link.ReadFrame(streamB, &f); err != nil {
			t.Fatalf("read frame: %v", err)
		}
		switch p := f.Payload.(type) {
		case *v2pb.ProcessFrame_Stdout:
			stdout = append(stdout, p.Stdout...)
		case *v2pb.ProcessFrame_Stderr:
			t.Logf("stderr: %s", p.Stderr)
		case *v2pb.ProcessFrame_Exit:
			if p.Exit.GetCode() != 0 {
				t.Errorf("exit code = %d, want 0", p.Exit.GetCode())
			}
			sawExit = true
		}
	}
	if !sawExit {
		t.Fatal("never saw exit frame")
	}
	if !strings.Contains(string(stdout), "hello") {
		t.Errorf("stdout = %q, want to contain 'hello'", stdout)
	}

	select {
	case err := <-dispatchDone:
		if err != nil {
			t.Errorf("dispatch err: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("DispatchStream did not return")
	}
}

// TestProcessOpen_DeniesUnlistedCommand exercises the policy
// boundary: a manifest that claims `process` with a narrower
// allowlist must reject any spawn outside the list. We override the
// shipped manifest's `commands: ["*"]` to a literal /bin/true and
// verify that requesting /bin/false comes back as an error.
func TestProcessOpen_DeniesUnlistedCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/bin/false not available on windows")
	}
	wasm := stagedWasmBytes(t, "com.platypus.sys-process", stagedVersion(t, "com.platypus.sys-process"), "sys_process.wasm")
	manifestBytes := stagedManifestBytes(t, "com.platypus.sys-process", stagedVersion(t, "com.platypus.sys-process"))

	pluginRoot := t.TempDir()
	paths := plugin.NewPaths(pluginRoot)
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)),
		[]byte(pluginbundle.EncodePublicKey(pk, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestStr := rewriteManifestKeyID(string(manifestBytes), pluginbundle.HumanKeyID(pk))
	// Narrow BOTH wildcards (sys-process declares exec + process
	// capability families post-merge; this test exercises the
	// `process` family via STREAM_TYPE_PROCESS_OPEN, so leaving the
	// `process:` block at "*" would let /bin/false through). Any
	// other binary on either family should be rejected with
	// command_not_in_allowlist.
	manifestStr = strings.ReplaceAll(manifestStr, `commands: ["*"]`,
		`commands: ["/bin/true"]`)
	sig, err := pluginbundle.SignPackage(sk, []byte(manifestStr), wasm)
	if err != nil {
		t.Fatal(err)
	}

	reg, err := plugin.New(plugin.Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(context.Background())

	if err := reg.InstallFromBytes(context.Background(), plugin.InstallParams{
		PluginID:            "com.platypus.sys-process",
		Version:             stagedVersion(t, "com.platypus.sys-process"),
		PublisherPubkey:     []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:            []byte(manifestStr),
		Wasm:                wasm,
		Signature:           sig,
		Actor:               "test",
		GrantedCapabilities: []pluginbundle.CapabilityID{"process"},
	}, nil); err != nil {
		t.Fatal(err)
	}

	streamA, streamB := net.Pipe()
	defer streamA.Close()
	defer streamB.Close()

	meta, err := proto.Marshal(&v2pb.ProcessOpenRequest{
		Command: "/bin/false", // NOT in the narrowed allowlist
		Pty:     false,
	})
	if err != nil {
		t.Fatal(err)
	}

	dispatchDone := make(chan error, 1)
	go func() {
		_, err := reg.DispatchStream(context.Background(),
			v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, streamA, meta)
		dispatchDone <- err
	}()

	var openResp v2pb.ProcessOpenResponse
	if err := link.ReadFrame(streamB, &openResp); err != nil {
		t.Fatalf("read open response: %v", err)
	}
	if !strings.Contains(strings.ToLower(openResp.GetError()), "allowlist") {
		t.Errorf("error = %q, want to mention allowlist", openResp.GetError())
	}

	select {
	case <-dispatchDone:
	case <-time.After(5 * time.Second):
		t.Fatal("DispatchStream did not return")
	}
}

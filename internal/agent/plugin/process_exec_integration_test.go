package plugin_test

import (
	"context"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// installSysProcess wires the staged sys-process wasm (the one the
// server embeds) into a fresh registry. Caller picks which
// capabilities to grant (the merged plugin declares both `exec` and
// `process` independently).
func installSysProcess(t *testing.T, granted []pluginbundle.CapabilityID) *plugin.Registry {
	t.Helper()
	const id = "com.platypus.sys-process"
	ver := stagedVersion(t, id)
	wasm := stagedWasmBytes(t, id, ver, "sys_process.wasm")
	manifestBytes := stagedManifestBytes(t, id, ver)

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
	sig, err := pluginbundle.SignPackage(sk, []byte(manifestStr), wasm)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := plugin.New(plugin.Options{Paths: paths, SystemPublisherKey: []byte(pluginbundle.EncodePublicKey(pk, ""))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })

	if err := reg.InstallFromBytes(context.Background(), plugin.InstallParams{
		PluginID:            id,
		Version:             ver,
		PublisherPubkey:     []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:            []byte(manifestStr),
		Wasm:                wasm,
		Signature:           sig,
		Actor:               "test",
		GrantedCapabilities: granted,
	}, nil); err != nil {
		t.Fatal(err)
	}
	return reg
}

// TestProcessExec_Stdout: a simple `/bin/echo hello` returns exit
// code 0, stdout containing "hello", and an empty error.
func TestProcessExec_Stdout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/bin/echo not available on windows")
	}
	if _, err := os.Stat("/bin/echo"); err != nil {
		t.Skipf("/bin/echo not present: %v", err)
	}
	reg := installSysProcess(t, []pluginbundle.CapabilityID{"exec"})

	resp := bridge.Exec(reg)(context.Background(), &v2pb.ExecRequest{
		Command:   "/bin/echo",
		Args:      []string{"hello"},
		TimeoutMs: 5000,
	})
	if resp.GetError() != "" {
		t.Fatalf("exec error: %s", resp.GetError())
	}
	if resp.GetExitCode() != 0 {
		t.Errorf("exit_code = %d; want 0", resp.GetExitCode())
	}
	if !strings.Contains(string(resp.GetStdout()), "hello") {
		t.Errorf("stdout = %q; want to contain hello", resp.GetStdout())
	}
}

// TestProcessExec_NonZeroExit: exit codes round-trip; an explicit
// `sh -c "exit 7"` lands as exit_code=7 with no transport error.
func TestProcessExec_NonZeroExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/bin/sh not available on windows")
	}
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skipf("/bin/sh not present: %v", err)
	}
	reg := installSysProcess(t, []pluginbundle.CapabilityID{"exec"})

	resp := bridge.Exec(reg)(context.Background(), &v2pb.ExecRequest{
		Command:   "/bin/sh",
		Args:      []string{"-c", "exit 7"},
		TimeoutMs: 5000,
	})
	if resp.GetExitCode() != 7 {
		t.Errorf("exit_code = %d; want 7", resp.GetExitCode())
	}
}

// TestProcessExec_TimeoutSaysSo: the exit code of a command killed at its
// timeout (1 on Windows, -1 elsewhere) does not tell why it ended.
func TestProcessExec_TimeoutSaysSo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sleep not available on windows")
	}
	reg := installSysProcess(t, []pluginbundle.CapabilityID{"exec"})
	resp := bridge.Exec(reg)(context.Background(), &v2pb.ExecRequest{
		Command: "sleep", Args: []string{"30"}, TimeoutMs: 300,
	})
	if got := string(resp.GetStderr()) + resp.GetError(); !strings.Contains(got, "timed out after 300 ms") {
		t.Errorf("a timeout is reported as exit %d, %q", resp.GetExitCode(), got)
	}
}

// TestProcessExec_DeniedWithoutCapability: granting only `process`
// (not `exec`) means the host rejects exec calls with capability
// denied. Different families = independent grants, mirroring the
// merge's intent.
func TestProcessExec_DeniedWithoutCapability(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/bin/echo not available on windows")
	}
	reg := installSysProcess(t, []pluginbundle.CapabilityID{"process"}) // exec NOT granted

	resp := bridge.Exec(reg)(context.Background(), &v2pb.ExecRequest{
		Command:   "/bin/echo",
		Args:      []string{"x"},
		TimeoutMs: 5000,
	})
	// Plugin sees capability denial as Envelope.error; bridge surfaces
	// it through ExecResponse.error rather than as a transport error.
	if resp.GetError() == "" {
		t.Errorf("expected a denied error, got exit_code=%d stdout=%q",
			resp.GetExitCode(), resp.GetStdout())
	}
}

// TestProcessExec_StderrCapture: we route stderr through the same
// envelope as stdout. Confirm a process writing to stderr surfaces
// non-empty Stderr in the response.
func TestProcessExec_StderrCapture(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/bin/sh not available on windows")
	}
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skipf("/bin/sh not present: %v", err)
	}
	reg := installSysProcess(t, []pluginbundle.CapabilityID{"exec"})

	resp := bridge.Exec(reg)(context.Background(), &v2pb.ExecRequest{
		Command:   "/bin/sh",
		Args:      []string{"-c", "echo OUT; echo ERR 1>&2"},
		TimeoutMs: 5000,
	})
	if resp.GetError() != "" {
		t.Fatalf("exec error: %s", resp.GetError())
	}
	if !strings.Contains(string(resp.GetStdout()), "OUT") {
		t.Errorf("stdout = %q; want to contain OUT", resp.GetStdout())
	}
	if !strings.Contains(string(resp.GetStderr()), "ERR") {
		t.Errorf("stderr = %q; want to contain ERR", resp.GetStderr())
	}
}

// TestProcessExec_ChildKeepsOutputOpen: a child that a command leaves
// behind with its output open does not hold the call, whether the command
// ended by itself or at its timeout.
func TestProcessExec_ChildKeepsOutputOpen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh")
	}
	reg := installSysProcess(t, []pluginbundle.CapabilityID{"exec"})
	for name, tc := range map[string]struct {
		script string
		ok     bool
	}{
		"ended":     {"echo hello; sleep 40 & exit 0", true},
		"timed out": {"echo hello; sleep 40 & sleep 40", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // each waits about five seconds for the child
			start := time.Now()
			resp := bridge.Exec(reg)(context.Background(), &v2pb.ExecRequest{
				Command: "/bin/sh", Args: []string{"-c", tc.script}, TimeoutMs: 1000,
			})
			if took := time.Since(start); took > 25*time.Second {
				t.Errorf("took %v", took)
			}
			if ok := resp.GetError() == "" && resp.GetExitCode() == 0; ok != tc.ok {
				t.Errorf("exit %d, error %q", resp.GetExitCode(), resp.GetError())
			}
			if tc.ok && !strings.Contains(string(resp.GetStdout()), "hello") {
				t.Errorf("stdout = %q", resp.GetStdout())
			}
		})
	}
}

// The output goes past the plugin: every byte of it, up to a limit that fits
// into one frame, also where the plugin has not that much memory.
func TestProcessExec_EveryByteUpToTheLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh")
	}
	reg := installSysProcess(t, []pluginbundle.CapabilityID{"exec"})
	run := func(script string) *v2pb.ExecResponse {
		t.Helper()
		r := bridge.Exec(reg)(context.Background(), &v2pb.ExecRequest{Command: "/bin/sh", Args: []string{"-c", script}, Raw: true, TimeoutMs: 20_000})
		if r.GetError() != "" {
			t.Fatal(r.GetError())
		}
		return r
	}
	if r := run(`printf 'a\000\377'; printf '\376' >&2; exit 3`); string(r.GetStdout()) != "a\x00\xff" || string(r.GetStderr()) != "\xfe" || r.GetExitCode() != 3 || r.GetStdoutTruncated() || r.GetStderrTruncated() {
		t.Errorf("bytes: %v", r)
	}
	r := run(`echo first; head -c 40000000 /dev/zero; head -c 40000000 /dev/zero >&2; exit 4`)
	if !r.GetStdoutTruncated() || !r.GetStderrTruncated() || !strings.HasPrefix(string(r.GetStdout()), "first\n") || r.GetExitCode() != 4 {
		t.Errorf("a flood: %d and %d bytes, exit code %d", len(r.GetStdout()), len(r.GetStderr()), r.GetExitCode())
	}
	if err := link.WriteFrame(io.Discard, &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: r}}); err != nil {
		t.Errorf("it does not fit into a frame: %v", err)
	}
}

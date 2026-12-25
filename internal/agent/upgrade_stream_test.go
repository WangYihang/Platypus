package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fakeDistributor stands in for the server's distributor routes
// during agent-side upgrade tests. The release pipeline normally
// uploads manifest + sig + binary to S3 and the server proxies
// reads back; for unit tests we just serve hand-built bytes
// straight from memory.
type fakeDistributor struct {
	manifest     []byte
	signature    []byte
	binary       []byte
	binarySHA256 string

	// Knobs for negative-path tests.
	manifestStatus int // 0 → 200
	sigStatus      int // 0 → 200
	binStatus      int // 0 → 200
}

func (f *fakeDistributor) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/manifest/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case len(r.URL.Path) >= len("/v1/manifest/") && r.URL.Path[len("/v1/manifest/"):] == "stable/signature":
			if f.sigStatus != 0 {
				http.Error(w, "boom", f.sigStatus)
				return
			}
			_, _ = w.Write(f.signature)
		case r.URL.Path == "/v1/manifest/stable":
			if f.manifestStatus != 0 {
				http.Error(w, "boom", f.manifestStatus)
				return
			}
			_, _ = w.Write(f.manifest)
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/v1/artifacts/", func(w http.ResponseWriter, r *http.Request) {
		if f.binStatus != 0 {
			http.Error(w, "boom", f.binStatus)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(f.binary)))
		_, _ = w.Write(f.binary)
	})
	return mux
}

// buildFakeRelease signs a manifest for this platform with a new key and
// returns what the runner needs for an upgrade.
func buildFakeRelease(t *testing.T, version string) (*fakeDistributor, string, ed25519.PrivateKey) {
	t.Helper()
	return buildRelease(t, version, fakeAgent(t, "fake-agent-"+version))
}

// fakeAgent is a program that starts, with name in it. Windows runs no
// scripts: there it is this test, which ends in TestMain.
func fakeAgent(t *testing.T, name string) []byte {
	t.Helper()
	if runtime.GOOS != "windows" {
		return []byte("#!/bin/sh\necho " + name + "\n")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self) //nolint:gosec // G304: this test
	if err != nil {
		t.Fatal(err)
	}
	return append(b, name...)
}

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		os.Exit(0) // as a fakeAgent
	}
	os.Exit(m.Run())
}

// buildRelease is buildFakeRelease with the given agent.
func buildRelease(t *testing.T, version string, binary []byte) (*fakeDistributor, string, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("genkey: %v", err)
	}

	sum := sha256.Sum256(binary)

	manifest := distributorManifest{
		Version:    version,
		Channel:    "stable",
		ReleasedAt: time.Now().UTC(),
		Artifacts: []distributorArtifact{{
			OS:     runtime.GOOS,
			Arch:   runtime.GOARCH,
			Key:    "platypus-agent-" + version,
			Size:   int64(len(binary)),
			SHA256: hex.EncodeToString(sum[:]),
		}},
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	sig := ed25519.Sign(priv, manifestBytes)
	sigB64 := base64.StdEncoding.EncodeToString(sig)

	return &fakeDistributor{
		manifest:     manifestBytes,
		signature:    []byte(sigB64),
		binary:       binary,
		binarySHA256: hex.EncodeToString(sum[:]),
	}, base64.StdEncoding.EncodeToString(pub), priv
}

// readAllProgress drains the client side of the paired stream until
// it sees a terminal phase. Returns the slice of frames in order so
// tests can assert phase progression and final state.
func readAllProgress(t *testing.T, r *bytes.Buffer, until time.Time) []*v2pb.UpgradeProgress {
	t.Helper()
	var out []*v2pb.UpgradeProgress
	for time.Now().Before(until) {
		var p v2pb.UpgradeProgress
		if err := link.ReadFrame(r, &p); err != nil {
			break
		}
		out = append(out, &p)
		if p.Phase == v2pb.UpgradeProgress_PHASE_EXITING ||
			p.Phase == v2pb.UpgradeProgress_PHASE_FAILED {
			break
		}
	}
	return out
}

// runUpgrade wires up the runner against a fake distributor, drives
// one Handle() call, and returns the parsed progress frames + the
// post-upgrade state of the binary path.
func runUpgrade(t *testing.T, fd *fakeDistributor, pubB64 string, req *v2pb.AgentUpgradeRequest) (
	progress []*v2pb.UpgradeProgress,
	binaryPath string,
	restarted bool,
	err error,
) {
	t.Helper()
	return runUpgradeAs(t, fd, pubB64, req, "")
}

// runUpgradeAs is runUpgrade with the running agent's version set
// ("" keeps version.Version).
func runUpgradeAs(t *testing.T, fd *fakeDistributor, pubB64 string, req *v2pb.AgentUpgradeRequest, running string) (
	progress []*v2pb.UpgradeProgress,
	binaryPath string,
	restarted bool,
	err error,
) {
	t.Helper()

	srv := httptest.NewTLSServer(fd.handler())
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	binaryPath = filepath.Join(dir, "platypus-agent")
	if err := os.WriteFile(binaryPath, []byte("OLD"), 0o755); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// One end of an in-memory full-duplex byte stream feeds the
	// runner (it writes progress here); the other end is read in
	// the test thread.
	pipeRead := &bytes.Buffer{}
	pipeWrite := &threadSafeWriter{w: pipeRead}

	runner := &UpgradeRunner{
		DistributorBaseURL:  func() string { return srv.URL },
		HTTPClient:          srv.Client(),
		SigningPublicKeyB64: pubB64,
		BinaryPath:          binaryPath,
		Restart:             func() error { restarted = true; return nil },
		Now:                 time.Now,
		CurrentVersion:      running,
	}

	stream := &readWriteCloser{Writer: pipeWrite, Reader: &bytes.Buffer{} /* runner only writes */}
	err = runner.Handle(context.Background(), stream, req)

	progress = readAllProgress(t, pipeRead, time.Now().Add(2*time.Second))
	return
}

// threadSafeWriter serializes concurrent writes from runner ↔
// progressReader so the bytes.Buffer underneath stays consistent.
type threadSafeWriter struct {
	mu sync.Mutex
	w  *bytes.Buffer
}

func (t *threadSafeWriter) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.w.Write(b)
}

// readWriteCloser glues a Writer + Reader into the io.ReadWriteCloser
// that Handle expects. Close is a no-op because the in-memory buffer
// has no underlying resource.
type readWriteCloser struct {
	Writer interface {
		Write([]byte) (int, error)
	}
	Reader interface {
		Read([]byte) (int, error)
	}
}

func (r *readWriteCloser) Write(b []byte) (int, error) { return r.Writer.Write(b) }
func (r *readWriteCloser) Read(b []byte) (int, error)  { return r.Reader.Read(b) }
func (r *readWriteCloser) Close() error                { return nil }

func TestUpgradeRunner_HappyPath(t *testing.T) {
	fd, pub, _ := buildFakeRelease(t, "1.6.0")

	progress, binaryPath, restarted, err := runUpgrade(t, fd, pub, &v2pb.AgentUpgradeRequest{
		TargetVersion: "1.6.0",
		Channel:       "stable",
		Actor:         "user:tester",
	})

	if err != nil {
		t.Fatalf("Handle: unexpected error: %v", err)
	}
	if !restarted {
		t.Fatal("not restarted")
	}

	// We expect to see at minimum: FETCH_MANIFEST → VERIFY_SIG →
	// DOWNLOAD → VERIFY_SHA256 → INSTALL → EXITING. The download
	// may emit extra DOWNLOAD frames depending on tick timing;
	// tolerate that.
	expectedTerminal := v2pb.UpgradeProgress_PHASE_EXITING
	gotTerminal := progress[len(progress)-1].Phase
	if gotTerminal != expectedTerminal {
		t.Fatalf("terminal phase = %v; want %v; frames = %+v",
			gotTerminal, expectedTerminal, progress)
	}
	wantPhases := []v2pb.UpgradeProgress_Phase{
		v2pb.UpgradeProgress_PHASE_FETCH_MANIFEST,
		v2pb.UpgradeProgress_PHASE_VERIFY_SIG,
		v2pb.UpgradeProgress_PHASE_DOWNLOAD,
		v2pb.UpgradeProgress_PHASE_VERIFY_SHA256,
		v2pb.UpgradeProgress_PHASE_INSTALL,
		v2pb.UpgradeProgress_PHASE_EXITING,
	}
	seen := map[v2pb.UpgradeProgress_Phase]bool{}
	for _, p := range progress {
		seen[p.Phase] = true
	}
	for _, want := range wantPhases {
		if !seen[want] {
			t.Errorf("missing phase %v in progress trace; got phases %v", want, progress)
		}
	}

	// Binary on disk should now be the new content.
	got, err := os.ReadFile(binaryPath)
	if err != nil {
		t.Fatalf("read installed binary: %v", err)
	}
	if !bytes.Contains(got, []byte("fake-agent-1.6.0")) {
		t.Fatalf("installed binary content = %q; want fake-agent-1.6.0", got)
	}

	// .bak should hold the old content.
	bak, err := os.ReadFile(binaryPath + ".bak")
	if err != nil {
		t.Fatalf("read .bak: %v", err)
	}
	if string(bak) != "OLD" {
		t.Fatalf(".bak content = %q; want OLD", bak)
	}
}

func TestUpgradeRunner_VersionMismatchRefuses(t *testing.T) {
	fd, pub, _ := buildFakeRelease(t, "1.6.0")

	progress, _, restarted, err := runUpgrade(t, fd, pub, &v2pb.AgentUpgradeRequest{
		TargetVersion: "1.7.0", // manifest says 1.6.0, operator wanted 1.7.0
		Channel:       "stable",
	})
	if err == nil {
		t.Fatalf("Handle: expected error on version mismatch")
	}
	if restarted {
		t.Fatal("restarted")
	}
	last := progress[len(progress)-1]
	if last.Phase != v2pb.UpgradeProgress_PHASE_FAILED {
		t.Fatalf("terminal phase = %v; want FAILED", last.Phase)
	}
	if last.ErrorCode != "version_mismatch" {
		t.Fatalf("error_code = %q; want version_mismatch", last.ErrorCode)
	}
}

func TestUpgradeRunner_BadSignatureRefuses(t *testing.T) {
	fd, pub, _ := buildFakeRelease(t, "1.6.0")
	// Tamper: flip a bit in the signature.
	fd.signature = []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa==")

	progress, _, restarted, err := runUpgrade(t, fd, pub, &v2pb.AgentUpgradeRequest{Channel: "stable"})
	if err == nil {
		t.Fatalf("Handle: expected error on bad signature")
	}
	if restarted {
		t.Fatal("restarted")
	}
	last := progress[len(progress)-1]
	if last.Phase != v2pb.UpgradeProgress_PHASE_FAILED {
		t.Fatalf("terminal phase = %v; want FAILED", last.Phase)
	}
	if last.ErrorCode != "signature_mismatch" {
		t.Fatalf("error_code = %q; want signature_mismatch", last.ErrorCode)
	}
}

// What is not the agent at all is named before the hash is compared.
func TestUpgradeRunner_NamesAWrongDownload(t *testing.T) {
	for _, tc := range []struct {
		name, body, code string
	}{
		{"a page", "<!DOCTYPE html><html></html>", "artifact_not_a_binary"},
		{"cut", "#!/bin/sh", "size_mismatch"},
		{"too long", strings.Repeat("x", 1000), "size_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fd, pub, _ := buildFakeRelease(t, "1.6.0")
			fd.binary = []byte(tc.body)
			progress, bin, restarted, err := runUpgradeAs(t, fd, pub, &v2pb.AgentUpgradeRequest{}, "1.5.0")
			if err == nil || restarted {
				t.Fatalf("err = %v, exit = %v; want a refused upgrade", err, restarted)
			}
			if got := progress[len(progress)-1].ErrorCode; got != tc.code {
				t.Errorf("error_code = %q; want %q", got, tc.code)
			}
			if raw, _ := os.ReadFile(bin); string(raw) != "OLD" {
				t.Errorf("the binary was replaced by %q", raw)
			}
			if _, err := os.Stat(bin + ".new"); err == nil {
				t.Error("the download was left behind")
			}
		})
	}
}

func TestUpgradeRunner_NoSigningKeyRefuses(t *testing.T) {
	fd, _, _ := buildFakeRelease(t, "1.6.0")

	progress, _, restarted, err := func() ([]*v2pb.UpgradeProgress, string, bool, error) {
		// Replicate runUpgrade but with empty pubkey.
		srv := httptest.NewTLSServer(fd.handler())
		t.Cleanup(srv.Close)
		dir := t.TempDir()
		bin := filepath.Join(dir, "agent")
		_ = os.WriteFile(bin, []byte("OLD"), 0o755)
		var restarted bool
		buf := &bytes.Buffer{}
		stream := &readWriteCloser{Writer: &threadSafeWriter{w: buf}, Reader: &bytes.Buffer{}}
		runner := &UpgradeRunner{
			DistributorBaseURL:  func() string { return srv.URL },
			HTTPClient:          srv.Client(),
			SigningPublicKeyB64: "", // the gate we're testing
			BinaryPath:          bin,
			Restart:             func() error { restarted = true; return nil },
		}
		err := runner.Handle(context.Background(), stream, &v2pb.AgentUpgradeRequest{Channel: "stable"})
		return readAllProgress(t, buf, time.Now().Add(time.Second)), bin, restarted, err
	}()

	if err == nil {
		t.Fatalf("Handle: expected error when SigningPublicKeyB64 is empty")
	}
	if restarted {
		t.Fatal("restarted")
	}
	if len(progress) == 0 {
		t.Fatalf("expected at least a PHASE_FAILED frame")
	}
	last := progress[len(progress)-1]
	if last.Phase != v2pb.UpgradeProgress_PHASE_FAILED {
		t.Fatalf("terminal phase = %v; want FAILED", last.Phase)
	}
	if last.ErrorCode != "not_configured" {
		t.Fatalf("error_code = %q; want not_configured", last.ErrorCode)
	}
}

func TestUpgradeRunner_ManifestFetchFailureSurfaces(t *testing.T) {
	fd, pub, _ := buildFakeRelease(t, "1.6.0")
	fd.manifestStatus = http.StatusServiceUnavailable

	progress, _, restarted, err := runUpgrade(t, fd, pub, &v2pb.AgentUpgradeRequest{Channel: "stable"})
	if err == nil {
		t.Fatalf("Handle: expected error on manifest 503")
	}
	if restarted {
		t.Fatal("restarted")
	}
	last := progress[len(progress)-1]
	if last.Phase != v2pb.UpgradeProgress_PHASE_FAILED {
		t.Fatalf("terminal phase = %v; want FAILED", last.Phase)
	}
	if last.ErrorCode != "manifest_fetch_failed" {
		t.Fatalf("error_code = %q; want manifest_fetch_failed", last.ErrorCode)
	}
}

func TestUpgradeRunner_PlatformUnsupportedRefuses(t *testing.T) {
	fd, pub, priv := buildFakeRelease(t, "1.6.0")
	// Rewrite the manifest with a single artifact for some other
	// platform that won't match the test runner.
	m := distributorManifest{
		Version: "1.6.0",
		Channel: "stable",
		Artifacts: []distributorArtifact{{
			OS:     "plan9", // never matches a real Go test runner
			Arch:   "amd64",
			Key:    "platypus-agent-plan9-amd64",
			Size:   1,
			SHA256: hex.EncodeToString(sha256.New().Sum(nil)),
		}},
	}
	mb, _ := json.Marshal(m)
	fd.manifest = mb
	fd.signature = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, mb)))

	progress, _, restarted, err := runUpgrade(t, fd, pub, &v2pb.AgentUpgradeRequest{Channel: "stable"})
	if err == nil {
		t.Fatalf("Handle: expected error on platform mismatch")
	}
	if restarted {
		t.Fatal("restarted")
	}
	last := progress[len(progress)-1]
	if last.Phase != v2pb.UpgradeProgress_PHASE_FAILED {
		t.Fatalf("terminal phase = %v; want FAILED", last.Phase)
	}
	if last.ErrorCode != "platform_unsupported" {
		t.Fatalf("error_code = %q; want platform_unsupported", last.ErrorCode)
	}
}

// _ = tls is here so a future add of a TLS-cert assertion test
// already has the import without a churn-y diff.
var _ = tls.VersionTLS12

// TestUpgradeRunner_OneAtATime: a second upgrade is refused while one
// runs, the first still installs, and what an earlier one left is removed.
func TestUpgradeRunner_OneAtATime(t *testing.T) {
	fd, pub, _ := buildFakeRelease(t, "1.6.0")
	started, release := make(chan struct{}), make(chan struct{})
	inner := fd.handler()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/artifacts/") {
			close(started)
			<-release
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	bin := filepath.Join(dir, "platypus-agent")
	for _, name := range []string{"platypus-agent", "platypus-agent.new", "platypus-agent.123.new", "platypus-agent.conf.new"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("OLD"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	runner := &UpgradeRunner{
		DistributorBaseURL: func() string { return srv.URL }, HTTPClient: srv.Client(), SigningPublicKeyB64: pub,
		BinaryPath: bin, Restart: func() error { return nil },
	}
	handle := func() error {
		stream := &readWriteCloser{Writer: &threadSafeWriter{w: &bytes.Buffer{}}, Reader: &bytes.Buffer{}}
		return runner.Handle(context.Background(), stream, &v2pb.AgentUpgradeRequest{})
	}
	first := make(chan error, 1)
	go func() { first <- handle() }()
	select {
	case <-started:
	case err := <-first:
		t.Fatalf("ended before the download: %v", err)
	}
	second := handle()
	close(release)
	var ue *upgradeError
	if !errors.As(second, &ue) || ue.Code != "upgrade_in_progress" {
		t.Errorf("second upgrade: %v", second)
	}
	if err := <-first; err != nil {
		t.Fatalf("first upgrade: %v", err)
	}
	if got, err := os.ReadFile(bin); err != nil || !bytes.Contains(got, []byte("fake-agent-1.6.0")) {
		t.Errorf("installed %q, %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{"platypus-agent", "platypus-agent.bak", "platypus-agent.conf.new"}; !slices.Equal(names, want) {
		t.Errorf("files %v, want %v", names, want)
	}
}

// TestUpgradeRunner_OtherBinaryRefuses: a download that is not what the
// manifest names is not installed and leaves no file.
func TestUpgradeRunner_OtherBinaryRefuses(t *testing.T) {
	fd, pub, _ := buildFakeRelease(t, "1.6.0")
	fd.binary = bytes.Repeat([]byte("x"), len(fd.binary))
	_, bin, restarted, err := runUpgrade(t, fd, pub, &v2pb.AgentUpgradeRequest{})
	var ue *upgradeError
	if !errors.As(err, &ue) || ue.Code != "sha256_mismatch" || restarted {
		t.Fatalf("err %v, restarted %v", err, restarted)
	}
	if got, _ := os.ReadFile(bin); string(got) != "OLD" {
		t.Errorf("binary = %q", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(bin)); len(entries) != 1 {
		t.Errorf("files left: %v", entries)
	}
}

// What can go wrong after the checks must leave the host with a running
// agent and a whole binary: the old one.
func TestUpgradeRunner_KeepsTheOldAgent(t *testing.T) {
	restarts := func() error { return nil }
	for name, tc := range map[string]struct {
		binary  string
		restart func() error
		code    string // of the error
		started bool   // the upgrade got as far as the restart
	}{
		"new one does not start":   {"#!/bin/sh\necho no such library >&2; exit 127\n", restarts, "install_failed", false},
		"not for this system":      {"\x7fELF of another one", restarts, "install_failed", false},
		"platform without restart": {string(fakeAgent(t, "")), nil, "restart_unsupported", false},
		"restart fails":            {string(fakeAgent(t, "")), func() error { return errors.New("exec: permission denied") }, "restart_failed", true},
	} {
		t.Run(name, func(t *testing.T) {
			fd, pub, _ := buildRelease(t, "1.6.0", []byte(tc.binary))
			srv := httptest.NewTLSServer(fd.handler())
			defer srv.Close()
			bin := filepath.Join(t.TempDir(), "platypus-agent")
			if err := os.WriteFile(bin, []byte("OLD"), 0o700); err != nil { //nolint:gosec // G306: a binary
				t.Fatal(err)
			}
			buf := &bytes.Buffer{}
			runner := &UpgradeRunner{
				DistributorBaseURL: func() string { return srv.URL }, HTTPClient: srv.Client(), SigningPublicKeyB64: pub,
				BinaryPath: bin, Restart: tc.restart, CurrentVersion: "1.5.0",
			}
			err := runner.Handle(context.Background(), &readWriteCloser{Writer: buf, Reader: &bytes.Buffer{}}, &v2pb.AgentUpgradeRequest{})
			var uerr *upgradeError
			if !errors.As(err, &uerr) || uerr.Code != tc.code {
				t.Fatalf("error %v; want %s", err, tc.code)
			}
			frames := readAllProgress(t, buf, time.Now().Add(time.Second))
			if last := frames[len(frames)-1]; (last.Phase == v2pb.UpgradeProgress_PHASE_EXITING) != tc.started {
				t.Errorf("ended with %v", last)
			}
			if got, err := os.ReadFile(bin); err != nil || string(got) != "OLD" { //nolint:gosec // G304: the test's file
				t.Errorf("binary is %q, %v", got, err)
			}
			if _, err := os.Stat(bin + ".new"); err == nil {
				t.Error(".new was left behind")
			}
		})
	}
}

// On Windows the running binary is moved away, not replaced.
func TestSwapRunning(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "agent.exe")
	tmp, bak := bin+".new", bin+".bak"
	is := func(path, want string) {
		t.Helper()
		if got, _ := os.ReadFile(path); string(got) != want { //nolint:gosec // G304: the test's file
			t.Errorf("%s is %q, want %q", path, got, want)
		}
	}
	for path, body := range map[string]string{bin: "old", tmp: "new", bak: "older"} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := swapRunning(tmp, bin, bak); err != nil {
		t.Fatal(err)
	}
	is(bin, "new")
	is(bak, "old")
	// Without a new one the current goes back to its place.
	if err := swapRunning(tmp, bin, bak); err == nil {
		t.Error("no error without a new binary")
	}
	is(bin, "new")
}

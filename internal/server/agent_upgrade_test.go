package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/core/artifact"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/webui"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The keys of a release as each publisher writes them. Those of the image
// and of release-publish.sh are read from the files, so that a change
// there is tested here too; a GitHub release has flat names (.goreleaser.yaml).
func releaseKeys(t *testing.T, version string) map[string]string {
	t.Helper()
	line := regexp.MustCompile(`(?m)^\s*key="(artifacts/.*)"`)
	fill := strings.NewReplacer(
		"${relver}", version, "${os}", runtime.GOOS, "${arch}", runtime.GOARCH, "${ext}", "",
		"${VERSION}", version, "${GOOS}", runtime.GOOS, "${GOARCH}", runtime.GOARCH,
		`$(basename "$out")`, "platypus-agent",
	)
	keys := map[string]string{
		"GitHub release": fmt.Sprintf("platypus-agent_%s_%s", runtime.GOOS, runtime.GOARCH),
	}
	for _, file := range []string{"Dockerfile", "scripts/release-publish.sh"} {
		raw, err := os.ReadFile(filepath.Join("../..", file))
		if err != nil {
			t.Fatal(err)
		}
		m := line.FindSubmatch(raw)
		if m == nil {
			t.Fatalf("%s: no line key=\"artifacts/…\"", file)
		}
		key := fill.Replace(string(m[1]))
		if strings.Contains(key, "$") {
			t.Fatalf("%s: unknown variable in %q", file, key)
		}
		keys[file] = key
	}
	return keys
}

// testRelease is a signed release tree with one agent for this platform.
type testRelease struct {
	version, key, pub string
	binary            []byte
	files             map[string][]byte
}

func newTestRelease(t *testing.T, version, key string) *testRelease {
	t.Helper()
	return newTestReleaseFor(t, version, key, runtime.GOOS, runtime.GOARCH)
}

func newTestReleaseFor(t *testing.T, version, key, osName, arch string) *testRelease {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	r := &testRelease{version: version, key: key, pub: base64.StdEncoding.EncodeToString(pub)}
	r.binary = append([]byte("#!/bin/sh\nexit 0\n"), bytes.Repeat([]byte("agent "+version+"\n"), 100_000)...) // starts, as the agent tries
	manifest := fmt.Appendf(nil,
		`{"version":"%s","channel":"stable","released_at":"2026-12-22T00:00:00Z","artifacts":[{"os":"%s","arch":"%s","key":"%s","size":%d,"sha256":"%x"}]}`,
		version, osName, arch, key, len(r.binary), sha256.Sum256(r.binary))
	r.files = map[string][]byte{
		"manifest/stable.json":     manifest,
		"manifest/stable.json.sig": ed25519.Sign(priv, manifest),
		key:                        r.binary,
	}
	return r
}

func (r *testRelease) local(t *testing.T) artifact.Store {
	t.Helper()
	dir := t.TempDir()
	for name, data := range r.files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	store, err := artifact.NewLocalStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func (r *testRelease) bucket(t *testing.T) artifact.Store {
	t.Helper()
	objects := objstoretest.S3(t)
	for name, data := range r.files {
		if err := objstore.PutBytes(context.Background(), objects, releasesPrefix+name, data, objstore.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	return &artifact.ObjectStore{Objects: objects, Root: releasesPrefix}
}

// serveReleases is the server as an agent sees it: the distributor, and
// the web UI for what no route takes.
func serveReleases(t *testing.T, store, fallback artifact.Store) *httptest.Server {
	t.Helper()
	engine := gin.New()
	core.RegisterDistributorRoutes(engine, core.DistributorArgs{Store: store, Fallback: fallback})
	webui.RegisterRoutes(engine)
	srv := httptest.NewTLSServer(engine)
	t.Cleanup(srv.Close)
	return srv
}

type progressLog struct{ bytes.Buffer }

func (*progressLog) Close() error { return nil }

// last returns the final progress frame.
func (p *progressLog) last() *v2pb.UpgradeProgress {
	last := &v2pb.UpgradeProgress{}
	for {
		var frame v2pb.UpgradeProgress
		if link.ReadFrame(&p.Buffer, &frame) != nil {
			return last
		}
		last = &frame
	}
}

// upgradeAgent runs the agent's own upgrade against srv and returns what
// it reported last and the binary it left.
func upgradeAgent(t *testing.T, srv *httptest.Server, pub string) (*v2pb.UpgradeProgress, []byte) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "platypus-agent")
	if err := os.WriteFile(bin, []byte("old"), 0o700); err != nil { //nolint:gosec // G306: a binary to run
		t.Fatal(err)
	}
	progress := &progressLog{}
	runner := &agent.UpgradeRunner{
		DistributorBaseURL: func() string { return srv.URL }, HTTPClient: srv.Client(), SigningPublicKeyB64: pub,
		BinaryPath: bin, CurrentVersion: "v2.0.0-rc.1", Restart: func() error { return nil },
	}
	_ = runner.Handle(context.Background(), progress, &v2pb.AgentUpgradeRequest{Channel: "stable"})
	got, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	return progress.last(), got
}

// The agent's own upgrade against the server's own routes, for a release
// of every publisher, up to the replaced binary.
func TestAgentUpgradesFromServer(t *testing.T) {
	const version = "v2.0.0-rc.2"
	for publisher, key := range releaseKeys(t, version) {
		r := newTestRelease(t, version, key)
		stores := map[string]func(*testing.T) artifact.Store{"local": r.local, "s3": r.bucket}
		for name, store := range stores {
			t.Run(publisher+"/"+name, func(t *testing.T) {
				srv := serveReleases(t, store(t), nil)
				last, got := upgradeAgent(t, srv, r.pub)
				if last.Phase != v2pb.UpgradeProgress_PHASE_EXITING || !bytes.Equal(got, r.binary) {
					t.Fatalf("ended with %v %s %q; replaced: %v", last.Phase, last.ErrorCode, last.ErrorMessage, bytes.Equal(got, r.binary))
				}
				checkArtifactPaths(t, srv, r)
			})
		}
	}
}

// The image has the agents of a few platforms; the others come from the
// release, with the manifest and signature that belong together.
func TestAgentOfAPlatformTheImageLacks(t *testing.T) {
	const version = "v2.0.0-rc.2"
	image := newTestReleaseFor(t, version, "artifacts/x", "linux", "mips")
	release := newTestRelease(t, version, "platypus-agent_here")
	both := serveReleases(t, image.local(t), release.local(t))

	last, got := upgradeAgent(t, both, release.pub)
	if last.Phase != v2pb.UpgradeProgress_PHASE_EXITING || !bytes.Equal(got, release.binary) {
		t.Errorf("upgrade from the release ended with %v %s %q", last.Phase, last.ErrorCode, last.ErrorMessage)
	}
	checkArtifactPaths(t, both, release)
	for query, want := range map[string]*testRelease{
		"": image, "?os=linux&arch=mips": image, "?os=plan9&arch=arm": image,
		"?os=" + runtime.GOOS + "&arch=" + runtime.GOARCH: release,
	} {
		_, _, manifest := fetch(t, both, "/v1/manifest/stable"+query)
		_, _, sig := fetch(t, both, "/v1/manifest/stable/signature"+query)
		if !bytes.Equal(manifest, want.files["manifest/stable.json"]) || !bytes.Equal(sig, want.files["manifest/stable.json.sig"]) {
			t.Errorf("%q: not the manifest and signature of one release", query)
		}
	}

	off := artifact.Unavailable{Reason: "release downloads are off (--release-url)"}
	older := newTestRelease(t, "v2.0.0-rc.1", "platypus-agent_here").local(t)
	for name, tc := range map[string]struct {
		fallback artifact.Store
		limited  string
		offered  int
	}{
		"both":            {release.local(t), "", 2},
		"off":             {off, off.Reason, 1},
		"another version": {older, "version v2.0.0-rc.1", 1},
		"none":            {nil, "", 1},
	} {
		srv := serveReleases(t, image.local(t), tc.fallback)
		live := (&core.Distributor{Store: image.local(t), Fallback: tc.fallback}).LivePlatforms(context.Background())
		if len(live.Artifacts) != tc.offered || live.Version != version || !strings.Contains(live.Limited, tc.limited) || (tc.limited == "") != (live.Limited == "") {
			t.Errorf("%s: offers %+v", name, live)
		}
		status, _, body := fetch(t, srv, "/v1/artifacts/"+runtime.GOOS+"/"+runtime.GOARCH+"/latest")
		if (status == http.StatusOK) != (tc.offered == 2) || (tc.offered == 1 && !strings.Contains(string(body), tc.limited)) {
			t.Errorf("%s: agent for this platform = %d %.200s", name, status, body)
		}
	}
}

// checkArtifactPaths asks for the agent by every name it has, among them
// the escaped key that agents up to v2.0.0-rc.1 use, and by names that
// must not work.
func checkArtifactPaths(t *testing.T, srv *httptest.Server, r *testRelease) {
	t.Helper()
	platform := "/v1/artifacts/" + runtime.GOOS + "/" + runtime.GOARCH + "/"
	for _, ref := range []string{"latest", r.version, url.PathEscape(r.key), r.key} {
		status, ct, body := fetch(t, srv, platform+ref)
		if status != http.StatusOK || ct != "application/octet-stream" || !bytes.Equal(body, r.binary) {
			t.Errorf("%s = %d %s, %d bytes; want the agent", ref, status, ct, len(body))
		}
	}
	other := "artifacts/v2.0.0-rc.1/" + runtime.GOOS + "/" + runtime.GOARCH + "/platypus-agent"
	for _, path := range []string{
		platform, platform + "latest/", platform + r.version + "/", platform + "v2.0.0-rc.1",
		platform + other, platform + url.PathEscape(other), platform + r.key + "/", platform + r.key[1:],
		platform + "manifest/stable.json", platform + url.PathEscape("manifest/stable.json"),
		platform + "../" + runtime.GOARCH + "/latest", platform + "..%2F..%2Fmanifest%2Fstable.json",
		platform + url.PathEscape("../"+r.key), platform + "%252e%252e%252flatest",
		"/v1/artifacts/plan9/amd64/latest", "/v1/artifacts/plan9/amd64/" + url.PathEscape(r.key),
		"/v1/artifacts/" + runtime.GOOS + "/pdp11/latest", "/v1/artifacts/" + runtime.GOOS, "/v1/",
	} {
		if status, ct, _ := fetch(t, srv, path); status != http.StatusNotFound || !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s = %d %s; want a 404 in JSON", path, status, ct)
		}
	}
}

func fetch(t *testing.T, srv *httptest.Server, path string) (int, string, []byte) {
	t.Helper()
	resp, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header.Get("Content-Type"), body
}

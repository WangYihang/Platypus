package releases

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/core/artifact"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
)

// fakeRelease is an httptest server holding one release's assets,
// signed with a throwaway key.
type fakeRelease struct {
	t      *testing.T
	pub    ed25519.PublicKey
	priv   ed25519.PrivateKey
	assets map[string][]byte
	hits   atomic.Int64
	srv    *httptest.Server
}

func newFakeRelease(t *testing.T) *fakeRelease {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRelease{t: t, pub: pub, priv: priv, assets: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		b, ok := f.assets[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRelease) client() *Client {
	return &Client{URL: f.srv.URL, Key: f.pub, HTTP: f.srv.Client()}
}

// put stores an asset and, with sign, its signature.
func (f *fakeRelease) put(name string, data []byte, sign bool) {
	f.assets[name] = data
	if sign {
		f.assets[name+SignatureSuffix] = ed25519.Sign(f.priv, data)
	}
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// publish lays out a release: two files plus checksums.txt(.sig).
func (f *fakeRelease) publish(files map[string][]byte) {
	var lines []string
	for n, b := range files {
		f.put(n, b, false)
		lines = append(lines, fmt.Sprintf("%s  %s", sha(b), n))
	}
	f.put(ChecksumsAsset, []byte(strings.Join(lines, "\n")+"\n"), true)
}

func TestDownloadListedGood(t *testing.T) {
	f := newFakeRelease(t)
	f.publish(map[string][]byte{"ip2region_v4.xdb": []byte("geo-v4")})
	c := f.client()
	sums, err := c.Checksums(context.Background())
	if err != nil {
		t.Fatalf("Checksums: %v", err)
	}
	dst := filepath.Join(t.TempDir(), "geo", "ip2region_v4.xdb")
	if err := c.DownloadListed(context.Background(), sums, "ip2region_v4.xdb", dst); err != nil {
		t.Fatalf("DownloadListed: %v", err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "geo-v4" {
		t.Errorf("content = %q", b)
	}
	if err := c.DownloadListed(context.Background(), sums, "other", dst); !errors.Is(err, ErrNotListed) {
		t.Errorf("unlisted asset: err = %v", err)
	}
}

func TestDownloadBadChecksum(t *testing.T) {
	f := newFakeRelease(t)
	f.publish(map[string][]byte{"ip2region_v4.xdb": []byte("geo-v4")})
	f.assets["ip2region_v4.xdb"] = []byte("tampered") // served bytes differ from the signed sum
	c := f.client()
	sums, err := c.Checksums(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "ip2region_v4.xdb")
	if err := c.DownloadListed(context.Background(), sums, "ip2region_v4.xdb", dst); !errors.Is(err, ErrChecksum) {
		t.Fatalf("err = %v, want ErrChecksum", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Error("a file that failed its checksum was left at the destination")
	}
}

func TestChecksumsBadSignature(t *testing.T) {
	f := newFakeRelease(t)
	f.publish(map[string][]byte{"a": []byte("a")})
	// Edit the list after signing: a swapped hash must not verify.
	f.assets[ChecksumsAsset] = []byte(strings.Repeat("0", 64) + "  a\n")
	if _, err := f.client().Checksums(context.Background()); !errors.Is(err, ErrSignature) {
		t.Fatalf("err = %v, want ErrSignature", err)
	}
}

func TestChecksumsUnknownKey(t *testing.T) {
	f := newFakeRelease(t)
	f.publish(map[string][]byte{"a": []byte("a")})
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	c := f.client()
	c.Key = other // the release was signed by a key this build does not trust
	if _, err := c.Checksums(context.Background()); !errors.Is(err, ErrSignature) {
		t.Fatalf("err = %v, want ErrSignature", err)
	}
}

func TestNoPublicKey(t *testing.T) {
	f := newFakeRelease(t)
	f.publish(map[string][]byte{"a": []byte("a")})
	c := f.client()
	c.Key = nil
	if _, err := c.Checksums(context.Background()); !errors.Is(err, ErrNoPublicKey) {
		t.Fatalf("err = %v, want ErrNoPublicKey", err)
	}
	if f.hits.Load() != 0 {
		t.Error("fetched from the network without a key to verify against")
	}
}

func TestVerifyAcceptsBase64Signature(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	sig := ed25519.Sign(priv, []byte("x"))
	if err := Verify(pub, []byte("x"), []byte(base64.StdEncoding.EncodeToString(sig)+"\n")); err != nil {
		t.Fatal(err)
	}
	k, err := ParsePublicKey(base64.StdEncoding.EncodeToString(pub))
	if err != nil || !k.Equal(pub) {
		t.Fatalf("ParsePublicKey: %v", err)
	}
	if _, err := ParsePublicKey("bm9wZQ=="); err == nil {
		t.Error("short key accepted")
	}
}

func TestFetchFiles(t *testing.T) {
	f := newFakeRelease(t)
	f.publish(map[string][]byte{"v4.xdb": []byte("4"), "v6.xdb": []byte("6")})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "v6.xdb"), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	wrote, err := f.client().FetchFiles(context.Background(), dir, "v4.xdb", "v6.xdb")
	if err != nil || len(wrote) != 1 || wrote[0] != "v4.xdb" {
		t.Fatalf("FetchFiles = %v, %v", wrote, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "v6.xdb")); string(b) != "local" {
		t.Error("existing file overwritten")
	}
}

// agentRelease publishes a signed agent manifest with one binary.
func agentRelease(t *testing.T, bin []byte) *fakeRelease {
	f := newFakeRelease(t)
	key := "platypus-agent_v2.0.0_linux_amd64"
	m := agentManifest{Version: "v2.0.0", Artifacts: []manifestArtifact{
		{OS: "linux", Arch: "amd64", Key: key, Size: int64(len(bin)), SHA256: sha(bin)},
	}}
	raw, _ := json.Marshal(m)
	f.put(AgentManifestAsset, raw, true)
	f.put(key, bin, false)
	return f
}

func TestAgentStoreFetchesLazilyAndCaches(t *testing.T) {
	f := agentRelease(t, []byte("agent-binary"))
	dir := t.TempDir()
	s := &AgentStore{Client: f.client(), Objects: localObjects(t, dir), KeyPrefix: "release-cache/v2.0.0/"}
	ctx := context.Background()

	raw, err := s.GetObject(ctx, "manifest/stable.json")
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	sig, err := s.GetObject(ctx, "manifest/stable.json.sig")
	if err != nil || Verify(f.pub, raw, sig) != nil {
		t.Fatalf("signature not served intact: %v", err)
	}
	for range 2 {
		r, n, _, err := s.GetObjectReader(ctx, "platypus-agent_v2.0.0_linux_amd64")
		if err != nil {
			t.Fatalf("artifact: %v", err)
		}
		b, _ := io.ReadAll(r)
		_ = r.Close()
		if string(b) != "agent-binary" || n != int64(len(b)) {
			t.Fatalf("artifact = %q (%d)", b, n)
		}
	}
	// manifest + sig + one binary download; the second read is cached.
	if got := f.hits.Load(); got != 3 {
		t.Errorf("HTTP requests = %d, want 3", got)
	}
	if _, _, _, err := s.GetObjectReader(ctx, "../../etc/passwd"); err == nil {
		t.Error("key outside the manifest served")
	}

	// A fresh store on the same dir starts from the verified cache.
	f.srv.Close()
	s2 := &AgentStore{Client: f.client(), Objects: localObjects(t, dir), KeyPrefix: "release-cache/v2.0.0/"}
	if _, _, _, err := s2.GetObjectReader(ctx, "platypus-agent_v2.0.0_linux_amd64"); err != nil {
		t.Fatalf("cached store: %v", err)
	}
}

func TestAgentStoreRejectsTamperedBinary(t *testing.T) {
	f := agentRelease(t, []byte("agent-binary"))
	f.assets["platypus-agent_v2.0.0_linux_amd64"] = []byte("evil")
	s := &AgentStore{Client: f.client(), Objects: localObjects(t, t.TempDir())}
	_, _, _, err := s.GetObjectReader(context.Background(), "platypus-agent_v2.0.0_linux_amd64")
	if !errors.Is(err, ErrChecksum) || !errors.Is(err, artifact.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrChecksum wrapped in ErrUnavailable", err)
	}
}

func TestAgentStoreUnavailable(t *testing.T) {
	f := agentRelease(t, []byte("bin"))
	f.assets[AgentManifestAsset] = []byte(`{"version":"v9","artifacts":[]}`) // signature now stale
	s := &AgentStore{Client: f.client(), Objects: localObjects(t, t.TempDir())}
	_, err := s.GetObject(context.Background(), "manifest/stable.json")
	if !errors.Is(err, ErrSignature) || !errors.Is(err, artifact.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	before := f.hits.Load()
	_, _ = s.GetObject(context.Background(), "manifest/stable.json")
	if f.hits.Load() != before {
		t.Error("failed manifest fetch retried immediately")
	}
}

// Who asks may leave: what is fetched is there for the next one, and it is no
// failure of the release.
func TestAgentStoreCallerLeaves(t *testing.T) {
	f := agentRelease(t, []byte("agent-binary"))
	arrived, answer := make(chan struct{}, 10), make(chan struct{})
	files := f.srv.Config.Handler
	f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		<-answer
		files.ServeHTTP(w, r)
	})
	s := &AgentStore{Client: f.client(), Objects: localObjects(t, t.TempDir())}
	ctx, leave := context.WithCancel(context.Background())
	left := make(chan error, 1)
	go func() {
		_, err := s.GetObject(ctx, "manifest/stable.json")
		left <- err
	}()
	<-arrived
	leave()
	if err := <-left; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	close(answer)
	if _, err := s.GetObject(context.Background(), "manifest/stable.json"); err != nil {
		t.Fatalf("the next one: %v", err)
	}
	if got := f.hits.Load(); got != 2 {
		t.Errorf("HTTP requests = %d, want 2: the manifest and its signature", got)
	}
}

// Each failure in a row doubles the wait, up to a few minutes, and a success
// starts again with the first.
func TestFetchBacksOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &AgentStore{}
		tries, failing := 0, true
		ask := func() {
			_ = s.once(t.Context(), "file", time.Minute, func(context.Context) error {
				tries++
				if failing {
					return errors.New("no route")
				}
				return nil
			})
		}
		waits := func(most time.Duration) {
			t.Helper()
			ask()
			failed := tries
			time.Sleep(most*3/4 - time.Millisecond)
			ask()
			if tries != failed {
				t.Fatalf("tried again before %v", most*3/4)
			}
			time.Sleep(most/4 + time.Millisecond)
		}
		first := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second}
		for _, most := range first {
			waits(most)
		}
		for range 5 {
			ask()
			time.Sleep(retryMost)
		}
		waits(retryMost)
		failing = false
		ask()
		failing = true
		waits(first[0])
		waits(first[1])
	})
}

func TestAgentStoreFailedDownloadWaits(t *testing.T) {
	f := agentRelease(t, []byte("agent-binary"))
	f.assets["platypus-agent_v2.0.0_linux_amd64"] = []byte("other")
	s := &AgentStore{Client: f.client(), Objects: localObjects(t, t.TempDir())}
	for i := range 3 {
		if _, _, _, err := s.GetObjectReader(context.Background(), "platypus-agent_v2.0.0_linux_amd64"); !errors.Is(err, ErrChecksum) {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if got := f.hits.Load(); got != 3 {
		t.Errorf("HTTP requests = %d, want 3: manifest, signature and one download", got)
	}
}

func localObjects(t *testing.T, dir string) objstore.Store {
	t.Helper()
	l, err := objstore.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// The release cache works the same on S3: a second store (another
// replica) serves the binary the first one cached, without the release.
func TestAgentStoreSharedS3Cache(t *testing.T) {
	f := agentRelease(t, []byte("agent-binary"))
	objects := objstoretest.S3(t)
	ctx := context.Background()
	a := &AgentStore{Client: f.client(), Objects: objects, KeyPrefix: "release-cache/v2.0.0/"}
	r, _, _, err := a.GetObjectReader(ctx, "platypus-agent_v2.0.0_linux_amd64")
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	f.srv.Close()
	b := &AgentStore{Client: f.client(), Objects: objects, KeyPrefix: "release-cache/v2.0.0/"}
	r, n, _, err := b.GetObjectReader(ctx, "platypus-agent_v2.0.0_linux_amd64")
	if err != nil {
		t.Fatalf("second replica: %v", err)
	}
	data, _ := io.ReadAll(r)
	_ = r.Close()
	if string(data) != "agent-binary" || n != int64(len(data)) {
		t.Fatalf("second replica served %q", data)
	}
}

// A tampered cached binary is replaced by a fresh verified download.
func TestAgentStoreReplacesTamperedCache(t *testing.T) {
	f := agentRelease(t, []byte("agent-binary"))
	objects := localObjects(t, t.TempDir())
	ctx := context.Background()
	_ = objstore.PutBytes(ctx, objects, "assets/platypus-agent_v2.0.0_linux_amd64", []byte("evil"), objstore.PutOptions{})
	s := &AgentStore{Client: f.client(), Objects: objects}
	r, _, _, err := s.GetObjectReader(ctx, "platypus-agent_v2.0.0_linux_amd64")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(r)
	_ = r.Close()
	if string(data) != "agent-binary" {
		t.Fatalf("served %q", data)
	}
}

func TestMain(m *testing.M) { objstoretest.Main(m) }

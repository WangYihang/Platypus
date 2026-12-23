package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"testing/iotest"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core/artifact"
)

// The agent comes compressed for who asks for it, unless enough others are
// being compressed, and is the same file each time.
func TestArtifactIsCompressedOnTheWay(t *testing.T) {
	agent := bytes.Repeat([]byte("an agent "), 50_000)
	sum := sha256.Sum256(agent)
	manifest, err := json.Marshal(Manifest{Version: "v1.0.0", Channel: "stable", Artifacts: []ManifestArtifact{
		{OS: "linux", Arch: "amd64", Key: "agent", Size: int64(len(agent)), SHA256: hex.EncodeToString(sum[:])},
	}})
	if err != nil {
		t.Fatal(err)
	}
	store := artifact.NewFSStore(fstest.MapFS{"manifest/stable.json": {Data: manifest}, "agent": {Data: agent}})
	engine := gin.New()
	engine.GET("/v1/artifacts/:os/:arch/*ref", (&Distributor{Store: store}).handleArtifact)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	// get returns the unpacked body, and whether it came compressed.
	get := func(accept string) ([]byte, bool) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/artifacts/linux/amd64/latest", nil)
		if accept != "" {
			req.Header.Set("Accept-Encoding", accept)
		} // else Go asks for gzip and unpacks it, as the agent does
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%d, %v", resp.StatusCode, err)
		}
		if resp.Header.Get("Vary") != "Accept-Encoding" {
			t.Errorf("Vary: %q", resp.Header.Get("Vary"))
		}
		if !resp.Uncompressed && resp.Header.Get("Content-Length") != strconv.Itoa(len(agent)) {
			t.Errorf("Content-Length: %q", resp.Header.Get("Content-Length"))
		}
		return body, resp.Uncompressed
	}
	check := func(name, accept string, want bool) {
		t.Helper()
		if body, zip := get(accept); zip != want || !bytes.Equal(body, agent) {
			t.Errorf("%s: compressed: %v, the same file: %v", name, zip, bytes.Equal(body, agent))
		}
	}
	check("asks for gzip", "", true)
	check("asks for none", "identity", false)
	for range cap(compressions) {
		compressions <- struct{}{}
	}
	check("all places taken", "", false)
	for range cap(compressions) {
		endCompression()
	}
	check("places free again", "", true)
}

// The curl of the install script unpacks the agent, and one that breaks on the
// way is a failed download.
func TestInstallScriptDownload_Compressed(t *testing.T) {
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("no curl on this host")
	}
	agent := bytes.Repeat([]byte("an agent "), 50_000)
	var zipped atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zip := strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
		zipped.Store(zip)
		if zip {
			w.Header().Set("Content-Encoding", "gzip")
		}
		var body io.Reader = bytes.NewReader(agent)
		if r.URL.Path == "/broken" {
			body = io.MultiReader(bytes.NewReader(agent[:len(agent)/2]), iotest.ErrReader(errors.New("the store is gone")))
		}
		_ = sendArtifact(w, body, int64(len(agent)), zip, defaultDownloadPace)
	}))
	defer srv.Close()

	// No other downloader, which would try again.
	bin := t.TempDir()
	for name, path := range map[string]string{"curl": curl, "grep": "grep"} {
		if path, err = exec.LookPath(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	for path, whole := range map[string]bool{"/whole": true, "/broken": false} {
		out := filepath.Join(t.TempDir(), "agent")
		script := strings.Join(posixDownloadFunc, "\n") + "\nTLS_MODE=insecure\ndownload_with_fallback \"$1\" \"$2\"\n"
		cmd := exec.Command("/bin/sh", "-c", script, "sh", srv.URL+path, out)
		cmd.Env = []string{"PATH=" + bin}
		said, err := cmd.CombinedOutput()
		if !zipped.Load() {
			t.Skip("this curl cannot unpack gzip")
		}
		got, _ := os.ReadFile(out)
		if (err == nil) != whole || bytes.Equal(got, agent) != whole {
			t.Errorf("%s: %v, %d of %d bytes: %s", path, err, len(got), len(agent), said)
		}
	}
}

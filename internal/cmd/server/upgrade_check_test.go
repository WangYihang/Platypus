package server

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/releases"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

func TestUpgradeCheck(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func(key, v string) { releases.PublicKey, version.Version = key, v }(releases.PublicKey, version.Version)
	releases.PublicKey, version.Version = base64.StdEncoding.EncodeToString(pub), "v2.1.0"
	version.Edition = "example.1"
	err = upgradeCheck(t.Context(), &config.Options{}, upgradeCheckCmd{To: "v2.2.0"}, io.Discard, io.Discard)
	if version.Edition = ""; err == nil || !strings.Contains(err.Error(), "v2.1.0 (Example 1)") {
		t.Errorf("another edition: %v", err)
	}
	schema, err := storage.ExpectedSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}

	const program = "the new program"
	digest := "sha256:" + strings.Repeat("0a", 32)
	files := map[string][]byte{
		"platypus-server_" + runtime.GOOS + "_" + runtime.GOARCH: []byte(program),
		releases.ChecksumsAsset:                                  fmt.Appendf(nil, "%x  platypus-server_%s_%s\n", sha256.Sum256([]byte(program)), runtime.GOOS, runtime.GOARCH),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, sig := strings.CutSuffix(path.Base(r.URL.Path), releases.SignatureSuffix)
		if data := files[name]; data == nil {
			http.NotFound(w, r)
		} else if sig {
			_, _ = w.Write(ed25519.Sign(priv, data))
		} else {
			_, _ = w.Write(data)
		}
	}))
	defer srv.Close()

	cfg := &config.Options{DataDir: t.TempDir(), ReleaseURL: srv.URL}
	db, err := storage.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	manifests := filepath.Join(cfg.ReleasesDir(), "manifest")
	if err := os.MkdirAll(manifests, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manifests, "stable.json"), []byte(`{"version":"main-9daf17f9"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		to               string
		schema, requires int64
		want, wantErr    string
	}{
		{"v2.2.0", schema + 2, schema, "back=plain\n", ""},
		{"v2.2.0", schema + 2, schema + 1, "back=backup\n", ""},
		{"v2.2.0", schema - 1, 1, "", "newer build"},
		{"v2.3.0", schema, schema, "", "is of v2.2.0"},
		{"v2.1.0", schema, schema, "", "already"},
		{"v2.0.0", schema, schema, "", "older than this server"},
		{"latest", schema, schema, "", "not a version"},
	} {
		r := releases.Release{Version: "v2.2.0", Schema: c.schema, SchemaRequires: c.requires, SecureFrom: "v2.0.0", Images: map[string]string{"server": digest}}
		if files[releases.ReleaseAsset], err = json.Marshal(r); err != nil {
			t.Fatal(err)
		}
		var out, say bytes.Buffer
		saved := filepath.Join(t.TempDir(), "platypus-server")
		err := upgradeCheck(t.Context(), cfg, upgradeCheckCmd{To: c.to, Save: saved}, &out, &say)
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) || out.Len() > 0 {
				t.Errorf("%s: %v, want %q; wrote %q", c.to, err, c.wantErr, &out)
			}
			continue
		}
		if got := out.String(); err != nil || !strings.Contains(got, c.want) || !strings.Contains(got, "from=v2.1.0\nto=v2.2.0\nimage="+digest+"\n") {
			t.Errorf("%v\n%s", err, got)
		}
		if !strings.Contains(say.String(), "main-9daf17f9") {
			t.Errorf("does not name the agents that win:\n%s", &say)
		}
		if raw, err := os.ReadFile(saved); string(raw) != program {
			t.Errorf("saved %q, %v", raw, err)
		}
	}
	var before, same, fresh bytes.Buffer
	identity := func(cfg *config.Options, out *bytes.Buffer) {
		if err := upgradeCheck(t.Context(), cfg, upgradeCheckCmd{Identity: true}, out, io.Discard); err != nil {
			t.Error(err)
		}
	}
	other := &config.Options{DataDir: t.TempDir()}
	otherDB, err := storage.Open(other.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = otherDB.Close() }()
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	for _, db := range []*storage.DB{db, otherDB} {
		if _, err := linkkey.New(db).Ensure(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	identity(cfg, &before)
	identity(cfg, &same)
	identity(other, &fresh)
	if before.String() != same.String() || before.String() == fresh.String() || !strings.HasSuffix(before.String(), " 0\n") {
		t.Errorf("identity %q, again %q, of another server %q", &before, &same, &fresh)
	}
	version.Version = "main-9daf17f9"
	if to, err := upgradeTarget(t.Context(), ""); err == nil {
		t.Errorf("a build of main is sent to %s", to)
	}
	if got, err := wayBack(schemas{1, 1}, &releases.Release{Schema: 2, SchemaRequires: 2}, false); got != "dump" || err != nil {
		t.Errorf("PostgreSQL: %q, %v", got, err)
	}
}

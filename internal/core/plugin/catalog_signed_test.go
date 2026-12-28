package plugin

import (
	"encoding/base64"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/pluginindex"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// site serves an index and its signature, nil for an answer of 404.
type site struct {
	*httptest.Server
	index, sig []byte
	key        pluginbundle.SecretKey
	asked      int
}

func newSite(t *testing.T) *site {
	t.Helper()
	sk, _, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	s := &site{key: sk}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := s.index
		if strings.HasSuffix(r.URL.Path, pluginindex.SignatureSuffix) {
			body = s.sig
		} else {
			s.asked++
		}
		if body == nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *site) url() string { return s.URL + "/plugins/index.json" }

// sign publishes an index with one plugin, made at madeAt.
func (s *site) sign(t *testing.T, madeAt int64) {
	t.Helper()
	_, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	const id, sum = "io.github.anna.disk", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	file := pluginbundle.EncodePublicKey(pk, "")
	_, keyID, err := pluginbundle.LoadPublicKeyFromBytes([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	at := id + "/1.0.0/"
	s.index, s.sig, err = pluginindex.Sign(s.key, &Index{
		GeneratedAt: madeAt,
		Plugins: []IndexEntry{{
			PluginID: id, Version: "1.0.0", LatestVersion: "1.0.0", Name: "Disk", PublisherKeyID: keyID,
			PublisherPubkeyB64: base64.StdEncoding.EncodeToString([]byte(file)),
			ManifestURL:        at + "plugin.yaml", WasmURL: at + "disk.wasm", SignatureURL: at + "disk.wasm.minisig",
			ManifestSHA256Hex: sum, WasmSHA256Hex: sum, SignatureSHA256Hex: sum,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (s *site) official(t *testing.T, on *bool) *Catalog {
	t.Helper()
	c := New(storagetest.OpenDB(t).Pool, "").WithOfficial(s.url(), func() bool { return *on })
	c.indexKey = s.key.PublicKey()
	return c
}

func listed(t *testing.T, c *Catalog) int {
	t.Helper()
	rows, err := c.Search(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

// An index that fails a check leaves the last good one in place.
func TestCatalog_OfficialIndexMustBeSigned(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(t *testing.T, s *site)
		want   error
		status string
	}{
		"newer":         {func(t *testing.T, s *site) { s.sign(t, 101) }, nil, "ok"},
		"the same date": {func(t *testing.T, s *site) { s.sign(t, 100) }, nil, "ok"},
		"older":         {func(t *testing.T, s *site) { s.sign(t, 99) }, ErrOlder, "older_index"},
		"no signature":  {func(_ *testing.T, s *site) { s.sig = nil }, pluginindex.ErrSignature, "signature_error"},
		"a page instead of a signature": {func(_ *testing.T, s *site) {
			s.sig = []byte("<!doctype html>")
		}, pluginindex.ErrSignature, "signature_error"},
		"changed": {func(_ *testing.T, s *site) {
			s.index = []byte(strings.Replace(string(s.index), "Disk", "Dusk", 1))
		}, pluginindex.ErrSignature, "signature_error"},
		"another key": {func(t *testing.T, s *site) {
			sk, _, err := pluginbundle.GenerateKeyPair()
			if err != nil {
				t.Fatal(err)
			}
			s.key = sk
			s.sign(t, 101)
		}, pluginindex.ErrSignature, "signature_error"},
	} {
		t.Run(name, func(t *testing.T) {
			s, on := newSite(t), true
			c := s.official(t, &on)
			s.sign(t, 100)
			if n, err := c.Refresh(t.Context()); err != nil || n != 1 {
				t.Fatalf("first refresh = %d, %v", n, err)
			}
			tc.change(t, s)
			if _, err := c.Refresh(t.Context()); !errors.Is(err, tc.want) {
				t.Errorf("refresh = %v, want %v", err, tc.want)
			}
			if n := listed(t, c); n != 1 {
				t.Errorf("lists %d plugins, want the one it had", n)
			}
			if rs, _, err := c.LastRefresh(t.Context()); err != nil || rs.LastStatus != tc.status || rs.SignedAt < 100 {
				t.Errorf("status = %+v, %v, want %s", rs, err, tc.status)
			}
		})
	}
}

// Off until an admin turns it on, and turning it off forgets it, but not
// how new the last index was.
func TestCatalog_OfficialIndexIsASwitch(t *testing.T) {
	s, on := newSite(t), false
	c := s.official(t, &on)
	s.sign(t, 100)
	if n, err := c.Refresh(t.Context()); err != nil || n != 0 || s.asked != 0 || c.Configured() {
		t.Fatalf("off: %d, %v, asked %d times", n, err, s.asked)
	}
	on = true
	if n, err := c.Refresh(t.Context()); err != nil || n != 1 || !c.Configured() {
		t.Fatalf("on: %d, %v", n, err)
	}
	row, ok, err := c.Get(t.Context(), "io.github.anna.disk", "1.0.0")
	if err != nil || !ok || row.WasmURL != s.URL+"/plugins/io.github.anna.disk/1.0.0/disk.wasm" || row.ManifestSHA256Hex == "" {
		t.Errorf("row = %+v, %v, %v", row, ok, err)
	}
	on = false
	if err := c.DropOthers(t.Context()); err != nil || listed(t, c) != 0 {
		t.Errorf("off again: %v, %d plugins", err, listed(t, c))
	}
	on = true
	s.sign(t, 99)
	if _, err := c.Refresh(t.Context()); !errors.Is(err, ErrOlder) {
		t.Errorf("an older index after turning it off and on = %v", err)
	}
	if own := New(c.db, "https://plugins.example.com/index.json").WithOfficial(s.url(), func() bool { return true }); own.index() != own.own {
		t.Error("the operator's own index does not win")
	}
}

// The worker asks the website once a day, and after a failure once an hour.
// That there is no index yet is no error.
func TestCatalog_OfficialIndexOnceADay(t *testing.T) {
	s, on := newSite(t), true
	c := s.official(t, &on)
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }
	for _, step := range []struct {
		after  time.Duration
		asked  int
		status string
	}{
		{0, 1, "not_published"},
		{15 * time.Minute, 1, "not_published"},
		{45 * time.Minute, 2, "ok"},
		{2 * time.Hour, 2, "ok"},
		{22 * time.Hour, 3, "http_error"},
		{15 * time.Minute, 3, "http_error"},
	} {
		if s.index = nil; step.status == "ok" {
			s.sign(t, 100)
		}
		now = now.Add(step.after)
		c.refreshAlone(t.Context())
		if rs, _, err := c.LastRefresh(t.Context()); err != nil || rs.LastStatus != step.status {
			t.Errorf("%s later: status %q, %v, want %s", step.after, rs.LastStatus, err, step.status)
		}
		if s.asked != step.asked {
			t.Errorf("%s later: asked %d times, want %d", step.after, s.asked, step.asked)
		}
	}
}

// An index of one's own may be unsigned, until it had a signature.
func TestCatalog_OwnIndexStaysSigned(t *testing.T) {
	s := newSite(t)
	c := New(storagetest.OpenDB(t).Pool, s.url())
	c.indexKey = s.key.PublicKey()
	s.sign(t, 100)
	signature := s.sig
	sk, _, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	byAnother, err := pluginbundle.Sign(sk, s.index, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, sig := range map[string][]byte{"no signature": nil, "a page": []byte("<!doctype html>"), "the operator's": []byte(pluginbundle.EncodeSignature(byAnother))} {
		s.sig = sig
		if n, err := c.Refresh(t.Context()); err != nil || n != 1 {
			t.Fatalf("%s = %d, %v", name, n, err)
		}
	}
	if rs, _, _ := c.LastRefresh(t.Context()); rs.SignedAt != 0 {
		t.Errorf("unsigned, but signed at %d", rs.SignedAt)
	}
	s.sig = signature
	if _, err := c.Refresh(t.Context()); err != nil {
		t.Fatalf("signed = %v", err)
	}
	s.sig = nil
	if _, err := c.Refresh(t.Context()); !errors.Is(err, pluginindex.ErrSignature) {
		t.Errorf("unsigned again = %v", err)
	}
}

// Withdrawn versions are kept with their reasons and not offered. An index
// of one's own cannot withdraw a built-in plugin.
func TestCatalog_Withdrawn(t *testing.T) {
	s := newSite(t)
	c := New(storagetest.OpenDB(t).Pool, s.url())
	s.index = []byte(`{"generated_at_unix": 1, "plugins": [
		{"plugin_id": "acme.disk", "version": "1.0.0", "latest_version": "1.1.0", "wasm_sha256_hex": "00"},
		{"plugin_id": "acme.disk", "version": "1.1.0", "latest_version": "1.1.0", "wasm_sha256_hex": "00"}
	], "withdrawn": [
		{"plugin_id": "acme.disk", "version": "1.0.0", "reason": "sends data away"},
		{"plugin_id": "acme.disk", "version": "0.9.0"},
		{"plugin_id": "com.platypus.sys-info", "version": "1.0.0", "reason": "x"}
	]}`)
	if _, err := c.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := c.Withdrawn(t.Context(), "acme.disk")
	if want := map[string]string{"1.0.0": "sends data away", "0.9.0": "no reason given"}; err != nil || !maps.Equal(got, want) {
		t.Errorf("withdrawn = %v, %v", got, err)
	}
	if got, err := c.Withdrawn(t.Context(), "com.platypus.sys-info"); err != nil || len(got) != 0 {
		t.Errorf("a built-in plugin = %v, %v", got, err)
	}
	if rows, err := c.Versions(t.Context(), "acme.disk"); err != nil || len(rows) != 1 || rows[0].Version != "1.1.0" {
		t.Errorf("offers %+v, %v", rows, err)
	}
	s.index = []byte(`{"plugins": []}`)
	if _, err := c.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Withdrawn(t.Context(), "acme.disk"); len(got) != 0 {
		t.Errorf("not withdrawn any more = %v", got)
	}
}

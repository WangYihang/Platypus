package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// indexFile writes an index of entries and returns its file:// URL.
func indexFile(t *testing.T, entries ...IndexEntry) string {
	t.Helper()
	raw, err := json.Marshal(Index{Plugins: entries})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "index.json")
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return "file://" + file
}

func entry(id, version string, pubkey []byte) IndexEntry {
	return IndexEntry{PluginID: id, Version: version, Name: id, LatestVersion: version, PublisherPubkeyB64: base64.StdEncoding.EncodeToString(pubkey)}
}

// Only what the configured index listed counts: the versions of another
// index, or of one that is turned off, are gone, also when the new index
// does not answer and for every reader of the shared database.
func TestCatalog_FollowsConfiguredIndex(t *testing.T) {
	ctx := context.Background()
	off := func(*testing.T, string) string { return "" }
	for name, tc := range map[string]struct {
		// then is the index of the next start; before is the first one's.
		then func(t *testing.T, before string) string
		want []string
	}{
		"turned off":           {then: off},
		"another, unreachable": {then: func(*testing.T, string) string { return "file:///nonexistent/index.json" }},
		"another": {then: func(t *testing.T, _ string) string {
			return indexFile(t, entry("com.example.b", "1.0.0", []byte("KEY-B")))
		}, want: []string{"com.example.b"}},
		"the same": {then: func(_ *testing.T, before string) string { return before }, want: []string{"com.example.a"}},
		"the same, unreachable": {then: func(t *testing.T, before string) string {
			if err := os.Remove(strings.TrimPrefix(before, "file://")); err != nil {
				t.Fatal(err)
			}
			return before
		}, want: []string{"com.example.a"}},
	} {
		t.Run(name, func(t *testing.T) {
			db := storagetest.OpenDB(t)
			before := indexFile(t, entry("com.example.a", "1.0.0", []byte("KEY-A")))
			if _, err := New(db.Pool, before).Refresh(ctx); err != nil {
				t.Fatal(err)
			}
			url := tc.then(t, before)
			cat := New(db.Pool, url)
			cat.RefreshLoop(ctx, 0) // a start without the periodic refresh
			_, _ = cat.Refresh(ctx)
			for reader, c := range map[string]*Catalog{"this server": cat, "cache reader": New(db.Pool, "")} {
				rows, err := c.Search(ctx, "")
				if err != nil {
					t.Fatal(err)
				}
				var ids []string
				for _, r := range rows {
					ids = append(ids, r.PluginID)
				}
				if !slices.Equal(ids, tc.want) {
					t.Errorf("%s lists %v, want %v", reader, ids, tc.want)
				}
				if _, ok, err := c.Get(ctx, "com.example.a", "1.0.0"); err != nil || ok != slices.Contains(tc.want, "com.example.a") {
					t.Errorf("%s: Get = %v, %v", reader, ok, err)
				}
			}
			listings, err := db.PluginPublishers().MarketplaceListings(ctx)
			if err != nil || len(listings) != len(tc.want) {
				t.Errorf("listed keys = %+v, %v, want of %v", listings, err, tc.want)
			}
			if rs, ok, err := cat.LastRefresh(ctx); err != nil || ok != (url != "") || rs.IndexURL != url {
				t.Errorf("status = %+v, %v, %v, want of %q", rs, ok, err, url)
			}
		})
	}
}

// Versions are newest first by semantic versioning.
func TestCatalog_VersionsNewestFirst(t *testing.T) {
	db := newTestDB(t)
	cat := New(db, indexFile(t, entry("com.example.a", "1.9.0", nil), entry("com.example.a", "1.10.0", nil), entry("com.example.a", "1.2.0", nil)))
	if _, err := cat.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := cat.Versions(t.Context(), "com.example.a")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Version)
	}
	if want := []string{"1.10.0", "1.9.0", "1.2.0"}; !slices.Equal(got, want) {
		t.Errorf("versions = %v, want %v", got, want)
	}
}

// Ids of the built-in plugins are listed only with a key that signs them.
func TestCatalog_ReservedIDs(t *testing.T) {
	keyFile := func() []byte {
		_, pk, err := pluginbundle.GenerateKeyPair()
		if err != nil {
			t.Fatal(err)
		}
		return []byte(pluginbundle.EncodePublicKey(pk, ""))
	}
	own, other := keyFile(), keyFile()
	db := newTestDB(t)
	turned := entry("com.example.turned", "1.0.0", other)
	turned.Name = "a\u202eb"
	cat := New(db, indexFile(t,
		entry("com.platypus.other", "1.0.0", other),
		entry("com.platypus.nokey", "1.0.0", nil),
		entry("fail2ban", "1.0.0", other),
		turned,
		entry("com.platypus.system", "1.0.0", []byte(pluginbundle.SystemPublisherKey)),
		entry("com.platypus.own", "1.0.0", own),
		entry("com.example.a", "1.0.0", other),
	)).WithSystemKey(own)
	if n, err := cat.Refresh(t.Context()); err != nil || n != 3 {
		t.Fatalf("refresh = %d, %v, want 3", n, err)
	}
	for id, want := range map[string]bool{
		"com.platypus.other": false, "com.platypus.nokey": false, "fail2ban": false, "com.example.turned": false,
		"com.platypus.system": true, "com.platypus.own": true, "com.example.a": true,
	} {
		if _, ok, err := cat.Get(t.Context(), id, "1.0.0"); err != nil || ok != want {
			t.Errorf("%s listed = %v, %v, want %v", id, ok, err, want)
		}
	}
}

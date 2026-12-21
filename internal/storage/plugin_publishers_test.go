package storage_test

import (
	"context"
	"errors"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestPluginPublishers_SeenTrustUntrust(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	repo := db.PluginPublishers()

	if _, err := repo.Get(ctx, "k1"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("Get unknown = %v", err)
	}
	// Seen by an agent first: known by id only.
	if isNew, err := repo.RecordSeen(ctx, "k1", "", "agent:a1", 100); err != nil || !isNew {
		t.Fatalf("RecordSeen new = %v, %v", isNew, err)
	}
	// Seen again with the key: the key is filled in, the first sight kept.
	if isNew, err := repo.RecordSeen(ctx, "k1", "PUB1", "user:u1", 200); err != nil || isNew {
		t.Fatalf("RecordSeen again = %v, %v", isNew, err)
	}
	// A later different key never replaces a stored one.
	if _, err := repo.RecordSeen(ctx, "k1", "PUB2", "user:u2", 300); err != nil {
		t.Fatal(err)
	}
	p, err := repo.Get(ctx, "k1")
	if err != nil {
		t.Fatal(err)
	}
	want := storage.PluginPublisher{KeyID: "k1", Pubkey: "PUB1", FirstSeenAt: 100, FirstSeenBy: "agent:a1"}
	if p != want {
		t.Fatalf("after sightings = %+v, want %+v", p, want)
	}

	// Trusting keeps the first sight and records the decision.
	if err := repo.SetTrust(ctx, "k1", "PUB1", "Acme", true, "user:admin", 400); err != nil {
		t.Fatal(err)
	}
	p, _ = repo.Get(ctx, "k1")
	if !p.Trusted || p.Name != "Acme" || p.FirstSeenBy != "agent:a1" || p.DecidedAt != 400 || p.DecidedBy != "user:admin" {
		t.Fatalf("after trust = %+v", p)
	}
	// An empty name keeps the old one.
	if err := repo.SetTrust(ctx, "k1", "PUB1", "", true, "user:admin", 450); err != nil {
		t.Fatal(err)
	}
	if p, _ = repo.Get(ctx, "k1"); p.Name != "Acme" {
		t.Fatalf("name lost: %+v", p)
	}
	// Trusting a key never seen records the admin as its first sight.
	if err := repo.SetTrust(ctx, "k0", "PUB0", "", true, "user:admin", 500); err != nil {
		t.Fatal(err)
	}
	if p, _ = repo.Get(ctx, "k0"); !p.Trusted || p.FirstSeenAt != 500 || p.FirstSeenBy != "user:admin" {
		t.Fatalf("new trusted key = %+v", p)
	}

	if err := repo.Untrust(ctx, "k1", "user:admin2", 600); err != nil {
		t.Fatal(err)
	}
	if p, _ = repo.Get(ctx, "k1"); p.Trusted || p.DecidedBy != "user:admin2" || p.Pubkey != "PUB1" {
		t.Fatalf("after untrust = %+v", p)
	}
	if err := repo.Untrust(ctx, "nope", "user:admin", 700); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("untrust unknown = %v", err)
	}

	list, err := repo.List(ctx)
	if err != nil || len(list) != 2 || list[0].KeyID != "k0" || list[1].KeyID != "k1" {
		t.Fatalf("List = %+v, %v", list, err)
	}
}

func TestPluginPublishers_MarketplaceListings(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	for _, r := range []struct {
		id, version string
		pub         []byte
	}{
		{"b.plugin", "1.0.0", []byte("KEY-B")},
		{"b.plugin", "1.1.0", []byte("KEY-B")},
		{"a.plugin", "1.0.0", []byte("KEY-A")},
		{"legacy.plugin", "1.0.0", []byte{}},
	} {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO marketplace_plugin_versions
			  (plugin_id, version, name, latest_version, publisher_key_id, wasm_url, signature_url,
			   wasm_sha256_hex, fetched_at_unix, publisher_pubkey)
			VALUES (?, ?, ?, ?, 'kid', 'w', 's', 'sha', 1, ?)`, r.id, r.version, r.id, r.version, r.pub); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.PluginPublishers().MarketplaceListings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].PluginID != "a.plugin" || string(got[0].PubkeyFile) != "KEY-A" ||
		got[1].PluginID != "b.plugin" || string(got[1].PubkeyFile) != "KEY-B" {
		t.Fatalf("listings = %+v", got)
	}
}

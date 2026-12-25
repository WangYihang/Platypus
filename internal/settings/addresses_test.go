package settings_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

func wantAddresses(t *testing.T, r *settings.Registry, want ...string) {
	t.Helper()
	if got := r.Addresses(context.Background()); !slices.Equal(got, want) {
		t.Fatalf("addresses = %v, want %v", got, want)
	}
}

func remember(t *testing.T, r *settings.Registry, addr string) {
	t.Helper()
	ctx := context.Background()
	if err := r.Set(ctx, settings.KeyServerAddresses, r.RememberedAddresses(ctx, addr), storage.SystemUserID); err != nil {
		t.Fatal(err)
	}
}

func TestAddresses(t *testing.T) {
	db := storagetest.OpenDB(t)
	seedAdminUser(t, db, storage.SystemUserID)
	ctx := context.Background()
	start := func(external string) *settings.Registry {
		t.Helper()
		r := settings.New(db, &config.Options{ExternalAddr: external})
		if err := r.ExternalAddrGiven(ctx); err != nil {
			t.Fatal(err)
		}
		return r
	}
	set := func(r *settings.Registry, v string) error {
		return r.Set(ctx, settings.KeyServerAddresses, v, storage.SystemUserID)
	}

	r := start("old.test:443")
	wantAddresses(t, r, "old.test:443")
	remember(t, r, "lan.test:9443") // install commands keep their address
	remember(t, r, "LAN.test:9443")
	wantAddresses(t, r, "old.test:443", "lan.test:9443")

	// The button of the web UI, which a restart keeps.
	if err := set(r, `["new.test:443","lan.test:9443"]`); err != nil {
		t.Fatal(err)
	}
	wantAddresses(t, start("old.test:443"), "new.test:443", "lan.test:9443", "old.test:443")

	// Another --external-addr comes first, one that is known too.
	wantAddresses(t, start("env.test:443"), "env.test:443", "new.test:443", "old.test:443", "lan.test:9443")
	r = start("lan.test:9443")
	wantAddresses(t, r, "lan.test:9443", "env.test:443", "new.test:443", "old.test:443")

	for _, bad := range []string{`["new.test"]`, `["new.test:0"]`, `"new.test:443"`, `[""]`} {
		if err := set(r, bad); !errors.Is(err, settings.ErrBadValue) {
			t.Errorf("%s: %v", bad, err)
		}
	}

	// Agents keep their addresses while the database does not answer.
	_ = db.Close()
	wantAddresses(t, r, "lan.test:9443", "env.test:443", "new.test:443", "old.test:443")
}

// The random name of a quick tunnel goes when another address takes its place.
func TestQuickTunnelIsForgotten(t *testing.T) {
	db := storagetest.OpenDB(t)
	seedAdminUser(t, db, storage.SystemUserID)
	ctx := context.Background()
	start := func(external string) *settings.Registry {
		t.Helper()
		r := settings.New(db, &config.Options{ExternalAddr: external})
		if err := r.ExternalAddrGiven(ctx); err != nil {
			t.Fatal(err)
		}
		return r
	}
	const a, b, c = "a.trycloudflare.com:443", "b.trycloudflare.com:443", "c.trycloudflare.com:443"
	wantAddresses(t, start(a), a)
	r := start(b)
	wantAddresses(t, r, b)
	remember(t, r, "lan.test:443")
	wantAddresses(t, r, b, "lan.test:443")

	// The button of the web UI, while --external-addr still has the old one.
	if err := r.Set(ctx, settings.KeyServerAddresses, `["`+c+`","lan.test:443"]`, storage.SystemUserID); err != nil {
		t.Fatal(err)
	}
	wantAddresses(t, start(b), c, "lan.test:443")
	wantAddresses(t, start("fixed.test:443"), "fixed.test:443", "lan.test:443")
}

// A new quick tunnel is accepted also while a full disk keeps it from being stored.
func TestQuickTunnelOnFullDisk(t *testing.T) {
	db := storagetest.OpenDB(t)
	seedAdminUser(t, db, storage.SystemUserID)
	ctx := context.Background()
	r := settings.New(db, &config.Options{ExternalAddr: "a.trycloudflare.com:443"})
	if err := r.ExternalAddrGiven(ctx); err != nil {
		t.Fatal(err)
	}
	remember(t, r, "lan.test:443")
	defer storagetest.BlockWrites(t, db)()
	r = settings.New(db, &config.Options{ExternalAddr: "b.trycloudflare.com:443"})
	if err := r.ExternalAddrGiven(ctx); err == nil {
		t.Fatal("stored")
	}
	wantAddresses(t, r, "a.trycloudflare.com:443", "lan.test:443", "b.trycloudflare.com:443")
}

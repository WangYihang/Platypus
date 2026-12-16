package linkkey

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
)

func newStore(t *testing.T) (*Store, *storage.DB) {
	t.Helper()
	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	t.Setenv(cryptobox.EnvVar, hex.EncodeToString(kek))
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return New(db), db
}

func TestEnsure_GeneratesOnceAndSealsPrivateKey(t *testing.T) {
	s, db := newStore(t)
	ctx := context.Background()
	k1, err := s.Ensure(ctx)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	k2, err := s.Ensure(ctx)
	if err != nil {
		t.Fatalf("Ensure again: %v", err)
	}
	if k1.ID != k2.ID {
		t.Fatal("Ensure generated a second key")
	}
	row, err := db.ServerLinkKeys().Get(ctx, k1.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	sk, err := s.Resolve(k1.ID)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if bytes.Contains(row.PrivKeyCT, sk.Private) {
		t.Fatal("private key stored in clear")
	}
	if !bytes.Equal(sk.Public, k1.Public) {
		t.Fatal("resolved key does not match")
	}
}

func TestRotateAndRetire(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	old, err := s.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := s.Rotate(ctx)
	if err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	primary, err := s.Primary(ctx)
	if err != nil || primary.ID != fresh.ID {
		t.Fatalf("Primary = %v, %v; want the rotated key", primary.ID, err)
	}
	live, err := s.Live(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(live) != 2 || live[0] != fresh.Encoded() || live[1] != old.Encoded() {
		t.Fatalf("Live = %v", live)
	}
	// Both keys answer during the rotation window.
	for _, id := range []link.KeyID{old.ID, fresh.ID} {
		if _, err := s.Resolve(id); err != nil {
			t.Fatalf("Resolve %s: %v", id, err)
		}
	}
	n, err := s.Retire(ctx)
	if err != nil || n != 1 {
		t.Fatalf("Retire = %d, %v", n, err)
	}
	if _, err := s.Resolve(old.ID); !errors.Is(err, link.ErrUnknownServerKey) {
		t.Fatalf("retired key still resolves: %v", err)
	}
	if _, err := s.Resolve(fresh.ID); err != nil {
		t.Fatalf("primary stopped resolving: %v", err)
	}
	if live, _ := s.Live(ctx); len(live) != 1 {
		t.Fatalf("Live after retire = %v", live)
	}
}

func TestResolve_UnknownKey(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.Resolve(link.KeyID{1, 2, 3}); !errors.Is(err, link.ErrUnknownServerKey) {
		t.Fatalf("err = %v", err)
	}
}

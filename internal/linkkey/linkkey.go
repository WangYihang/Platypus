// Package linkkey manages the server's Noise keys, which agents pin at the
// install and check at every connect and enrollment (internal/link). They are
// in server_link_keys, the private halves sealed under the KEK.
//
// One key is primary: install commands have it, and agents are told to pin it
// when they connect. A rotation adds a new primary; the old one still answers
// until the operator retires it, once every agent has the new key.
package linkkey

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Key is the public view of one server link key.
type Key struct {
	ID        link.KeyID
	Public    []byte
	State     string
	CreatedAt time.Time
	RetiredAt *time.Time
}

// Encoded returns the public key in install-command form.
func (k Key) Encoded() string { return link.EncodeServerKey(k.Public) }

// ErrNoPrimary means the server has no primary key yet (Ensure has not
// run).
var ErrNoPrimary = errors.New("linkkey: no primary server link key")

// Store is the server-side key manager. Safe for concurrent use.
type Store struct {
	db *storage.DB

	looks singleflight.Group
	mu    sync.Mutex
	cache map[link.KeyID]link.StaticKey // unsealed private keys by id
}

// New returns a Store over db.
func New(db *storage.DB) *Store {
	return &Store{db: db, cache: map[link.KeyID]link.StaticKey{}}
}

// Ensure returns the primary key, generating one on first start.
func (s *Store) Ensure(ctx context.Context) (Key, error) {
	k, err := s.Primary(ctx)
	if err == nil {
		return k, nil
	}
	if !errors.Is(err, ErrNoPrimary) {
		return Key{}, err
	}
	return s.Rotate(ctx)
}

// Primary returns the current primary key.
func (s *Store) Primary(ctx context.Context) (Key, error) {
	keys, err := s.List(ctx)
	if err != nil {
		return Key{}, err
	}
	if len(keys) == 0 || keys[0].State != storage.LinkKeyPrimary {
		return Key{}, ErrNoPrimary
	}
	return keys[0], nil
}

// List returns every key, primary first, then accepted, then retired.
func (s *Store) List(ctx context.Context) ([]Key, error) {
	rows, err := s.db.ServerLinkKeys().List(ctx)
	if err != nil {
		return nil, fmt.Errorf("linkkey: list: %w", err)
	}
	out := make([]Key, 0, len(rows))
	for _, r := range rows {
		out = append(out, Key{
			ID:        link.KeyIDOf(r.PublicKey),
			Public:    r.PublicKey,
			State:     r.State,
			CreatedAt: r.CreatedAt,
			RetiredAt: r.RetiredAt,
		})
	}
	return out, nil
}

// Live returns the keys the server answers with (primary first) in
// install-command form. Agents pin this list on every connect.
func (s *Store) Live(ctx context.Context) ([]string, error) {
	keys, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, k := range keys {
		if k.State != storage.LinkKeyRetired {
			out = append(out, k.Encoded())
		}
	}
	return out, nil
}

// Rotate generates a new primary key. The previous primary stays
// accepted until Retire.
func (s *Store) Rotate(ctx context.Context) (Key, error) {
	sk, err := link.GenerateStaticKey()
	if err != nil {
		return Key{}, fmt.Errorf("linkkey: generate: %w", err)
	}
	nonce, ct, err := cryptobox.Seal(sk.Private)
	if err != nil {
		return Key{}, fmt.Errorf("linkkey: seal private key: %w", err)
	}
	id := link.KeyIDOf(sk.Public)
	now := time.Now().UTC()
	if err := s.db.ServerLinkKeys().InsertPrimary(ctx, &storage.ServerLinkKey{
		KeyID:        id.String(),
		PublicKey:    sk.Public,
		PrivKeyNonce: nonce,
		PrivKeyCT:    ct,
		CreatedAt:    now,
	}); err != nil {
		return Key{}, fmt.Errorf("linkkey: store: %w", err)
	}
	return Key{ID: id, Public: sk.Public, State: storage.LinkKeyPrimary, CreatedAt: now}, nil
}

// Retire stops answering with every non-primary key and returns how
// many were retired.
func (s *Store) Retire(ctx context.Context) (int64, error) {
	n, err := s.db.ServerLinkKeys().RetireAccepted(ctx, time.Now())
	if err != nil {
		return 0, fmt.Errorf("linkkey: retire: %w", err)
	}
	return n, nil
}

// Resolve is a link.KeyResolver: it returns the keypair for id when
// that key is primary or accepted. The state is read from the database
// on every call, so a rotation or retirement made with the CLI while
// the server runs takes effect at the next handshake.
func (s *Store) Resolve(id link.KeyID) (link.StaticKey, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Many agents that come at once share a look.
	look, err, _ := s.looks.Do(id.String(), func() (any, error) { return s.db.ServerLinkKeys().Get(ctx, id.String()) })
	if errors.Is(err, storage.ErrNotFound) {
		return link.StaticKey{}, link.ErrUnknownServerKey
	}
	if err != nil {
		return link.StaticKey{}, fmt.Errorf("linkkey: lookup %s: %w", id, err)
	}
	row := look.(*storage.ServerLinkKey)
	if row.State == storage.LinkKeyRetired {
		return link.StaticKey{}, fmt.Errorf("%w: key %s is retired", link.ErrUnknownServerKey, id)
	}
	return s.unseal(id, row)
}

func (s *Store) unseal(id link.KeyID, row *storage.ServerLinkKey) (link.StaticKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k, ok := s.cache[id]; ok {
		return k, nil
	}
	priv, err := cryptobox.Open(row.PrivKeyNonce, row.PrivKeyCT)
	if err != nil {
		return link.StaticKey{}, fmt.Errorf("linkkey: unseal %s: %w", id, err)
	}
	k, err := link.StaticKeyFromPrivate(priv)
	if err != nil {
		return link.StaticKey{}, err
	}
	s.cache[id] = k
	return k, nil
}

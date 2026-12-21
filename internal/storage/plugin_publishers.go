package storage

import (
	"context"
	"database/sql"
	"errors"
)

// PluginPublisher is a plugin publisher key the server has seen, and
// whether an admin trusts it (#475). See migration 000068.
type PluginPublisher struct {
	// KeyID is the key's human id (16 hex characters).
	KeyID string
	// Pubkey is the key's base64 line of its minisign .pub file; empty
	// while the key is known only by id (an agent reported it).
	Pubkey  string
	Name    string
	Trusted bool
	// FirstSeenAt and FirstSeenBy: when and by whom (user:<id>,
	// agent:<id>) the key was first seen.
	FirstSeenAt int64
	FirstSeenBy string
	// DecidedAt and DecidedBy: the last trust decision; 0 and empty when
	// none was made.
	DecidedAt int64
	DecidedBy string
}

// PluginPublishers returns the repo.
func (db *DB) PluginPublishers() *PluginPublisherRepo {
	return &PluginPublisherRepo{db: db.DB}
}

// PluginPublisherRepo persists plugin_publishers.
type PluginPublisherRepo struct{ db *sql.DB }

const pluginPublisherCols = `key_id, pubkey, name, trusted, first_seen_at_unix, first_seen_by, decided_at_unix, decided_by`

func scanPluginPublisher(row interface{ Scan(...any) error }) (PluginPublisher, error) {
	var (
		p       PluginPublisher
		trusted int64
	)
	err := row.Scan(&p.KeyID, &p.Pubkey, &p.Name, &trusted, &p.FirstSeenAt, &p.FirstSeenBy, &p.DecidedAt, &p.DecidedBy)
	p.Trusted = trusted != 0
	return p, err
}

// Get returns the key's row, or ErrNotFound.
func (r *PluginPublisherRepo) Get(ctx context.Context, keyID string) (PluginPublisher, error) {
	p, err := scanPluginPublisher(r.db.QueryRowContext(ctx,
		`SELECT `+pluginPublisherCols+` FROM plugin_publishers WHERE key_id = ?`, keyID))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// List returns every row, ordered by key id.
func (r *PluginPublisherRepo) List(ctx context.Context) ([]PluginPublisher, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+pluginPublisherCols+` FROM plugin_publishers ORDER BY key_id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []PluginPublisher{}
	for rows.Next() {
		p, err := scanPluginPublisher(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// RecordSeen records the first sight of keyID, untrusted, by whom and
// when. pubkey may be empty; a row that has none gets it filled in. A
// known key is otherwise left as it is: RecordSeen never changes a
// stored key or a decision. It reports whether the row is new.
func (r *PluginPublisherRepo) RecordSeen(ctx context.Context, keyID, pubkey, by string, atUnix int64) (bool, error) {
	if keyID == "" {
		return false, errors.New("plugin_publishers: key_id required")
	}
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO plugin_publishers (key_id, pubkey, first_seen_at_unix, first_seen_by)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(key_id) DO NOTHING`, keyID, pubkey, atUnix, by)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n > 0 || pubkey == "" {
		return n > 0, err
	}
	_, err = r.db.ExecContext(ctx,
		`UPDATE plugin_publishers SET pubkey = ? WHERE key_id = ? AND pubkey = ''`, pubkey, keyID)
	return false, err
}

// SetTrust stores an admin's decision on keyID: trusted or not, with
// the key itself and, when not empty, its display name. A key not seen
// before is recorded as first seen by the same admin. The caller has
// checked pubkey against any stored key.
func (r *PluginPublisherRepo) SetTrust(ctx context.Context, keyID, pubkey, name string, trusted bool, by string, atUnix int64) error {
	if keyID == "" || pubkey == "" {
		return errors.New("plugin_publishers: key_id and pubkey required")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO plugin_publishers
		  (key_id, pubkey, name, trusted, first_seen_at_unix, first_seen_by, decided_at_unix, decided_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(key_id) DO UPDATE SET
		  pubkey          = excluded.pubkey,
		  name            = CASE WHEN excluded.name = '' THEN plugin_publishers.name ELSE excluded.name END,
		  trusted         = excluded.trusted,
		  decided_at_unix = excluded.decided_at_unix,
		  decided_by      = excluded.decided_by`,
		keyID, pubkey, name, boolToInt(trusted), atUnix, by, atUnix, by)
	return err
}

// Untrust withdraws trust from keyID, keeping the row. ErrNotFound
// when the key is not stored.
func (r *PluginPublisherRepo) Untrust(ctx context.Context, keyID, by string, atUnix int64) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE plugin_publishers SET trusted = 0, decided_at_unix = ?, decided_by = ? WHERE key_id = ?`,
		atUnix, by, keyID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarketplaceListing is one plugin the marketplace index lists with a
// publisher key: the raw .pub file contents the index carries.
type MarketplaceListing struct {
	PluginID   string
	PubkeyFile []byte
}

// MarketplaceListings returns every distinct (plugin, publisher key)
// pair of the marketplace index mirror, ordered by plugin id. Rows
// without a key are left out.
func (r *PluginPublisherRepo) MarketplaceListings(ctx context.Context) ([]MarketplaceListing, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT plugin_id, publisher_pubkey FROM marketplace_plugin_versions
		 WHERE LENGTH(publisher_pubkey) > 0
		 ORDER BY plugin_id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []MarketplaceListing{}
	for rows.Next() {
		var l MarketplaceListing
		if err := rows.Scan(&l.PluginID, &l.PubkeyFile); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

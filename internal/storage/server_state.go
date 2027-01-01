package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Keys of server_state.
const (
	StateLastBackup = "last_backup"
	StateNewVersion = "new_version"
	// StateHiddenVersion is the version whose notice an administrator hid.
	StateHiddenVersion = "hidden_version"
	// StateExternalAddr is --external-addr as given at the last start.
	StateExternalAddr = "external_addr"
	// StateDisksTold is how little room the disks of the server had, by path,
	// when its channels were last told.
	StateDisksTold = "disks_told"
	// StateFailuresTold is failuresTold.
	StateFailuresTold = "failed_sign_ins_told"
	// StateAccountEventsAnswered says that an administrator chose whether channels
	// are told of AccountEvents.
	StateAccountEventsAnswered = "account_events_answered"
)

// NewVersion is the value of StateNewVersion: what the last check found.
type NewVersion struct {
	CheckedAt time.Time `json:"checked_at"`
	// AnsweredAt is when the last check had an answer, zero if none had since
	// v2.8.0.
	AnsweredAt time.Time `json:"answered_at"`
	// Version is "" when none is newer.
	Version    string `json:"version"`
	SecureFrom string `json:"secure_from"`
}

// LastBackup is the value of StateLastBackup.
type LastBackup struct {
	At      time.Time `json:"at"`
	Version string    `json:"version"`
	Bytes   int64     `json:"bytes"`
}

// SetState stores value as JSON under key.
func (db *DB) SetState(ctx context.Context, key string, value any) error {
	return setState(ctx, db, key, value)
}

func setState(ctx context.Context, db execer, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO server_state (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, string(raw), time.Now().Unix())
	return err
}

// RaiseState stores value under key if it is higher, as text, than what is
// there, and reports whether it did. Of several that store the same, one does.
func (db *DB) RaiseState(ctx context.Context, key, value string) (bool, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return false, err
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO server_state (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
		WHERE server_state.value < excluded.value`,
		key, string(raw), time.Now().Unix())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// State reads the value of key into value. ok is false when there is none.
func (db *DB) State(ctx context.Context, key string, value any) (ok bool, err error) {
	var raw string
	err = db.QueryRowContext(ctx, `SELECT value FROM server_state WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal([]byte(raw), value); err != nil {
		return false, fmt.Errorf("server_state %s: %w", key, err)
	}
	return true, nil
}

// InstalledAt is when the database was made: its first migration ran then.
func (db *DB) InstalledAt(ctx context.Context) (time.Time, error) {
	var at int64
	err := db.QueryRowContext(ctx, `SELECT COALESCE(MIN(applied_at), 0) FROM schema_migrations`).Scan(&at)
	return time.Unix(at, 0), err
}

// CountHosts counts the hosts of all projects.
func (db *DB) CountHosts(ctx context.Context) (n int, err error) {
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM hosts`).Scan(&n)
	return n, err
}

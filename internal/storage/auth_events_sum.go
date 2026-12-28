package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Failed logins of a host on the internet would fill the database. Old ones are
// summed: one row per hour, host, address and user (docs/design/failed-login-sums.md).

const (
	// AuthSumAge is how old a failed login is when it is summed: the 30 days that
	// are kept one by one, and a day more, as rules of alerts look back up to a
	// day from the oldest login they judge.
	AuthSumAge = 31 * 24 * time.Hour
	// authSumStored is how long it was stored before. A collection that broke off
	// reads again what it had, and must still find it.
	authSumStored = 24 * time.Hour
	// authSumAtOnce is how many failed logins one transaction sums.
	authSumAtOnce = 500

	authHourUs = int64(time.Hour / time.Microsecond)
)

// unsummedAuth is the condition of idx_host_auth_events_unsummed, word for word.
// sshd logs a connection that ended before a login with a reason.
const unsummedAuth = `sum_from_us = 0 AND dup_of = ''
   AND (kind IN ('login_failed', 'invalid_user', 'login_denied', 'max_attempts', 'pam_auth_failed')
        OR kind = 'disconnect' AND details LIKE '%"reason"%')`

// SumFailed sums the failed logins of every host that are old enough at now,
// and returns how many rows that took. It rests after each step for as long as
// the step took. Two servers can do it at once.
func (r *AuthEventRepo) SumFailed(ctx context.Context, now time.Time) (int64, error) {
	hosts, err := hostsOver(ctx, r.db, "host_auth_sources", 0)
	if err != nil {
		return 0, err
	}
	var total int64
	for host := range hosts {
		for {
			start := time.Now()
			n, err := r.sumPart(ctx, host, now)
			total += int64(n)
			if err != nil {
				return total, fmt.Errorf("host_auth_events: sum: %w", err)
			}
			if n < authSumAtOnce {
				break
			}
			select {
			case <-ctx.Done():
				return total, ctx.Err()
			case <-time.After(time.Since(start)):
			}
		}
	}
	return total, nil
}

// sumPart sums the oldest failed logins of a host that are one by one.
func (r *AuthEventRepo) sumPart(ctx context.Context, hostID string, now time.Time) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	// Only what this transaction deletes is counted.
	rows, err := tx.QueryContext(ctx, `DELETE FROM host_auth_events WHERE id IN (
		SELECT id FROM host_auth_events WHERE host_id = ? AND ts_us < ? AND collected_at_unix < ? AND `+unsummedAuth+`
		 ORDER BY ts_us LIMIT ?)
		RETURNING id, project_id, source, kind, ts_us, username, success, remote_ip, remote_host, times, collected_at_unix, details`,
		hostID, now.Add(-AuthSumAge).UnixMicro(), now.Add(-authSumStored).Unix(), authSumAtOnce)
	if err != nil {
		return 0, err
	}
	s := authSums{byKey: map[string]*authSum{}}
	if err := s.read(rows, hostID); err != nil || len(s.ids) == 0 {
		return 0, err
	}
	// Other logs have the same attempts, which must not be counted again.
	in, args := inList(s.ids)
	//nolint:gosec // G202: placeholders only, values bound
	if _, err := tx.ExecContext(ctx, `DELETE FROM host_auth_events WHERE dup_of IN (`+in+`) AND dup_of <> ''`, args...); err != nil {
		return 0, err
	}
	if err := s.store(ctx, tx); err != nil {
		return 0, err
	}
	return len(s.ids), tx.Commit()
}

type authSum struct {
	AuthEvent
	collectedAt int64
}

// authSums are the sums of some failed logins, and the ids of these.
type authSums struct {
	ids   []string
	byKey map[string]*authSum
}

func (s *authSums) read(rows *sql.Rows, hostID string) error {
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		e := authSum{AuthEvent: AuthEvent{HostID: hostID}}
		var success sql.NullInt64
		var details string
		if err := rows.Scan(&e.ID, &e.ProjectID, &e.Source, &e.Kind, &e.TsUs, &e.User, &success, &e.RemoteIP, &e.RemoteHost, &e.Count,
			&e.collectedAt, &details); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(details), &e.AuthEventDetails); err != nil {
			return fmt.Errorf("details of %s: %w", e.ID, err)
		}
		if success.Valid {
			ok := success.Int64 == 1
			e.Success = &ok
		}
		s.ids = append(s.ids, e.ID)
		s.add(&e)
	}
	return rows.Err()
}

func (s *authSums) add(e *authSum) {
	// What is the same for all of a sum, by its key; the port, the process and
	// the method are not.
	e.AuthEventDetails = AuthEventDetails{Service: e.Service, LogHost: e.LogHost, UserKnown: e.UserKnown, Reason: e.Reason}
	e.NamePrivate, e.SumFromUs = e.nameMayBePassword(), e.TsUs
	e.EventKey = e.sumKey()
	was := s.byKey[e.EventKey]
	if was == nil {
		s.byKey[e.EventKey] = e
		return
	}
	was.Count += e.Count
	was.SumFromUs, was.TsUs = min(was.SumFromUs, e.TsUs), max(was.TsUs, e.TsUs)
}

// sumKey is the same for all events of one sum: a later step adds to it.
func (e *authSum) sumKey() string {
	private := ""
	if e.NamePrivate {
		private = "private"
	}
	h := sha256.Sum256([]byte(strings.Join([]string{e.Source, e.Kind, e.RemoteIP, e.RemoteHost, e.User, private, e.Reason}, "\x00")))
	return fmt.Sprintf("sum/%d/%s", e.TsUs/authHourUs, hex.EncodeToString(h[:16]))
}

func (s *authSums) store(ctx context.Context, tx *sql.Tx) error {
	rows := make([][]any, 0, len(s.byKey))
	for _, e := range s.byKey {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		e.ID = id.String()
		rows = append(rows, e.row(e.collectedAt))
	}
	// In one order, or two servers could wait for each other.
	slices.SortFunc(rows, func(a, b []any) int { return strings.Compare(a[3].(string), b[3].(string)) })
	_, err := insertRows(ctx, tx, authEventsTable, authEventCols, `ON CONFLICT(host_id, event_key) DO UPDATE SET
		times = host_auth_events.times + excluded.times,
		sum_from_us = CASE WHEN excluded.sum_from_us < host_auth_events.sum_from_us THEN excluded.sum_from_us ELSE host_auth_events.sum_from_us END,
		ts_us = CASE WHEN excluded.ts_us > host_auth_events.ts_us THEN excluded.ts_us ELSE host_auth_events.ts_us END`, rows)
	return err
}

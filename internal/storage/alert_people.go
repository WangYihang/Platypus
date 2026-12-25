package storage

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"
)

// Who takes care of an alert, and what the channels hear of it.

// takenDelay is how long channels wait to hear that somebody took an alert:
// several become one message, and one given back at once is never told.
const takenDelay = 30 * time.Second

// AlertHolder is an alert that somebody has.
type AlertHolder struct{ ID, TakenBy string }

// checkAlerts is ErrNotFound unless every id is an alert of the project, about a
// host in reach and of one of these kinds.
func checkAlerts(ctx context.Context, tx *sql.Tx, reach HostReach, projectID string, kinds, ids []string) error {
	if len(ids) == 0 || len(kinds) == 0 {
		return ErrNotFound
	}
	in, idArgs := inList(ids)
	where, args := AlertFilter{ProjectID: projectID, Kinds: kinds}.where(reach)
	var found int
	//nolint:gosec // G202: constant fragments, values bound
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM alerts WHERE `+where+` AND id IN (`+in+`)`,
		append(args, idArgs...)...).Scan(&found); err != nil {
		return err
	}
	if missing := len(ids) - found; missing > 0 {
		return fmt.Errorf("%w: %d of %d", ErrNotFound, missing, len(ids))
	}
	return nil
}

// Take gives the open ones of ids that nobody has to user, and with over those
// that somebody else has. It returns how many that were, and which of ids
// somebody else still has. ErrNotFound is as in Acknowledge.
func (r *AlertsRepo) Take(ctx context.Context, reach HostReach, projectID string, kinds, ids []string, user string, over bool, now time.Time) (n int, others []AlertHolder, err error) {
	err = r.inTx(ctx, "take", func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		if err := checkAlerts(ctx, tx, reach, projectID, kinds, ids); err != nil {
			return err
		}
		ms := now.UnixMilli()
		if over {
			// First, so that those nobody has are not among them.
			from, err := giveTo(ctx, tx, user, ms, ids, `taken_by NOT IN ('', ?)`, user)
			if err != nil {
				return err
			}
			n = len(from)
		}
		free, err := giveTo(ctx, tx, user, ms, ids, `taken_by = ''`)
		if err != nil {
			return err
		}
		n += len(free)
		in, args := inList(ids)
		//nolint:gosec // G202: constant fragments, values bound
		others, err = queryRows(ctx, tx, `SELECT id, taken_by FROM alerts WHERE state = '`+AlertOpen+`' AND id IN (`+in+`) AND taken_by <> ? ORDER BY id`,
			append(args, user), 0, func(s rowScanner) (h AlertHolder, err error) { return h, s.Scan(&h.ID, &h.TakenBy) })
		if err != nil {
			return err
		}
		return noteHolder(ctx, tx, free, AlertEventTaken, AlertEventReleased, ms+takenDelay.Milliseconds())
	})
	return n, others, err
}

// giveTo gives the open ones of ids whose holder is so to user, and returns them.
func giveTo(ctx context.Context, tx *sql.Tx, user string, ms int64, ids []string, holder string, more ...any) ([]string, error) {
	in, args := inList(ids)
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := tx.QueryContext(ctx, `UPDATE alerts SET taken_by = ?, taken_at = ?
		WHERE state = '`+AlertOpen+`' AND id IN (`+in+`) AND `+holder+` RETURNING id`, slices.Concat([]any{user, ms}, args, more)...)
	if err != nil {
		return nil, err
	}
	return scanStrings(rows)
}

// Release takes the open ones of ids that user has from them and returns how
// many that were. ErrNotFound is as in Acknowledge.
func (r *AlertsRepo) Release(ctx context.Context, reach HostReach, projectID string, kinds, ids []string, user string, now time.Time) (n int, err error) {
	err = r.inTx(ctx, "release", func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		if err := checkAlerts(ctx, tx, reach, projectID, kinds, ids); err != nil {
			return err
		}
		in, args := inList(ids)
		//nolint:gosec // G202: constant fragments, values bound
		rows, err := tx.QueryContext(ctx, `UPDATE alerts SET taken_by = '', taken_at = 0
			WHERE state = '`+AlertOpen+`' AND id IN (`+in+`) AND taken_by = ? RETURNING id`, append(args, user)...)
		if err != nil {
			return err
		}
		freed, err := scanStrings(rows)
		if err != nil {
			return err
		}
		n = len(freed)
		return noteHolder(ctx, tx, freed, AlertEventReleased, AlertEventTaken, now.UnixMilli())
	})
	return n, err
}

// noteHolder tells event to the channels whose last news of an alert is that it
// opened, or undone, the opposite of event. Undone that has not arrived is
// taken back, and where it still waits for its message nothing is told. Where
// the alert itself still waits, its line has the name.
func noteHolder(ctx context.Context, tx *sql.Tx, alertIDs []string, event, undone string, due int64) error {
	if len(alertIDs) == 0 {
		return nil
	}
	in, args := inList(alertIDs)
	//nolint:gosec // G202: constant fragments, values bound
	if _, err := tx.ExecContext(ctx, `INSERT INTO alert_notices (alert_id, event, channel_id, round, due_at)
		SELECT l.alert_id, '`+event+`', l.channel_id, l.round + 1, CAST(? AS BIGINT) FROM alert_notices l
		  JOIN alert_channels c ON c.id = l.channel_id AND c.enabled = 1
		  JOIN alert_deliveries d ON d.id = l.delivery_id AND d.state <> '`+DeliveryFailed+`'
		 WHERE l.alert_id IN (`+in+`) AND l.event IN ('`+AlertEventOpened+`', '`+undone+`') AND NOT EXISTS (
		       SELECT 1 FROM alert_notices x WHERE x.alert_id = l.alert_id AND x.channel_id = l.channel_id AND x.round > l.round)`,
		append([]any{due}, args...)...); err != nil {
		return err
	}
	return dropUnsent(ctx, tx, alertIDs, undone)
}

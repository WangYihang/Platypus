package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ErrTooManyComments: the alert has as many comments as it may have.
var ErrTooManyComments = errors.New("alert_comments: too many")

// AlertComment is what somebody wrote about an alert.
type AlertComment struct {
	ID        string
	AlertID   string
	UserID    string
	Body      string
	CreatedAt int64 // Unix milliseconds
}

const alertCommentCols = `id, alert_id, user_id, body, created_at`

func scanAlertComment(s rowScanner) (c AlertComment, err error) {
	return c, s.Scan(&c.ID, &c.AlertID, &c.UserID, &c.Body, &c.CreatedAt)
}

// AddComment stores c and sets its id. The alert may have most in all.
func (r *AlertsRepo) AddComment(ctx context.Context, c *AlertComment, most int, now time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	c.ID, c.Body, c.CreatedAt = id.String(), storableText(c.Body), now.UnixMilli()
	res, err := checkedExec(ctx, r.db, `INSERT INTO alert_comments (`+alertCommentCols+`) SELECT ?, id, ?, ?, ? FROM alerts
		WHERE id = ? AND (SELECT COUNT(*) FROM alert_comments WHERE alert_id = ?) < ?`,
		c.ID, c.UserID, c.Body, c.CreatedAt, c.AlertID, c.AlertID, most)
	if err != nil {
		return fmt.Errorf("alert_comments: add: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrTooManyComments)
	}
	return nil
}

// Comment returns a comment of an alert, or ErrNotFound.
func (r *AlertsRepo) Comment(ctx context.Context, alertID, id string) (*AlertComment, error) {
	c, err := scanAlertComment(r.db.QueryRowContext(ctx, `SELECT `+alertCommentCols+` FROM alert_comments WHERE id = ? AND alert_id = ?`, id, alertID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("alert_comments: get: %w", err)
	}
	return &c, nil
}

// DeleteComment deletes a comment, if there still is one.
func (r *AlertsRepo) DeleteComment(ctx context.Context, id string) error {
	if _, err := checkedExec(ctx, r.db, `DELETE FROM alert_comments WHERE id = ?`, id); err != nil {
		return fmt.Errorf("alert_comments: delete: %w", err)
	}
	return nil
}

// Comments returns the comments of an alert, the oldest first.
func (r *AlertsRepo) Comments(ctx context.Context, alertID string) ([]AlertComment, error) {
	out, err := queryRows(ctx, r.db, `SELECT `+alertCommentCols+` FROM alert_comments WHERE alert_id = ? ORDER BY created_at, id`,
		[]any{alertID}, 0, scanAlertComment)
	if err != nil {
		return nil, fmt.Errorf("alert_comments: list: %w", err)
	}
	return out, nil
}

// CommentCounts counts the comments of these alerts, without those that have none.
func (r *AlertsRepo) CommentCounts(ctx context.Context, alertIDs []string) (map[string]int, error) {
	out := map[string]int{}
	if len(alertIDs) == 0 {
		return out, nil
	}
	in, args := inList(alertIDs)
	//nolint:gosec // G202: placeholders only
	_, err := queryRows(ctx, r.db, `SELECT alert_id, COUNT(*) FROM alert_comments WHERE alert_id IN (`+in+`) GROUP BY alert_id`,
		args, 0, func(s rowScanner) (id string, err error) {
			var n int
			err = s.Scan(&id, &n)
			out[id] = n
			return id, err
		})
	if err != nil {
		return nil, fmt.Errorf("alert_comments: count: %w", err)
	}
	return out, nil
}

// CommentedBefore returns the newest alert before a of the same rule and
// subject that has comments, or ErrNotFound.
func (r *AlertsRepo) CommentedBefore(ctx context.Context, a *Alert) (*Alert, error) {
	last, err := scanAlert(r.db.QueryRowContext(ctx, `SELECT `+alertCols+` FROM alerts
		WHERE rule_id = ? AND subject = ? AND id <> ? AND opened_at <= ? AND EXISTS (SELECT 1 FROM alert_comments c WHERE c.alert_id = alerts.id)
		ORDER BY opened_at DESC, id DESC LIMIT 1`, a.RuleID, a.Subject, a.ID, a.OpenedAt))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("alerts: commented before: %w", err)
	}
	return last, nil
}

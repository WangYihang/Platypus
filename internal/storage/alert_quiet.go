package storage

import (
	"context"
	"fmt"
	"time"
)

// QuietSubjects returns the subjects of a rule's active alerts that were
// last seen before a time.
func (r *AlertsRepo) QuietSubjects(ctx context.Context, ruleID string, before time.Time) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT active_key FROM alerts WHERE rule_id = ? AND active_key IS NOT NULL AND last_seen_at < ?`,
		ruleID, before.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("alerts: quiet subjects: %w", err)
	}
	return scanStrings(rows)
}

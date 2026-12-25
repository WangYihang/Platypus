package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// BotPresence is which hosts the bot of the server last told as online. A
// host that it never told of is not in it.
func (r *AlertsRepo) BotPresence(ctx context.Context) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT host_id, online FROM bot_presence`)
	if err != nil {
		return nil, fmt.Errorf("bot_presence: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		var online bool
		if err := rows.Scan(&id, &online); err != nil {
			return nil, err
		}
		out[id] = online
	}
	return out, rows.Err()
}

// StartBotPresence is for a bot that never ran: it takes the hosts as they
// are. One that was online before the server stopped, as host_presence
// says, counts as online.
func (r *AlertsRepo) StartBotPresence(ctx context.Context, seenFrom time.Time) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO bot_presence (host_id, online)
		SELECT h.id, CASE WHEN h.last_seen_at >= ? OR p.online = 1 THEN 1 ELSE 0 END
		FROM hosts h LEFT JOIN host_presence p ON p.host_id = h.id
		WHERE h.archived_at IS NULL AND h.approval_status = 'approved'`, seenFrom.UTC())
	if err != nil {
		return fmt.Errorf("bot_presence: start: %w", err)
	}
	return nil
}

// NoteBotPresence records what the bot tells of hosts, and forgets those that
// are gone.
func (r *AlertsRepo) NoteBotPresence(ctx context.Context, told map[string]bool, gone []string) error {
	return r.inTx(ctx, "bot presence", func(tx *sql.Tx) error {
		for id, online := range told {
			if _, err := tx.ExecContext(ctx, `INSERT INTO bot_presence (host_id, online) SELECT id, CAST(? AS BIGINT) FROM hosts WHERE id = ?
				ON CONFLICT (host_id) DO UPDATE SET online = excluded.online`, boolInt(online), id); err != nil {
				return err
			}
		}
		for _, id := range gone {
			if _, err := tx.ExecContext(ctx, `DELETE FROM bot_presence WHERE host_id = ?`, id); err != nil {
				return err
			}
		}
		return nil
	})
}

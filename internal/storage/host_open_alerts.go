package storage

import (
	"context"
	"fmt"
)

// OpenAlerts are N alerts of a host that are open, of one severity and with
// the same user working on them.
type OpenAlerts struct {
	Severity string
	N        int
	// Taken: somebody works on them. TakenByName is empty for one who was
	// deleted or whose name is a mail address.
	Taken       bool
	TakenByName string
}

// OpenOfHost counts the open alerts of a host, the worst first. That it is
// offline is left out.
func (r *AlertsRepo) OpenOfHost(ctx context.Context, hostID string) ([]OpenAlerts, error) {
	out, err := queryRows(ctx, r.db, `SELECT severity, CASE WHEN taken_by = '' THEN 0 ELSE 1 END, name, COUNT(*) FROM (
			SELECT severity, taken_by, `+takenByName+` AS name FROM alerts WHERE host_id = ? AND state = '`+AlertOpen+`' AND kind <> '`+AlertHostOffline+`') a
		GROUP BY severity, taken_by, name ORDER BY `+worstFirst+`, name`, []any{hostID}, 0,
		func(s rowScanner) (OpenAlerts, error) {
			var a OpenAlerts
			return a, s.Scan(&a.Severity, &a.Taken, &a.TakenByName, &a.N)
		})
	if err != nil {
		return nil, fmt.Errorf("alerts: open of a host: %w", err)
	}
	return out, nil
}

package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// UsageAverage is the average use of many hosts at a time, in percent, and nil
// where none of them recorded it.
type UsageAverage struct {
	At          time.Time
	CPU, Memory *float64
}

// Averages are the averages of CPU and memory over the hosts of o in reach, for
// each step from since to before until. A step in which nobody recorded anything
// is left out.
func (r *HostUsageRepo) Averages(ctx context.Context, reach HostReach, o HostListOpts, step time.Duration, since, until time.Time) ([]UsageAverage, error) {
	where, args := hostListWhere(reach, o, nil)
	secs := int64(step / time.Second)
	args = append([]any{secs, secs}, args...)
	//nolint:gosec // G202: hostListWhere emits constant fragments with ? placeholders
	query := `SELECT at_unix / ? * ? AS at, AVG(cpu_avg), AVG(memory_avg) FROM host_metrics_minutes
		WHERE host_id IN (SELECT id FROM hosts WHERE ` + where + `) AND at_unix >= ? AND at_unix < ? GROUP BY 1 ORDER BY 1`
	rows, err := r.db.QueryContext(ctx, query,
		append(args, since.Unix(), until.Unix())...)
	if err != nil {
		return nil, fmt.Errorf("host usage: averages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []UsageAverage
	for rows.Next() {
		var (
			at          int64
			cpu, memory sql.NullFloat64
		)
		if err := rows.Scan(&at, &cpu, &memory); err != nil {
			return nil, fmt.Errorf("host usage: averages: %w", err)
		}
		a := UsageAverage{At: time.Unix(at, 0).UTC()}
		for _, v := range []struct {
			from sql.NullFloat64
			kind UsageKind
			to   **float64
		}{{cpu, UsageCPU, &a.CPU}, {memory, UsageMemory, &a.Memory}} {
			if v.from.Valid {
				percent := v.from.Float64 / usageColumns[v.kind].scale
				*v.to = &percent
			}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

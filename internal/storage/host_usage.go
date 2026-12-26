package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// UsageKind is one of the values measured on a host over time.
type UsageKind int

// The kinds, in the order of their columns.
const (
	UsageCPU UsageKind = iota
	UsageMemory
	UsageSwap
	UsageLoad
	UsageReceive
	UsageTransmit
	UsageCPUPressure
	UsageMemoryPressure
	UsageIOPressure
	usageKinds
)

// usageColumns are the columns of a kind, <name>_avg and <name>_max. A
// value is stored as a whole number of 1/scale.
var usageColumns = [usageKinds]struct {
	name  string
	scale float64
}{
	UsageCPU: {"cpu", 10}, UsageMemory: {"memory", 10}, UsageSwap: {"swap", 10},
	UsageLoad: {"load", 100}, UsageReceive: {"rx", 1}, UsageTransmit: {"tx", 1},
	UsageCPUPressure: {"cpu_pressure", 10}, UsageMemoryPressure: {"memory_pressure", 10}, UsageIOPressure: {"io_pressure", 10},
}

// diskScale is that of the percentages in the columns disks and services.
const diskScale = 10

// UsageValue is the average and the maximum over some time.
type UsageValue struct{ Avg, Max float64 }

// HostUsage is what a host used in the minute, the hour or the step of a
// chart that begins at At. What it did not report is nil or absent.
type HostUsage struct {
	At     time.Time
	Values [usageKinds]*UsageValue
	// Disks is how full each file system was at most, in percent.
	Disks map[string]float64
	// Services are those that used most, when the host was busy.
	Services []ServiceUsage
}

// ServiceUsage is what a systemd unit, a container or a program used at
// most, in percent of the host.
type ServiceUsage struct {
	Name      string
	Container bool
	CPU       float64
	Memory    float64
}

// UsageTable is a table of usage: a row per minute or one per hour.
type UsageTable struct {
	name string
	// Step is the time a row stands for.
	Step time.Duration
}

// The tables. UsageHours is filled from UsageMinutes.
var (
	UsageMinutes = UsageTable{"host_metrics_minutes", time.Minute}
	UsageHours   = UsageTable{"host_metrics_hours", time.Hour}
)

var usageValueColumns = func() string {
	var b strings.Builder
	for _, c := range usageColumns {
		b.WriteString(c.name + "_avg, " + c.name + "_max, ")
	}
	return b.String() + "disks, services"
}()

// HostUsageRepo stores the usage of hosts over time.
type HostUsageRepo struct{ db *Pool }

// HostUsage returns the repo handle.
func (db *DB) HostUsage() *HostUsageRepo { return &HostUsageRepo{db: db.Pool} }

// UsageRow is the usage of a host.
type UsageRow struct {
	HostID string
	HostUsage
}

// Insert writes rows into t. A host has one row per time: a second one is
// ignored. Each statement commits by itself, so none waits for the global
// write lock on PostgreSQL.
func (r *HostUsageRepo) Insert(ctx context.Context, t UsageTable, rows []UsageRow) error {
	values := make([][]any, len(rows))
	for i := range rows {
		v, err := rows[i].row()
		if err != nil {
			return err
		}
		values[i] = v
	}
	_, err := insertRows(ctx, r.db, t.name, "host_id, at_unix, "+usageValueColumns, "ON CONFLICT (host_id, at_unix) DO NOTHING", values)
	return err
}

func (u *UsageRow) row() ([]any, error) {
	row := []any{u.HostID, u.At.Unix()}
	for k, v := range u.Values {
		if v == nil {
			row = append(row, nil, nil)
			continue
		}
		scale := usageColumns[k].scale
		row = append(row, int64(math.Round(v.Avg*scale)), int64(math.Round(v.Max*scale)))
	}
	services, err := encodeServices(u.Services)
	if err != nil {
		return nil, err
	}
	if len(u.Disks) == 0 {
		return append(row, nil, services), nil
	}
	disks := make(map[string]int64, len(u.Disks))
	for mount, v := range u.Disks {
		disks[mount] = int64(math.Round(v * diskScale))
	}
	raw, err := json.Marshal(disks)
	if err != nil {
		return nil, fmt.Errorf("host usage: encode disks: %w", err)
	}
	return append(row, string(raw), services), nil
}

// List returns the rows of a host from since until before until, oldest
// first.
func (r *HostUsageRepo) List(ctx context.Context, t UsageTable, hostID string, since, until time.Time) ([]HostUsage, error) {
	q := `SELECT at_unix, ` + usageValueColumns + ` FROM ` + t.name + ` WHERE host_id = ? AND at_unix >= ? AND at_unix < ? ORDER BY at_unix` //nolint:gosec // G202: constant names
	rows, err := r.db.QueryContext(ctx, q, hostID, since.Unix(), until.Unix())
	if err != nil {
		return nil, fmt.Errorf("%s: list: %w", t.name, err)
	}
	defer func() { _ = rows.Close() }()
	var out []HostUsage
	for rows.Next() {
		u, err := scanUsage(rows)
		if err != nil {
			return nil, fmt.Errorf("%s: scan: %w", t.name, err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// scanUsage reads a row: what goes into first, then at_unix and
// usageValueColumns.
func scanUsage(row rowScanner, first ...any) (u HostUsage, err error) {
	var (
		at       int64
		values   [2 * usageKinds]sql.NullInt64
		disks    sql.NullString
		services sql.NullString
	)
	dest := append(first, &at)
	for i := range values {
		dest = append(dest, &values[i])
	}
	if err := row.Scan(append(dest, &disks, &services)...); err != nil {
		return u, err
	}
	u.At = time.Unix(at, 0).UTC()
	for k, c := range usageColumns {
		if avg, highest := values[2*k], values[2*k+1]; avg.Valid && highest.Valid {
			u.Values[k] = &UsageValue{Avg: float64(avg.Int64) / c.scale, Max: float64(highest.Int64) / c.scale}
		}
	}
	if disks.Valid {
		if u.Disks, err = decodeDisks(disks.String); err != nil {
			return u, err
		}
	}
	if services.Valid {
		u.Services, err = decodeServices(services.String)
	}
	return u, err
}

// DiskHours returns the hours of hostIDs from since on, by host id, the oldest
// first. They have only the disks.
func (r *HostUsageRepo) DiskHours(ctx context.Context, hostIDs []string, since time.Time) (map[string][]HostUsage, error) {
	in, args := inList(hostIDs)
	//nolint:gosec // G202: placeholders
	rows, err := r.db.QueryContext(ctx, `SELECT host_id, at_unix, disks FROM host_metrics_hours
		WHERE host_id IN (`+in+`) AND at_unix >= ? AND disks IS NOT NULL ORDER BY host_id, at_unix`, append(args, since.Unix())...)
	if err != nil {
		return nil, fmt.Errorf("host usage: disks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string][]HostUsage, len(hostIDs))
	for rows.Next() {
		var id, disks string
		var at int64
		if err := rows.Scan(&id, &at, &disks); err != nil {
			return nil, fmt.Errorf("host usage: disks: %w", err)
		}
		u := HostUsage{At: time.Unix(at, 0).UTC()}
		if u.Disks, err = decodeDisks(disks); err != nil {
			return nil, fmt.Errorf("host usage: disks: %w", err)
		}
		out[id] = append(out[id], u)
	}
	return out, rows.Err()
}

func decodeDisks(raw string) (map[string]float64, error) {
	var disks map[string]float64
	if err := json.Unmarshal([]byte(raw), &disks); err != nil {
		return nil, err
	}
	for mount := range disks {
		disks[mount] /= diskScale
	}
	return disks, nil
}

// Latest returns the newest minute of each of hostIDs that has one since
// then, by host id.
func (r *HostUsageRepo) Latest(ctx context.Context, hostIDs []string, since time.Time) (map[string]HostUsage, error) {
	out := map[string]HostUsage{}
	for chunk := range slices.Chunk(hostIDs, 1000) {
		args := make([]any, 0, len(chunk)+1)
		for _, id := range chunk {
			args = append(args, id)
		}
		q := `SELECT m.host_id, m.at_unix, ` + usageValueColumns + ` FROM hosts h JOIN host_metrics_minutes m
			ON m.host_id = h.id AND m.at_unix = (SELECT MAX(at_unix) FROM host_metrics_minutes WHERE host_id = h.id)
			WHERE h.id IN (` + placeholders(len(chunk)) + `) AND m.at_unix >= ?` //nolint:gosec // G202: constant names
		if err := r.addLatest(ctx, out, q, append(args, since.Unix())); err != nil {
			return nil, fmt.Errorf("host usage: latest: %w", err)
		}
	}
	return out, nil
}

func (r *HostUsageRepo) addLatest(ctx context.Context, out map[string]HostUsage, query string, args []any) error {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		u, err := scanUsage(rows, &id)
		if err != nil {
			return err
		}
		out[id] = u
	}
	return rows.Err()
}

// CondenseUsage joins rows, oldest first, into one per step: the mean of
// the averages and the highest maximum of what was reported. A step
// without rows stays absent.
func CondenseUsage(rows []HostUsage, step time.Duration) []HostUsage {
	var out []HostUsage
	var counts [usageKinds]int
	for _, r := range rows {
		at := r.At.Truncate(step)
		if len(out) == 0 || !out[len(out)-1].At.Equal(at) {
			out, counts = append(out, HostUsage{At: at}), [usageKinds]int{}
		}
		out[len(out)-1].join(r, &counts)
	}
	return out
}

// join adds r to u, which has the mean of counts rows.
func (u *HostUsage) join(r HostUsage, counts *[usageKinds]int) {
	for k, v := range r.Values {
		if v == nil {
			continue
		}
		counts[k]++
		if u.Values[k] == nil {
			u.Values[k] = &UsageValue{Avg: v.Avg, Max: v.Max}
			continue
		}
		sum := u.Values[k]
		sum.Avg += (v.Avg - sum.Avg) / float64(counts[k])
		sum.Max = max(sum.Max, v.Max)
	}
	for mount, v := range r.Disks {
		if u.Disks == nil {
			u.Disks = map[string]float64{}
		}
		u.Disks[mount] = max(u.Disks[mount], v)
	}
	u.Services = joinServices(u.Services, r.Services)
}

// UsageSpan is what is stored of a host: its first and last minute and
// its last hour. A zero time is none.
type UsageSpan struct {
	HostID                            string
	FirstMinute, LastMinute, LastHour time.Time
}

// Spans returns the span of every host that has any.
func (r *HostUsageRepo) Spans(ctx context.Context) ([]UsageSpan, error) {
	// Each is one seek in the primary key; MIN and MAX over a join read
	// every row.
	rows, err := r.db.QueryContext(ctx, `
		SELECT id,
		       COALESCE((SELECT MIN(at_unix) FROM host_metrics_minutes WHERE host_id = hosts.id), 0),
		       COALESCE((SELECT MAX(at_unix) FROM host_metrics_minutes WHERE host_id = hosts.id), 0),
		       COALESCE((SELECT MAX(at_unix) FROM host_metrics_hours WHERE host_id = hosts.id), 0)
		  FROM hosts`)
	if err != nil {
		return nil, fmt.Errorf("host usage: spans: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []UsageSpan
	for rows.Next() {
		var s UsageSpan
		var at [3]int64
		if err := rows.Scan(&s.HostID, &at[0], &at[1], &at[2]); err != nil {
			return nil, fmt.Errorf("host usage: scan span: %w", err)
		}
		for i, t := range []*time.Time{&s.FirstMinute, &s.LastMinute, &s.LastHour} {
			if at[i] != 0 {
				*t = time.Unix(at[i], 0).UTC()
			}
		}
		if at != [3]int64{} {
			out = append(out, s)
		}
	}
	return out, rows.Err()
}

// DeleteBefore deletes the rows of hostIDs from before cutoff.
func (r *HostUsageRepo) DeleteBefore(ctx context.Context, t UsageTable, hostIDs []string, cutoff time.Time) (int64, error) {
	var total int64
	for chunk := range slices.Chunk(hostIDs, historyChunk) {
		args := []any{cutoff.Unix()}
		for _, id := range chunk {
			args = append(args, id)
		}
		res, err := r.db.ExecContext(ctx, `DELETE FROM `+t.name+` WHERE at_unix < ? AND host_id IN (`+placeholders(len(chunk))+`)`, args...) //nolint:gosec // G202: constant name
		if err != nil {
			return total, fmt.Errorf("%s: delete old rows: %w", t.name, err)
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

// IDsByAgent returns the hosts of agents, by agent id. An agent without a
// host is absent.
func (r *HostRepo) IDsByAgent(ctx context.Context, agentIDs []string) (map[string]string, error) {
	return r.pairs(ctx, `SELECT agent_id, id FROM hosts WHERE agent_id IN `, agentIDs)
}

// AgentsByID returns the agents of hosts, by host id.
func (r *HostRepo) AgentsByID(ctx context.Context, hostIDs []string) (map[string]string, error) {
	return r.pairs(ctx, `SELECT id, COALESCE(agent_id, '') FROM hosts WHERE id IN `, hostIDs)
}

// pairs runs a query of two columns for keys, a chunk at a time. query is
// a constant.
func (r *HostRepo) pairs(ctx context.Context, query string, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for chunk := range slices.Chunk(keys, 1000) {
		args := make([]any, len(chunk))
		for i, k := range chunk {
			args[i] = k
		}
		if err := r.addPairs(ctx, out, query+`(`+placeholders(len(chunk))+`)`, args); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *HostRepo) addPairs(ctx context.Context, out map[string]string, query string, args []any) error {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("hosts: look up: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return fmt.Errorf("hosts: look up: %w", err)
		}
		out[k] = v
	}
	return rows.Err()
}

package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ErrTooManyAlertMutes: the project has as many mutes that are not over as it
// may have.
var ErrTooManyAlertMutes = errors.New("alert_mutes: too many")

// AlertMute holds back the messages about alerts for a while. The alerts
// open and end as always. Times are Unix milliseconds.
type AlertMute struct {
	ID        string
	ProjectID string
	// HostID or Tag, a key or key=value, says which hosts; without both it
	// is all of them.
	HostID string
	Tag    string
	// RuleID is "" for all rules.
	RuleID    string
	StartsAt  int64
	EndsAt    int64
	Reason    string
	CreatedBy string
	CreatedAt int64
	// EndedBy is who ended it early.
	EndedBy string
	// Hostname, RuleName and RuleKind are as they are now, "" when the host or
	// the rule is deleted.
	Hostname string
	RuleName string
	RuleKind string
}

// ---------- which notices are held back ----------

// muteHasHost is the condition that mute m is for a host.
func muteHasHost(hostID string) string {
	return `m.host_id IN ('', ` + hostID + `) AND (m.tag = '' OR EXISTS (SELECT 1 FROM host_tags mt
		WHERE mt.host_id = ` + hostID + ` AND m.tag IN (mt.key, mt.key || '=' || mt.value)))`
}

// alertMutes joins the mutes m that cover alert a. A login after failed
// attempts must be named: maintenance does not cause it, an intruder may.
var alertMutes = ` alerts a JOIN alert_mutes m ON m.project_id = a.project_id
	AND (m.rule_id = a.rule_id OR (m.rule_id = '' AND a.kind <> '` + AlertLoginAfterFailures + `')) AND ` + muteHasHost("a.host_id")

// mutesOf is, by table of notices, the mutes m that cover one of them.
var mutesOf = map[string]string{
	"alert_notices": `SELECT 1 FROM` + alertMutes + ` WHERE a.id = alert_notices.alert_id`,
	"host_notices": `SELECT 1 FROM alert_channels mc JOIN alert_mutes m ON m.project_id = mc.project_id AND m.rule_id = ''
		AND ` + muteHasHost("host_notices.host_id") + ` WHERE mc.id = host_notices.channel_id`,
}

// muteRuns takes the time twice.
const muteRuns = `m.starts_at <= ? AND m.ends_at > ?`

// noticeDue is the condition that a notice waits, is due and not held back.
// Its arguments are dueArgs.
func noticeDue(table string) string {
	due := table + `.delivery_id IS NULL AND ` + table + `.due_at <= ?`
	if mutes, ok := mutesOf[table]; ok {
		due += ` AND NOT EXISTS (` + mutes + ` AND ` + muteRuns + `)`
	}
	return due
}

func dueArgs(table string, ms int64) []any {
	if _, ok := mutesOf[table]; ok {
		return []any{ms, ms, ms}
	}
	return []any{ms}
}

// dropMuted forgets what a mute that is over held back from a channel and nobody
// has to know any more: alerts that are not open, and hosts in the state that
// the channel was told last.
func dropMuted(ctx context.Context, tx *sql.Tx, channelID string, ms int64) error {
	held := func(table string) string {
		return table + `.channel_id = ? AND ` + noticeDue(table) + ` AND EXISTS (` + mutesOf[table] + ` AND m.starts_at <= ? AND m.ends_at > ` + table + `.due_at)`
	}
	args := []any{channelID, ms, ms, ms, ms}
	//nolint:gosec // G202: constant fragments, values bound
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_notices WHERE channel_id = ? AND delivery_id IS NULL AND alert_id IN (
		SELECT alert_notices.alert_id FROM alert_notices JOIN alerts o ON o.id = alert_notices.alert_id AND o.state <> '`+AlertOpen+`'
		 WHERE alert_notices.event = '`+AlertEventOpened+`' AND `+held("alert_notices")+`)`, append([]any{channelID}, args...)...); err != nil {
		return err
	}
	//nolint:gosec // G202: constant fragments, values bound
	_, err := tx.ExecContext(ctx, `DELETE FROM host_notices WHERE `+held("host_notices")+` AND online = COALESCE((
		SELECT t.online FROM host_notices t WHERE t.channel_id = host_notices.channel_id AND t.host_id = host_notices.host_id AND t.delivery_id IS NOT NULL
		 ORDER BY t.noted_at DESC LIMIT 1), 1)`, args...)
	return err
}

// MutedUntil returns until when these alerts are muted, by id, without those
// that are not.
func (r *AlertsRepo) MutedUntil(ctx context.Context, alertIDs []string, now time.Time) (map[string]int64, error) {
	out := map[string]int64{}
	if len(alertIDs) == 0 {
		return out, nil
	}
	in, args := inList(alertIDs)
	ms := now.UnixMilli()
	//nolint:gosec // G202: constant fragments, values bound
	_, err := queryRows(ctx, r.db, `SELECT a.id, MAX(m.ends_at) FROM`+alertMutes+` WHERE a.id IN (`+in+`) AND `+muteRuns+` GROUP BY a.id`,
		append(args, ms, ms), 0, func(row rowScanner) (id string, err error) {
			var until int64
			err = row.Scan(&id, &until)
			out[id] = until
			return id, err
		})
	if err != nil {
		return nil, fmt.Errorf("alert_mutes: of alerts: %w", err)
	}
	return out, nil
}

// MutedHosts returns the hosts of all projects that a mute of all rules
// covers now.
func (r *AlertsRepo) MutedHosts(ctx context.Context, now time.Time) (map[string]bool, error) {
	ms := now.UnixMilli()
	ids, err := queryRows(ctx, r.db, `SELECT DISTINCT h.id FROM hosts h JOIN alert_mutes m ON m.project_id = h.project_id AND m.rule_id = '' AND `+
		muteHasHost("h.id")+` WHERE `+muteRuns, []any{ms, ms}, 0, func(row rowScanner) (id string, err error) { return id, row.Scan(&id) })
	if err != nil {
		return nil, fmt.Errorf("alert_mutes: hosts: %w", err)
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// ---------- the mutes themselves ----------

const mutesFrom = `SELECT m.id, m.project_id, m.host_id, m.tag, m.rule_id, m.starts_at, m.ends_at, m.reason, m.created_by, m.created_at, m.ended_by,
	COALESCE(NULLIF(h.primary_alias, ''), h.hostname, ''), COALESCE(r.name, ''), COALESCE(r.kind, '')
	FROM alert_mutes m LEFT JOIN hosts h ON h.id = m.host_id LEFT JOIN alert_rules r ON r.id = m.rule_id WHERE `

func scanAlertMute(s rowScanner) (*AlertMute, error) {
	m := &AlertMute{}
	return m, s.Scan(&m.ID, &m.ProjectID, &m.HostID, &m.Tag, &m.RuleID, &m.StartsAt, &m.EndsAt, &m.Reason, &m.CreatedBy, &m.CreatedAt, &m.EndedBy,
		&m.Hostname, &m.RuleName, &m.RuleKind)
}

// MuteFilter selects mutes of a project.
type MuteFilter struct {
	ProjectID string
	// Kinds are those of the rules to list. A mute of all rules, or of a
	// deleted one, is always listed.
	Kinds []string
	// EndsAfter leaves out those that end before, in Unix milliseconds.
	EndsAfter int64
	// HostID leaves out those that are not for this host.
	HostID string
	// Now tells the running mutes from the planned and the ended ones.
	Now time.Time
	PageOpts
}

// Added to the end of a mute, these sort the running before the planned, and
// both before those that are over.
const (
	mutePlanned = int64(1) << 50
	muteRunning = int64(2) << 50
)

func muteOrder(m *AlertMute, ms int64) int64 {
	switch {
	case m.EndsAt <= ms:
		return m.EndsAt
	case m.StartsAt > ms:
		return m.EndsAt + mutePlanned
	}
	return m.EndsAt + muteRunning
}

// MutesPage returns one page of mutes: the running, the planned, then those
// that are over, each with the last to end first. Who reaches only some hosts
// gets the mutes for one of these.
func (r *AlertsRepo) MutesPage(ctx context.Context, reach HostReach, f MuteFilter) ([]*AlertMute, string, error) {
	reached, args := reach.ofRows("m")
	q, args := mutesFrom+`m.project_id = ? AND m.ends_at > ?`+reached, append([]any{f.ProjectID, f.EndsAfter}, args...)
	q += ` AND (r.id IS NULL`
	if len(f.Kinds) > 0 {
		in, kinds := inList(f.Kinds)
		q, args = q+` OR r.kind IN (`+in+`)`, append(args, kinds...)
	}
	q += `)`
	if f.HostID != "" {
		q, args = q+` AND `+muteHasHost("?"), append(args, f.HostID, f.HostID)
	}
	ms := f.Now.UnixMilli()
	order := fmt.Sprintf(`(m.ends_at + CASE WHEN m.ends_at <= %d THEN 0 WHEN m.starts_at > %d THEN %d ELSE %d END)`, ms, ms, mutePlanned, muteRunning)
	after, afterArgs, err := afterKeyID(f.Cursor, order, "m.id", keyInt)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q, args = q+` AND `+after, append(args, afterArgs...)
	}
	mutes, next, err := queryPage(ctx, r.db, q+` ORDER BY `+order+` DESC, m.id DESC`, args, f.Size(), scanAlertMute,
		func(m *AlertMute) []string { return []string{intKey(muteOrder(m, ms)), m.ID} })
	if err != nil {
		return nil, "", fmt.Errorf("alert_mutes: list: %w", err)
	}
	return mutes, next, nil
}

// Mute returns a mute, or ErrNotFound.
func (r *AlertsRepo) Mute(ctx context.Context, id string) (*AlertMute, error) {
	m, err := scanAlertMute(r.db.QueryRowContext(ctx, mutesFrom+`m.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("alert_mutes: get: %w", err)
	}
	return m, nil
}

// CreateMute stores a new mute and sets its id. The project may have most
// that are not over.
func (r *AlertsRepo) CreateMute(ctx context.Context, m *AlertMute, most int, now time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	err = r.inTx(ctx, "create mute", func(tx *sql.Tx) error {
		ms := now.UnixMilli()
		n, err := execCount(ctx, tx, `INSERT INTO alert_mutes (id, project_id, host_id, tag, rule_id, starts_at, ends_at, reason, created_by, created_at)
			SELECT ?, id, ?, ?, ?, ?, ?, ?, ?, ? FROM projects
			 WHERE id = ? AND (SELECT COUNT(*) FROM alert_mutes WHERE project_id = ? AND ends_at > ?) < ?`,
			id.String(), m.HostID, m.Tag, m.RuleID, m.StartsAt, m.EndsAt, m.Reason, m.CreatedBy, ms, m.ProjectID, m.ProjectID, ms, most)
		if err == nil && n == 0 {
			return ErrTooManyAlertMutes
		}
		return err
	})
	if err == nil {
		m.ID = id.String()
	}
	return err
}

// MoveMuteEnd changes when a mute ends. ErrNotFound: it is over.
func (r *AlertsRepo) MoveMuteEnd(ctx context.Context, id string, endsAt int64, now time.Time) error {
	return r.inTx(ctx, "move mute", func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `UPDATE alert_mutes SET ends_at = ? WHERE id = ? AND ends_at > ?`, endsAt, id, now.UnixMilli())
		if err == nil && n == 0 {
			return ErrNotFound
		}
		return err
	})
}

// EndMute ends a mute now, and deletes one that has not begun. ErrNotFound: it
// is over.
func (r *AlertsRepo) EndMute(ctx context.Context, id, by string, now time.Time) error {
	ms := now.UnixMilli()
	return r.inTx(ctx, "end mute", func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `DELETE FROM alert_mutes WHERE id = ? AND starts_at > ?`, id, ms)
		if err != nil || n > 0 {
			return err
		}
		n, err = execCount(ctx, tx, `UPDATE alert_mutes SET ends_at = ?, ended_by = ? WHERE id = ? AND ends_at > ?`, ms, by, id, ms)
		if err == nil && n == 0 {
			return ErrNotFound
		}
		return err
	})
}

// DeleteMutesEndedBefore deletes the mutes that ended before cutoff.
func (r *AlertsRepo) DeleteMutesEndedBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteWhere(ctx, r.db, "alert_mutes", `ends_at < ?`, []any{cutoff.UnixMilli()}, 0)
}

package storage

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
)

// Kinds of a HostStep, besides WorkTerminal, WorkDesktop and WorkTask.
const (
	StepStop    = "stop"
	StepUpgrade = "upgrade"
)

// HostStep is something that Platypus did on a host.
type HostStep struct {
	At   time.Time
	Kind string
	// Username is empty for the server, a user who was deleted, and one whose
	// name is a mail address.
	Username string
	// TaskKind and Script are those of a bulk task. Automatic: its schedule
	// or a new host began it.
	TaskKind, Script string
	Automatic        bool
}

// stepActions are the actions of the activity log that are steps.
var stepActions = map[string]string{
	"shell.open": WorkTerminal, "desktop.open": WorkDesktop, "host.stop": StepStop, "agent.upgrade.start": StepUpgrade,
}

const agentUpgradeTask = "agent_upgrade"

// Steps returns the last n steps on h between from and to, the oldest first.
func (r *HostWorkRepo) Steps(ctx context.Context, h *Host, from, to time.Time, n int) ([]HostStep, error) {
	steps, err := queryRows(ctx, r.db, `SELECT a.at, a.action, COALESCE(u.username, '') FROM activities a LEFT JOIN users u ON u.id = a.actor_user AND u.username NOT LIKE '%@%'
		WHERE a.coalesce_key IS NULL AND a.at >= ? AND a.at <= ? AND a.outcome = 'success' AND a.action IN ('shell.open', 'desktop.open', 'host.stop', 'agent.upgrade.start')
		  AND ((a.target_type = 'host' AND a.target_id = ?) OR (a.target_type = 'agent' AND a.target_id = ?))
		ORDER BY a.at DESC, a.id DESC LIMIT 20`, []any{from.UTC(), to.UTC(), h.ID, h.AgentID}, 0,
		func(s rowScanner) (HostStep, error) {
			var v HostStep
			var action string
			err := s.Scan(&v.At, &action, &v.Username)
			v.Kind = stepActions[action]
			return v, err
		})
	if err != nil {
		return nil, fmt.Errorf("activities: steps: %w", err)
	}
	tasks, err := queryRows(ctx, r.db, `SELECT b.started_at, t.kind, COALESCE(s.name, ''), t.scheduled + t.new_hosts, COALESCE(u.username, '')
		FROM bulk_task_hosts b JOIN bulk_tasks t ON t.id = b.task_id LEFT JOIN scripts s ON s.id = t.script_id LEFT JOIN users u ON u.id = t.created_by AND u.username NOT LIKE '%@%'
		WHERE b.host_id = ? AND b.started_at >= ? AND b.started_at <= ? ORDER BY b.started_at DESC, b.task_id DESC LIMIT 20`,
		[]any{h.ID, from.UnixMilli(), to.UnixMilli()}, 0,
		func(s rowScanner) (HostStep, error) {
			v := HostStep{Kind: WorkTask}
			var at, automatic int64
			err := s.Scan(&at, &v.TaskKind, &v.Script, &automatic, &v.Username)
			v.At, v.Automatic = time.UnixMilli(at), automatic > 0
			return v, err
		})
	if err != nil {
		return nil, fmt.Errorf("bulk_task_hosts: steps: %w", err)
	}
	// An upgrade by a task is in the log of activities too.
	if slices.ContainsFunc(tasks, func(v HostStep) bool { return v.TaskKind == agentUpgradeTask }) {
		steps = slices.DeleteFunc(steps, func(v HostStep) bool { return v.Kind == StepUpgrade })
	}
	steps = append(steps, tasks...)
	slices.SortStableFunc(steps, func(a, b HostStep) int { return cmp.Compare(a.At.UnixMilli(), b.At.UnixMilli()) })
	return steps[max(0, len(steps)-n):], nil
}

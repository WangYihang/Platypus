package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/plugincompat"
)

// Inventory kinds, the rows of host_inventory_status.
const (
	InventoryKindEnv     = "environment"
	InventoryKindHistory = "command_history"
	// InventoryKindSSHAudit: sshd settings, keys and accounts.
	InventoryKindSSHAudit = "ssh_audit"
	// InventoryKindAuthEvents: logins, failed logins, sudo and su.
	InventoryKindAuthEvents = "auth_events"
	// InventoryKindAutostart: what starts by itself, and sudoers.
	InventoryKindAutostart = "autostart"
	// InventoryKindContainers: containers and images.
	InventoryKindContainers = "containers"
	// InventoryKindCredentialFiles: files that hold credentials.
	InventoryKindCredentialFiles = "credential_files" //nolint:gosec // G101: a kind
	// InventoryKindNetworkSecurity: listeners, firewall, resolvers and
	// certificates.
	InventoryKindNetworkSecurity = "network_security"
	// InventoryKindPackageAudit: pending updates, repositories and the
	// keys the package manager trusts.
	InventoryKindPackageAudit = "package_audit"
	// InventoryKindHardware: hardware, kernel modules and boot health.
	InventoryKindHardware = "hardware"
	// InventoryKindDeveloperTools: runtimes and tools with their versions.
	InventoryKindDeveloperTools = "developer_tools"
	// InventoryKindGitRepositories: Git repositories and their remotes.
	InventoryKindGitRepositories = "git_repositories"
	// InventoryKindFileIntegrity: changes of watched files.
	InventoryKindFileIntegrity = "file_integrity"
	// InventoryKindNeighbours: the machines on the host's networks.
	InventoryKindNeighbours = "neighbours"
	// InventoryKindServices: services and timers, and which failed.
	InventoryKindServices = "services"
	// InventoryKindBackups: how the project's backup checks went.
	InventoryKindBackups = "backups"
	// InventoryKindVulnerabilities: the installed packages, compared with the
	// known vulnerabilities (#603).
	InventoryKindVulnerabilities = "vulnerabilities"
)

// Collection triggers recorded in host_inventory_status.last_trigger.
const (
	InventoryTriggerConnect  = "connect"
	InventoryTriggerManual   = "manual"
	InventoryTriggerSchedule = "schedule"
	// InventoryTriggerAlert: the schedule, sooner because of an alert.
	InventoryTriggerAlert = "alert"
)

// inventoryErrorMax bounds the stored error text.
const inventoryErrorMax = 512

// InventoryWarningsMax bounds the stored warnings: at most this many,
// each cut at inventoryErrorMax bytes.
const InventoryWarningsMax = 20

// InventoryStatus is the outcome of the last collection attempt of
// one kind on one host.
type InventoryStatus struct {
	HostID              string
	Kind                string
	ProjectID           string
	LastAttemptUnix     int64
	LastSuccessUnix     int64
	LastError           string
	LastTrigger         string
	ConsecutiveFailures int
	// LastWarnings is what the last successful collection could not
	// cover, e.g. a home whose history it was not allowed to read.
	LastWarnings []string
}

// InventoryStatuses returns the repo handle.
func (db *DB) InventoryStatuses() *InventoryStatusRepo {
	return &InventoryStatusRepo{db: db.Pool}
}

// InventoryStatusRepo stores host_inventory_status rows.
type InventoryStatusRepo struct {
	db *Pool
}

// Record stores one attempt: errMsg "" is a success (resets the
// failure count and replaces the warnings), anything else a failure
// (increments it and keeps the last success time and its warnings).
func (r *InventoryStatusRepo) Record(
	ctx context.Context, hostID, projectID, kind, trigger string, atUnix int64, errMsg string, warnings []string,
) error {
	return r.RecordFrom(ctx, hostID, projectID, kind, trigger, atUnix, errMsg, warnings, "")
}

// RecordFrom is Record with the version of the plugin that collected, ""
// when it is not known. A failure keeps the version of the last success.
func (r *InventoryStatusRepo) RecordFrom(
	ctx context.Context, hostID, projectID, kind, trigger string, atUnix int64, errMsg string, warnings []string, collector string,
) error {
	if hostID == "" || kind == "" {
		return errors.New("host_inventory_status: host_id + kind required")
	}
	errMsg = truncateUTF8(errMsg, inventoryErrorMax)
	warn := encodeWarnings(warnings)
	success, failures := atUnix, 0
	if errMsg != "" {
		success, failures = 0, 1
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO host_inventory_status (
			host_id, kind, project_id, last_attempt_unix, last_success_unix,
			last_error, last_trigger, consecutive_failures, last_warnings, collector
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(host_id, kind) DO UPDATE SET
			project_id           = excluded.project_id,
			last_attempt_unix    = excluded.last_attempt_unix,
			last_success_unix    = CASE WHEN excluded.last_error = ''
			                            THEN excluded.last_attempt_unix
			                            ELSE host_inventory_status.last_success_unix END,
			last_error           = excluded.last_error,
			last_trigger         = excluded.last_trigger,
			consecutive_failures = CASE WHEN excluded.last_error = ''
			                            THEN 0
			                            ELSE host_inventory_status.consecutive_failures + 1 END,
			last_warnings        = CASE WHEN excluded.last_error = ''
			                            THEN excluded.last_warnings
			                            ELSE host_inventory_status.last_warnings END,
			collector            = CASE WHEN excluded.last_error = ''
			                            THEN excluded.collector
			                            ELSE host_inventory_status.collector END`,
		hostID, kind, projectID, atUnix, success, errMsg, trigger, failures, warn, collector)
	if err != nil {
		return fmt.Errorf("host_inventory_status: record: %w", err)
	}
	return nil
}

// Collector returns when kind was last collected on the host and the
// version of the plugin that did, "" when it is not known.
func (r *InventoryStatusRepo) Collector(ctx context.Context, hostID, kind string) (version string, at int64, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT collector, last_success_unix FROM host_inventory_status WHERE host_id = ? AND kind = ?`, hostID, kind).
		Scan(&version, &at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", 0, fmt.Errorf("host_inventory_status: collector: %w", err)
	}
	return version, at, nil
}

// ListByHost returns the host's status rows keyed by kind.
func (r *InventoryStatusRepo) ListByHost(ctx context.Context, hostID string) (map[string]*InventoryStatus, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT host_id, kind, project_id, last_attempt_unix, last_success_unix,
		       last_error, last_trigger, consecutive_failures, last_warnings
		  FROM host_inventory_status
		 WHERE host_id = ?`, hostID)
	if err != nil {
		return nil, fmt.Errorf("host_inventory_status: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*InventoryStatus{}
	for rows.Next() {
		var s InventoryStatus
		var warn string
		if err := rows.Scan(&s.HostID, &s.Kind, &s.ProjectID, &s.LastAttemptUnix, &s.LastSuccessUnix,
			&s.LastError, &s.LastTrigger, &s.ConsecutiveFailures, &warn); err != nil {
			return nil, fmt.Errorf("host_inventory_status: scan: %w", err)
		}
		s.LastWarnings = decodeWarnings(warn)
		out[s.Kind] = &s
	}
	return out, rows.Err()
}

// AgentInventory is a host with an agent and when its inventory was
// collected.
type AgentInventory struct {
	HostID, ProjectID, OS string
	// LookOnly: the host is set to look only and refuses some collectors.
	LookOnly bool
	// Statuses, by kind, have only the times and the failure count.
	Statuses map[string]*InventoryStatus
}

// lookOnlySupport is what the agent_support of a look-only host is LIKE.
const lookOnlySupport = `%"` + plugincompat.FeatureLookOnly + `"%`

// ByAgent returns every host that has an agent, by agent id.
func (r *InventoryStatusRepo) ByAgent(ctx context.Context) (map[string]*AgentInventory, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT h.agent_id, h.id, h.project_id, h.os, COALESCE(h.agent_support, '') LIKE ?, COALESCE(s.kind, ''), COALESCE(s.last_attempt_unix, 0),
		       COALESCE(s.last_success_unix, 0), COALESCE(s.consecutive_failures, 0)
		  FROM hosts h LEFT JOIN host_inventory_status s ON s.host_id = h.id
		 WHERE h.agent_id <> ''`, lookOnlySupport)
	if err != nil {
		return nil, fmt.Errorf("host_inventory_status: by agent: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*AgentInventory{}
	for rows.Next() {
		var agentID string
		h, s := &AgentInventory{Statuses: map[string]*InventoryStatus{}}, &InventoryStatus{}
		if err := rows.Scan(&agentID, &h.HostID, &h.ProjectID, &h.OS, &h.LookOnly, &s.Kind, &s.LastAttemptUnix,
			&s.LastSuccessUnix, &s.ConsecutiveFailures); err != nil {
			return nil, fmt.Errorf("host_inventory_status: scan: %w", err)
		}
		if out[agentID] == nil {
			out[agentID] = h
		}
		out[agentID].Statuses[s.Kind] = s
	}
	return out, rows.Err()
}

// HostKind is a kind of inventory that a host has data of.
type HostKind struct {
	HostID, Hostname, OS, Kind string
	CollectedAtUnix            int64
}

// OnLookOnlyHosts are the kinds with data on the hosts of the project that are
// set to look only, by the name of the host.
func (r *InventoryStatusRepo) OnLookOnlyHosts(ctx context.Context, reach HostReach, projectID string) ([]HostKind, error) {
	reached, args := reach.ofRows("s")
	scan := func(row rowScanner) (k HostKind, err error) {
		return k, row.Scan(&k.HostID, &k.Hostname, &k.OS, &k.Kind, &k.CollectedAtUnix)
	}
	//nolint:gosec // G202: constant fragments, values bound
	out, err := selectAll(ctx, r.db, scan, `SELECT hosts.id, `+hostNameExpr+` AS name, hosts.os, s.kind, s.last_success_unix
		  FROM hosts JOIN host_inventory_status s ON s.host_id = hosts.id
		 WHERE hosts.project_id = ? AND hosts.archived_at IS NULL AND COALESCE(hosts.agent_support, '') LIKE ? AND s.last_success_unix > 0`+reached+`
		 ORDER BY name, hosts.id, s.kind`, append([]any{projectID, lookOnlySupport}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("host_inventory_status: on look-only hosts: %w", err)
	}
	return out, nil
}

// encodeWarnings stores warnings one per line, bounded.
func encodeWarnings(warnings []string) string {
	lines := make([]string, 0, min(len(warnings), InventoryWarningsMax))
	for _, w := range warnings {
		w = strings.TrimSpace(strings.ReplaceAll(w, "\n", " "))
		if w == "" {
			continue
		}
		if len(lines) == InventoryWarningsMax {
			break
		}
		lines = append(lines, truncateUTF8(w, inventoryErrorMax))
	}
	return strings.Join(lines, "\n")
}

func decodeWarnings(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[:max]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

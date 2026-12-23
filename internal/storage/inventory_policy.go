package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Inventory policy modes (#460).
const (
	// InventoryModeFull collects the inventory and shows values to
	// callers allowed to see them. The default.
	InventoryModeFull = "full"
	// InventoryModeMasked collects the inventory and masks values that
	// match the policy's name patterns or a secret detector, for every
	// caller.
	InventoryModeMasked = "masked"
	// InventoryModeDisabled stops collection (on connect and on
	// demand). Stored data stays readable.
	InventoryModeDisabled = "disabled"
)

// ValidInventoryMode reports whether m is a known mode.
func ValidInventoryMode(m string) bool {
	switch m {
	case InventoryModeFull, InventoryModeMasked, InventoryModeDisabled:
		return true
	}
	return false
}

// InventoryPolicy is the collection and redaction policy of a project
// (HostID empty) or of one host, overriding its project's.
type InventoryPolicy struct {
	ProjectID      string
	HostID         string
	Mode           string
	RedactPatterns []string
	UpdatedAtUnix  int64
	UpdatedBy      string
	// Skip holds the kinds whose automatic (connect-time and
	// scheduled) collection is off (#461). A kind not in it collects;
	// a manual refresh ignores it, but for OptIn. Only kinds in InventoryPolicyKinds
	// are stored.
	Skip map[string]bool
}

// AutoCollects reports whether automatic collection of kind is allowed
// by p; a nil policy is the default.
func (p *InventoryPolicy) AutoCollects(kind string) bool {
	return p.On(kind) && (p == nil || p.Mode != InventoryModeDisabled)
}

// On is the switch of kind, whatever the mode is. The default, a nil policy,
// has all on but those of OptIn.
func (p *InventoryPolicy) On(kind string) bool {
	if p == nil {
		return !OptIn(kind)
	}
	return !p.Skip[kind]
}

// OptIn says whether kind is collected only where someone switched it on, also
// when someone asks for it: it is about others than the host (#490).
func OptIn(kind string) bool { return kind == InventoryKindNeighbours }

// PolicyKindMetrics is the usage of a host over time (#553). It is no
// inventory kind: agents send it, and only the policy knows it.
const PolicyKindMetrics = "metrics"

// inventoryPolicyColumns maps each inventory kind to its
// inventory_policies switch column (1 collects automatically, 0 does
// not). A new kind adds its column in a migration (INTEGER NOT NULL
// DEFAULT 1, or 0 for one of OptIn) and an entry here. One column per kind, rather than a
// list of switched-off kinds in one column, keeps rows written by an
// older server in a cluster valid: its upsert sets only the columns
// it knows and leaves a newer kind's switch as it was.
var inventoryPolicyColumns = []struct{ kind, column string }{
	{InventoryKindEnv, "collect_env"},
	{InventoryKindHistory, "collect_history"},
	{InventoryKindSSHAudit, "collect_ssh_audit"},
	{InventoryKindAuthEvents, "collect_auth_events"},
	{InventoryKindAutostart, "collect_autostart"},
	{InventoryKindContainers, "collect_containers"},
	{InventoryKindCredentialFiles, "collect_credential_files"},
	{InventoryKindNetworkSecurity, "collect_network_security"},
	{InventoryKindPackageAudit, "collect_package_audit"},
	{PolicyKindMetrics, "collect_metrics"},
	{InventoryKindHardware, "collect_hardware"},
	{InventoryKindDeveloperTools, "collect_developer_tools"},
	{InventoryKindGitRepositories, "collect_git_repositories"},
	{InventoryKindFileIntegrity, "collect_file_integrity"},
	{InventoryKindNeighbours, "collect_neighbours"},
	{InventoryKindServices, "collect_services"},
	{InventoryKindBackups, "collect_backups"},
	{InventoryKindVulnerabilities, "collect_vulnerabilities"},
}

// InventoryPolicyKinds lists the kinds the policy has a switch for.
func InventoryPolicyKinds() []string {
	out := make([]string, len(inventoryPolicyColumns))
	for i, c := range inventoryPolicyColumns {
		out[i] = c.kind
	}
	return out
}

// Policy statements, built once from inventoryPolicyColumns (constant
// column names; every value is a bound parameter).
var inventoryPolicySelectSQL, inventoryPolicyPutSQL = buildInventoryPolicySQL()

func buildInventoryPolicySQL() (sel, put string) {
	cols := make([]string, len(inventoryPolicyColumns))
	sets := make([]string, len(inventoryPolicyColumns))
	for i, c := range inventoryPolicyColumns {
		cols[i] = c.column
		sets[i] = fmt.Sprintf(",\n\t\t\t%s = excluded.%s", c.column, c.column)
	}
	sel = `
		SELECT project_id, host_id, mode, redact_patterns, updated_at_unix, updated_by,
		       ` + strings.Join(cols, ", ") + `
		  FROM inventory_policies`
	put = `
		INSERT INTO inventory_policies (
			project_id, host_id, mode, redact_patterns, updated_at_unix, updated_by,
			` + strings.Join(cols, ", ") + `
		) VALUES (?, ?, ?, ?, ?, ?` + strings.Repeat(", ?", len(cols)) + `)
		ON CONFLICT(project_id, host_id) DO UPDATE SET
			mode            = excluded.mode,
			redact_patterns = excluded.redact_patterns,
			updated_at_unix = excluded.updated_at_unix,
			updated_by      = excluded.updated_by` + strings.Join(sets, "")
	return sel, put
}

// InventoryPolicies returns the repo handle.
func (db *DB) InventoryPolicies() *InventoryPolicyRepo {
	return &InventoryPolicyRepo{db: db.DB}
}

// InventoryPolicyRepo stores inventory_policies rows.
type InventoryPolicyRepo struct {
	db *sql.DB
}

// Patterns are stored one per line; a pattern never contains a
// newline (the operation layer validates them).
func joinPatterns(p []string) string { return strings.Join(p, "\n") }

func splitPatterns(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// Get returns the policy row for (projectID, hostID); hostID "" is the
// project's own. ErrNotFound when none was set.
func (r *InventoryPolicyRepo) Get(ctx context.Context, projectID, hostID string) (*InventoryPolicy, error) {
	return scanInventoryPolicy(r.db.QueryRowContext(ctx, inventoryPolicySelectSQL+` WHERE project_id = ? AND host_id = ?`, projectID, hostID))
}

// InventoryPolicies are all policy rows, by project and host id.
type InventoryPolicies map[[2]string]*InventoryPolicy

// Effective is InventoryPolicyRepo.Effective.
func (p InventoryPolicies) Effective(projectID, hostID string) *InventoryPolicy {
	if own := p[[2]string{projectID, hostID}]; own != nil {
		return own
	}
	return p[[2]string{projectID, ""}]
}

// All returns every policy row.
func (r *InventoryPolicyRepo) All(ctx context.Context) (InventoryPolicies, error) {
	rows, err := r.db.QueryContext(ctx, inventoryPolicySelectSQL)
	if err != nil {
		return nil, fmt.Errorf("inventory_policies: all: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := InventoryPolicies{}
	for rows.Next() {
		p, err := scanInventoryPolicy(rows)
		if err != nil {
			return nil, err
		}
		out[[2]string{p.ProjectID, p.HostID}] = p
	}
	return out, rows.Err()
}

func scanInventoryPolicy(row rowScanner) (*InventoryPolicy, error) {
	var (
		p        InventoryPolicy
		patterns string
		collect  = make([]int, len(inventoryPolicyColumns))
	)
	dest := []any{&p.ProjectID, &p.HostID, &p.Mode, &patterns, &p.UpdatedAtUnix, &p.UpdatedBy}
	for i := range collect {
		dest = append(dest, &collect[i])
	}
	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("inventory_policies: get: %w", err)
	}
	p.RedactPatterns = splitPatterns(patterns)
	for i, c := range inventoryPolicyColumns {
		if collect[i] == 0 {
			if p.Skip == nil {
				p.Skip = map[string]bool{}
			}
			p.Skip[c.kind] = true
		}
	}
	return &p, nil
}

// Hosts lists the hosts that have a policy of their own.
func (p InventoryPolicies) Hosts() []string {
	var out []string
	for key := range p {
		if key[1] != "" {
			out = append(out, key[1])
		}
	}
	return out
}

// AnyCollects says whether kind is collected on any host of a project, by its
// policy or that of a host.
func (r *InventoryPolicyRepo) AnyCollects(ctx context.Context, projectID, kind string) (bool, error) {
	all, err := r.All(ctx)
	if err != nil {
		return false, err
	}
	on := all[[2]string{projectID, ""}].AutoCollects(kind)
	for key, p := range all {
		on = on || key[0] == projectID && p.AutoCollects(kind)
	}
	return on, nil
}

// Effective returns the policy that applies to a host: its own row,
// else its project's, else nil (the default policy).
func (r *InventoryPolicyRepo) Effective(ctx context.Context, projectID, hostID string) (*InventoryPolicy, error) {
	if hostID != "" {
		p, err := r.Get(ctx, projectID, hostID)
		if err == nil || !errors.Is(err, ErrNotFound) {
			return p, err
		}
	}
	p, err := r.Get(ctx, projectID, "")
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return p, err
}

// Put creates or replaces a policy row.
func (r *InventoryPolicyRepo) Put(ctx context.Context, p *InventoryPolicy) error {
	if p == nil || p.ProjectID == "" {
		return errors.New("inventory_policies: project_id required")
	}
	if !ValidInventoryMode(p.Mode) {
		return fmt.Errorf("inventory_policies: invalid mode %q", p.Mode)
	}
	args := []any{p.ProjectID, p.HostID, p.Mode, joinPatterns(p.RedactPatterns), p.UpdatedAtUnix, p.UpdatedBy}
	for _, c := range inventoryPolicyColumns {
		args = append(args, boolInt(!p.Skip[c.kind]))
	}
	_, err := r.db.ExecContext(ctx, inventoryPolicyPutSQL, args...)
	if err != nil {
		return fmt.Errorf("inventory_policies: put: %w", err)
	}
	return nil
}

// Delete removes a policy row; deleting a host's row makes it inherit
// its project's policy again. Deleting a missing row is not an error.
func (r *InventoryPolicyRepo) Delete(ctx context.Context, projectID, hostID string) error {
	_, err := r.db.ExecContext(ctx,
		`DELETE FROM inventory_policies WHERE project_id = ? AND host_id = ?`, projectID, hostID)
	if err != nil {
		return fmt.Errorf("inventory_policies: delete: %w", err)
	}
	return nil
}

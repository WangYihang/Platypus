package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/plugincompat"
)

// HostState is a host's presence, as host lists show and filter it.
type HostState string

// Host states: online is as hostOnlineSQL has it, offline is approved and
// not, pending waits for an admin's approval.
const (
	HostStateOnline   HostState = "online"
	HostStateOffline  HostState = "offline"
	HostStatePending  HostState = "pending"
	HostStateRejected HostState = "rejected"
)

// HostStates are all of them.
var HostStates = []HostState{HostStateOnline, HostStateOffline, HostStatePending, HostStateRejected}

// HostListOpts narrows, orders and pages the live (unarchived) host list.
type HostListOpts struct {
	// ProjectIDs are the projects whose hosts are listed; none lists
	// nothing.
	ProjectIDs []string
	// IDs keeps these hosts, at most MaxHostListIDs; nil keeps all.
	IDs []string
	// Tags keeps the hosts carrying every tag (see TagFilter).
	Tags []TagFilter
	// Query keeps the hosts with this case-insensitive substring in
	// their hostname, alias, id, agent id, primary IP, OS or platform.
	Query string
	// HardwareIn are the projects in which Query also looks at the hardware ID
	// and the serial number: whoever may not see them could guess them.
	HardwareIn []string
	// SharedMachine keeps the hosts whose machine has several hosts, at most
	// one of them online.
	SharedMachine bool
	// States keeps the hosts in any of these states; none keeps all.
	States      []HostState
	OnlineAfter time.Time
	// Platforms and MachineTypes keep the hosts with any of these
	// values, as HostFacets lists them; none keeps all.
	Platforms, MachineTypes []string
	// NeedsUpgrade keeps the hosts whose agent runs one of OldBuilds, or
	// is too old for a plugin version held back from it. AgentPlatforms
	// are the "os/arch" pairs there is an agent for: a host of another one
	// is left out. nil: not known, which leaves out none.
	NeedsUpgrade   bool
	OldBuilds      []string
	AgentPlatforms []string
	// Sort is the column the list is ordered by, "" for the hostname.
	// Ties are in hostname order, then id, whatever Desc.
	Sort HostSort
	Desc bool
	PageOpts
}

// MaxHostListIDs caps HostListOpts.IDs: each takes a bound variable, of
// which SQLite allows 32766.
const MaxHostListIDs = 30_000

// HostPage is one page of hosts, the cursor of the next page ("" on the
// last) and the number of hosts matching the filter over all pages.
type HostPage struct {
	Hosts      []*Host
	NextCursor string
	Total      int
}

// HostSort names a column the host list can be ordered by.
type HostSort string

// Host list orders.
const (
	HostSortHostname  HostSort = "hostname"
	HostSortOS        HostSort = "os"
	HostSortFirstSeen HostSort = "first_seen"
	HostSortLastSeen  HostSort = "last_seen"
	HostSortCPU       HostSort = "cpu"
	HostSortMemory    HostSort = "memory"
)

const (
	hostnameExpr = `COALESCE(hostname, '')`
	// hostPlatformExpr is what a host runs: its platform ("ubuntu"), or
	// the bare OS when the agent did not report one.
	hostPlatformExpr = `COALESCE(NULLIF(platform, ''), os, '')`
)

// hostSort is the SQL of a sort column, the same value read from a row
// for the cursor, and back.
type hostSort struct {
	expr  string
	key   func(h *Host, onlineAfter time.Time) string
	parse func(string) (any, error)
}

func textKey(s string) (any, error) { return s, nil }

func anyKey[T any](parse func(string) (T, error)) func(string) (any, error) {
	return func(s string) (any, error) { return parse(s) }
}

// heardMark stands in a hostSort for whether the host's agent was heard.
const heardMark = `{heard}`

var hostSorts = map[HostSort]hostSort{
	HostSortHostname: {hostnameExpr, func(h *Host, _ time.Time) string { return h.Hostname }, textKey},
	HostSortOS: {
		hostPlatformExpr + ` || ' ' || COALESCE(platform_version, '')`,
		func(h *Host, _ time.Time) string {
			platform := h.Platform
			if platform == "" {
				platform = h.OS
			}
			return platform + " " + h.PlatformVersion
		}, textKey,
	},
	HostSortFirstSeen: {`first_seen_at`, func(h *Host, _ time.Time) string { return timeKey(h.FirstSeenAt) }, anyKey(keyTime)},
	// Hosts seen after OnlineAfter tie: a heartbeat moves last_seen_at
	// every 20 seconds, and must neither reshuffle a walk nor make a
	// page differ behind an unchanged ETag. The ? are OnlineAfter.
	HostSortLastSeen: {
		`CASE WHEN last_seen_at > ? OR ` + heardMark + ` THEN ? ELSE last_seen_at END`,
		func(h *Host, onlineAfter time.Time) string {
			if h.LastSeenAt.After(onlineAfter) {
				return timeKey(onlineAfter)
			}
			return timeKey(h.LastSeenAt)
		}, anyKey(keyTime),
	},
	HostSortCPU:    {`COALESCE(num_cpu, 0)`, func(h *Host, _ time.Time) string { return intKey(int64(h.NumCPU)) }, anyKey(keyInt)},
	HostSortMemory: {`COALESCE(mem_total_bytes, 0)`, func(h *Host, _ time.Time) string { return intKey(h.MemTotalBytes) }, anyKey(keyInt)},
}

// Valid reports whether the list can be ordered by s.
func (s HostSort) Valid() bool {
	_, ok := hostSorts[s]
	return ok
}

// hostSearchCols are the columns Query matches.
var hostSearchCols = []string{"hostname", "primary_alias", "id", "agent_id", "primary_ip", "os", "platform"}

// ListPage returns one page of the live hosts in reach that match o. SQL filters, sorts
// and counts. The cursor has the sort value, hostname and id of the last row,
// so changes elsewhere in the list do not move a page. It also has the order,
// which must be the same again, and OnlineAfter, so that who is online does
// not change during a walk.
func (r *HostRepo) ListPage(ctx context.Context, reach HostReach, o HostListOpts) (*HostPage, error) {
	if len(o.ProjectIDs) == 0 {
		return &HostPage{Hosts: []*Host{}}, nil
	}
	if o.Sort == "" {
		o.Sort = HostSortHostname
	}
	by, ok := hostSorts[o.Sort]
	if !ok {
		return nil, fmt.Errorf("hosts: cannot sort by %q", o.Sort)
	}
	// PostgreSQL keeps microseconds; the cursor must hold the same value.
	o.OnlineAfter = o.OnlineAfter.UTC().Truncate(time.Microsecond)
	dir, after := "", ">"
	if o.Desc {
		dir, after = " DESC", "<"
	}
	from, err := o.resume(by)
	if err != nil {
		return nil, err
	}

	heard := r.of.heard(ctx)
	where, args := hostListWhere(reach, o, heard)
	out := &HostPage{}
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM hosts WHERE `+where, args...).Scan(&out.Total); err != nil { //nolint:gosec // G202: hostListWhere emits constant fragments with ? placeholders
		return nil, err
	}
	sortArgs := make([]any, strings.Count(by.expr, "?"))
	for i := range sortArgs {
		sortArgs[i] = o.OnlineAfter
	}
	q := `SELECT ` + hostAllCols + ` FROM (SELECT hosts.*, ` + strings.Replace(by.expr, heardMark, heard.sql("hosts"), 1) + ` AS sort_key FROM hosts WHERE ` + where + `) AS hosts` //nolint:gosec // G202: constant fragments, values bound via args
	if from != nil {
		// The leading comparison is implied by the rest; an index can seek to it.
		q += ` WHERE sort_key ` + after + `= ? AND (sort_key ` + after + ` ? OR (sort_key = ? AND (` +
			hostnameExpr + ` > ? OR (` + hostnameExpr + ` = ? AND id > ?))))`
	}
	q += ` ORDER BY sort_key` + dir + `, ` + hostnameExpr + `, id`
	out.Hosts, out.NextCursor, err = queryPage(ctx, r.db, q, append(append(sortArgs, args...), from...), o.Size(), heard.scan,
		func(h *Host) []string {
			return []string{o.order(), timeKey(o.OnlineAfter), by.key(h, o.OnlineAfter), h.Hostname, h.ID}
		})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListAddresses returns the hosts in reach matching o's filters, in no order and
// not paged, with only what tells where they are and whether they are
// online: ID, AgentID, ApprovalStatus, LastSeenAt, Unlinked and the addresses.
func (r *HostRepo) ListAddresses(ctx context.Context, reach HostReach, o HostListOpts) ([]*Host, error) {
	heard := r.of.heard(ctx)
	where, args := hostListWhere(reach, o, heard)
	cols := `id, COALESCE(agent_id, ''), approval_status, last_seen_at, ` + hostUnlinkedSQL("hosts") + `, COALESCE(egress_ip, ''), COALESCE(public_ip, ''), COALESCE(public_ipv4, ''), COALESCE(public_ipv6, '')`
	rows, err := r.db.QueryContext(ctx, `SELECT `+cols+` FROM hosts WHERE `+where, args...) //nolint:gosec // G202: hostListWhere emits constant fragments with ? placeholders
	if err != nil {
		return nil, fmt.Errorf("hosts: addresses: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []*Host{}
	for rows.Next() {
		h := &Host{}
		if err := rows.Scan(&h.ID, &h.AgentID, &h.ApprovalStatus, &h.LastSeenAt, &h.Unlinked, &h.EgressIP, &h.PublicIP, &h.PublicIPv4, &h.PublicIPv6); err != nil {
			return nil, fmt.Errorf("hosts: addresses: %w", err)
		}
		heard.seen(h.AgentID, &h.LastSeenAt, &h.Unlinked)
		out = append(out, h)
	}
	return out, rows.Err()
}

// order names the list's order in a cursor.
func (o *HostListOpts) order() string {
	if o.Desc {
		return "-" + string(o.Sort)
	}
	return string(o.Sort)
}

// resume restores the OnlineAfter o.Cursor carries and returns the args
// of the condition that a row comes after it: none for the first page.
func (o *HostListOpts) resume(by hostSort) ([]any, error) {
	if o.Cursor == "" {
		return nil, nil
	}
	key, err := decodeCursor(o.Cursor, 5)
	if err != nil {
		return nil, err
	}
	if key[0] != o.order() {
		return nil, fmt.Errorf("%w: it is of a list ordered by %q", ErrInvalidCursor, key[0])
	}
	if o.OnlineAfter, err = keyTime(key[1]); err != nil {
		return nil, err
	}
	v, err := by.parse(key[2])
	if err != nil {
		return nil, err
	}
	return []any{v, v, v, key[3], key[3], key[4]}, nil
}

// hostQuerySQL finds o.Query in the hosts.
func hostQuerySQL(o HostListOpts) (string, []any) {
	var args []any
	pat := "%" + escapeLike(strings.ToLower(o.Query)) + "%"
	ors := make([]string, len(hostSearchCols))
	for i, col := range hostSearchCols {
		ors[i] = `LOWER(COALESCE(` + col + `, '')) LIKE ? ESCAPE '!'`
		args = append(args, pat)
	}
	if len(o.HardwareIn) > 0 {
		in, projects := inList(o.HardwareIn)
		ors = append(ors, `(project_id IN (`+in+`) AND (LOWER(hardware_uuid) LIKE ? ESCAPE '!' OR LOWER(hardware_serial) LIKE ? ESCAPE '!'))`)
		args = append(append(args, projects...), pat, pat)
	}
	return ` AND (` + strings.Join(ors, ` OR `) + `)`, args
}

// hostListWhere is the WHERE clause (without the keyword) of o's
// filters and its args, for the hosts in reach.
func hostListWhere(reach HostReach, o HostListOpts, heard heardAgents) (string, []any) {
	var b strings.Builder
	in, args := inList(o.ProjectIDs)
	reached, reachArgs := reach.ofHosts()
	b.WriteString(`archived_at IS NULL AND project_id IN (` + in + `)` + reached)
	args = append(args, reachArgs...)
	switch {
	case len(o.IDs) > 0:
		in, ids := inList(o.IDs)
		b.WriteString(` AND id IN (` + in + `)`)
		args = append(args, ids...)
	case o.IDs != nil:
		b.WriteString(` AND 1 = 0`)
	}
	if o.Query != "" {
		where, queryArgs := hostQuerySQL(o)
		b.WriteString(where)
		args = append(args, queryArgs...)
	}
	if o.SharedMachine {
		in, projects := inList(o.ProjectIDs)
		b.WriteString(` AND approval_status <> 'pending' AND (project_id, hardware_key) IN (SELECT project_id, hardware_key FROM hosts WHERE project_id IN (` + in + `)` + reached + sharedMachines(heard) + `)`)
		args = append(append(append(args, projects...), reachArgs...), o.OnlineAfter)
	}
	if len(o.States) > 0 {
		in, states := inList(o.States)
		b.WriteString(` AND ` + hostStateExpr(heard) + ` IN (` + in + `)`)
		args = append(append(args, o.OnlineAfter), states...)
	}
	for _, f := range []struct {
		expr   string
		values []string
	}{
		{hostPlatformExpr, o.Platforms},
		{`machine_type`, o.MachineTypes},
	} {
		if len(f.values) == 0 {
			continue
		}
		in, values := inList(f.values)
		b.WriteString(` AND ` + f.expr + ` IN (` + in + `)`)
		args = append(args, values...)
	}
	if o.NeedsUpgrade {
		b.WriteString(` AND agent_id <> '' AND (EXISTS (SELECT 1 FROM plugin_install_blocks b WHERE b.agent_id = hosts.agent_id AND b.reason LIKE ?)`)
		args = append(args, plugincompat.NeedsUpgradePrefix+"%")
		if len(o.OldBuilds) > 0 {
			in, builds := inList(o.OldBuilds)
			b.WriteString(` OR build_version IN (` + in + `)`)
			args = append(args, builds...)
		}
		b.WriteString(`)`)
		if o.AgentPlatforms != nil {
			in, platforms := inList(o.AgentPlatforms)
			b.WriteString(` AND (COALESCE(os, '') = '' OR COALESCE(arch, '') = '' OR os || '/' || arch IN (` + in + `))`)
			args = append(args, platforms...)
		}
	}
	tagWhere, tagArgs := tagFilterSQL(o.Tags)
	b.WriteString(tagWhere)
	return b.String(), append(args, tagArgs...)
}

// sharedMachines ends a query of the machines that have several live hosts. What
// hosts report that are online together is a copy or no real value. Its ? is the
// start of the online window.
func sharedMachines(heard heardAgents) string {
	return ` AND archived_at IS NULL AND approval_status <> 'pending' AND hardware_key IS NOT NULL
	GROUP BY project_id, hardware_key HAVING COUNT(*) > 1 AND SUM(CASE WHEN ` + heard.onlineSQL("hosts") + ` THEN 1 ELSE 0 END) <= 1`
}

// hostStateExpr is a host's HostState; its ? is OnlineAfter.
func hostStateExpr(heard heardAgents) string {
	return `CASE WHEN approval_status = 'pending' THEN 'pending'
	WHEN approval_status = 'rejected' THEN 'rejected' WHEN ` + heard.onlineSQL("hosts") + ` THEN 'online' ELSE 'offline' END`
}

// MaxHostFacetValues caps each list of values in a HostFacets, the
// most common first.
const MaxHostFacetValues = 200

// HostFacet is one value a host list can be filtered by, and how many
// hosts have it.
type HostFacet struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// HostFacets are the values in use of the host list's filters. Hosts
// waiting for approval count in Status only.
type HostFacets struct {
	Status      []HostFacet `json:"status"`
	OS          []HostFacet `json:"os"`
	MachineType []HostFacet `json:"machine_type"`
	Tag         []HostFacet `json:"tag"`
	// Machines is how many machines the hosts run on, as far as they are known
	// by their hardware; a container counts for none. SharedMachine is how many
	// hosts are on a machine that has several.
	Machines      int `json:"machines"`
	SharedMachine int `json:"shared_machine"`
	// LastAddress is the address of the server that the host which connected
	// last had used, while none is online.
	LastAddress string `json:"last_address,omitempty" example:"platypus.example.com:443"`
	// Windows is how many hosts run Windows, while none is online: they need
	// another install command. OS has names like "Microsoft Windows 11 Pro".
	Windows int `json:"windows,omitempty"`
}

// Facets counts the project's live hosts in reach by each filter of ListPage.
func (r *HostRepo) Facets(ctx context.Context, reach HostReach, projectID string, onlineAfter time.Time) (*HostFacets, error) {
	reached, reachArgs := reach.ofHosts()
	of := append([]any{projectID}, reachArgs...)
	live := ` FROM hosts WHERE archived_at IS NULL AND project_id = ?` + reached
	decided := live + ` AND approval_status <> 'pending'`
	heard := r.of.heard(ctx)
	out := &HostFacets{}
	for _, f := range []struct {
		into  *[]HostFacet
		query string
		args  []any
	}{
		{&out.Status, `SELECT ` + hostStateExpr(heard) + ` AS v, COUNT(*) AS n` + live, append([]any{onlineAfter.UTC()}, of...)},
		{&out.OS, `SELECT ` + hostPlatformExpr + ` AS v, COUNT(*) AS n` + decided, of},
		{&out.MachineType, `SELECT COALESCE(machine_type, '') AS v, COUNT(*) AS n` + decided, of},
		{&out.Tag, `SELECT CASE WHEN t.value = '' THEN t.key ELSE t.key || '=' || t.value END AS v, COUNT(*) AS n
			FROM host_tags t WHERE t.host_id IN (SELECT id` + decided + `)`, of},
	} {
		var err error
		if *f.into, err = r.facet(ctx, f.query, f.args...); err != nil {
			return nil, err
		}
	}
	var shared, sharing int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(n), 0) FROM (SELECT COUNT(*) AS n FROM hosts WHERE project_id = ?`+reached+sharedMachines(heard)+`) AS m`, //nolint:gosec // G202: constant fragments, values bound via args
		append(slices.Clone(of), onlineAfter.UTC())...).Scan(&shared, &sharing); err != nil {
		return nil, fmt.Errorf("hosts: machines: %w", err)
	}
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*)`+decided+` AND COALESCE(machine_type, '') <> 'container'`, of...).Scan(&out.Machines); err != nil {
		return nil, fmt.Errorf("hosts: machines: %w", err)
	}
	out.Machines += shared - sharing
	out.SharedMachine = sharing
	if slices.ContainsFunc(out.Status, func(f HostFacet) bool { return f.Value == string(HostStateOnline) }) {
		return out, nil
	}
	err := r.db.QueryRowContext(ctx, `SELECT ingress_addr FROM sessions WHERE ingress_addr <> '' AND host_id IN (SELECT id`+decided+`)
		ORDER BY connected_at DESC LIMIT 1`, of...).Scan(&out.LastAddress) //nolint:gosec // G202: constant fragments, values bound via args
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("hosts: last address: %w", err)
	}
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*)`+decided+` AND os = 'windows'`, of...).Scan(&out.Windows); err != nil {
		return nil, fmt.Errorf("hosts: windows: %w", err)
	}
	return out, nil
}

// Builds are the agent builds the projects' live hosts in reach run.
func (r *HostRepo) Builds(ctx context.Context, reach HostReach, projectIDs []string) ([]string, error) {
	in, args := inList(projectIDs)
	reached, reachArgs := reach.ofHosts()
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT build_version FROM hosts WHERE archived_at IS NULL AND build_version <> '' AND project_id IN (`+in+`)`+reached, append(args, reachArgs...)...) //nolint:gosec // G202: placeholders
	if err != nil {
		return nil, fmt.Errorf("hosts: builds: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("hosts: builds: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// facet runs q, which selects a value v and COUNT(*) n, for each v but "".
func (r *HostRepo) facet(ctx context.Context, q string, args ...any) ([]HostFacet, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT v, n FROM (`+q+` GROUP BY 1) AS f WHERE v <> '' ORDER BY n DESC, v LIMIT ?`, //nolint:gosec // G202: q is one of the constants in Summary
		append(args, MaxHostFacetValues)...)
	if err != nil {
		return nil, fmt.Errorf("hosts: facets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []HostFacet{}
	for rows.Next() {
		var f HostFacet
		if err := rows.Scan(&f.Value, &f.Count); err != nil {
			return nil, fmt.Errorf("hosts: facets: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

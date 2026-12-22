package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// InspectedHost is a host with the stored data that inspections judge.
type InspectedHost struct {
	ID       string
	Hostname string
	OS       string
	// Kinds are the inventory kinds that were ever attempted.
	Kinds map[string]*InspectedKind
	// Findings by inventory kind.
	Findings map[string][]InspectionFinding
	// Items by inventory kind, those of the type asked for.
	Items map[string][]json.RawMessage
	// Usage is the newest record since the time asked for, nil without one.
	Usage *HostUsage
}

// InspectedKind is the state of one kind of data of a host.
type InspectedKind struct {
	// CollectedAtUnix is 0 before the first collection.
	CollectedAtUnix int64
	// LastError of the last attempt, "" when it succeeded.
	LastError string
	// Incomplete: the collection left something out; Reason is the first
	// thing it named.
	Incomplete bool
	Reason     string
}

// InspectionNeeds says what InspectedHosts reads.
type InspectionNeeds struct {
	Kinds []string
	// Items is the type of host_audit_items to read, by inventory kind.
	Items map[string]string
	// UsageSince is zero when usage is not needed.
	UsageSince time.Time
}

// InspectedHosts returns up to limit hosts of the project in scope with
// what is needed, in the order of their ids after the one given.
func (r *InspectionsRepo) InspectedHosts(ctx context.Context, projectID string, scope AlertScope, need InspectionNeeds, after string, limit int) ([]*InspectedHost, error) {
	q, args := scope.sql()
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT id, `+hostNameExpr+`, os`+inAlertScope+q+` AND id > ? ORDER BY id LIMIT ?`,
		append(append([]any{projectID}, args...), after, limit)...)
	if err != nil {
		return nil, fmt.Errorf("inspections: hosts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var hosts []*InspectedHost
	for rows.Next() {
		h := &InspectedHost{Kinds: map[string]*InspectedKind{}, Findings: map[string][]InspectionFinding{}, Items: map[string][]json.RawMessage{}}
		if err := rows.Scan(&h.ID, &h.Hostname, &h.OS); err != nil {
			return nil, err
		}
		hosts = append(hosts, h)
	}
	if err := rows.Err(); err != nil || len(hosts) == 0 {
		return nil, err
	}
	return hosts, r.fill(ctx, hosts, need)
}

func (r *InspectionsRepo) fill(ctx context.Context, hosts []*InspectedHost, need InspectionNeeds) error {
	ids, byID := make([]string, len(hosts)), make(map[string]*InspectedHost, len(hosts))
	for i, h := range hosts {
		ids[i], byID[h.ID] = h.ID, h
	}
	if len(need.Kinds) > 0 {
		if err := r.fillStatus(ctx, ids, byID); err != nil {
			return fmt.Errorf("inspections: status: %w", err)
		}
	}
	for _, kind := range need.Kinds {
		if err := r.fillCoverage(ctx, kind, ids, byID); err != nil {
			return fmt.Errorf("inspections: %s: %w", kind, err)
		}
		if err := r.fillFindings(ctx, kind, ids, byID); err != nil {
			return fmt.Errorf("inspections: findings of %s: %w", kind, err)
		}
	}
	for kind, itemType := range need.Items {
		if err := r.fillItems(ctx, kind, itemType, ids, byID); err != nil {
			return fmt.Errorf("inspections: items of %s: %w", kind, err)
		}
	}
	if need.UsageSince.IsZero() {
		return nil
	}
	usage, err := (&HostUsageRepo{db: r.db}).Latest(ctx, ids, need.UsageSince)
	for id, u := range usage {
		byID[id].Usage = &u
	}
	return err
}

// eachRow runs a query whose only arguments are args and ids, for an IN
// list at %s, and scans each row.
func (r *InspectionsRepo) eachRow(ctx context.Context, query string, args []any, ids []string, scan func(rowScanner) error) error {
	in, idArgs := inList(ids)
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(query, in), append(args, idArgs...)...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (r *InspectionsRepo) fillStatus(ctx context.Context, ids []string, byID map[string]*InspectedHost) error {
	return r.eachRow(ctx, `SELECT host_id, kind, last_error FROM host_inventory_status WHERE host_id IN (%s)`, nil, ids, func(row rowScanner) error {
		var id, kind string
		k := &InspectedKind{}
		err := row.Scan(&id, &kind, &k.LastError)
		if err == nil {
			byID[id].Kinds[kind] = k
		}
		return err
	})
}

// inspectedStore is where the snapshots of kind are.
func inspectedStore(kind string) snapshotStore {
	if kind == InventoryKindSSHAudit {
		return snapshotStore{table: sshAuditTable}
	}
	return findingStores[kind]
}

// fillCoverage reads from the snapshots of kind when they were collected and
// whether they are complete.
func (r *InspectionsRepo) fillCoverage(ctx context.Context, kind string, ids []string, byID map[string]*InspectedHost) error {
	store := inspectedStore(kind)
	where, args := equal(`1 = 1`, nil, "kind", store.kind)
	return r.eachRow(ctx, `SELECT host_id, collected_at_unix, payload, payload_encoding FROM `+store.table+` WHERE `+where+` AND host_id IN (%s)`, args, ids, func(row rowScanner) error {
		var id, payload, encoding string
		var at int64
		if err := row.Scan(&id, &at, &payload, &encoding); err != nil {
			return err
		}
		var head struct {
			Incomplete bool     `json:"incomplete"`
			Reasons    []string `json:"incomplete_reasons"`
		}
		if err := json.Unmarshal(decodeSnapshotPayload(payload, encoding), &head); err != nil {
			return fmt.Errorf("host %s: %w", id, err)
		}
		k := byID[id].Kinds[kind]
		if k == nil {
			k = &InspectedKind{}
			byID[id].Kinds[kind] = k
		}
		k.CollectedAtUnix, k.Incomplete = at, head.Incomplete
		if len(head.Reasons) > 0 {
			k.Reason = head.Reasons[0]
		}
		return nil
	})
}

// fillFindings reads the findings of kind, the worst first.
func (r *InspectionsRepo) fillFindings(ctx context.Context, kind string, ids []string, byID map[string]*InspectedHost) error {
	from, args := `host_inventory_findings WHERE kind = ? AND`, []any{kind}
	if kind == InventoryKindSSHAudit {
		from, args = `host_ssh_findings WHERE`, nil
	}
	return r.eachRow(ctx, `SELECT host_id, check_id, severity, title FROM `+from+` host_id IN (%s) ORDER BY severity_rank, id`, args, ids, func(row rowScanner) error {
		var id string
		var f InspectionFinding
		err := row.Scan(&id, &f.ID, &f.Severity, &f.Title)
		if err == nil {
			byID[id].Findings[kind] = append(byID[id].Findings[kind], f)
		}
		return err
	})
}

func (r *InspectionsRepo) fillItems(ctx context.Context, kind, itemType string, ids []string, byID map[string]*InspectedHost) error {
	return r.eachRow(ctx, `SELECT host_id, details FROM host_audit_items WHERE kind = ? AND type = ? AND host_id IN (%s) ORDER BY host_id, seq`,
		[]any{kind, itemType}, ids, func(row rowScanner) error {
			var id, details string
			err := row.Scan(&id, &details)
			if err == nil {
				byID[id].Items[kind] = append(byID[id].Items[kind], json.RawMessage(details))
			}
			return err
		})
}

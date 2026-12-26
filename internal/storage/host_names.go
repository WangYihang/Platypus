package storage

import (
	"context"
	"fmt"
)

// Names are what the given hosts are called, by id: the alias, else the
// hostname. Hosts with neither, and unknown ids, are left out; archived
// hosts are not.
func (r *HostRepo) Names(ctx context.Context, ids []string) (map[string]string, error) {
	return queryNames(ctx, r.db, `SELECT id, `+hostNameExpr+` FROM hosts WHERE id IN `, ids)
}

// NamesByAgent is Names by AgentKey, for the hosts these agents run on.
func (r *HostRepo) NamesByAgent(ctx context.Context, agentIDs []string) (map[string]string, error) {
	return queryNames(ctx, r.db, `SELECT project_id || ' ' || agent_id, `+hostNameExpr+` FROM hosts WHERE agent_id IN `, agentIDs)
}

// AgentKey is an agent within a project: a host is named to those who
// see its own project only.
func AgentKey(projectID, agentID string) string { return projectID + " " + agentID }

// queryNames runs a query of (key, name) that ends in "id IN ".
func queryNames(ctx context.Context, db *Pool, q string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	in, args := inList(ids)
	rows, err := db.QueryContext(ctx, q+`(`+in+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("names: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key, name string
		if err := rows.Scan(&key, &name); err != nil {
			return nil, fmt.Errorf("names: %w", err)
		}
		if name != "" {
			out[key] = name
		}
	}
	return out, rows.Err()
}

package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Access to chosen hosts of a project, by tag (docs/design/access-by-tag.md).

// HostLimit are the tags, "key" or "key=value", that a host must all have for
// a member to see it. Nil is no limit.
type HostLimit []string

// brokenLimit is one that no host meets: no tag has an empty key.
var brokenLimit = HostLimit{""}

func (l HostLimit) column() string {
	if len(l) == 0 {
		return ""
	}
	b, _ := json.Marshal([]string(l)) // strings always marshal
	return string(b)
}

// hostLimit reads column. What it cannot read limits to nothing.
func hostLimit(column string) HostLimit {
	if column == "" {
		return nil
	}
	var l HostLimit
	if err := json.Unmarshal([]byte(column), &l); err != nil || len(l) == 0 {
		return brokenLimit
	}
	return l
}

func (l HostLimit) filters() []TagFilter {
	out := make([]TagFilter, 0, len(l))
	for _, t := range l {
		out = append(out, ParseTagFilter(t))
	}
	return out
}

// Within says that whoever has l sees no host that somebody with outer does
// not see.
func (l HostLimit) Within(outer HostLimit) bool {
	own := l.filters()
	for _, want := range outer.filters() {
		if !slices.ContainsFunc(own, func(f TagFilter) bool {
			return f.Key == want.Key && (want.Value == "" || f.Value == want.Value)
		}) {
			return false
		}
	}
	return true
}

// HiddenLimit stands for a limit in an answer to somebody who may not know its
// tags.
func HiddenLimit() HostLimit { return brokenLimit }

// Tags are those of l to show; ok is false if they are not to be shown.
func (l HostLimit) Tags() (tags []string, ok bool) {
	if slices.Contains(l, "") {
		return nil, false
	}
	return l, true
}

// HostReach is which hosts somebody may know of. A method that returns or
// counts hosts, or rows about hosts, takes one. Its zero value reaches
// nothing, so what forgets to ask for one shows nothing.
//
// Only internal/authz makes one for a caller. The server's own work says
// AllHosts.
type HostReach struct {
	known  bool
	limits map[string]HostLimit // by project, only for those with a limit
}

// AllHosts reaches every host.
func AllHosts() HostReach { return HostReach{known: true} }

// LimitedHosts reaches every host but those in the projects of limits that do
// not have the tags.
func LimitedHosts(limits map[string]HostLimit) HostReach {
	r := HostReach{known: true}
	for id, l := range limits {
		if len(l) > 0 {
			if r.limits == nil {
				r.limits = map[string]HostLimit{}
			}
			r.limits[id] = l
		}
	}
	return r
}

// Limited says that r may leave out hosts.
func (r HostReach) Limited() bool { return !r.known || len(r.limits) > 0 }

// LimitIn is the limit in one project, nil for none.
func (r HostReach) LimitIn(projectID string) HostLimit {
	if !r.known {
		return brokenLimit
	}
	return r.limits[projectID]
}

// Key names r for a cache or an ETag; "" without a limit.
func (r HostReach) Key() string {
	if !r.Limited() {
		return ""
	}
	if !r.known {
		return "none"
	}
	b, _ := json.Marshal(r.limits) // map keys are sorted
	return string(b)
}

// where is the condition, "" or starting with " AND", that keeps the rows about
// a host that r reaches. project and host are the SQL for the ids in a row. A
// row of a project with a limit that names no host, or one that is gone, is
// left out. Both name their table: a bare host_id would be that of the tag.
func (r HostReach) where(project, host string) (string, []any) {
	if !strings.Contains(project, ".") || !strings.Contains(host, ".") {
		panic("storage: name the table of " + project + " and " + host)
	}
	if !r.known {
		return " AND 1 = 0", nil
	}
	var (
		b    strings.Builder
		args []any
	)
	for _, id := range slices.Sorted(maps.Keys(r.limits)) {
		tags, tagArgs := tagsOfHostSQL(host, r.limits[id].filters())
		b.WriteString(" AND (" + project + " <> ? OR (1 = 1" + tags + "))")
		args = append(append(args, id), tagArgs...)
	}
	return b.String(), args
}

// ofHosts is where for rows of the table hosts.
func (r HostReach) ofHosts() (string, []any) { return r.where("hosts.project_id", "hosts.id") }

// ofRows is where for the rows of a table that has the columns project_id and
// host_id.
func (r HostReach) ofRows(table string) (string, []any) {
	return r.where(table+".project_id", table+".host_id")
}

// among is ofRows added to a list of conditions.
func (r HostReach) among(table string, conds []string, args []any) ([]string, []any) {
	reached, reachArgs := r.ofRows(table)
	if reached == "" {
		return conds, args
	}
	return append(conds, "1 = 1"+reached), append(args, reachArgs...)
}

// Reached are those of hostIDs that r reaches.
func (r *HostRepo) Reached(ctx context.Context, reach HostReach, hostIDs ...string) (map[string]bool, error) {
	return reached(ctx, r.db, reach, hostIDs)
}

// Reached is HostRepo.Reached.
func (w *WriteReader) Reached(ctx context.Context, reach HostReach, hostIDs ...string) (map[string]bool, error) {
	return reached(ctx, w.db, reach, hostIDs)
}

func reached(ctx context.Context, db queryer, reach HostReach, hostIDs []string) (map[string]bool, error) {
	out := make(map[string]bool, len(hostIDs))
	if len(hostIDs) == 0 {
		return out, nil
	}
	if !reach.Limited() {
		for _, id := range hostIDs {
			out[id] = true
		}
		return out, nil
	}
	in, args := inList(hostIDs)
	where, reachArgs := reach.where("hosts.project_id", "hosts.id")
	rows, err := db.QueryContext(ctx, `SELECT hosts.id FROM hosts WHERE hosts.id IN (`+in+`)`+where, append(args, reachArgs...)...) //nolint:gosec // G202: constant fragments, values bound via args
	if err != nil {
		return nil, fmt.Errorf("hosts reached: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// ProtectedTagKeys are the keys that the limits of the project's members name.
func (r *ProjectRepo) ProtectedTagKeys(ctx context.Context, projectID string) ([]string, error) {
	return protectedTagKeys(ctx, r.db, projectID)
}

// ProtectedTagKeys is ProjectRepo.ProtectedTagKeys.
func (w *WriteReader) ProtectedTagKeys(ctx context.Context, projectID string) ([]string, error) {
	return protectedTagKeys(ctx, w.db, projectID)
}

func protectedTagKeys(ctx context.Context, db queryer, projectID string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT host_tags FROM project_members WHERE project_id = ? AND host_tags <> ''`, projectID)
	if err != nil {
		return nil, fmt.Errorf("protected tags: %w", err)
	}
	defer func() { _ = rows.Close() }()
	keys := []string{}
	for rows.Next() {
		var column string
		if err := rows.Scan(&column); err != nil {
			return nil, err
		}
		for _, f := range hostLimit(column).filters() {
			if f.Key != "" && !slices.Contains(keys, f.Key) {
				keys = append(keys, f.Key)
			}
		}
	}
	slices.Sort(keys)
	return keys, rows.Err()
}

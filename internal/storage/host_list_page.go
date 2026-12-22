package storage

import (
	"context"
	"strings"
	"time"
)

// HostListOpts narrows and pages the live (unarchived) host list.
type HostListOpts struct {
	// ProjectIDs are the projects whose hosts are listed; none lists
	// nothing.
	ProjectIDs []string
	// Tags keeps the hosts carrying every tag (see TagFilter).
	Tags []TagFilter
	// Query keeps the hosts with this case-insensitive substring in
	// their hostname, alias, id, agent id, primary IP, OS or platform.
	Query string
	// Online, when set, keeps the approved hosts seen after OnlineAfter
	// (true) or every other host (false).
	Online      *bool
	OnlineAfter time.Time
	PageOpts
}

// HostPage is one page of hosts in hostname order (then id), the
// cursor of the next page ("" on the last) and the number of hosts
// matching the filter over all pages.
type HostPage struct {
	Hosts      []*Host
	NextCursor string
	Total      int
}

// hostSearchCols are the columns Query matches.
var hostSearchCols = []string{"hostname", "primary_alias", "id", "agent_id", "primary_ip", "os", "platform"}

// ListPage returns one page of the live hosts matching o, ordered by
// hostname then id, so a page boundary stays put when hosts are added
// or removed elsewhere in the list (#518). The filters run in SQL, so
// only the page's rows are read; Total is one COUNT over the same
// filter.
func (r *HostRepo) ListPage(ctx context.Context, o HostListOpts) (*HostPage, error) {
	if len(o.ProjectIDs) == 0 {
		return &HostPage{Hosts: []*Host{}}, nil
	}
	var key []string
	if o.Cursor != "" {
		var err error
		if key, err = decodeCursor(o.Cursor, 2); err != nil {
			return nil, err
		}
	}
	where, args := hostListWhere(o)
	out := &HostPage{}
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM hosts WHERE `+where, args...).Scan(&out.Total); err != nil { //nolint:gosec // G202: hostListWhere emits constant fragments with ? placeholders
		return nil, err
	}
	if key != nil {
		where += ` AND COALESCE(hostname, '') >= ? AND (COALESCE(hostname, '') > ? OR (COALESCE(hostname, '') = ? AND id > ?))`
		args = append(args, key[0], key[0], key[0], key[1])
	}
	q := `SELECT ` + hostAllCols + ` FROM hosts WHERE ` + where + ` ORDER BY COALESCE(hostname, ''), id` //nolint:gosec // G202: constant fragments, values bound via args
	var err error
	out.Hosts, out.NextCursor, err = queryPage(ctx, r.db, q, args, o.Size(), scanHostRow,
		func(h *Host) []string { return []string{h.Hostname, h.ID} })
	if err != nil {
		return nil, err
	}
	return out, nil
}

// hostListWhere is the WHERE clause (without the keyword) of o's
// filters and its args.
func hostListWhere(o HostListOpts) (string, []any) {
	var b strings.Builder
	args := make([]any, 0, len(o.ProjectIDs)+len(hostSearchCols)+2*len(o.Tags)+1)
	in, pargs := inList(o.ProjectIDs)
	b.WriteString(`archived_at IS NULL AND project_id IN (` + in + `)`)
	args = append(args, pargs...)
	if o.Query != "" {
		pat := "%" + escapeLike(strings.ToLower(o.Query)) + "%"
		ors := make([]string, len(hostSearchCols))
		for i, col := range hostSearchCols {
			ors[i] = `LOWER(COALESCE(` + col + `, '')) LIKE ? ESCAPE '!'`
			args = append(args, pat)
		}
		b.WriteString(` AND (` + strings.Join(ors, ` OR `) + `)`)
	}
	if o.Online != nil {
		if *o.Online {
			b.WriteString(` AND approval_status = ? AND last_seen_at > ?`)
		} else {
			b.WriteString(` AND (approval_status <> ? OR last_seen_at <= ?)`)
		}
		args = append(args, string(HostApprovalApproved), o.OnlineAfter.UTC())
	}
	tagWhere, tagArgs := tagFilterSQL(o.Tags)
	b.WriteString(tagWhere)
	return b.String(), append(args, tagArgs...)
}

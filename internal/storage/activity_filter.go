package storage

import (
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// activityWhere turns a filter (minus Limit and Cursor) into WHERE
// predicates and their arguments. List and Count share it so the
// header total always matches the listing.
func activityWhere(reach HostReach, f ActivityFilter, dialect string) ([]string, []any) {
	w := &whereBuilder{dialect: dialect}
	w.reach(reach, f.Viewer)
	w.project(f.ProjectID, f.IncludeGlobal, f.GlobalActor)
	if f.ID != 0 {
		w.add(`id = ?`, f.ID)
	}
	w.in("category", f.Categories)
	w.in("action", f.Actions)
	if len(f.NotActions) > 0 {
		list, args := inList(f.NotActions)
		w.add(`action NOT IN (`+list+`)`, args...)
	}
	if f.Unrepeated {
		w.add(`coalesce_key IS NULL`)
	}
	w.in("actor_type", f.ActorTypes)
	if f.ActorUserID != "" {
		w.in("actor_user", []string{f.ActorUser, f.ActorUserID})
	} else {
		w.eq("actor_user", f.ActorUser)
	}
	w.eq("outcome", f.Outcome)
	w.eq("session_id", f.SessionID)
	w.eq("actor_token_id", f.ActorTokenID)
	w.eq("target_type", f.TargetType)
	w.eq("target_id", f.TargetID)
	w.search(f.Search, f.FullCommands)
	if !f.From.IsZero() {
		w.add(`at >= ?`, f.From.UTC())
	}
	if !f.To.IsZero() {
		w.add(`at <= ?`, f.To.UTC())
	}
	return w.where, w.args
}

// planEach has PostgreSQL plan a statement for its arguments each time, for a
// search of words or parts of them. A prepared statement soon gets one plan for
// all, which is slow for the rare ones. The words stay arguments: traces and
// logs have the text of a statement.
func planEach(args []any) []any { return append([]any{pgx.QueryExecModeExec}, args...) }

func activityArgs(f ActivityFilter, dialect string, args []any) []any {
	if dialect != dialectPostgres || f.Search == "" {
		return args
	}
	return planEach(args)
}

type whereBuilder struct {
	dialect string
	where   []string
	args    []any
}

func (w *whereBuilder) add(clause string, args ...any) {
	w.where = append(w.where, clause)
	w.args = append(w.args, args...)
}

// eq adds `col = ?` when v is set. col is always a literal from this
// file, never caller input.
func (w *whereBuilder) eq(col, v string) {
	if v != "" {
		w.add(col+` = ?`, v)
	}
}

func (w *whereBuilder) in(col string, vs []string) {
	if len(vs) == 0 {
		return
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(vs)), ",")
	args := make([]any, 0, len(vs))
	for _, v := range vs {
		args = append(args, v)
	}
	w.add(col+` IN (`+placeholders+`)`, args...)
}

// reach keeps the rows about a host in reach, what viewer did, and those without
// a project.
func (w *whereBuilder) reach(reach HostReach, viewer string) {
	const host = `CASE activities.target_type WHEN 'host' THEN activities.target_id
		WHEN 'agent' THEN (SELECT h.id FROM hosts h WHERE h.agent_id = activities.target_id) END`
	if reached, args := reach.where("activities.project_id", host); reached != "" {
		w.add(`(project_id IS NULL OR (actor_type <> 'agent' AND actor_user = ?) OR (1 = 1`+reached+`))`, append([]any{viewer}, args...)...)
	}
}

// project has three states: nil (no project filter), "" (only global
// rows), or an id (that project, optionally plus global rows, all of
// them or those of globalActor).
func (w *whereBuilder) project(pid *string, includeGlobal bool, globalActor string) {
	switch {
	case pid == nil:
	case *pid == "":
		w.add(`project_id IS NULL`)
	case includeGlobal && globalActor != "":
		w.add(`(project_id = ? OR (project_id IS NULL AND actor_user = ?))`, *pid, globalActor)
	case includeGlobal:
		w.add(`(project_id = ? OR project_id IS NULL)`, *pid)
	default:
		w.add(`project_id = ?`, *pid)
	}
}

// search keeps rows whose action, target_label or meta match. SQLite has the
// FTS5 index activities_fts, PostgreSQL the column search_vec with a GIN index
// and the same semantics (tsMatchQuery). A query without a word matches
// nothing. With commands it looks in complete commands, too: rows that have one
// are in a second index, with all their text.
func (w *whereBuilder) search(s string, commands bool) {
	if strings.TrimSpace(s) == "" {
		return
	}
	if w.dialect == dialectPostgres {
		if q := tsMatchQuery(s); q != "" {
			const match = ` @@ to_tsquery('simple', lower(unaccent(?)))`
			if commands {
				// Not search_full in the OR itself: for a rare word the planner
				// then reads all rows by time and uses neither index.
				w.add(`(search_vec`+match+` OR id = ANY(ARRAY(SELECT id FROM activities WHERE search_full`+match+`)))`, q, q)
				return
			}
			w.add(`search_vec`+match, q)
			return
		}
	} else if q := ftsMatchQuery(s); q != "" {
		if commands {
			w.add(`id IN (SELECT rowid FROM activities_fts WHERE activities_fts MATCH ?
				UNION SELECT rowid FROM activities_fts_full WHERE activities_fts_full MATCH ?)`, q, q)
			return
		}
		w.add(`id IN (SELECT rowid FROM activities_fts WHERE activities_fts MATCH ?)`, q)
		return
	}
	w.add(`1 = 0`)
}

// tsMatchQuery is ftsMatchQuery for PostgreSQL. A term is split into runs of
// letters and digits as activities_search_vector splits documents. They must
// follow each other (<->), the last as a prefix (:*); all terms must match.
// SQL lowers case and accents, as in the index.
func tsMatchQuery(s string) string {
	var parts []string
	for term := range strings.FieldsSeq(s) {
		toks := strings.FieldsFunc(term, func(r rune) bool { return !isSearchable(r) })
		if len(toks) == 0 {
			continue
		}
		for i, t := range toks {
			toks[i] = "'" + t + "'"
		}
		parts = append(parts, strings.Join(toks, " <-> ")+":*")
	}
	return strings.Join(parts, " & ")
}

// ftsMatchQuery makes every word of the text a quoted prefix phrase; all must
// match. The quotes keep operators in the input from being parsed: "/etc/pass"
// is the phrase "etc pass*". Words without a letter or digit are dropped, as
// the index has none.
func ftsMatchQuery(s string) string {
	var parts []string
	for term := range strings.FieldsSeq(s) {
		if strings.IndexFunc(term, isSearchable) < 0 {
			continue
		}
		parts = append(parts, `"`+strings.ReplaceAll(term, `"`, `""`)+`"*`)
	}
	return strings.Join(parts, " ")
}

func isSearchable(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

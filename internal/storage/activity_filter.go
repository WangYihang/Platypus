package storage

import (
	"strings"
	"unicode"
)

// activityWhere turns a filter (minus Limit and Cursor) into WHERE
// predicates and their arguments. List and Count share it so the
// header total always matches the listing.
func activityWhere(f ActivityFilter, dialect string) ([]string, []any) {
	w := &whereBuilder{dialect: dialect}
	w.project(f.ProjectID, f.IncludeGlobal, f.GlobalActor)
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
	w.search(f.Search)
	if !f.From.IsZero() {
		w.add(`at >= ?`, f.From.UTC())
	}
	if !f.To.IsZero() {
		w.add(`at <= ?`, f.To.UTC())
	}
	return w.where, w.args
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

// search narrows to rows whose action, target_label or meta match the
// free-text query. On SQLite that is the activities_fts FTS5 index: the
// subquery yields only the matching rowids, so the cost follows the
// matches rather than the table size. On PostgreSQL it is the GIN-indexed
// activities.search_vec tsvector, queried with the same semantics (see
// tsMatchQuery). A query with no searchable term matches nothing.
func (w *whereBuilder) search(s string) {
	if strings.TrimSpace(s) == "" {
		return
	}
	if w.dialect == dialectPostgres {
		if q := tsMatchQuery(s); q != "" {
			w.add(`search_vec @@ to_tsquery('simple', lower(unaccent(?)))`, q)
			return
		}
	} else if q := ftsMatchQuery(s); q != "" {
		w.add(`id IN (SELECT rowid FROM activities_fts WHERE activities_fts MATCH ?)`, q)
		return
	}
	w.add(`1 = 0`)
}

// tsMatchQuery is ftsMatchQuery for a PostgreSQL tsquery. Each term is
// split into its letter/digit runs the way the indexing side
// (activities_search_vector) splits documents; the runs must appear
// adjacent and in order (<->), the last as a prefix (:*), and the terms
// are ANDed: the FTS5 prefix-phrase semantics. Lower-casing and accent
// folding happen in SQL so they match the index exactly.
func tsMatchQuery(s string) string {
	var parts []string
	for _, term := range strings.Fields(s) {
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

// ftsMatchQuery turns free text into an FTS5 query: every
// whitespace-separated term becomes a quoted prefix phrase, and the
// terms are ANDed. Quoting keeps FTS5 operators and punctuation in user
// input from being parsed as query syntax ("/etc/pass" becomes the
// phrase "etc pass*", "file.list" the phrase "file list*"). Terms with no
// letter or digit are dropped since the tokenizer would index nothing
// for them.
func ftsMatchQuery(s string) string {
	var parts []string
	for _, term := range strings.Fields(s) {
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

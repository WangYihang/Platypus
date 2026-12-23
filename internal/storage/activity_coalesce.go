package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"
)

// DefaultCoalesceWindow is how far back a coalescible read looks for a
// row to fold into. A row never spans more than this: the window is
// measured from the row's first call (At), not its latest.
const DefaultCoalesceWindow = 5 * time.Minute

// coalescibleActions is the explicit allow-list of read-only actions
// whose repeats may share a row. Default deny: anything not listed —
// writes, deletes, uploads / downloads, command execution, sessions,
// auth and permission changes, exports — is always recorded one row per
// call. Only add an action here if it cannot change state and carries
// no security signal beyond "who looked at what, when".
var coalescibleActions = map[string]struct{}{
	"file.list":     {}, // GET /fs/list: one directory page
	"file.stat":     {}, // GET /fs/stat: metadata of one path
	"agent.sysinfo": {}, // GET /sys: host info snapshot
	// Inventory views (#460): repeats of the same view (same caller,
	// host and filters) share a row with a count; every refresh and
	// policy change keeps its own.
	"inventory.env.view":              {},
	"inventory.history.view":          {},
	"inventory.ssh.view":              {},
	"inventory.ssh.keys":              {},
	"inventory.auth.view":             {},
	"inventory.auth.summary":          {},
	"inventory.autostart.view":        {},
	"inventory.autostart.list":        {},
	"inventory.containers.view":       {},
	"inventory.containers.list":       {},
	"inventory.containers.images":     {},
	"inventory.credential_files.view": {},
	"inventory.changes.view":          {},
	"timeline.view":                   {},
	"inventory.credential_files.list": {},
	"inventory.network_security.view": {},
	"inventory.network_security.list": {},
	"inventory.package_audit.view":    {},
	"inventory.package_audit.list":    {},
	"inventory.hardware.view":         {},
	"inventory.hardware.list":         {},
	"inventory.services.view":         {},
	"inventory.services.list":         {},
	"inventory.backups.view":          {},
	"inventory.backups.list":          {},
	"inventory.developer_tools.view":  {},
	"inventory.developer_tools.list":  {},
	"inventory.git_repositories.view": {},
	"inventory.git_repositories.list": {},
	// Not the diff, which shows what is in a file.
	"inventory.file_integrity.view":    {},
	"inventory.file_integrity.list":    {},
	"inventory.file_integrity.changes": {},
	"inventory.neighbours.view":        {},
	"inventory.neighbours.list":        {},
}

// IsCoalescibleAction reports whether action is on the allow-list.
func IsCoalescibleAction(action string) bool {
	_, ok := coalescibleActions[action]
	return ok
}

// CoalescibleActions returns the allow-list, sorted.
func CoalescibleActions() []string {
	out := make([]string, 0, len(coalescibleActions))
	for a := range coalescibleActions {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

// coalescible reports whether e may fold into an earlier row: the
// action is allow-listed and the call succeeded. Denied and failed
// calls are security signal and always keep their own row.
func coalescible(e *Activity) bool {
	return e.Outcome == OutcomeSuccess && IsCoalescibleAction(e.Action)
}

// coalesceKey hashes the fields that make two calls "the same": who
// (actor type, user, token, IP), where (project, host), what (category,
// action, target, meta — the path and listing options live in meta) and
// session. Fields that vary per call without changing what was looked
// at (request id, duration, user agent) are left out; the row keeps the
// first call's values for them.
func coalesceKey(e *Activity) string {
	project := ""
	if e.ProjectID != nil {
		project = *e.ProjectID
	}
	fields := []string{
		project, e.ActorType, e.ActorUser, e.ActorTokenID, e.ActorIP,
		e.Category, e.Action, e.TargetType, e.TargetID, e.TargetLabel,
		e.Outcome, e.SessionID, e.Meta,
	}
	h := sha256.New()
	for _, f := range fields {
		// Length-prefix each field so ("ab","c") and ("a","bc") differ.
		_, _ = fmt.Fprintf(h, "%d:%s|", len(f), f)
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// recordCoalesced folds e into the latest row with the same key whose
// first call lies within window of e, or inserts a new row. Both steps
// run in one transaction; the DSN's _txlock=immediate makes BEGIN take
// SQLite's write lock up front, so two concurrent calls serialise: the
// second sees the first's row and bumps its count instead of inserting
// a twin, and no increment is lost.
func (r *ActivityRepo) recordCoalesced(ctx context.Context, e *Activity, window time.Duration) (bool, error) {
	key := coalesceKey(e)
	at := e.At.UTC()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE activities
		   SET count = count + 1,
		       last_at = CASE
		           WHEN COALESCE(last_at, at) < ? THEN ?
		           ELSE COALESCE(last_at, at)
		       END
		 WHERE id = (
		       SELECT id FROM activities
		        WHERE coalesce_key = ? AND at >= ? AND at <= ?
		        ORDER BY at DESC
		        LIMIT 1)`,
		at, at, key, at.Add(-window), at.Add(window))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	coalesced := n > 0
	if !coalesced {
		if err := insertActivity(ctx, tx, e, key); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return coalesced, nil
}

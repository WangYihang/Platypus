package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"
	"time"
)

// DefaultCoalesceWindow is how far back a coalescible read looks for a
// row to fold into. A row never spans more than this: the window is
// measured from the row's first call (At), not its latest.
const DefaultCoalesceWindow = 5 * time.Minute

// coalescibleActions are the reads whose repeats may share a row; everything
// else has one row per call. Add an action only if it changes nothing and says
// no more than who looked at what.
var coalescibleActions = map[string]struct{}{
	"file.list":     {}, // GET /fs/list: one directory page
	"file.stat":     {}, // GET /fs/stat: metadata of one path
	"agent.sysinfo": {}, // GET /sys: host info snapshot
	// Inventory views: repeats of the same view (same caller,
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

// ActionWrongAddress is a try with a valid token from an address where it may
// not be used. A script may repeat it all day.
const ActionWrongAddress = "pat.wrong_address"

// coalescible reports whether e may fold into an earlier row: the
// action is allow-listed and the call succeeded. Other denied and failed
// calls are security signal and always keep their own row.
func coalescible(e *Activity) bool {
	return e.Action == ActionWrongAddress || e.Outcome == OutcomeSuccess && IsCoalescibleAction(e.Action)
}

// coalesceKey hashes what makes two calls the same: who, where, what (with
// meta, which has the path and the options) and the session. The request id,
// the duration and the user agent do not count; the row keeps those of the
// first call.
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

// recordCoalesced adds e to the latest row with the same key if that began
// less than window ago, else inserts one. Both in one transaction that takes
// the write lock at its start, so that two calls at once do not make two rows
// or lose a count.
func (r *ActivityRepo) recordCoalesced(ctx context.Context, e *Activity, window time.Duration) (coalesced bool, err error) {
	err = inTx(ctx, r.db, func(tx *sql.Tx) error {
		coalesced, err = coalesce(ctx, tx, e, window)
		return err
	})
	return coalesced && err == nil, err
}

func coalesce(ctx context.Context, tx *sql.Tx, e *Activity, window time.Duration) (bool, error) {
	key := coalesceKey(e)
	at := e.At.UTC()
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
	if n > 0 {
		return true, nil
	}
	return false, insertActivity(ctx, tx, e, key)
}

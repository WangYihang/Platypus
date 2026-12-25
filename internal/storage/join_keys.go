package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"time"
)

// MaxJoinKeys is how many good join keys a project can have: the hosts try
// each question of the search with each.
const MaxJoinKeys = 32

// joinRepeat is for how long a request can be sent again.
const joinRepeat = 10 * time.Minute

// JoinKey is what an enrollment token has more if a host joins with it by
// itself (#680).
type JoinKey struct {
	// Door is what the hosts of the project know of the key.
	Door []byte
	// ServerEndpoint is told to who enrolls; InKey, that the key has it too.
	ServerEndpoint string
	InKey          bool
	Addrs          []string    // in the key: hosts to ask
	Networks       []string    // that new hosts may be in, all if empty
	Tags           [][2]string // that new hosts get
	// WritesTags: who made the key could write every tag. Else it does not set
	// one that decides which hosts a member sees.
	WritesTags bool
}

// JoinToken is a join key with its token.
type JoinToken struct {
	*EnrollmentToken
	JoinKey
}

// JoinDoor recognises who has a join key.
type JoinDoor struct {
	Door      []byte
	ExpiresAt *time.Time // nil: no end
}

// ConsumedToken is a token that somebody used, or tried to.
type ConsumedToken struct {
	*EnrollmentToken
	Join *JoinKey // nil for another token
	// Before is the agent that the request made the first time, with
	// EnrollmentOutcomeRepeated.
	Before string
}

// ErrTooManyJoinKeys is CreateJoinKey's at MaxJoinKeys.
var ErrTooManyJoinKeys = errors.New("storage: too many join keys")

// goodJoinKeys is the condition for tokens t, with project and time.
const goodJoinKeys = `t.project_id = ? AND t.revoked = 0
	AND (t.expires_at IS NULL OR t.expires_at > ?) AND (t.max_uses IS NULL OR t.uses < t.max_uses)`

// CreateJoinKey stores a token that is a join key.
func (r *EnrollmentTokenRepo) CreateJoinKey(ctx context.Context, t *JoinToken) error {
	addrs, networks, tags, err := joinJSON(&t.JoinKey)
	if err != nil {
		return err
	}
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		// The update makes a second one wait, so that both count.
		if _, err := tx.ExecContext(ctx, `UPDATE projects SET join_enabled = join_enabled WHERE id = ?`, t.ProjectID); err != nil {
			return err
		}
		var good int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM join_keys j JOIN enrollment_tokens t ON t.token_id = j.token_id WHERE `+goodJoinKeys,
			t.ProjectID, t.IssuedAt.UTC()).Scan(&good); err != nil {
			return err
		}
		if good >= MaxJoinKeys {
			return ErrTooManyJoinKeys
		}
		if err := insertEnrollmentToken(ctx, tx, t.EnrollmentToken); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO join_keys (token_id, door, server_endpoint, in_key, addrs, networks, tags, writes_tags) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			t.TokenID, hex.EncodeToString(t.Door), t.ServerEndpoint, boolToInt(t.InKey), addrs, networks, tags, boolToInt(t.WritesTags))
		return err
	})
}

func joinJSON(j *JoinKey) (addrs, networks, tags string, err error) {
	a, errA := json.Marshal(append([]string{}, j.Addrs...))
	n, errN := json.Marshal(append([]string{}, j.Networks...))
	t, errT := json.Marshal(append([][2]string{}, j.Tags...))
	return string(a), string(n), string(t), errors.Join(errA, errN, errT)
}

const joinCols = `j.door, j.server_endpoint, j.in_key, j.addrs, j.networks, j.tags, j.writes_tags`

// joinScan returns where to scan joinCols, and what to call afterwards.
func joinScan(j *JoinKey) (dest []any, done func() error) {
	var door, addrs, networks, tags string
	var inKey, writes int
	return []any{&door, &j.ServerEndpoint, &inKey, &addrs, &networks, &tags, &writes}, func() (err error) {
		j.InKey, j.WritesTags = inKey != 0, writes != 0
		j.Door, err = hex.DecodeString(door)
		return errors.Join(err, json.Unmarshal([]byte(addrs), &j.Addrs),
			json.Unmarshal([]byte(networks), &j.Networks), json.Unmarshal([]byte(tags), &j.Tags))
	}
}

// JoinKeyOf returns what a token has as a join key; ErrNotFound if it is none.
func (r *EnrollmentTokenRepo) JoinKeyOf(ctx context.Context, tokenID string) (*JoinKey, error) {
	return joinKeyOf(ctx, r.db, tokenID)
}

func joinKeyOf(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, tokenID string,
) (*JoinKey, error) {
	j := &JoinKey{}
	dest, done := joinScan(j)
	err := db.QueryRowContext(ctx, `SELECT `+joinCols+` FROM join_keys j WHERE j.token_id = ?`, tokenID).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return j, done()
}

// JoinKeyFilter says which join keys of a project are listed.
type JoinKeyFilter struct {
	Inactive bool   // also those that are revoked, expired or used up
	HostID   string // only those that this host joined with; "" for any
	MadeBy   string // only those that this user made; "" for any
}

// JoinKeys returns one page of a project's join keys, the newest first, and the
// cursor of the next one.
func (r *EnrollmentTokenRepo) JoinKeys(ctx context.Context, projectID string, f JoinKeyFilter, page PageOpts) ([]*JoinToken, string, error) {
	after, args, err := afterTimeID(page.Cursor, "t.issued_at", "t.token_id")
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		after = ` AND ` + after
	}
	where, whereArgs := `t.project_id = ?`, []any{projectID}
	if !f.Inactive {
		where, whereArgs = goodJoinKeys, append(whereArgs, time.Now().UTC())
	}
	if f.HostID != "" {
		where += ` AND EXISTS (SELECT 1 FROM join_uses u JOIN hosts h ON h.agent_id = u.agent_id WHERE u.token_id = t.token_id AND h.id = ?)`
		whereArgs = append(whereArgs, f.HostID)
	}
	if f.MadeBy != "" {
		where += ` AND t.issued_by_user = ?`
		whereArgs = append(whereArgs, f.MadeBy)
	}
	return queryPage(ctx, r.db, `
		SELECT t.token_id, t.secret_hash, t.project_id, t.issued_by_user, t.issued_at,
		       t.expires_at, t.max_uses, t.uses, t.binding_machine_id,
		       t.binding_host_alias, t.description, t.auto_approve, t.revoked, t.revoked_at,
		       t.revoked_by_user, t.revoked_reason, `+joinCols+`
		  FROM enrollment_tokens t JOIN join_keys j ON j.token_id = t.token_id
		 WHERE `+where+after+` ORDER BY t.issued_at DESC, t.token_id DESC`,
		append(whereArgs, args...), page.Size(), scanJoinToken,
		func(t *JoinToken) []string { return []string{timeKey(t.IssuedAt), t.TokenID} })
}

func scanJoinToken(row rowScanner) (*JoinToken, error) {
	t := &JoinToken{}
	dest, done := joinScan(&t.JoinKey)
	var err error
	if t.EnrollmentToken, err = scanEnrollmentToken(withMore{row, dest}); err != nil {
		return nil, err
	}
	return t, done()
}

// withMore scans more columns after those that are asked for.
type withMore struct {
	rowScanner
	more []any
}

func (w withMore) Scan(dest ...any) error {
	return w.rowScanner.Scan(append(slices.Clip(dest), w.more...)...)
}

func joinDoors(ctx context.Context, db *sql.DB, projectID string, now time.Time) ([]JoinDoor, error) {
	return relayRows(ctx, db, func(rows *sql.Rows) (d JoinDoor, err error) {
		var door string
		if err = rows.Scan(&door, &d.ExpiresAt); err == nil {
			d.Door, err = hex.DecodeString(door)
		}
		return d, err
	}, `
		SELECT j.door, t.expires_at FROM join_keys j JOIN enrollment_tokens t ON t.token_id = j.token_id
		  JOIN projects p ON p.id = t.project_id
		 WHERE p.join_enabled <> 0 AND `+goodJoinKeys+` ORDER BY t.issued_at DESC, t.token_id LIMIT ?`, projectID, now.UTC(), MaxJoinKeys)
}

// checkJoin is check for what only a join key has.
func (c *ConsumedToken) checkJoin(ctx context.Context, tx *sql.Tx, u TokenUse) (EnrollmentTokenOutcome, error) {
	var on int
	if err := tx.QueryRowContext(ctx, `SELECT join_enabled FROM projects WHERE id = ?`, c.ProjectID).Scan(&on); err != nil {
		return "", err
	}
	if on == 0 {
		return EnrollmentOutcomeJoinOff, nil
	}
	if !inNetworks(c.Join.Networks, u.IP) {
		return EnrollmentOutcomeNetworkNotAllowed, nil
	}
	var used int64
	err := tx.QueryRowContext(ctx, `SELECT agent_id, used_unix FROM join_uses WHERE token_id = ? AND key_hash = ?`, u.TokenID, u.KeyHash).
		Scan(&c.Before, &used)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return EnrollmentOutcomeSuccess, nil
	case err != nil:
		return "", err
	case u.Now.Sub(time.Unix(used, 0)) >= joinRepeat:
		c.Before = ""
	}
	return EnrollmentOutcomeRepeated, nil
}

func addJoinUse(ctx context.Context, tx *sql.Tx, u TokenUse) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO join_uses (token_id, key_hash, agent_id, used_unix) VALUES (?, ?, ?, ?)`,
		u.TokenID, u.KeyHash, u.AgentID, u.Now.Unix())
	return err
}

// inNetworks tells whether ip is in one of the networks, or there are none.
func inNetworks(networks []string, ip string) bool {
	a, err := netip.ParseAddr(ip)
	a = a.Unmap().WithZone("")
	return len(networks) == 0 || err == nil && slices.ContainsFunc(networks, func(n string) bool {
		p, err := netip.ParsePrefix(n)
		return err == nil && p.Contains(a)
	})
}

// JoinEnabled returns whether hosts can join the project with a key;
// ErrNotFound without the project.
func (r *ProjectRepo) JoinEnabled(ctx context.Context, projectID string) (bool, error) {
	var on int
	err := r.db.QueryRowContext(ctx, `SELECT join_enabled FROM projects WHERE id = ?`, projectID).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return on != 0, err
}

// SetJoinEnabled sets the project's switch; ErrNotFound without the project.
func (r *ProjectRepo) SetJoinEnabled(ctx context.Context, projectID string, on bool) error {
	res, err := checkedExec(ctx, r.db, `UPDATE projects SET join_enabled = ? WHERE id = ?`, boolToInt(on), projectID)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

// JoinKeyHash is KeyHash of a TokenUse for a public key in PEM.
func JoinKeyHash(publicKeyPEM string) string {
	h := sha256.Sum256([]byte(publicKeyPEM))
	return hex.EncodeToString(h[:])
}

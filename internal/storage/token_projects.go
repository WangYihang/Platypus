package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/WangYihang/Platypus/internal/optoken"
)

// TokenProjects says where a personal access token works: in every project
// of its owner, or only in those with these IDs, so without any in none.
type TokenProjects struct {
	All bool
	IDs []string
}

// tokenProjects reads where a token works; all is auth_tokens.all_projects.
func (r *AuthTokenRepo) tokenProjects(ctx context.Context, tokenID string, all bool) (TokenProjects, error) {
	if all {
		return TokenProjects{All: true}, nil
	}
	ids, err := r.projectsOf(ctx, `WHERE token_id = ?`, tokenID)
	return TokenProjects{IDs: ids[tokenID]}, err
}

// projectsOf are the project ids of the limited tokens that where selects,
// by token.
func (r *AuthTokenRepo) projectsOf(ctx context.Context, where string, args ...any) (map[string][]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT token_id, project_id FROM token_projects `+where+` ORDER BY token_id, project_id`, args...) //nolint:gosec // G202: where is one of two literals
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var token, project string
		if err := rows.Scan(&token, &project); err != nil {
			return nil, err
		}
		out[token] = append(out[token], project)
	}
	return out, rows.Err()
}

// insertTokenProjects writes the rows of a limited token.
func insertTokenProjects(ctx context.Context, tx *sql.Tx, tokenID string, p TokenProjects) error {
	if p.All {
		return nil
	}
	for _, id := range p.IDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO token_projects (token_id, project_id) VALUES (?, ?)`, tokenID, id); err != nil {
			return err
		}
	}
	return nil
}

// UpdatePAT changes a personal access token in one write transaction:
// change gets it as it is now and edits its name, description, scopes and
// projects. An error of change ends it and changes nothing. The scopes bind
// everywhere from then on. ErrNotFound for a token that is not there.
func (r *AuthTokenRepo) UpdatePAT(ctx context.Context, tokenID string, change func(*PAT) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	p, err := patForUpdate(ctx, tx, tokenID)
	if err != nil {
		return err
	}
	if err := change(p); err != nil {
		return err
	}
	if err := validatePAT(p); err != nil {
		return err
	}
	if err := writePAT(ctx, tx, p); err != nil {
		return err
	}
	return tx.Commit()
}

// patForUpdate reads the token inside of the write transaction tx.
func patForUpdate(ctx context.Context, tx *sql.Tx, tokenID string) (*PAT, error) {
	rec, err := scanAuthTokenRow(tx.QueryRowContext(ctx, baseSelect+` WHERE token_id = ? AND kind = 'pat'`, tokenID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p := rowToPAT(rec)
	if p.Projects.All {
		return p, nil
	}
	p.SecretHash = optoken.UnlimitedHash(p.SecretHash)
	p.Projects.IDs, err = queryTxStrings(ctx, tx, `SELECT project_id FROM token_projects WHERE token_id = ? ORDER BY project_id`, tokenID)
	return p, err
}

// writePAT writes what UpdatePAT may change. p.SecretHash is the one of an
// unlimited token.
func writePAT(ctx context.Context, tx *sql.Tx, p *PAT) error {
	hash := p.SecretHash
	if !p.Projects.All {
		hash = optoken.LimitedHash(hash)
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE auth_tokens
		   SET name = ?, description = ?, scopes = ?, scopes_enforced = 1, all_projects = ?, secret_hash = ?
		 WHERE token_id = ?`,
		p.Name, nullableString(p.Description), optoken.FormatList(p.Scopes), boolToInt(p.Projects.All), hash, p.TokenID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM token_projects WHERE token_id = ?`, p.TokenID); err != nil {
		return err
	}
	return insertTokenProjects(ctx, tx, p.TokenID, p.Projects)
}

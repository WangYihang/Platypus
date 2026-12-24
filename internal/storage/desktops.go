package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// DesktopPolicy is what a project says about remote desktops.
type DesktopPolicy struct {
	Enabled   bool
	Clipboard bool
	Ports     []string // protocol:port, on the host itself
}

// DesktopPolicy returns what a project says; ErrNotFound without the project.
func (r *ProjectRepo) DesktopPolicy(ctx context.Context, projectID string) (*DesktopPolicy, error) {
	var enabled, clipboard int
	var ports string
	err := r.db.QueryRowContext(ctx,
		`SELECT desktops_enabled, desktop_clipboard, desktop_ports FROM projects WHERE id = ?`, projectID).Scan(&enabled, &clipboard, &ports)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p := &DesktopPolicy{Enabled: enabled != 0, Clipboard: clipboard != 0}
	return p, json.Unmarshal([]byte(ports), &p.Ports)
}

// SetDesktopPolicy stores a project's policy; ErrNotFound without the project.
func (r *ProjectRepo) SetDesktopPolicy(ctx context.Context, projectID string, p *DesktopPolicy) error {
	ports, err := json.Marshal(append([]string{}, p.Ports...))
	if err != nil {
		return err
	}
	res, err := checkedExec(ctx, r.db, `UPDATE projects SET desktops_enabled = ?, desktop_clipboard = ?, desktop_ports = ? WHERE id = ?`,
		boolToInt(p.Enabled), boolToInt(p.Clipboard), string(ports), projectID)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

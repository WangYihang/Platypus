package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// HostBefore is a host as it was when it was recorded offline.
type HostBefore struct {
	LastSeenAt      time.Time `json:"last_seen_at"`
	BootTimeUnix    int64     `json:"boot_time_unix,omitempty"`
	OS              string    `json:"os,omitempty"`
	Platform        string    `json:"platform,omitempty"`
	PlatformVersion string    `json:"platform_version,omitempty"`
	KernelVersion   string    `json:"kernel_version,omitempty"`
	BuildVersion    string    `json:"build_version,omitempty"`
	PrimaryIP       string    `json:"primary_ip,omitempty"`
	PublicIPv4      string    `json:"public_ipv4,omitempty"`
	PublicIPv6      string    `json:"public_ipv6,omitempty"`
	NumCPU          int       `json:"num_cpu,omitempty"`
	MemTotalBytes   int64     `json:"mem_total_bytes,omitempty"`
}

// keepBefore stores the values of a host that was just recorded offline.
func keepBefore(ctx context.Context, tx *sql.Tx, hostID string) error {
	h, err := scanHostRow(tx.QueryRowContext(ctx, `SELECT `+hostAllCols+` FROM hosts WHERE id = ?`, hostID))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(HostBefore{
		LastSeenAt: h.LastSeenAt.UTC(), BootTimeUnix: h.BootTimeUnix, OS: h.OS, Platform: h.Platform, PlatformVersion: h.PlatformVersion, KernelVersion: h.KernelVersion,
		BuildVersion: h.BuildVersion, PrimaryIP: h.PrimaryIP, PublicIPv4: h.PublicIPv4, PublicIPv6: h.PublicIPv6,
		NumCPU: h.NumCPU, MemTotalBytes: h.MemTotalBytes,
	})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE host_presence SET was = ? WHERE host_id = ?`, string(raw), hostID)
	return err
}

// HostBefore returns the host as it was when it last went offline, nil when
// it never did.
func (r *AlertsRepo) HostBefore(ctx context.Context, hostID string) (*HostBefore, error) {
	was, err := queryRows(ctx, r.db, `SELECT was FROM host_presence WHERE host_id = ? AND was <> ''`, []any{hostID}, 1,
		func(s rowScanner) (*HostBefore, error) {
			var raw string
			if err := s.Scan(&raw); err != nil {
				return nil, err
			}
			out := &HostBefore{}
			return out, json.Unmarshal([]byte(raw), out)
		})
	if err != nil {
		return nil, fmt.Errorf("host_presence: before: %w", err)
	}
	if len(was) == 0 {
		return nil, nil
	}
	return was[0], nil
}

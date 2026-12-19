package storage

import (
	"context"
	"time"
)

// HostPresence is the lightweight host projection used by outbound
// presence notifications. It carries only the fields an operator
// needs to identify a host and its project, without loading the full
// Host row or doing IP enrichment.
type HostPresence struct {
	ID              string
	ProjectID       string
	ProjectName     string
	ProjectSlug     string
	Hostname        string
	PrimaryAlias    string
	OS              string
	Arch            string
	Platform        string
	PlatformVersion string
	KernelVersion   string
	CPUModel        string
	NumCPU          int
	MemTotalBytes   int64
	BootTimeUnix    int64
	BuildVersion    string
	BuildCommit     string
	BuildDate       string
	CurrentUser     string
	PrimaryIP       string
	EgressIP        string
	PublicIP        string
	PublicIPv4      string
	PublicIPv6      string
	LastSeenAt      time.Time

	CPUPercent           float64
	MemUsedBytes         int64
	DiskUsedBytes        int64
	DiskTotalBytes       int64
	MetricsSampledAtUnix int64
}

// ListApprovedPresence returns every unarchived, approved host with the
// fields needed by presence notifications. Pending/rejected hosts are
// excluded so a newly enrolled host doesn't trigger online/offline
// alerts until an admin approves it (or its PAT auto-approves it).
func (r *HostRepo) ListApprovedPresence(ctx context.Context) ([]HostPresence, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT h.id, h.project_id, COALESCE(p.name, ''), COALESCE(p.slug, ''),
		       COALESCE(h.hostname, ''), COALESCE(h.primary_alias, ''), COALESCE(h.os, ''), COALESCE(h.arch, ''),
		       COALESCE(h.platform, ''), COALESCE(h.platform_version, ''), COALESCE(h.kernel_version, ''),
		       COALESCE(h.cpu_model, ''), COALESCE(h.num_cpu, 0), COALESCE(h.mem_total_bytes, 0),
		       COALESCE(h.boot_time_unix, 0), COALESCE(h.build_version, ''), COALESCE(h.build_commit, ''),
		       COALESCE(h.build_date, ''), COALESCE(h.current_user, ''),
		       COALESCE(h.primary_ip, ''), COALESCE(h.egress_ip, ''), COALESCE(h.public_ip, ''),
		       COALESCE(h.public_ipv4, ''), COALESCE(h.public_ipv6, ''), h.last_seen_at,
		       COALESCE(m.cpu_percent, 0), COALESCE(m.mem_used_bytes, 0),
		       COALESCE(m.disk_used_bytes, 0), COALESCE(m.disk_total_bytes, 0),
		       COALESCE(m.sampled_at_unix, 0)
		  FROM hosts h
		  JOIN projects p ON p.id = h.project_id
		  LEFT JOIN host_metrics_snapshots m ON m.host_id = h.id
		 WHERE h.archived_at IS NULL
		   AND h.approval_status = ?
		 ORDER BY p.slug ASC, h.id ASC`, string(HostApprovalApproved))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []HostPresence
	for rows.Next() {
		var h HostPresence
		if err := rows.Scan(
			&h.ID, &h.ProjectID, &h.ProjectName, &h.ProjectSlug,
			&h.Hostname, &h.PrimaryAlias, &h.OS, &h.Arch,
			&h.Platform, &h.PlatformVersion, &h.KernelVersion,
			&h.CPUModel, &h.NumCPU, &h.MemTotalBytes, &h.BootTimeUnix,
			&h.BuildVersion, &h.BuildCommit, &h.BuildDate,
			&h.CurrentUser, &h.PrimaryIP, &h.EgressIP, &h.PublicIP,
			&h.PublicIPv4, &h.PublicIPv6, &h.LastSeenAt,
			&h.CPUPercent, &h.MemUsedBytes,
			&h.DiskUsedBytes, &h.DiskTotalBytes,
			&h.MetricsSampledAtUnix,
		); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

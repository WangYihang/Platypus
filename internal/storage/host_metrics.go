package storage

import "context"

// HostMetricsSnapshot is the latest lightweight resource-usage sample
// reported by an agent's SysInfo RPC.
type HostMetricsSnapshot struct {
	HostID         string
	ProjectID      string
	CPUPercent     float64
	MemUsedBytes   int64
	MemTotalBytes  int64
	DiskUsedBytes  int64
	DiskTotalBytes int64
	SampledAtUnix  int64
}

// SetMetricsSnapshot replaces the host's latest snapshot.
func (r *HostRepo) SetMetricsSnapshot(ctx context.Context, s *HostMetricsSnapshot) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO host_metrics_snapshots
		    (host_id, project_id, cpu_percent, mem_used_bytes, mem_total_bytes,
		     disk_used_bytes, disk_total_bytes, sampled_at_unix)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (host_id) DO UPDATE SET
		    project_id = excluded.project_id,
		    cpu_percent = excluded.cpu_percent,
		    mem_used_bytes = excluded.mem_used_bytes,
		    mem_total_bytes = excluded.mem_total_bytes,
		    disk_used_bytes = excluded.disk_used_bytes,
		    disk_total_bytes = excluded.disk_total_bytes,
		    sampled_at_unix = excluded.sampled_at_unix`,
		s.HostID, s.ProjectID, s.CPUPercent, s.MemUsedBytes, s.MemTotalBytes,
		s.DiskUsedBytes, s.DiskTotalBytes, s.SampledAtUnix)
	return err
}

package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/hardwareid"
)

// HostIdentity carries the agent-reported identity we upsert into the
// hosts table. SeenAt is used for both first_seen_at (on insert) and
// last_seen_at (always). Rich fields mirror Host and are optional —
// callers leave them zero when only the minimal identity is known.
type HostIdentity struct {
	ProjectID   string
	MachineID   string
	Fingerprint string
	Hostname    string
	OS          string
	SeenAt      time.Time

	AgentID         string
	Arch            string
	Platform        string
	PlatformFamily  string
	PlatformVersion string
	KernelVersion   string
	CPUModel        string
	NumCPU          int
	MemTotalBytes   int64
	CurrentUser     string
	Timezone        string
	PrimaryIP       string
	PrimaryMAC      string
	BootTimeUnix    int64
	// Addresses are the MACs and IP addresses by which others see the host,
	// none when the agent does not say (host_addresses).
	Addresses []string

	// SetEgressIP writes EgressIP at a connect; the others come with SysInfo
	// through Upsert, which derives PublicIP from them when it is not set.
	EgressIP   string
	PublicIP   string
	PublicIPv4 string
	PublicIPv6 string
	// PublicAddresses replace the stored ones if one of the two is set.
	PublicAddresses []PublicAddress

	BuildVersion    string
	BuildCommit     string
	BuildDate       string
	ProtocolVersion uint32

	MachineType   string
	ChassisType   string
	ProductVendor string
	ProductName   string
	BIOSVendor    string
	BIOSVersion   string
	GPUSummary    string

	// Hardware and HardwareMissing are as in Host, both empty when the agent
	// does not say.
	Hardware        hardwareid.Values
	HardwareMissing string

	// InitialApproval is the approval_status to stamp on a fresh
	// hosts row only — Upsert never overwrites an existing row's
	// approval state. Empty defaults to HostApprovalPending so a
	// caller that forgets to set it still gets the safe behaviour.
	InitialApproval HostApprovalStatus
}

// Upsert stores what an agent reports. It updates the row of its agent id,
// else the one with its machine id, else the one with its fingerprint, else it
// adds one.
//
// A row found by machine id or fingerprint is updated only when it has the
// same agent. These two are only claims, and any holder of an enrollment token
// can enroll an agent, so they never bind a host to another one: the newcomer
// gets a pending row marked as conflicting, whatever approval its token gives,
// and an admin decides (ReplaceWithConflicting).
//
// An agent keeps the stored machine id or fingerprint when the one it reports
// now belongs to another row. FirstSeenAt never changes; LastSeenAt becomes
// SeenAt.
func (r *HostRepo) Upsert(ctx context.Context, ident *HostIdentity) (*Host, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	rollback := true
	defer func() {
		if rollback {
			_ = tx.Rollback()
		}
	}()

	existing, field, err := findHostForIdentity(ctx, tx, ident)
	if err != nil {
		return nil, err
	}
	var h *Host
	switch {
	case existing == nil:
		h = newHostFromIdentity(ident)
		if err = noteReinstalled(ctx, tx, h, nil); err == nil {
			h, err = insertHost(ctx, tx, h)
		}
	case existing.AgentID != ident.AgentID:
		h, err = insertHost(ctx, tx, newConflictingHost(ident, existing, field))
	default:
		h, err = updateOwnHost(ctx, tx, existing, ident)
	}
	if err == nil && (existing == nil || existing.AgentID != ident.AgentID) {
		err = noteNewHost(ctx, tx, h)
	}
	if err == nil {
		err = saveHostAddresses(ctx, tx, h, ident.Addresses)
	}
	if err != nil {
		return nil, err
	}
	rollback = false
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return h, nil
}

// findHostForIdentity returns the row ident matches (nil for none) and
// the identifier it matched on.
func findHostForIdentity(ctx context.Context, tx *sql.Tx, ident *HostIdentity) (*Host, string, error) {
	type lookup struct {
		field, query string
		args         []any
		skip         bool
	}
	for _, l := range []lookup{
		// Preferred for link reconnects, where the server knows the
		// agent id from the certificate it issued.
		{"agent_id", `agent_id = ?`, []any{ident.AgentID}, ident.AgentID == ""},
		{ConflictFieldMachineID, `project_id = ? AND machine_id = ?`, []any{ident.ProjectID, ident.MachineID}, ident.MachineID == ""},
		{ConflictFieldFingerprint, `project_id = ? AND fingerprint = ?`, []any{ident.ProjectID, ident.Fingerprint}, false},
	} {
		if l.skip {
			continue
		}
		h, err := scanHostSingle(tx.QueryRowContext(ctx, `SELECT `+hostAllCols+` FROM hosts WHERE `+l.query, l.args...))
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		return h, l.field, nil
	}
	return nil, "", nil
}

// claimIdentity returns the id of the other host that holds the project's value
// of column (machine_id or fingerprint), "" if host can have it. It takes the
// value from an archived host whose agent has no valid certificate left
// (Remove): that one cannot come back. While host waits for a decision the
// other keeps it, as host may replace it.
func claimIdentity(ctx context.Context, tx *sql.Tx, column, value string, host *Host) (holder string, err error) {
	if host.ConflictHostID == "" || host.ApprovalStatus != HostApprovalPending {
		// Both at once: it has them from the same agent.
		if _, err := tx.ExecContext(ctx, `
			UPDATE hosts
			   SET machine_id = NULL, fingerprint_fallback = 1, fingerprint = 'fp-removed-' || id
			 WHERE project_id = ? AND ? IN (machine_id, fingerprint) AND id <> ? AND archived_at IS NOT NULL
			   AND NOT EXISTS (SELECT 1 FROM issued_certs c
			        WHERE c.project_id = hosts.project_id AND c.agent_id = hosts.agent_id AND c.revoked_at IS NULL)`,
			host.ProjectID, value, host.ID); err != nil {
			return "", err
		}
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM hosts WHERE project_id = ? AND `+column+` = ? AND id <> ?`,
		host.ProjectID, value, host.ID).Scan(&holder)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return holder, err
}

// MachineIDHolder returns the host that has the machine id which h's agent
// reports too, or "".
func (h *Host) MachineIDHolder() string {
	switch {
	case h.MachineID != "":
		return ""
	case h.ConflictField == ConflictFieldMachineID:
		return h.ConflictHostID
	case h.ConflictKeptField != "":
		return ""
	}
	return h.ConflictKeptHostID
}

// updateOwnHost merges ident into existing, the row of the same agent.
func updateOwnHost(ctx context.Context, tx *sql.Tx, existing *Host, ident *HostIdentity) (*Host, error) {
	// For optional rich fields we take the new value when non-zero but
	// otherwise keep the existing one — a reconnecting agent that
	// can't re-collect (e.g. gopsutil denied /proc) shouldn't wipe
	// historical info.
	merged := mergeHost(existing, ident)
	merged.Hostname = coalesceString(ident.Hostname, existing.Hostname)
	merged.OS = coalesceString(ident.OS, existing.OS)
	merged.LastSeenAt = ident.SeenAt.UTC()
	if err := mergeHardware(ctx, tx, merged, existing, ident); err != nil {
		return nil, err
	}
	var machineIDHolder *string
	if ident.MachineID != "" && ident.MachineID != existing.MachineID {
		holder, err := claimIdentity(ctx, tx, "machine_id", ident.MachineID, existing)
		if err != nil {
			return nil, err
		}
		if holder == "" {
			merged.MachineID, merged.FingerprintFallback = ident.MachineID, false
		}
		machineIDHolder = &holder
	}
	if err := noteReinstalled(ctx, tx, merged, machineIDHolder); err != nil {
		return nil, err
	}
	if ident.Fingerprint != existing.Fingerprint {
		holder, err := claimIdentity(ctx, tx, "fingerprint", ident.Fingerprint, existing)
		if err != nil {
			return nil, err
		}
		if holder == "" {
			merged.Fingerprint = ident.Fingerprint
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE hosts
		   SET machine_id = ?, fingerprint = ?, fingerprint_fallback = ?,
		       hostname = ?, os = ?, last_seen_at = ?,
		       agent_id = ?, arch = ?, platform = ?, platform_family = ?,
		       platform_version = ?, kernel_version = ?, cpu_model = ?,
		       num_cpu = ?, mem_total_bytes = ?, "current_user" = ?,
		       timezone = ?, primary_ip = ?, primary_mac = ?,
		       boot_time_unix = ?,
		       egress_ip = ?, public_ip = ?, public_ipv4 = ?, public_ipv6 = ?, public_addresses = ?,
		       build_version = ?, build_commit = ?, build_date = ?,
		       protocol_version = ?,
		       machine_type = ?, chassis_type = ?, product_vendor = ?,
		       product_name = ?, bios_vendor = ?, bios_version = ?,
		       gpu_summary = ?, conflict_host_id = ?, conflict_field = ?,
		       conflict_kept_host_id = ?, conflict_kept_field = ?,
		       hardware_uuid = ?, hardware_serial = ?, hardware_model = ?,
		       hardware_key = ?, hardware_missing = ?,
		       -- An agent that comes back un-archives its own
		       -- row. The alternative is a machine that is
		       -- demonstrably live staying invisible in the
		       -- fleet list because someone archived it once,
		       -- with no hint as to why it never reappeared.
		       -- The row keeps its id and its history either
		       -- way, so nothing is duplicated by this. Only the
		       -- same agent gets here: another agent reporting
		       -- this machine gets a conflicting row of its own.
		       archived_at = NULL,
		       archived_by_user = NULL,
		       archived_reason = NULL
		 WHERE id = ?`,
		nullIfEmpty(merged.MachineID), merged.Fingerprint, merged.FingerprintFallback,
		merged.Hostname, merged.OS, merged.LastSeenAt,
		nullIfEmpty(merged.AgentID), nullIfEmpty(merged.Arch), nullIfEmpty(merged.Platform),
		nullIfEmpty(merged.PlatformFamily), nullIfEmpty(merged.PlatformVersion),
		nullIfEmpty(merged.KernelVersion), nullIfEmpty(merged.CPUModel),
		nullIfInt(merged.NumCPU), nullIfInt64(merged.MemTotalBytes),
		nullIfEmpty(merged.CurrentUser), nullIfEmpty(merged.Timezone),
		nullIfEmpty(merged.PrimaryIP), nullIfEmpty(merged.PrimaryMAC),
		nullIfInt64(merged.BootTimeUnix),
		nullIfEmpty(merged.EgressIP), nullIfEmpty(merged.PublicIP),
		nullIfEmpty(merged.PublicIPv4), nullIfEmpty(merged.PublicIPv6), publicAddressesJSON(merged.PublicAddresses),
		nullIfEmpty(merged.BuildVersion), nullIfEmpty(merged.BuildCommit),
		nullIfEmpty(merged.BuildDate), nullIfUint32(merged.ProtocolVersion),
		nullIfEmpty(merged.MachineType), nullIfEmpty(merged.ChassisType),
		nullIfEmpty(merged.ProductVendor), nullIfEmpty(merged.ProductName),
		nullIfEmpty(merged.BIOSVendor), nullIfEmpty(merged.BIOSVersion),
		nullIfEmpty(merged.GPUSummary), nullIfEmpty(merged.ConflictHostID), nullIfEmpty(merged.ConflictField),
		nullIfEmpty(merged.ConflictKeptHostID), nullIfEmpty(merged.ConflictKeptField),
		nullIfEmpty(merged.Hardware.UUID), nullIfEmpty(merged.Hardware.Serial), nullIfEmpty(merged.Hardware.Model),
		nullIfEmpty(merged.Hardware.Key()), nullIfEmpty(merged.HardwareMissing),
		existing.ID,
	); err != nil {
		return nil, err
	}
	// merged was built from the pre-update row, so it still carries
	// the archive fields the UPDATE just cleared. Callers read the
	// returned Host rather than re-fetching, so mirror the write here
	// or they see a live agent as archived.
	merged.ArchivedAt = nil
	merged.ArchivedBy = ""
	merged.ArchivedReason = ""
	return merged, nil
}

// newConflictingHost is the pending row of an agent that reported the
// identity of existing, a host bound to another agent. It holds none
// of the matched identifiers (both are unique per project): machine id
// empty, a fingerprint of its own.
func newConflictingHost(ident *HostIdentity, existing *Host, field string) *Host {
	own := *ident
	own.MachineID = ""
	own.Fingerprint = "fp-conflict-" + uuid.NewString()
	own.InitialApproval = HostApprovalPending
	h := newHostFromIdentity(&own)
	h.ConflictHostID, h.ConflictField = existing.ID, field
	return h
}

// newHostFromIdentity is the fresh row for ident. Approval defaults to
// pending unless the caller said otherwise (e.g. a token with
// auto_approve=true).
func newHostFromIdentity(ident *HostIdentity) *Host {
	approval := ident.InitialApproval
	if approval == "" {
		approval = HostApprovalPending
	}
	h := &Host{
		ID:                  uuid.NewString(),
		ProjectID:           ident.ProjectID,
		MachineID:           ident.MachineID,
		Fingerprint:         ident.Fingerprint,
		FingerprintFallback: ident.MachineID == "",
		Hostname:            ident.Hostname,
		OS:                  ident.OS,
		FirstSeenAt:         ident.SeenAt.UTC(),
		LastSeenAt:          ident.SeenAt.UTC(),
		AgentID:             ident.AgentID,
		Arch:                ident.Arch,
		Platform:            ident.Platform,
		PlatformFamily:      ident.PlatformFamily,
		PlatformVersion:     ident.PlatformVersion,
		KernelVersion:       ident.KernelVersion,
		CPUModel:            ident.CPUModel,
		NumCPU:              ident.NumCPU,
		MemTotalBytes:       ident.MemTotalBytes,
		CurrentUser:         ident.CurrentUser,
		Timezone:            ident.Timezone,
		PrimaryIP:           ident.PrimaryIP,
		PrimaryMAC:          ident.PrimaryMAC,
		BootTimeUnix:        ident.BootTimeUnix,
		EgressIP:            ident.EgressIP,
		PublicIP:            ident.PublicIP,
		PublicIPv4:          ident.PublicIPv4,
		PublicIPv6:          ident.PublicIPv6,
		PublicAddresses:     ident.PublicAddresses,
		BuildVersion:        ident.BuildVersion,
		BuildCommit:         ident.BuildCommit,
		BuildDate:           ident.BuildDate,
		ProtocolVersion:     ident.ProtocolVersion,
		MachineType:         ident.MachineType,
		ChassisType:         ident.ChassisType,
		ProductVendor:       ident.ProductVendor,
		ProductName:         ident.ProductName,
		BIOSVendor:          ident.BIOSVendor,
		BIOSVersion:         ident.BIOSVersion,
		GPUSummary:          ident.GPUSummary,
		Hardware:            ident.Hardware,
		HardwareMissing:     ident.HardwareMissing,
		ApprovalStatus:      approval,
	}
	// auto_approve=true on the PAT → admin/system already decided at
	// mint time; stamp the decision so the audit trail is uniform.
	if approval == HostApprovalApproved {
		decidedAt := ident.SeenAt.UTC()
		h.ApprovalDecidedAt = &decidedAt
		h.ApprovalDecidedBy = "system:auto-approve"
	}
	return h
}

// insertHost writes the fresh row h.
func insertHost(ctx context.Context, tx *sql.Tx, h *Host) (*Host, error) {
	var decidedAt any
	if h.ApprovalDecidedAt != nil {
		decidedAt = *h.ApprovalDecidedAt
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO hosts
		  (id, project_id, machine_id, fingerprint, fingerprint_fallback,
		   hostname, primary_alias, os, first_seen_at, last_seen_at,
		   agent_id, arch, platform, platform_family, platform_version,
		   kernel_version, cpu_model, num_cpu, mem_total_bytes,
		   "current_user", timezone, primary_ip, primary_mac,
		   boot_time_unix,
		   egress_ip, public_ip, public_ipv4, public_ipv6, public_addresses,
		   build_version, build_commit, build_date, protocol_version,
		   machine_type, chassis_type, product_vendor, product_name,
		   bios_vendor, bios_version, gpu_summary,
		   approval_status, approval_decided_at, approval_decided_by, approval_reason,
		   conflict_host_id, conflict_field,
		   hardware_uuid, hardware_serial, hardware_model, hardware_key, hardware_missing)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
		        ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
		        ?,
		        ?, ?, ?, ?, ?,
		        ?, ?, ?, ?,
		        ?, ?, ?, ?, ?, ?, ?,
		        ?, ?, ?, ?,
		        ?, ?,
		        ?, ?, ?, ?, ?)`,
		h.ID, h.ProjectID, nullIfEmpty(h.MachineID), h.Fingerprint,
		h.FingerprintFallback, h.Hostname, h.PrimaryAlias, h.OS,
		h.FirstSeenAt, h.LastSeenAt,
		nullIfEmpty(h.AgentID), nullIfEmpty(h.Arch), nullIfEmpty(h.Platform),
		nullIfEmpty(h.PlatformFamily), nullIfEmpty(h.PlatformVersion),
		nullIfEmpty(h.KernelVersion), nullIfEmpty(h.CPUModel),
		nullIfInt(h.NumCPU), nullIfInt64(h.MemTotalBytes),
		nullIfEmpty(h.CurrentUser), nullIfEmpty(h.Timezone),
		nullIfEmpty(h.PrimaryIP), nullIfEmpty(h.PrimaryMAC),
		nullIfInt64(h.BootTimeUnix),
		nullIfEmpty(h.EgressIP), nullIfEmpty(h.PublicIP),
		nullIfEmpty(h.PublicIPv4), nullIfEmpty(h.PublicIPv6), publicAddressesJSON(h.PublicAddresses),
		nullIfEmpty(h.BuildVersion), nullIfEmpty(h.BuildCommit),
		nullIfEmpty(h.BuildDate), nullIfUint32(h.ProtocolVersion),
		nullIfEmpty(h.MachineType), nullIfEmpty(h.ChassisType),
		nullIfEmpty(h.ProductVendor), nullIfEmpty(h.ProductName),
		nullIfEmpty(h.BIOSVendor), nullIfEmpty(h.BIOSVersion),
		nullIfEmpty(h.GPUSummary),
		string(h.ApprovalStatus), decidedAt,
		nullIfEmpty(h.ApprovalDecidedBy), nullIfEmpty(h.ApprovalReason),
		nullIfEmpty(h.ConflictHostID), nullIfEmpty(h.ConflictField),
		nullIfEmpty(h.Hardware.UUID), nullIfEmpty(h.Hardware.Serial), nullIfEmpty(h.Hardware.Model),
		nullIfEmpty(h.Hardware.Key()), nullIfEmpty(h.HardwareMissing),
	); err != nil {
		return nil, err
	}
	return h, nil
}

// mergeHost returns a copy of existing with optional fields overwritten
// by any non-zero values in ident. Fields carrying identity (ID,
// ProjectID, FirstSeenAt) are never changed here.
func mergeHost(existing *Host, ident *HostIdentity) *Host {
	h := *existing
	if ident.AgentID != "" {
		h.AgentID = ident.AgentID
	}
	if ident.Arch != "" {
		h.Arch = ident.Arch
	}
	if ident.Platform != "" {
		h.Platform = ident.Platform
	}
	if ident.PlatformFamily != "" {
		h.PlatformFamily = ident.PlatformFamily
	}
	if ident.PlatformVersion != "" {
		h.PlatformVersion = ident.PlatformVersion
	}
	if ident.KernelVersion != "" {
		h.KernelVersion = ident.KernelVersion
	}
	if ident.CPUModel != "" {
		h.CPUModel = ident.CPUModel
	}
	if ident.NumCPU != 0 {
		h.NumCPU = ident.NumCPU
	}
	if ident.MemTotalBytes != 0 {
		h.MemTotalBytes = ident.MemTotalBytes
	}
	if ident.CurrentUser != "" {
		h.CurrentUser = ident.CurrentUser
	}
	if ident.Timezone != "" {
		h.Timezone = ident.Timezone
	}
	if ident.PrimaryIP != "" {
		h.PrimaryIP = ident.PrimaryIP
	}
	if ident.PrimaryMAC != "" {
		h.PrimaryMAC = ident.PrimaryMAC
	}
	if ident.BootTimeUnix != 0 {
		h.BootTimeUnix = ident.BootTimeUnix
	}
	if ident.EgressIP != "" {
		h.EgressIP = ident.EgressIP
	}
	if ident.PublicIP != "" {
		h.PublicIP = ident.PublicIP
	}
	h.mergePublicAddresses(ident)
	// Keep the legacy single-family column in sync with the dual-stack
	// pair so callers that still read PublicIP get something sensible
	// even when the agent only set the new fields. Prefer v4 for parity
	// with the pre-split behaviour.
	if h.PublicIP == "" {
		if h.PublicIPv4 != "" {
			h.PublicIP = h.PublicIPv4
		} else if h.PublicIPv6 != "" {
			h.PublicIP = h.PublicIPv6
		}
	}
	if ident.BuildVersion != "" {
		h.BuildVersion = ident.BuildVersion
	}
	if ident.BuildCommit != "" {
		h.BuildCommit = ident.BuildCommit
	}
	if ident.BuildDate != "" {
		h.BuildDate = ident.BuildDate
	}
	if ident.ProtocolVersion != 0 {
		h.ProtocolVersion = ident.ProtocolVersion
	}
	if ident.MachineType != "" {
		h.MachineType = ident.MachineType
	}
	if ident.ChassisType != "" {
		h.ChassisType = ident.ChassisType
	}
	if ident.ProductVendor != "" {
		h.ProductVendor = ident.ProductVendor
	}
	if ident.ProductName != "" {
		h.ProductName = ident.ProductName
	}
	if ident.BIOSVendor != "" {
		h.BIOSVendor = ident.BIOSVendor
	}
	if ident.BIOSVersion != "" {
		h.BIOSVersion = ident.BIOSVersion
	}
	if ident.GPUSummary != "" {
		h.GPUSummary = ident.GPUSummary
	}
	return &h
}

func coalesceString(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

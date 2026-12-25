package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/hardwareid"
	"github.com/WangYihang/Platypus/internal/plugincompat"
)

// Host mirrors a row in the hosts table. FingerprintFallback is true when
// the agent didn't report a platform-level machine_id and the server is
// aggregating sessions purely on hostname + sorted MACs. The UI surfaces
// that flag so operators know the merge may be lossy.
type Host struct {
	ID                  string
	ProjectID           string
	MachineID           string // "" when FingerprintFallback=true
	Fingerprint         string
	FingerprintFallback bool
	Hostname            string
	PrimaryAlias        string
	OS                  string
	FirstSeenAt         time.Time
	LastSeenAt          time.Time
	// Unlinked: the links of the agent are all closed, so the host is
	// offline however recently it was seen (see hostUnlinkedSQL).
	Unlinked bool

	// --- Rich agent-reported system info (all optional). Populated
	// on enroll and refreshed on every agent reconnect. The UI uses
	// these to show "what's on the box" even when the agent is
	// offline. ---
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

	// EgressIP is the address that the server saw the link come from.
	// PublicIPv4 and PublicIPv6 are the host's own, one per family; PublicIP is
	// one of the two, for older readers. They can differ from EgressIP, as
	// behind a relay. All are optional.
	EgressIP   string
	PublicIP   string
	PublicIPv4 string
	PublicIPv6 string
	// PublicAddresses are all that the agent found, with how; the two above
	// are the first of their family. Empty with an agent from before v2.3.
	PublicAddresses []PublicAddress

	// The build of the agent, from the enrollment and each SysInfo. It is only
	// information: nothing about security may depend on it. ProtocolVersion is
	// a number of its own, see internal/link.ProtocolVersion.
	BuildVersion    string
	BuildCommit     string
	BuildDate       string
	ProtocolVersion uint32

	// Hardware, all optional. MachineType is "container", "vm", "bare_metal",
	// "laptop", "desktop" or "unknown"; GPUSummary is such as "NVIDIA RTX
	// 4090; Intel UHD 770".
	MachineType   string
	ChassisType   string
	ProductVendor string
	ProductName   string
	BIOSVendor    string
	BIOSVersion   string
	GPUSummary    string

	// A new host is pending unless its token had auto_approve, and an admin
	// approves or rejects it. The link of one that is not approved is refused,
	// so a leaked token does not get an agent in.
	ApprovalStatus    HostApprovalStatus
	ApprovalDecidedAt *time.Time
	ApprovalDecidedBy string
	ApprovalReason    string

	// PluginSpecs are the plugins that the operator chose for this host, with
	// version, grants and config. At each connect the agent gets those it
	// lacks.
	PluginSpecs []PluginSpec

	// --- Archive (migration 000036). A soft delete: archived hosts
	// stay in the table with every recording, scan and audit that
	// references them intact, but drop out of the fleet list and the
	// approval queue. Restore clears all three fields. Re-enrolment
	// clears them too — see Upsert. ---
	ArchivedAt     *time.Time
	ArchivedBy     string
	ArchivedReason string

	// AgentSupport is the agent's plugin-runtime advertisement
	// (migration 000038, #406): the host functions it registers and
	// its feature flags. nil = the agent never advertised (built
	// before #406); plugincompat.Resolve(nil) gives the legacy set.
	// Written only by SetAgentSupport, never by Upsert.
	AgentSupport *plugincompat.Advertisement

	// --- Identity conflict. Set on a row for an agent that reported the
	// machine id or fingerprint ("machine_id" or "fingerprint" in
	// ConflictField) of ConflictHostID, which is bound to another agent. What
	// an agent reports never binds that host again: an admin approves this row
	// as a new host, then ConflictKeptHostID is the other one, or lets it
	// replace the existing one (ReplaceWithConflicting). A pending row waits
	// for that, an approved one does not (#624). ---
	ConflictHostID     string
	ConflictField      string
	ConflictKeptHostID string
	// ConflictKeptField is ConflictField of then, "" for the machine id.
	ConflictKeptField string

	// Hardware tells the machine. Private: only for inventory:secrets.
	// HardwareMissing is why there is none ("container", "no_permission",
	// "none"), "" also for an agent that does not say.
	Hardware        hardwareid.Values `json:"-"`
	HardwareMissing string

	// LatencyMS is the round trip to the agent in milliseconds, as the
	// link's heartbeat last measured it (migration 000078). Nil until
	// measured; it outlives the link, so show it only while online.
	LatencyMS *int64
}

// Identifiers a conflicting enrollment can match on.
const (
	ConflictFieldMachineID   = "machine_id"
	ConflictFieldFingerprint = "fingerprint"
	ConflictFieldHardwareID  = "hardware_id"
	ConflictFieldSerial      = "serial_number"
)

// HostApprovalStatus is the host-level approval state. See migration
// 000022 for the lifecycle semantics.
type HostApprovalStatus string

const (
	HostApprovalPending  HostApprovalStatus = "pending"
	HostApprovalApproved HostApprovalStatus = "approved"
	HostApprovalRejected HostApprovalStatus = "rejected"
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

func (db *DB) Hosts() *HostRepo { return &HostRepo{db: db.DB} }

type HostRepo struct {
	db *sql.DB
}

// hostAllCols are the columns that scanHostRow reads, in its order.
var hostAllCols = `id, project_id, machine_id, fingerprint, fingerprint_fallback,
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
       plugin_specs,
       archived_at, archived_by_user, archived_reason,
       agent_support,
       conflict_host_id, conflict_field, conflict_kept_host_id, conflict_kept_field,
       hardware_uuid, hardware_serial, hardware_model, hardware_missing,
       latency_ms, ` + hostUnlinkedSQL("hosts")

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
	if ident.PublicIPv4 != "" || ident.PublicIPv6 != "" {
		h.PublicAddresses = ident.PublicAddresses
	}
	if ident.PublicIPv4 != "" {
		h.PublicIPv4 = ident.PublicIPv4
	}
	if ident.PublicIPv6 != "" {
		h.PublicIPv6 = ident.PublicIPv6
	}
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

// ListByProject returns the project's live hosts in reach. Archived rows are
// excluded — see ListArchivedByProject for those.
func (r *HostRepo) ListByProject(ctx context.Context, reach HostReach, projectID string) ([]*Host, error) {
	return r.ListByProjectTagged(ctx, reach, projectID, nil)
}

// ListByProjectTagged is ListByProject narrowed to the hosts carrying
// every tag in tags (see TagFilter); no tags means no narrowing.
func (r *HostRepo) ListByProjectTagged(ctx context.Context, reach HostReach, projectID string, tags []TagFilter) ([]*Host, error) {
	where, tagArgs := tagFilterSQL(tags)
	reached, reachArgs := reach.ofHosts()
	q := `SELECT ` + hostAllCols + ` FROM hosts WHERE project_id = ? AND archived_at IS NULL` + where + reached + ` ORDER BY hostname ASC` //nolint:gosec // G202: tagFilterSQL emits constant fragments with ? placeholders; tag values bound via tagArgs
	return r.query(ctx, q, append(append([]any{projectID}, tagArgs...), reachArgs...)...)
}

// ByIDs returns the hosts with these ids that exist, in no order.
func (r *HostRepo) ByIDs(ctx context.Context, ids []string) ([]*Host, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	in, args := inList(ids)
	return r.query(ctx, `SELECT `+hostAllCols+` FROM hosts WHERE id IN (`+in+`)`, args...) //nolint:gosec // G202: placeholders only
}

func (r *HostRepo) query(ctx context.Context, q string, args ...any) ([]*Host, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []*Host{}
	for rows.Next() {
		h, err := scanHostRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (r *HostRepo) GetByID(ctx context.Context, id string) (*Host, error) {
	h, err := scanHostSingle(r.db.QueryRowContext(ctx, `
		SELECT `+hostAllCols+` FROM hosts WHERE id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return h, nil
}

// GetByAgentID looks up a host by its associated agent_id. Returns
// ErrNotFound when no row has claimed that agent (yet) — callers
// typically fall back to the Upsert path.
func (r *HostRepo) GetByAgentID(ctx context.Context, agentID string) (*Host, error) {
	h, err := scanHostSingle(r.db.QueryRowContext(ctx, `
		SELECT `+hostAllCols+` FROM hosts WHERE agent_id = ?`, agentID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return h, nil
}

// TouchLastSeen sets last_seen_at of the agent's host, on every heartbeat.
// ErrNotFound may only mean that enrollment is not finished: try again at the
// next one. latencyMS is the round trip of the link; nil keeps the last.
func (r *HostRepo) TouchLastSeen(ctx context.Context, agentID string, at time.Time, latencyMS *int64) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE hosts SET last_seen_at = ?, latency_ms = COALESCE(?, latency_ms) WHERE agent_id = ?`,
		at.UTC(), latencyMS, agentID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetEgressIP stores the address that the link came from; an empty one clears
// it. It spares the connect a full Upsert. ErrNotFound can mean that the row
// is not there yet: the next connect tries again.
func (r *HostRepo) SetEgressIP(ctx context.Context, hostID, ip string) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE hosts SET egress_ip = ? WHERE id = ?`,
		nullIfEmpty(ip), hostID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// scanHostRow scans a single row from *sql.Rows or *sql.Row via rowScanner.
func scanHostRow(s rowScanner) (*Host, error) {
	var (
		h               Host
		machineID       sql.NullString
		primary         sql.NullString
		agentID         sql.NullString
		arch            sql.NullString
		platform        sql.NullString
		platformFamily  sql.NullString
		platformVersion sql.NullString
		kernelVersion   sql.NullString
		cpuModel        sql.NullString
		numCPU          sql.NullInt64
		memTotalBytes   sql.NullInt64
		currentUser     sql.NullString
		timezone        sql.NullString
		primaryIP       sql.NullString
		primaryMAC      sql.NullString
		bootTimeUnix    sql.NullInt64
		egressIP        sql.NullString
		publicIP        sql.NullString
		publicIPv4      sql.NullString
		publicIPv6      sql.NullString
		publicAddresses sql.NullString
		buildVersion    sql.NullString
		buildCommit     sql.NullString
		buildDate       sql.NullString
		protocolVersion sql.NullInt64
		machineType     sql.NullString
		chassisType     sql.NullString
		productVendor   sql.NullString
		productName     sql.NullString
		biosVendor      sql.NullString
		biosVersion     sql.NullString
		gpuSummary      sql.NullString
		approvalStatus  string
		approvalAt      sql.NullTime
		approvalBy      sql.NullString
		approvalReason  sql.NullString
		baselineCSV     sql.NullString
		archivedAt      sql.NullTime
		archivedBy      sql.NullString
		archivedReason  sql.NullString
		agentSupport    sql.NullString
		conflictHostID  sql.NullString
		conflictField   sql.NullString
		conflictKept    sql.NullString
		keptField       sql.NullString
		hwUUID          sql.NullString
		hwSerial        sql.NullString
		hwModel         sql.NullString
		hwMissing       sql.NullString
	)
	err := s.Scan(
		&h.ID, &h.ProjectID, &machineID, &h.Fingerprint, &h.FingerprintFallback,
		&h.Hostname, &primary, &h.OS, &h.FirstSeenAt, &h.LastSeenAt,
		&agentID, &arch, &platform, &platformFamily, &platformVersion,
		&kernelVersion, &cpuModel, &numCPU, &memTotalBytes,
		&currentUser, &timezone, &primaryIP, &primaryMAC,
		&bootTimeUnix,
		&egressIP, &publicIP, &publicIPv4, &publicIPv6, &publicAddresses,
		&buildVersion, &buildCommit, &buildDate, &protocolVersion,
		&machineType, &chassisType, &productVendor, &productName,
		&biosVendor, &biosVersion, &gpuSummary,
		&approvalStatus, &approvalAt, &approvalBy, &approvalReason,
		&baselineCSV,
		&archivedAt, &archivedBy, &archivedReason,
		&agentSupport,
		&conflictHostID, &conflictField, &conflictKept, &keptField,
		&hwUUID, &hwSerial, &hwModel, &hwMissing,
		&h.LatencyMS, &h.Unlinked,
	)
	if err != nil {
		return nil, err
	}
	h.ConflictHostID, h.ConflictField, h.ConflictKeptHostID = conflictHostID.String, conflictField.String, conflictKept.String
	h.ConflictKeptField, h.HardwareMissing = keptField.String, hwMissing.String
	if h.PublicAddresses, err = parsePublicAddresses(publicAddresses.String); err != nil {
		return nil, err
	}
	h.Hardware = hardwareid.Values{UUID: hwUUID.String, Serial: hwSerial.String, Model: hwModel.String}
	if agentSupport.Valid && agentSupport.String != "" {
		var adv plugincompat.Advertisement
		if err := json.Unmarshal([]byte(agentSupport.String), &adv); err != nil {
			return nil, fmt.Errorf("hosts: decode agent_support: %w", err)
		}
		h.AgentSupport = &adv
	}
	if archivedAt.Valid {
		t := archivedAt.Time
		h.ArchivedAt = &t
	}
	if archivedBy.Valid {
		h.ArchivedBy = archivedBy.String
	}
	if archivedReason.Valid {
		h.ArchivedReason = archivedReason.String
	}
	if machineID.Valid {
		h.MachineID = machineID.String
	}
	if primary.Valid {
		h.PrimaryAlias = primary.String
	}
	if agentID.Valid {
		h.AgentID = agentID.String
	}
	if arch.Valid {
		h.Arch = arch.String
	}
	if platform.Valid {
		h.Platform = platform.String
	}
	if platformFamily.Valid {
		h.PlatformFamily = platformFamily.String
	}
	if platformVersion.Valid {
		h.PlatformVersion = platformVersion.String
	}
	if kernelVersion.Valid {
		h.KernelVersion = kernelVersion.String
	}
	if cpuModel.Valid {
		h.CPUModel = cpuModel.String
	}
	if numCPU.Valid {
		h.NumCPU = int(numCPU.Int64)
	}
	if memTotalBytes.Valid {
		h.MemTotalBytes = memTotalBytes.Int64
	}
	if currentUser.Valid {
		h.CurrentUser = currentUser.String
	}
	if timezone.Valid {
		h.Timezone = timezone.String
	}
	if primaryIP.Valid {
		h.PrimaryIP = primaryIP.String
	}
	if primaryMAC.Valid {
		h.PrimaryMAC = primaryMAC.String
	}
	if bootTimeUnix.Valid {
		h.BootTimeUnix = bootTimeUnix.Int64
	}
	if egressIP.Valid {
		h.EgressIP = egressIP.String
	}
	if publicIP.Valid {
		h.PublicIP = publicIP.String
	}
	if publicIPv4.Valid {
		h.PublicIPv4 = publicIPv4.String
	}
	if publicIPv6.Valid {
		h.PublicIPv6 = publicIPv6.String
	}
	if buildVersion.Valid {
		h.BuildVersion = buildVersion.String
	}
	if buildCommit.Valid {
		h.BuildCommit = buildCommit.String
	}

	if buildDate.Valid {
		h.BuildDate = buildDate.String
	}
	if protocolVersion.Valid {
		h.ProtocolVersion = uint32(protocolVersion.Int64)
	}
	if machineType.Valid {
		h.MachineType = machineType.String
	}
	if chassisType.Valid {
		h.ChassisType = chassisType.String
	}
	if productVendor.Valid {
		h.ProductVendor = productVendor.String
	}
	if productName.Valid {
		h.ProductName = productName.String
	}
	if biosVendor.Valid {
		h.BIOSVendor = biosVendor.String
	}
	if biosVersion.Valid {
		h.BIOSVersion = biosVersion.String
	}
	if gpuSummary.Valid {
		h.GPUSummary = gpuSummary.String
	}
	h.ApprovalStatus = HostApprovalStatus(approvalStatus)
	if approvalAt.Valid {
		v := approvalAt.Time
		h.ApprovalDecidedAt = &v
	}
	if approvalBy.Valid {
		h.ApprovalDecidedBy = approvalBy.String
	}
	if approvalReason.Valid {
		h.ApprovalReason = approvalReason.String
	}
	if specs, err := DecodePluginSpecs(baselineCSV.String); err == nil {
		h.PluginSpecs = specs
	}
	return &h, nil
}

// SetAgentSupport stores what the agent says its plugin runtime can do. nil is
// an agent that says nothing, such as after a downgrade. ErrNotFound when no
// host has that agent id.
func (r *HostRepo) SetAgentSupport(ctx context.Context, agentID string, adv *plugincompat.Advertisement) error {
	var v any
	if adv != nil {
		b, err := json.Marshal(adv)
		if err != nil {
			return err
		}
		v = string(b)
	}
	res, err := r.db.ExecContext(ctx, `UPDATE hosts SET agent_support = ? WHERE agent_id = ?`, v, agentID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// AgentSupportByAgentID resolves the agent's support set from its host
// row. ErrNotFound when no host has that agent id.
func (r *HostRepo) AgentSupportByAgentID(ctx context.Context, agentID string) (plugincompat.Support, error) {
	h, err := r.GetByAgentID(ctx, agentID)
	if err != nil {
		return plugincompat.Support{}, err
	}
	return plugincompat.Resolve(h.AgentSupport), nil
}

func scanHostSingle(row *sql.Row) (*Host, error) {
	h, err := scanHostRow(row)
	if err != nil {
		return nil, err
	}
	return h, nil
}

// nullIfEmpty maps "" to a NULL value so UNIQUE(project_id, machine_id)
// doesn't collide across multiple fingerprint-only rows (SQLite treats
// NULLs as distinct in UNIQUE constraints).
func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Approve makes a pending or rejected host approved and records who did it.
// One that conflicts with another host becomes a host of its own and loses the
// mark. ErrNotFound for an unknown id.
func (r *HostRepo) Approve(ctx context.Context, id, byUser, reason string, at time.Time) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		// First, so its row lock has one of two at once tell of it.
		changed, err := execCount(ctx, tx, `UPDATE hosts SET approval_status = 'approved' WHERE id = ? AND approval_status <> 'approved'`, id)
		if err != nil {
			return err
		}
		n, err := execCount(ctx, tx, `
			UPDATE hosts
			   SET approval_decided_at = ?,
			       approval_decided_by = ?,
			       approval_reason = ?,
			       -- Approving a conflicting row makes it a host of
			       -- its own: the conflict is decided, for good.
			       conflict_kept_field = CASE WHEN conflict_field IN ('hardware_id', 'serial_number') THEN conflict_field
			                                  WHEN conflict_field = 'machine_id' THEN NULL ELSE conflict_kept_field END,
			       conflict_kept_host_id = CASE WHEN conflict_field IN ('machine_id', 'hardware_id', 'serial_number')
			                                    THEN conflict_host_id ELSE conflict_kept_host_id END,
			       conflict_host_id = NULL,
			       conflict_field = NULL
			 WHERE id = ?`,
			at.UTC(), byUser, nullIfEmpty(reason), id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		if changed == 0 {
			return nil
		}
		return noteApproved(ctx, tx, id, byUser, at)
	})
}

// Reject transitions a host to `rejected`. Same shape as Approve.
// Callers should also revoke any cert linked to this host so the
// agent can't re-link by simply retrying — Reject only updates the
// approval flag.
func (r *HostRepo) Reject(ctx context.Context, id, byUser, reason string, at time.Time) error {
	res, err := checkedExec(ctx, r.db, `
		UPDATE hosts
		   SET approval_status = 'rejected',
		       hardware_uuid = NULL, hardware_serial = NULL, hardware_model = NULL, hardware_key = NULL,
		       approval_decided_at = ?,
		       approval_decided_by = ?,
		       approval_reason = ?
		 WHERE id = ?`,
		at.UTC(), byUser, nullIfEmpty(reason), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListPendingByProject returns every host in reach in a project still awaiting
// admin approval, oldest first so the operator works through the
// queue in arrival order. Drives the per-project approval drawer
// + the badge count on the top-bar.
func (r *HostRepo) ListPendingByProject(ctx context.Context, reach HostReach, projectID string) ([]*Host, error) {
	reached, args := reach.ofHosts()
	return r.query(ctx, `SELECT `+hostAllCols+` FROM hosts
		 WHERE project_id = ? AND approval_status = 'pending' AND archived_at IS NULL`+reached+`
		 ORDER BY first_seen_at ASC`, append([]any{projectID}, args...)...) //nolint:gosec // G202: constant fragments, values bound via args
}

// CountPendingByProject is a cheap COUNT(*) for the pending-approvals
// badge — avoids transferring all the rich-info columns when the UI
// only wants a number.
func (r *HostRepo) CountPendingByProject(ctx context.Context, reach HostReach, projectID string) (int, error) {
	var n int
	reached, args := reach.ofHosts()
	if err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM hosts
		 WHERE project_id = ? AND approval_status = 'pending'
		   AND archived_at IS NULL`+reached, append([]any{projectID}, args...)...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// nullIfInt / nullIfInt64 do the same for numeric columns — a zero
// means "not reported", which we want to persist as NULL rather than
// as a genuine 0 value.
func nullIfInt(n int) any {
	if n == 0 {
		return nil
	}
	return int64(n)
}

func nullIfInt64(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

// nullIfUint32 mirrors nullIfInt for unsigned 32-bit columns. Zero is
// a meaningful "not reported" sentinel for protocol_version (genuine
// versions start at 1), so we fold it to NULL rather than persisting
// it as a real zero.
func nullIfUint32(n uint32) any {
	if n == 0 {
		return nil
	}
	return int64(n)
}

// SetPluginSpecs persists the operator-chosen baseline as
// PluginSpec rows. Preserves version + granted_capabilities +
// config_overrides + schema_version per entry. Empty slice clears
// the column to "" (the reconciler then installs the default
// bundled system plugins).
func (r *HostRepo) SetPluginSpecs(ctx context.Context, hostID string, specs []PluginSpec) error {
	encoded, err := EncodePluginSpecs(specs)
	if err != nil {
		return err
	}
	value := ""
	if encoded != nil {
		s, _ := encoded.(string)
		value = s
	}
	res, err := r.db.ExecContext(ctx,
		`UPDATE hosts SET plugin_specs = ? WHERE id = ?`,
		nullableString(value), hostID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Archive hides a host from the lists and keeps its row and everything that
// belongs to it, such as recordings and scans. It is the only "delete" of a
// host: whoever clears a list does not decide to destroy evidence. Restore
// undoes it.
func (r *HostRepo) Archive(ctx context.Context, id, byUser, reason string, at time.Time) error {
	res, err := checkedExec(ctx, r.db, `
		UPDATE hosts
		   SET archived_at = ?,
		       archived_by_user = ?,
		       archived_reason = ?
		 WHERE id = ? AND archived_at IS NULL`,
		at.UTC(), nullIfEmpty(byUser), nullIfEmpty(reason), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		// Either no such host, or it was already archived. Both are
		// "nothing to do" for the caller; the handler distinguishes
		// them with a Get when it needs to.
		return ErrNotFound
	}
	return nil
}

// Remove archives a host and revokes every certificate of its agent, in one
// transaction. A host that is archived already only loses the certificates.
func (r *HostRepo) Remove(ctx context.Context, id, byUser, reason string, at time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	h, err := scanHostSingle(tx.QueryRowContext(ctx, `SELECT `+hostAllCols+` FROM hosts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE hosts
		   SET archived_at = ?, archived_by_user = ?, archived_reason = ?
		 WHERE id = ? AND archived_at IS NULL`,
		at.UTC(), nullIfEmpty(byUser), nullIfEmpty(reason), id); err != nil {
		return err
	}
	if _, err := revokeAgentCerts(ctx, tx, h.ProjectID, h.AgentID, byUser, "host removed", at.UTC()); err != nil {
		return err
	}
	// Gone for good: a working host is not offered to replace it.
	if _, err := tx.ExecContext(ctx, `
		UPDATE hosts SET conflict_host_id = NULL, conflict_field = NULL
		 WHERE conflict_host_id = ? AND approval_status = 'approved'`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Restore brings an archived host back into the fleet list, clearing
// the archive metadata so a later archive records its own actor and
// reason rather than inheriting the previous one.
func (r *HostRepo) Restore(ctx context.Context, id string) error {
	res, err := checkedExec(ctx, r.db, `
		UPDATE hosts
		   SET archived_at = NULL,
		       archived_by_user = NULL,
		       archived_reason = NULL
		 WHERE id = ? AND archived_at IS NOT NULL`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListArchivedByProject returns one page of the project's archived
// hosts, most recently archived first (then by id), and the cursor of
// the next page ("" on the last). Backs the "show archived" view an
// operator uses to find something to restore.
func (r *HostRepo) ListArchivedByProject(ctx context.Context, reach HostReach, projectID string, page PageOpts) ([]*Host, string, error) {
	reached, args := reach.ofHosts()
	q := `SELECT ` + hostAllCols + ` FROM hosts WHERE project_id = ? AND archived_at IS NOT NULL` + reached
	args = append([]any{projectID}, args...)
	after, afterArgs, err := afterTimeID(page.Cursor, "archived_at", "id")
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q += ` AND ` + after
		args = append(args, afterArgs...)
	}
	return queryPage(ctx, r.db, q+` ORDER BY archived_at DESC, id DESC`, args, page.Size(), scanHostRow,
		func(h *Host) []string { return []string{timeKey(*h.ArchivedAt), h.ID} })
}

const hostNameExpr = `COALESCE(NULLIF(primary_alias, ''), hostname, '')`

// Names are what the given hosts are called, by id: the alias, else the
// hostname. Hosts with neither, and unknown ids, are left out; archived
// hosts are not.
func (r *HostRepo) Names(ctx context.Context, ids []string) (map[string]string, error) {
	return queryNames(ctx, r.db, `SELECT id, `+hostNameExpr+` FROM hosts WHERE id IN `, ids)
}

// NamesByAgent is Names by AgentKey, for the hosts these agents run on.
func (r *HostRepo) NamesByAgent(ctx context.Context, agentIDs []string) (map[string]string, error) {
	return queryNames(ctx, r.db, `SELECT project_id || ' ' || agent_id, `+hostNameExpr+` FROM hosts WHERE agent_id IN `, agentIDs)
}

// AgentKey is an agent within a project: a host is named to those who
// see its own project only.
func AgentKey(projectID, agentID string) string { return projectID + " " + agentID }

// queryNames runs a query of (key, name) that ends in "id IN ".
func queryNames(ctx context.Context, db *sql.DB, q string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	in, args := inList(ids)
	rows, err := db.QueryContext(ctx, q+`(`+in+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("names: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key, name string
		if err := rows.Scan(&key, &name); err != nil {
			return nil, fmt.Errorf("names: %w", err)
		}
		if name != "" {
			out[key] = name
		}
	}
	return out, rows.Err()
}

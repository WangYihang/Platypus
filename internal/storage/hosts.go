package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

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

func (db *DB) Hosts() *HostRepo { return &HostRepo{db: db.Pool, of: db} }

type HostRepo struct {
	db *Pool
	of *DB // knows which agents are connected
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
	heard := r.of.heard(ctx)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []*Host{}
	for rows.Next() {
		h, err := heard.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (r *HostRepo) GetByID(ctx context.Context, id string) (*Host, error) {
	h, err := r.of.heard(ctx).scan(r.db.QueryRowContext(ctx, `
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
	h, err := r.of.heard(ctx).scan(r.db.QueryRowContext(ctx, `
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
		&egressIP, &publicIP, &publicIPv4, &publicIPv6, (*publicAddressList)(&h.PublicAddresses),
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

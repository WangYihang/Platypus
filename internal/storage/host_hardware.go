package storage

import (
	"cmp"
	"context"
	"database/sql"
	"time"

	"github.com/WangYihang/Platypus/internal/hardwareid"
)

// ChangeKindHardware and ChangeItemMachine are the kind and item of the change
// that says that a host runs on another machine now.
const (
	ChangeKindHardware = "hardware"
	ChangeItemMachine  = "machine"
)

// machineChangeEvery: two copies of an agent, on two machines, take turns.
const machineChangeEvery = 24 * time.Hour

// handOverTime is how long an old agent may still have been seen after the new
// one of the same machine enrolled.
const handOverTime = time.Hour

// hardwareConflict says whether field is one that hardwareTwin sets.
func hardwareConflict(field string) bool {
	return field == ConflictFieldHardwareID || field == ConflictFieldSerial
}

// HardwareConflict says whether h is marked for its hardware.
func (h *Host) HardwareConflict() bool { return hardwareConflict(h.ConflictField) }

// mergeHardware puts what ident says of the machine into merged, a copy of
// existing. If it is another machine, the host's changes get a row.
func mergeHardware(ctx context.Context, tx *sql.Tx, merged, existing *Host, ident *HostIdentity) error {
	was, is := existing.Hardware, ident.Hardware
	if was.Compare(is) == hardwareid.Different {
		merged.Hardware = is
		return noteOtherMachine(ctx, tx, existing, is, ident.SeenAt)
	}
	// What is missing says nothing.
	merged.Hardware = hardwareid.Values{
		UUID: cmp.Or(is.UUID, was.UUID), Serial: cmp.Or(is.Serial, was.Serial), Model: cmp.Or(is.Model, was.Model),
	}
	merged.HardwareMissing = ""
	if merged.Hardware.UUID == "" && merged.Hardware.Serial == "" {
		merged.HardwareMissing = cmp.Or(ident.HardwareMissing, existing.HardwareMissing)
	}
	return nil
}

func noteOtherMachine(ctx context.Context, tx *sql.Tx, h *Host, is hardwareid.Values, at time.Time) error {
	var recent int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_inventory_changes WHERE host_id = ? AND item = ? AND seen_at_unix > ?`,
		h.ID, ChangeItemMachine, at.Add(-machineChangeEvery).Unix()).Scan(&recent); err != nil || recent > 0 {
		return err
	}
	var details []ChangeDetail
	for _, d := range []ChangeDetail{
		{Field: "hardware_id", Before: h.Hardware.UUID, After: is.UUID, Private: true},
		{Field: "model", Before: h.Hardware.Model, After: is.Model},
		{Field: "serial", Before: h.Hardware.Serial, After: is.Serial, Private: true},
	} {
		if d.Before != d.After {
			details = append(details, d)
		}
	}
	src := AlertSource{HostID: h.ID, ProjectID: h.ProjectID, Source: ChangeKindHardware}
	if err := insertInventoryChanges(ctx, tx, src, at.Unix(), []InventoryChange{{
		Item: ChangeItemMachine, Change: ChangeChanged, ItemKey: ChangeItemMachine, Title: "Different machine",
		Severity: SeverityInfo, AfterAt: h.LastSeenAt.Unix(), Details: details,
	}}); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (?, ?, ?, 1)
		ON CONFLICT(host_id, source) DO UPDATE SET rev = alert_sources.rev + 1`, h.ID, AlertSourceMachine, h.ProjectID)
	return err
}

// hardwareTwin returns the host that h may be, installed again, by its
// hardware; nil for none. All others with the same hardware must have stopped
// before h came. Otherwise these are copies, or the vendor gives all its
// machines one value. A removed host cannot come back and does not count.
func hardwareTwin(ctx context.Context, q queryer, h *Host, onlineSince time.Time) (*Host, error) {
	key := h.Hardware.Key()
	if key == "" || h.ConflictKeptHostID != "" {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT `+hostAllCols+` FROM hosts
		WHERE project_id = ? AND id <> ? AND approval_status = 'approved'
		  AND (hardware_key = ? OR (hardware_serial = ? AND hardware_model = ?))
		  AND (archived_at IS NULL OR EXISTS (SELECT 1 FROM issued_certs c
		       WHERE c.project_id = hosts.project_id AND c.agent_id = hosts.agent_id AND c.revoked_at IS NULL))
		ORDER BY last_seen_at DESC, id`, h.ProjectID, h.ID, key, h.Hardware.Serial, h.Hardware.Model)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		twin, err := scanHostRow(rows)
		if err != nil {
			return nil, err
		}
		if twin.Hardware.Compare(h.Hardware) != hardwareid.Same {
			continue
		}
		// The rest was seen before this one.
		if twin.OnlineSince(onlineSince) || twin.LastSeenAt.After(h.FirstSeenAt.Add(handOverTime)) {
			return nil, nil
		}
		return twin, nil
	}
	return nil, rows.Err()
}

// HardwareTwin is hardwareTwin now, for a host that is marked with one.
func (r *HostRepo) HardwareTwin(ctx context.Context, h *Host, onlineSince time.Time) (*Host, error) {
	return hardwareTwin(ctx, r.db, h, onlineSince)
}

// checkTwin returns ErrReplacedOnline if h is marked for its hardware and that
// does not speak for target any more.
func checkTwin(ctx context.Context, tx *sql.Tx, h, target *Host, onlineSince time.Time) error {
	if !h.HardwareConflict() {
		return nil
	}
	twin, err := hardwareTwin(ctx, tx, h, onlineSince)
	if err == nil && (twin == nil || twin.ID != target.ID) {
		err = ErrReplacedOnline
	}
	return err
}

// noteReinstalled marks h as conflicting with the host that it perhaps is,
// installed again: the one with its hardware, else the one with the machine id
// that its agent reports. machineIDHolder is that host's id, "" if h can have the
// id, and nil if the agent did not report another one than before.
//
// Online hosts are marked too, as an old agent may still be about to stop.
// Whoever shows the mark asks HardwareTwin again.
func noteReinstalled(ctx context.Context, tx *sql.Tx, h *Host, machineIDHolder *string) error {
	if h.ApprovalStatus == HostApprovalPending && h.ConflictField != "" {
		return nil // it waits for a decision about that
	}
	twin, err := hardwareTwin(ctx, tx, h, never)
	if err != nil {
		return err
	}
	switch {
	case twin != nil && machineIDHolder == nil && twin.ID == h.ConflictHostID:
	case twin != nil && (machineIDHolder == nil || *machineIDHolder != twin.ID):
		h.ConflictHostID, h.ConflictField = twin.ID, ConflictFieldHardwareID
		if twin.Hardware.UUID == "" || h.Hardware.UUID == "" {
			h.ConflictField = ConflictFieldSerial
		}
	case machineIDHolder != nil:
		h.ConflictHostID, h.ConflictField = "", ""
		return noteMachineIDHolder(ctx, tx, h, *machineIDHolder)
	case hardwareConflict(h.ConflictField):
		h.ConflictHostID, h.ConflictField = "", ""
	}
	return nil
}

// noteMachineIDHolder marks h if it has no machine id because holder has it. On
// other hardware h is a clone of holder, and nobody has to decide.
func noteMachineIDHolder(ctx context.Context, tx *sql.Tx, h *Host, holder string) error {
	if holder == "" || h.MachineID != "" || holder == h.ConflictKeptHostID {
		return nil
	}
	other, err := scanHostSingle(tx.QueryRowContext(ctx, `SELECT `+hostAllCols+` FROM hosts WHERE id = ?`, holder))
	if err != nil {
		return err
	}
	if h.Hardware.Compare(other.Hardware) == hardwareid.Different {
		h.ConflictKeptHostID, h.ConflictKeptField = holder, ""
		return nil
	}
	h.ConflictHostID, h.ConflictField = holder, ConflictFieldMachineID
	return nil
}

// never as onlineSince: no host counts as online.
var never = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

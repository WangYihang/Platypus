package storage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

type conflictFixture struct {
	db     *storage.DB
	ctx    context.Context
	admin  *user.User
	proj   *storage.Project
	victim *storage.Host
}

// newConflictFixture: one approved host, m-victim, bound to agent-victim.
func newConflictFixture(t *testing.T) *conflictFixture {
	t.Helper()
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m-victim", Fingerprint: "m-victim",
		Hostname: "victim", SeenAt: time.Now().UTC(), AgentID: "agent-victim",
		InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatalf("seed victim: %v", err)
	}
	return &conflictFixture{db: db, ctx: ctx, admin: admin, proj: proj, victim: h}
}

func (f *conflictFixture) enroll(t *testing.T, agentID, machineID, fingerprint string, approval storage.HostApprovalStatus) *storage.Host {
	t.Helper()
	h, err := f.db.Hosts().Upsert(f.ctx, &storage.HostIdentity{
		ProjectID: f.proj.ID, MachineID: machineID, Fingerprint: fingerprint,
		Hostname: "newcomer", SeenAt: time.Now().UTC(), AgentID: agentID, InitialApproval: approval,
	})
	if err != nil {
		t.Fatalf("Upsert %s: %v", agentID, err)
	}
	return h
}

// assertVictimUntouched: the victim row is still the victim agent's,
// approved, with its identity.
func (f *conflictFixture) assertVictimUntouched(t *testing.T) {
	t.Helper()
	v, err := f.db.Hosts().GetByID(f.ctx, f.victim.ID)
	if err != nil {
		t.Fatalf("GetByID victim: %v", err)
	}
	if v.AgentID != "agent-victim" || v.ApprovalStatus != storage.HostApprovalApproved ||
		v.MachineID != "m-victim" || v.Hostname != "victim" || v.ConflictHostID != "" {
		t.Fatalf("victim row changed: %+v", v)
	}
	got, err := f.db.Hosts().GetByAgentID(f.ctx, "agent-victim")
	if err != nil || got.ID != f.victim.ID {
		t.Fatalf("victim agent resolves to %v, %v; want %s", got, err, f.victim.ID)
	}
}

// Another agent reporting an approved host's machine id gets a pending
// row of its own, marked as conflicting, even with an auto-approving
// token; the existing row is not re-bound.
func TestHostRepo_Upsert_OtherAgentMachineIDConflicts(t *testing.T) {
	f := newConflictFixture(t)
	h := f.enroll(t, "agent-new", "m-victim", "m-victim", storage.HostApprovalApproved)
	if h.ID == f.victim.ID {
		t.Fatal("the newcomer was bound to the existing host")
	}
	if h.ApprovalStatus != storage.HostApprovalPending {
		t.Fatalf("conflicting row approval = %s, want pending", h.ApprovalStatus)
	}
	if h.ConflictHostID != f.victim.ID || h.ConflictField != storage.ConflictFieldMachineID {
		t.Fatalf("conflict = %q/%q, want %s/machine_id", h.ConflictHostID, h.ConflictField, f.victim.ID)
	}
	if h.MachineID != "" || h.Fingerprint == "m-victim" {
		t.Fatalf("conflicting row took the victim's identifiers: %q / %q", h.MachineID, h.Fingerprint)
	}
	f.assertVictimUntouched(t)

	stored, err := f.db.Hosts().GetByAgentID(f.ctx, "agent-new")
	if err != nil || stored.ID != h.ID || stored.ConflictHostID != f.victim.ID {
		t.Fatalf("stored conflicting row: %+v, %v", stored, err)
	}
	pending, err := f.db.Hosts().ListPendingByProject(f.ctx, storage.AllHosts(), f.proj.ID)
	if err != nil || len(pending) != 1 || pending[0].ID != h.ID {
		t.Fatalf("pending queue = %v, %v; want the conflicting row", pending, err)
	}
}

// The same for a fingerprint-only identity (an agent without a
// platform machine id).
func TestHostRepo_Upsert_OtherAgentFingerprintConflicts(t *testing.T) {
	f := newConflictFixture(t)
	fp, err := f.db.Hosts().Upsert(f.ctx, &storage.HostIdentity{
		ProjectID: f.proj.ID, Fingerprint: "fp-abc", Hostname: "fponly",
		SeenAt: time.Now().UTC(), AgentID: "agent-fp", InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := f.enroll(t, "agent-new", "", "fp-abc", storage.HostApprovalPending)
	if h.ID == fp.ID || h.ConflictHostID != fp.ID || h.ConflictField != storage.ConflictFieldFingerprint {
		t.Fatalf("want a conflicting row on fingerprint, got %+v", h)
	}
	got, err := f.db.Hosts().GetByAgentID(f.ctx, "agent-fp")
	if err != nil || got.ID != fp.ID {
		t.Fatalf("fingerprint host re-bound: %+v, %v", got, err)
	}
}

// An archived host is not un-archived by another agent reporting it.
func TestHostRepo_Upsert_OtherAgentDoesNotUnarchive(t *testing.T) {
	f := newConflictFixture(t)
	if err := f.db.Hosts().Archive(f.ctx, f.victim.ID, f.admin.ID, "gone", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	h := f.enroll(t, "agent-new", "m-victim", "m-victim", storage.HostApprovalPending)
	if h.ID == f.victim.ID || h.ConflictHostID != f.victim.ID {
		t.Fatalf("want a conflicting row, got %+v", h)
	}
	v, err := f.db.Hosts().GetByID(f.ctx, f.victim.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.ArchivedAt == nil || v.AgentID != "agent-victim" {
		t.Fatalf("archived host changed: archived_at=%v agent=%s", v.ArchivedAt, v.AgentID)
	}
}

// The same agent keeps updating its own row: identity, rich fields and
// un-archiving, as before.
func TestHostRepo_Upsert_SameAgentUpdatesOwnRow(t *testing.T) {
	f := newConflictFixture(t)
	if err := f.db.Hosts().Archive(f.ctx, f.victim.ID, f.admin.ID, "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	h, err := f.db.Hosts().Upsert(f.ctx, &storage.HostIdentity{
		ProjectID: f.proj.ID, MachineID: "m-victim-2", Fingerprint: "m-victim-2", Hostname: "victim-renamed",
		SeenAt: time.Now().UTC(), AgentID: "agent-victim", Arch: "arm64",
	})
	if err != nil {
		t.Fatal(err)
	}
	if h.ID != f.victim.ID || h.MachineID != "m-victim-2" || h.Hostname != "victim-renamed" || h.Arch != "arm64" {
		t.Fatalf("own row not refreshed: %+v", h)
	}
	if h.ArchivedAt != nil || h.ApprovalStatus != storage.HostApprovalApproved || h.ConflictHostID != "" {
		t.Fatalf("own row state: archived=%v approval=%s conflict=%q", h.ArchivedAt, h.ApprovalStatus, h.ConflictHostID)
	}
}

// An agent refreshing its own row with another host's machine id keeps
// its stored identity rather than failing on the unique index.
func TestHostRepo_Upsert_OwnRowKeepsIdentityTakenByAnother(t *testing.T) {
	f := newConflictFixture(t)
	other := f.enroll(t, "agent-other", "m-other", "m-other", storage.HostApprovalApproved)
	h, err := f.db.Hosts().Upsert(f.ctx, &storage.HostIdentity{
		ProjectID: f.proj.ID, MachineID: "m-victim", Fingerprint: "m-victim", Hostname: "other-2",
		SeenAt: time.Now().UTC(), AgentID: "agent-other",
	})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if h.ID != other.ID || h.MachineID != "m-other" || h.Fingerprint != "m-other" || h.Hostname != "other-2" {
		t.Fatalf("own row = %+v; want identity kept, rich fields refreshed", h)
	}
	f.assertVictimUntouched(t)
}

// Approving a conflicting row makes it a host of its own.
func TestHostRepo_Approve_ClearsConflict(t *testing.T) {
	f := newConflictFixture(t)
	h := f.enroll(t, "agent-new", "m-victim", "m-victim", storage.HostApprovalPending)
	if err := f.db.Hosts().Approve(f.ctx, h.ID, f.admin.ID, "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	got, err := f.db.Hosts().GetByID(f.ctx, h.ID)
	if err != nil || got.ConflictHostID != "" || got.ConflictField != "" || got.ApprovalStatus != storage.HostApprovalApproved {
		t.Fatalf("approved conflicting row = %+v, %v", got, err)
	}
	// Its refresh keeps working although its machine id is taken.
	if _, err := f.db.Hosts().Upsert(f.ctx, &storage.HostIdentity{
		ProjectID: f.proj.ID, MachineID: "m-victim", Fingerprint: "m-victim",
		SeenAt: time.Now().UTC(), AgentID: "agent-new",
	}); err != nil {
		t.Fatalf("refresh after approve: %v", err)
	}
	f.assertVictimUntouched(t)
}

// An agent installed again after its host was removed gets the machine id once
// it is approved as a host of its own; from a host that was only archived, whose
// agent may come back, it does not.
func TestHostRepo_Upsert_IdentityOfARemovedHost(t *testing.T) {
	for name, end := range map[string]func(f *conflictFixture) error{
		"removed": func(f *conflictFixture) error {
			return f.db.Hosts().Remove(f.ctx, f.victim.ID, f.admin.ID, "", time.Now())
		},
		"archived": func(f *conflictFixture) error {
			return f.db.Hosts().Archive(f.ctx, f.victim.ID, f.admin.ID, "", time.Now())
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newConflictFixture(t)
			seedCert(t, f.db, f.proj.ID, "agent-victim", 1)
			if err := end(f); err != nil {
				t.Fatal(err)
			}
			again := func() *storage.Host {
				return f.enroll(t, "agent-new", "m-victim", "m-victim", storage.HostApprovalPending)
			}
			again()
			// Until an admin decides, it may still replace the old host.
			h := again()
			if h.MachineID != "" || h.ConflictHostID != f.victim.ID {
				t.Fatalf("waiting: %+v", h)
			}
			if err := f.db.Hosts().Approve(f.ctx, h.ID, f.admin.ID, "", time.Now()); err != nil {
				t.Fatal(err)
			}
			h = again()
			old, err := f.db.Hosts().GetByID(f.ctx, f.victim.ID)
			if err != nil {
				t.Fatal(err)
			}
			if removed := name == "removed"; (h.MachineID == "m-victim") != removed || (h.Fingerprint == "m-victim") != removed ||
				h.FingerprintFallback == removed || (old.MachineID == "") != removed || old.ArchivedAt == nil {
				t.Errorf("new %q %q, old %q %q", h.MachineID, h.Fingerprint, old.MachineID, old.Fingerprint)
			}
		})
	}
}

func seedCert(t *testing.T, db *storage.DB, projectID, agentID string, serial int64) {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.IssuedCerts().InsertTx(context.Background(), tx, &storage.IssuedCert{
		Serial: serial, ProjectID: projectID, AgentID: agentID, CertPEM: "c", PubKeyPEM: "k",
		IssuedAt: now, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IssuedReason: "enroll",
	}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// Replacing: the newcomer takes over the host's row, the pending row
// goes, the old agent's certificates are revoked.
func TestHostRepo_ReplaceWithConflicting(t *testing.T) {
	f := newConflictFixture(t)
	if err := f.db.Hosts().Archive(f.ctx, f.victim.ID, f.admin.ID, "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	seedCert(t, f.db, f.proj.ID, "agent-victim", 1)
	seedCert(t, f.db, f.proj.ID, "agent-new", 2)
	h := f.enroll(t, "agent-new", "m-victim", "m-victim", storage.HostApprovalPending)
	if err := f.db.HostPluginSettings().Save(f.ctx, &storage.HostPluginSettings{HostID: f.victim.ID, PluginID: "p", Settings: []byte(`{}`), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}

	res, err := f.db.Hosts().ReplaceWithConflicting(f.ctx, storage.HostReplace{ConflictingID: h.ID, TargetID: f.victim.ID, ByUser: f.admin.ID, Reason: "reinstalled", At: time.Now()})
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if res.OldAgentID != "agent-victim" || res.NewAgentID != "agent-new" || res.RemovedHostID != h.ID || res.RevokedCerts != 1 {
		t.Fatalf("result = %+v", res)
	}
	x := res.Host
	if x.ID != f.victim.ID || x.AgentID != "agent-new" || x.MachineID != "m-victim" || x.Hostname != "victim" ||
		x.ApprovalStatus != storage.HostApprovalApproved || x.ApprovalDecidedBy != f.admin.ID ||
		x.ArchivedAt != nil || x.FirstSeenAt.Unix() != f.victim.FirstSeenAt.Unix() {
		t.Fatalf("replaced host = %+v", x)
	}
	if _, err := f.db.Hosts().GetByID(f.ctx, h.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("pending row still there: %v", err)
	}
	if got, err := f.db.Hosts().GetByAgentID(f.ctx, "agent-new"); err != nil || got.ID != f.victim.ID {
		t.Fatalf("new agent resolves to %v, %v", got, err)
	}
	if _, err := f.db.Hosts().GetByAgentID(f.ctx, "agent-victim"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("old agent still resolves: %v", err)
	}
	old, err := f.db.IssuedCerts().Get(f.ctx, f.proj.ID, 1)
	if err != nil || old.RevokedAt == nil {
		t.Fatalf("old agent's cert not revoked: %+v, %v", old, err)
	}
	if nw, err := f.db.IssuedCerts().Get(f.ctx, f.proj.ID, 2); err != nil || nw.RevokedAt != nil {
		t.Fatalf("new agent's cert touched: %+v, %v", nw, err)
	}
	if left, err := f.db.HostPluginSettings().OfHost(f.ctx, f.victim.ID); err != nil || len(left) != 0 {
		t.Fatalf("the new machine has settings of the old one: %+v, %v", left, err)
	}
}

// Replace only along a recorded conflict.
func TestHostRepo_ReplaceWithConflicting_Refusals(t *testing.T) {
	f := newConflictFixture(t)
	plain := f.enroll(t, "agent-plain", "m-plain", "m-plain", storage.HostApprovalPending)
	if _, err := f.db.Hosts().ReplaceWithConflicting(f.ctx, storage.HostReplace{ConflictingID: plain.ID, TargetID: f.victim.ID, ByUser: f.admin.ID, At: time.Now()}); !errors.Is(err, storage.ErrNoHostConflict) {
		t.Fatalf("replace without conflict: %v, want ErrNoHostConflict", err)
	}
	h := f.enroll(t, "agent-new", "m-victim", "m-victim", storage.HostApprovalPending)
	if _, err := f.db.Hosts().ReplaceWithConflicting(f.ctx, storage.HostReplace{ConflictingID: h.ID, TargetID: plain.ID, ByUser: f.admin.ID, At: time.Now()}); !errors.Is(err, storage.ErrNoHostConflict) {
		t.Fatalf("replace of another host: %v, want ErrNoHostConflict", err)
	}
	if _, err := f.db.Hosts().ReplaceWithConflicting(f.ctx, storage.HostReplace{ConflictingID: h.ID, TargetID: "missing", ByUser: f.admin.ID, At: time.Now()}); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("replace of a missing host: %v, want ErrNotFound", err)
	}
	f.assertVictimUntouched(t)
}

// reinstalled is the working host of an agent that enrolled without a machine
// id and reports that of the victim now.
func (f *conflictFixture) reinstalled(t *testing.T) *storage.Host {
	t.Helper()
	f.enroll(t, "agent-new", "", "fp-agent-new", storage.HostApprovalApproved)
	return f.enroll(t, "agent-new", "m-victim", "m-victim", "")
}

func TestHostRepo_Upsert_ReinstalledHostIsMarked(t *testing.T) {
	for name, c := range map[string]struct {
		decide    func(f *conflictFixture, h *storage.Host) error
		conflict  bool
		machineID string
	}{
		"undecided": {func(*conflictFixture, *storage.Host) error { return nil }, true, ""},
		"both kept": {func(f *conflictFixture, h *storage.Host) error {
			return f.db.Hosts().Approve(f.ctx, h.ID, f.admin.ID, "", time.Now())
		}, false, ""},
		"other removed": {func(f *conflictFixture, _ *storage.Host) error {
			return f.db.Hosts().Remove(f.ctx, f.victim.ID, f.admin.ID, "", time.Now())
		}, false, "m-victim"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newConflictFixture(t)
			h := f.reinstalled(t)
			if h.ApprovalStatus != storage.HostApprovalApproved || h.ConflictHostID != f.victim.ID || h.ConflictField != storage.ConflictFieldMachineID {
				t.Fatalf("not marked: %+v", h)
			}
			f.assertVictimUntouched(t)
			if err := c.decide(f, h); err != nil {
				t.Fatal(err)
			}
			stored, err := f.db.Hosts().GetByID(f.ctx, h.ID)
			if err != nil || (stored.ConflictHostID != "") != c.conflict {
				t.Fatalf("after the decision: conflict %q, %v", stored.ConflictHostID, err)
			}
			// The next connection does not bring it back.
			if h = f.enroll(t, "agent-new", "m-victim", "m-victim", ""); (h.ConflictHostID != "") != c.conflict || h.MachineID != c.machineID {
				t.Fatalf("connected again: conflict %q, machine id %q", h.ConflictHostID, h.MachineID)
			}
			if got := h.MachineIDHolder(); (got == f.victim.ID) != (c.machineID == "") {
				t.Fatalf("holder of the machine id = %q", got)
			}
		})
	}
}

func TestHostRepo_ReplaceWithConflicting_WorkingHost(t *testing.T) {
	f := newConflictFixture(t)
	h := f.reinstalled(t)
	now := time.Now().UTC()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.db.ExecContext(f.ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.Sessions().Insert(f.ctx, &storage.Session{ID: "s1", ProjectID: f.proj.ID, HostID: h.ID, ConnectedAt: now}); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO terminal_recordings (id, project_id, host_id, file_path, started_at) VALUES ('r1', ?, ?, 'r1.cast', ?)`, f.proj.ID, h.ID, now)
	exec(`INSERT INTO bulk_tasks (id, project_id, kind, title, request, max_concurrency, created_by, created_at) VALUES ('t1', ?, 'k', 't', '{}', 1, 'u', 0)`, f.proj.ID)
	exec(`INSERT INTO bulk_task_hosts (task_id, seq, host_id, agent_id, state) VALUES ('t1', 0, ?, 'agent-new', 'queued')`, h.ID)

	replace := func(onlineSince time.Time) error {
		_, err := f.db.Hosts().ReplaceWithConflicting(f.ctx, storage.HostReplace{
			ConflictingID: h.ID, TargetID: f.victim.ID, ByUser: f.admin.ID, At: now, OnlineSince: onlineSince,
		})
		return err
	}
	if err := replace(now.Add(-time.Minute)); !errors.Is(err, storage.ErrReplacedOnline) {
		t.Fatalf("other host online: %v", err)
	}
	if err := replace(now.Add(time.Minute)); !errors.Is(err, storage.ErrHostInTask) {
		t.Fatalf("in a bulk task: %v", err)
	}
	exec(`UPDATE bulk_task_hosts SET state = 'done'`)
	if err := replace(now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err := f.db.Hosts().GetByAgentID(f.ctx, "agent-new")
	if err != nil || got.ID != f.victim.ID || got.MachineID != "m-victim" {
		t.Fatalf("host of the new agent = %+v, %v", got, err)
	}
	for _, table := range []string{"sessions", "terminal_recordings"} {
		var host string
		if err := f.db.QueryRowContext(f.ctx, `SELECT host_id FROM `+table).Scan(&host); err != nil || host != f.victim.ID {
			t.Errorf("%s: host %q, %v", table, host, err)
		}
	}
}

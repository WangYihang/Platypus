package storage_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// issuedCertFixture: a project with certificates of two agents.
type issuedCertFixture struct {
	db    *storage.DB
	ctx   context.Context
	admin *user.User
	proj  *storage.Project
}

func newIssuedCertFixture(t *testing.T) *issuedCertFixture {
	t.Helper()
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	return &issuedCertFixture{db: db, ctx: context.Background(), admin: admin, proj: seedProject(t, db, "prod", "Production", admin)}
}

func (f *issuedCertFixture) insert(t *testing.T, serial int64, agentID, pubKey string) {
	t.Helper()
	tx, err := f.db.BeginTx(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := f.db.IssuedCerts().InsertTx(f.ctx, tx, &storage.IssuedCert{
		Serial: serial, ProjectID: f.proj.ID, AgentID: agentID, CertPEM: "c", PubKeyPEM: pubKey,
		IssuedAt: now, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IssuedReason: "enroll",
	}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func (f *issuedCertFixture) lock(serial int64, agentID string) error {
	tx, err := f.db.BeginTx(f.ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	return f.db.IssuedCerts().LockActiveTx(f.ctx, tx, f.proj.ID, serial, agentID)
}

func (f *issuedCertFixture) revoked(t *testing.T, serial int64) bool {
	t.Helper()
	c, err := f.db.IssuedCerts().Get(f.ctx, f.proj.ID, serial)
	if err != nil {
		t.Fatalf("Get %d: %v", serial, err)
	}
	return c.RevokedAt != nil
}

// LockActiveTx finds only an unrevoked certificate of the named agent.
func TestIssuedCerts_LockActiveTx(t *testing.T) {
	f := newIssuedCertFixture(t)
	f.insert(t, 1, "agent-a", "key-a")
	f.insert(t, 2, "agent-a", "key-a")
	if err := f.db.IssuedCerts().Revoke(f.ctx, f.proj.ID, 2, f.admin.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.lock(1, "agent-a"); err != nil {
		t.Fatalf("active certificate: %v", err)
	}
	for name, c := range map[string]struct {
		serial int64
		agent  string
	}{
		"revoked": {2, "agent-a"}, "unknown": {99, "agent-a"}, "other agent": {1, "agent-b"},
	} {
		if err := f.lock(c.serial, c.agent); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", name, err)
		}
	}
}

// LockActiveTx refuses a certificate that a newer unrevoked
// certificate of the same key has renewed; a revoked renewal or one of
// another key does not count.
func TestIssuedCerts_LockActiveTx_Superseded(t *testing.T) {
	f := newIssuedCertFixture(t)
	f.insert(t, 1, "agent-a", "key-a")
	f.insert(t, 2, "agent-a", "key-other")
	if err := f.lock(1, "agent-a"); err != nil {
		t.Fatalf("other key's newer certificate: %v", err)
	}
	f.insert(t, 3, "agent-a", "key-a")
	if err := f.lock(1, "agent-a"); !errors.Is(err, storage.ErrCertSuperseded) {
		t.Fatalf("renewed certificate: %v, want ErrCertSuperseded", err)
	}
	if err := f.lock(3, "agent-a"); err != nil {
		t.Fatalf("newest certificate: %v", err)
	}
	if err := f.db.IssuedCerts().Revoke(f.ctx, f.proj.ID, 3, f.admin.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.lock(1, "agent-a"); err != nil {
		t.Fatalf("renewal revoked: %v", err)
	}
}

// LatestActiveForKey is the highest unrevoked serial of the agent's key.
func TestIssuedCerts_LatestActiveForKey(t *testing.T) {
	f := newIssuedCertFixture(t)
	f.insert(t, 1, "agent-a", "key-a")
	f.insert(t, 2, "agent-a", "key-a")
	f.insert(t, 3, "agent-a", "key-a")
	f.insert(t, 4, "agent-a", "key-other")
	f.insert(t, 5, "agent-b", "key-a")
	if err := f.db.IssuedCerts().Revoke(f.ctx, f.proj.ID, 3, f.admin.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	c, err := f.db.IssuedCerts().LatestActiveForKey(f.ctx, f.proj.ID, "agent-a", "key-a")
	if err != nil || c.Serial != 2 {
		t.Fatalf("LatestActiveForKey = %+v, %v; want serial 2", c, err)
	}
	if _, err := f.db.IssuedCerts().LatestActiveForKey(f.ctx, f.proj.ID, "agent-c", "key-a"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown agent: %v, want ErrNotFound", err)
	}
}

// RevokeKey revokes the certificate and the unrevoked certificates of
// the same agent and key, and nothing else.
func TestIssuedCerts_RevokeKey(t *testing.T) {
	f := newIssuedCertFixture(t)
	f.insert(t, 1, "agent-a", "key-a")
	f.insert(t, 2, "agent-a", "key-a") // renewal of 1
	f.insert(t, 3, "agent-a", "key-a") // renewal of 2
	f.insert(t, 4, "agent-a", "key-old")
	f.insert(t, 5, "agent-b", "key-a")
	got, err := f.db.IssuedCerts().RevokeKey(f.ctx, f.proj.ID, 2, f.admin.ID, "compromised", time.Now())
	if err != nil {
		t.Fatalf("RevokeKey: %v", err)
	}
	slices.Sort(got)
	if !slices.Equal(got, []int64{1, 2, 3}) {
		t.Fatalf("revoked serials %v, want [1 2 3]", got)
	}
	for serial, want := range map[int64]bool{1: true, 2: true, 3: true, 4: false, 5: false} {
		if r := f.revoked(t, serial); r != want {
			t.Errorf("serial %d revoked=%v, want %v", serial, r, want)
		}
	}
	c, _ := f.db.IssuedCerts().Get(f.ctx, f.proj.ID, 3)
	if c.RevokedByUser != f.admin.ID || c.RevokedReason != "compromised" {
		t.Fatalf("sibling revocation not attributed: %+v", c)
	}

	// Again: idempotent, nothing more to sweep.
	got, err = f.db.IssuedCerts().RevokeKey(f.ctx, f.proj.ID, 2, f.admin.ID, "", time.Now())
	if err != nil || !slices.Equal(got, []int64{2}) {
		t.Fatalf("second RevokeKey: %v, %v", got, err)
	}
	if _, err := f.db.IssuedCerts().RevokeKey(f.ctx, f.proj.ID, 99, f.admin.ID, "", time.Now()); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown serial: %v, want ErrNotFound", err)
	}
}

// A replica whose clock is ahead issued the certificate: the host is removed all
// the same, and the certificate is revoked at its issued_at.
func TestHostRepo_Remove_CertificateIssuedLater(t *testing.T) {
	f := newIssuedCertFixture(t)
	h := mustUpsertHost(t, f.db, &storage.HostIdentity{ProjectID: f.proj.ID, AgentID: "agent-a", MachineID: "m1", Hostname: "h1"})
	f.insert(t, 1, "agent-a", "key-a")
	if err := f.db.Hosts().Remove(f.ctx, h.ID, f.admin.ID, "", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	c, err := f.db.IssuedCerts().Get(f.ctx, f.proj.ID, 1)
	if err != nil || c.RevokedAt == nil || !c.RevokedAt.Equal(c.IssuedAt) {
		t.Fatalf("certificate %+v, %v", c, err)
	}
}

// The agent renews its certificate while its host is removed: the new one is
// revoked too.
func TestHostRepo_Remove_DuringARenewal(t *testing.T) {
	if !storage.OnPostgres() {
		t.Skip("SQLite has one writer at a time")
	}
	f := newIssuedCertFixture(t)
	h := mustUpsertHost(t, f.db, &storage.HostIdentity{ProjectID: f.proj.ID, AgentID: "agent-a", MachineID: "m1", Hostname: "h1"})
	f.insert(t, 1, "agent-a", "key-a")
	tx, err := f.db.BeginTx(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	if err := errors.Join(f.db.IssuedCerts().LockActiveTx(f.ctx, tx, f.proj.ID, 1, "agent-a"),
		f.db.IssuedCerts().InsertTx(f.ctx, tx, &storage.IssuedCert{
			Serial: 2, ProjectID: f.proj.ID, AgentID: "agent-a", CertPEM: "c", PubKeyPEM: "key-a",
			IssuedAt: now, NotBefore: now, NotAfter: now.Add(time.Hour), IssuedReason: "rotation",
		})); err != nil {
		t.Fatal(err)
	}
	removed := make(chan error, 1)
	go func() { removed <- f.db.Hosts().Remove(f.ctx, h.ID, f.admin.ID, "", time.Now()) }()
	for waiting := 0; waiting == 0; time.Sleep(5 * time.Millisecond) {
		select {
		case err := <-removed:
			t.Fatalf("did not wait for the renewal: %v", err)
		default:
		}
		if err := f.db.QueryRowContext(f.ctx, `
			SELECT COUNT(*) FROM pg_stat_activity
			 WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tx.Commit(), <-removed); err != nil {
		t.Fatal(err)
	}
	if !f.revoked(t, 1) || !f.revoked(t, 2) {
		t.Errorf("revoked: %v, the renewed one: %v", f.revoked(t, 1), f.revoked(t, 2))
	}
}

// A row without a recorded key revokes alone.
func TestIssuedCerts_RevokeKey_NoKey(t *testing.T) {
	f := newIssuedCertFixture(t)
	f.insert(t, 1, "agent-a", "")
	f.insert(t, 2, "agent-a", "")
	got, err := f.db.IssuedCerts().RevokeKey(f.ctx, f.proj.ID, 1, f.admin.ID, "", time.Now())
	if err != nil || !slices.Equal(got, []int64{1}) {
		t.Fatalf("RevokeKey: %v, %v", got, err)
	}
	if f.revoked(t, 2) {
		t.Fatal("a certificate without a key was swept")
	}
}

// RecordRenewed adds the row once, never over another one, and not when the
// certificate that vouches for it is revoked.
func TestIssuedCerts_RecordRenewed(t *testing.T) {
	f := newIssuedCertFixture(t)
	f.insert(t, 1, "agent-a", "key-a")
	f.insert(t, 7, "agent-b", "key-b")
	known, err := f.db.IssuedCerts().Get(f.ctx, f.proj.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	record := func(serial int64) (bool, error) {
		c := *known
		c.Serial = serial
		return f.db.IssuedCerts().RecordRenewed(f.ctx, known, &c)
	}
	for _, step := range []struct {
		name   string
		serial int64
		want   bool
	}{{"another agent's serial", 7, false}, {"new", 5, true}, {"again", 5, false}} {
		if got, err := record(step.serial); err != nil || got != step.want {
			t.Fatalf("%s: %v, %v; want %v", step.name, got, err, step.want)
		}
	}
	if _, err := f.db.IssuedCerts().RevokeKey(f.ctx, f.proj.ID, 1, f.admin.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if ok, err := record(6); ok || !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("known certificate revoked: %v, %v; want ErrNotFound", ok, err)
	}
}

package cluster

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// formatReplica is one replica's database handle and node, heartbeating
// by hand. formats nil is the current build; empty plays a release that
// reads none of the gated formats.
func formatReplica(t *testing.T, path, id string, formats []string) (*storage.DB, *Node) {
	t.Helper()
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	n, err := New(db, core.NewAgentLinkService(), LocalBus{}, Config{
		ReplicaID: id, Advertise: "127.0.0.1:1", Secret: []byte("0123456789abcdef0123456789abcdef-secret"),
		Heartbeat: time.Second, Formats: formats,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := n.heartbeat(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db, n
}

// saveEnv stores a large snapshot through db and returns the encoding
// the row was written with.
func saveEnv(t *testing.T, db *storage.DB, host *storage.Host, seq int) string {
	t.Helper()
	ctx := context.Background()
	payload := `{"seq":` + strings.Repeat(" ", 600) + string(rune('0'+seq)) + `}`
	if err := db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
		HostID: host.ID, ProjectID: host.ProjectID, CollectedAtUnix: 1, UpdatedAtUnix: 1, Payload: []byte(payload),
	}); err != nil {
		t.Fatal(err)
	}
	var enc string
	if err := db.QueryRowContext(ctx, `SELECT payload_encoding FROM host_env_snapshots WHERE host_id = ?`, host.ID).
		Scan(&enc); err != nil {
		t.Fatal(err)
	}
	return enc
}

func seedFormatHost(t *testing.T, db *storage.DB) *storage.Host {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	u := &user.User{ID: "u1", Username: "admin", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: now}
	if err := db.Users().Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	p := &storage.Project{ID: "p1", Name: "P", Slug: "p", CreatedAt: now, CreatedBy: u.ID}
	if err := db.Projects().Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: p.ID, MachineID: "m1", Fingerprint: "fp1", Hostname: "h1", OS: "linux", SeenAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestFormatReady_WaitsForEveryReplica(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	ctx := context.Background()
	dbNew, nodeNew := formatReplica(t, path, "platypus-0", nil)
	_, nodeOld := formatReplica(t, path, "platypus-1", []string{})

	host := seedFormatHost(t, dbNew)

	// Mixed versions: the new replica writes plain JSON.
	if nodeNew.FormatReady(ctx, storage.FormatEnvGzip) {
		t.Fatal("ready while an older replica is live")
	}
	if enc := saveEnv(t, dbNew, host, 1); enc != "" {
		t.Fatalf("mixed replicas wrote encoding %q, want plain", enc)
	}

	// The older replica is replaced by the new release under the same
	// id: every live replica reads the format.
	nodeOld.Close(ctx)
	_, _ = formatReplica(t, path, "platypus-1", nil)
	nodeNew.formatsAt = time.Time{} // drop the cached rows
	if !nodeNew.FormatReady(ctx, storage.FormatEnvGzip) {
		t.Fatal("not ready once every replica reads the format")
	}
	if enc := saveEnv(t, dbNew, host, 2); enc != "gzip+base64" {
		t.Fatalf("all new replicas wrote encoding %q, want gzip", enc)
	}

	// An older server restarting under that id refreshes the row
	// without touching the formats columns: its row no longer counts.
	if _, err := dbNew.ExecContext(ctx, `UPDATE server_replicas SET boot_id = 'older' WHERE id = 'platypus-1'`); err != nil {
		t.Fatal(err)
	}
	nodeNew.formatsAt = time.Time{}
	if nodeNew.FormatReady(ctx, storage.FormatEnvGzip) {
		t.Fatal("ready on a row an older server refreshed")
	}
}

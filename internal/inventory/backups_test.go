package inventory

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostbackups"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func addBackupCheck(t *testing.T, db *storage.DB, c *storage.BackupCheck) *storage.BackupCheck {
	t.Helper()
	c.ProjectID, c.Name, c.MaxAgeSec = "p1", c.Target(), 26*3600
	if _, err := db.ExecContext(context.Background(), `UPDATE hosts SET approval_status = 'approved'`); err != nil {
		t.Fatal(err)
	}
	if err := db.Backups().Save(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCollectBackups(t *testing.T) {
	ctx := context.Background()
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-backups"
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	dump := addBackupCheck(t, db, &storage.BackupCheck{Path: "/backup/db/*"})
	huge := addBackupCheck(t, db, &storage.BackupCheck{Path: "/huge/*"})
	timer := addBackupCheck(t, db, &storage.BackupCheck{Unit: "backup.timer"})
	now := time.Now().Unix()

	var asked []string
	files := func(size int64) func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		return func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
			var req struct {
				Checks []struct{ Path string }
			}
			if err := json.Unmarshal(pc.GetPayload(), &req); err != nil || pc.GetPluginId() != FilesPluginID || pc.GetMethod() != "newest_files" {
				t.Errorf("asked %s %s %s, %v", pc.GetPluginId(), pc.GetMethod(), pc.GetPayload(), err)
			}
			for _, c := range req.Checks {
				asked = append(asked, c.Path)
			}
			// It has time for one of them in a call.
			if req.Checks[0].Path == huge.Path {
				return pluginResp(item{"items": []item{{"status": "too_many", "message": "more than 100 directories"}}})
			}
			return pluginResp(item{"items": []item{{"status": "ok", "matched": 1, "files": []item{
				{"path": "/backup/db/a.gz", "size": size, "mtime_unix": now - 3600},
			}}}})
		}
	}
	collect := func(handle func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse) error {
		t.Helper()
		_, _, err := RefreshAudit(ctx, fakePluginAgent(t, host.AgentID, handle), db, host, storage.InventoryKindBackups, storage.InventoryTriggerManual)
		return err
	}
	result := func(c *storage.BackupCheck) string {
		t.Helper()
		it, err := db.HostAudits(storage.InventoryKindBackups).Named(ctx, host.ID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		var b hostbackups.Backup
		if err := json.Unmarshal(it.Item.(json.RawMessage), &b); err != nil || b.State != it.Type {
			t.Fatalf("%s: %v", it.Item, err)
		}
		return strings.TrimSpace(b.State + " " + b.Problem + b.Why)
	}
	want := func(step string, results map[*storage.BackupCheck]string) {
		t.Helper()
		for c, w := range results {
			if got := result(c); got != w {
				t.Errorf("%s: %s is %q, want %q", step, c.Name, got, w)
			}
		}
	}

	if err := collect(files(0)); err != nil {
		t.Fatal(err)
	}
	want("first", map[*storage.BackupCheck]string{dump: "problem backup_empty", huge: "unchecked over_limit", timer: "unchecked no_services"})
	if got := strings.Join(asked, " "); got != "/backup/db/* /huge/* /huge/*" {
		t.Errorf("asked for %s", got)
	}

	// A timer has the result of what it starts.
	if _, _, err := RefreshAudit(ctx, fakePluginAgent(t, host.AgentID, auditAgent(hostServices, item{"manager": "systemd", "items": []item{
		{"name": "backup.timer", "load": "loaded", "active": "active", "triggers": "backup.service"},
		{"name": "backup.service", "load": "loaded", "active": "inactive", "result": "success", "exit_code": 0, "exited_at_unix": now - 30*3600},
	}})), db, host, storage.InventoryKindServices, storage.InventoryTriggerManual); err != nil {
		t.Fatal(err)
	}
	if err := collect(files(9)); err != nil {
		t.Fatal(err)
	}
	want("second", map[*storage.BackupCheck]string{dump: "good", timer: "problem backup_old"})
	history, _, err := db.Backups().Files(ctx, host.ID, dump.ID, storage.PageOpts{})
	if err != nil || len(history) != 1 || history[0].MadeAtUnix != now-3600 {
		t.Errorf("history = %+v, %v", history, err)
	}

	// An old plugin: said in words, and nothing is called good or repaired.
	if err := collect(func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		return &v2pb.PluginCallResponse{Error: "method_not_declared: newest_files"}
	}); err != nil {
		t.Fatal(err)
	}
	want("old plugin", map[*storage.BackupCheck]string{dump: "unchecked plugin", timer: "problem backup_old"})

	// A look-only host does not look for files; what its services say still counts.
	if err := collect(func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		return &v2pb.PluginCallResponse{Error: "host_look_only: this host is set to look only"}
	}); err != nil {
		t.Fatal(err)
	}
	want("look only", map[*storage.BackupCheck]string{dump: "unchecked look_only", timer: "problem backup_old"})

	// A call that failed is a failed collection, which leaves all as it was.
	if err := collect(func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		return &v2pb.PluginCallResponse{Error: "boom"}
	}); err == nil {
		t.Error("a failed call was taken for a result")
	}
	want("failed", map[*storage.BackupCheck]string{timer: "problem backup_old"})
}

// A host is asked only when a check applies to it, and soon after somebody
// changed one.
func TestBackupsAreCollectedForChecks(t *testing.T) {
	db, host := newInventoryTestDB(t)
	ctx := context.Background()
	setAgent(t, db, host, "agent-a")
	now := time.Unix(2_000_000_000, 0)
	ran := 0
	s := &Scheduler{
		db: db, settings: fixedInterval(24 * time.Hour), logger: discardLogger(),
		lanes: []lane{{kinds: []string{storage.InventoryKindBackups}, concurrency: 1}}, now: func() time.Time { return now },
		connected: func() []string { return []string{"agent-a"} },
		collect: func(_ context.Context, h *storage.Host, kind, trigger string) error {
			ran++
			return db.InventoryStatuses().Record(ctx, h.ID, h.ProjectID, kind, trigger, now.Unix(), "", nil)
		},
	}
	sweep := func(step string, want int) {
		t.Helper()
		now = now.Add(time.Minute)
		if ran = 0; s.Sweep(ctx) != want || ran != want {
			t.Errorf("%s: ran %d, want %d", step, ran, want)
		}
	}
	sweep("no check", 0)
	c := addBackupCheck(t, db, &storage.BackupCheck{Path: "/b/*", Tag: "role=db"})
	sweep("a check for other hosts", 0)
	if Wanted(ctx, db, host.ID, storage.InventoryKindBackups) || !Wanted(ctx, db, host.ID, storage.InventoryKindEnv) {
		t.Error("backups are wanted without a check that applies")
	}
	c.Tag = ""
	addBackupCheck(t, db, c)
	sweep("a check", 1)
	sweep("just looked", 0)
	c.UpdatedAtUnix = now.Unix() + 1
	addBackupCheck(t, db, c)
	sweep("a changed check", 1)
	sweep("just looked again", 0)
}

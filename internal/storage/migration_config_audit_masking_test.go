package storage

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
)

// The migration lists the stored results that may show a password, and
// MaskStored takes each off the list once.
func TestMigrationConfigAuditMasking(t *testing.T) {
	url := rollingURL(t)
	old, err := openURLWith(url, migrationsBefore(t, "000106"))
	must(t, err)
	ctx := context.Background()
	exec := func(db *DB, stmt string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, stmt, args...)
		must(t, err)
	}
	exec(old, `INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('u', 'u', 'x', 'admin', CURRENT_TIMESTAMP)`)
	exec(old, `INSERT INTO projects (id, name, slug, created_at, created_by) VALUES ('p', 'p', 'p', CURRENT_TIMESTAMP, 'u')`)
	exec(old, `INSERT INTO hosts (id, project_id, agent_id, fingerprint, fingerprint_fallback, hostname, os, first_seen_at, last_seen_at)
		VALUES ('h', 'p', 'a', 'm', 0, 'h', 'linux', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	// More than one batch, and each kind of row.
	leaks := []*ConfigLeak{
		{ID: "history", AuditorID: "shell.history", Location: "/root/.bash_history:3", MatchRedacted: "mysql -phunter2 shop"},
		{ID: "env", AuditorID: "env.process", Location: "pid=1 env=hunter2", MatchRedacted: "http****host"},
		{ID: "masked", AuditorID: "shell.history", Location: "/root/.bash_history:4", MatchRedacted: "AKIA****WXYZ"},
		{ID: "other", AuditorID: "webapp.config", Location: "/srv/hunter2/.env:1", MatchRedacted: "DB_P****word"},
	}
	for i := range maskBatch {
		leaks = append(leaks, &ConfigLeak{ID: fmt.Sprintf("more-%03d", i), AuditorID: "shell.history", MatchRedacted: "-phunter2"})
	}
	must(t, old.ConfigAudits().Save(ctx, &ConfigAudit{ID: "audit", ProjectID: "p", HostID: "h", StartedAtUnix: 7, AuditorsJSON: "[]"}, leaks))
	for id, j := range map[string]struct{ plugin, result string }{
		"audit":  {"com.platypus.sys-config-audit", `{"match":"hunter2"}`},
		"clean":  {"com.platypus.sys-config-audit", `{"match":"none"}`},
		"other":  {"com.example.x", `{"match":"hunter2"}`},
		"no-yet": {"com.platypus.sys-config-audit", ""},
	} {
		exec(old, `INSERT INTO resumable_jobs (id, project_id, host_id, agent_id, plugin_id, method, state, next_run_at, created_at, updated_at)
			VALUES (?, 'p', ?, ?, ?, 'config_audit', 'done', 0, 1, 1)`, id, "h", "agent-"+id, j.plugin)
		if j.result != "" {
			exec(old, `UPDATE resumable_jobs SET result = ? WHERE id = ?`, []byte(j.result), id)
		}
	}
	must(t, old.Close())

	db, err := openURLWith(url, migrationsFS)
	must(t, err)
	t.Cleanup(func() { _ = db.Close() })
	exec(db, `DELETE FROM host_config_leaks WHERE id = 'more-000'`) // gone since
	mask := func() int {
		t.Helper()
		n, err := db.ConfigAudits().MaskStored(ctx,
			func(s string) string { return strings.ReplaceAll(s, "hunter2", "[redacted]") },
			func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("hunter2"), []byte("[redacted]")) })
		must(t, err)
		return n
	}
	if n := mask(); n != maskBatch-1+3 {
		t.Errorf("changed %d results", n)
	}
	audit, got, err := db.ConfigAudits().GetAudit(ctx, "audit")
	must(t, err)
	if len(got) != len(leaks)-1 || audit.StartedAtUnix != 7 {
		t.Errorf("%d findings at %d", len(got), audit.StartedAtUnix)
	}
	want := map[string]string{
		"history": "/root/.bash_history:3 mysql -p[redacted] shop",
		"env":     "pid=1 env=[redacted] http****host",
		"masked":  "/root/.bash_history:4 AKIA****WXYZ",
		"other":   "/srv/hunter2/.env:1 DB_P****word",
	}
	for _, l := range got {
		if w, ok := want[l.ID]; ok && l.Location+" "+l.MatchRedacted != w || !ok && l.MatchRedacted != "-p[redacted]" {
			t.Errorf("%s: %s %s", l.ID, l.Location, l.MatchRedacted)
		}
	}
	for id, w := range map[string]string{
		"audit": `{"match":"[redacted]"}`, "clean": `{"match":"none"}`, "other": `{"match":"hunter2"}`, "no-yet": "",
	} {
		job, err := db.ResumableJobs().Get(ctx, id)
		must(t, err)
		if string(job.Result) != w {
			t.Errorf("job %s: %s", id, job.Result)
		}
	}
	if n := mask(); n != 0 {
		t.Errorf("the second run changed %d results", n)
	}
}

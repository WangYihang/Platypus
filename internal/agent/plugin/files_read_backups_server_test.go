package plugin_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostbackups"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The server looks for backups with the real plugin and stores how they are.
func TestBackups_CollectedByServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	const agent = "agent-backups"
	reg, dir := sourceSysFilesRead(t), t.TempDir()
	db, host := serverWithHost(t, agent)
	if err := db.Hosts().Approve(t.Context(), host.ID, "", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	want := map[string]string{}
	check := func(name, wanted string, sizes ...int) {
		t.Helper()
		// The newest file is an hour old, the others a day more each.
		for i, size := range sizes {
			path := filepath.Join(dir, name, string(rune('a'+i))+".gz")
			mustWrite(t, path, make([]byte, size))
			at := now.Add(-time.Hour - 24*time.Hour*time.Duration(i))
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}
		c := &storage.BackupCheck{ProjectID: "p1", Name: name, Path: filepath.Join(dir, name, "*.gz"), MaxAgeSec: 26 * 3600}
		if err := db.Backups().Save(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		want[name] = wanted
	}
	check("good", "good", 100, 90, 95, 105)
	check("small", "backup_small", 10, 90, 95, 105)
	check("empty", "backup_empty", 0, 90)
	check("never", "absent")
	if _, _, err := inventory.RefreshAudit(t.Context(), serveRegistry(t, reg, agent), db, host, storage.InventoryKindBackups, storage.InventoryTriggerManual); err != nil {
		t.Fatal(err)
	}
	found, err := db.Backups().OfHost(t.Context(), host.ID)
	if err != nil || len(found) != len(want) {
		t.Fatalf("%d results, %v", len(found), err)
	}
	problems := map[string]string{}
	list, _, err := db.Problems().List(t.Context(), storage.AllHosts(), storage.ProblemFilter{ProjectID: "p1"}, false, storage.PageOpts{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		problems[p.Name] = p.Problem
	}
	for _, r := range found {
		got := r.State
		if got == hostbackups.StateProblem {
			got = problems[r.Check.Name]
		}
		if got != want[r.Check.Name] {
			t.Errorf("%s: %q, want %q: %s", r.Check.Name, got, want[r.Check.Name], r.Details)
		}
	}
}

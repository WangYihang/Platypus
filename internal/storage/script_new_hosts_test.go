package storage_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// A host has one run of the script, by whichever server stores it first. It is
// new again only when nothing was sent to it.
func TestScriptNewHosts(t *testing.T) {
	t.Setenv(cryptobox.EnvVar, strings.Repeat("5a", 32))
	db := storagetest.OpenDB(t)
	fleet := storagetest.SeedFleet(t, db, 1, 1)
	ctx, repo, tasks, pid, now := t.Context(), db.Scripts(), db.BulkTasks(), fleet.Projects[0].ID, time.Now()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	host := func(name string) *storage.Host {
		t.Helper()
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: pid, MachineID: name, Fingerprint: name, Hostname: name, OS: "linux", SeenAt: now, AgentID: "ag-" + name,
			InitialApproval: storage.HostApprovalApproved,
		})
		must(err)
		must(db.HostPlugins().Upsert(ctx, storage.HostPluginUpsert{HostID: h.ID, PluginID: "com.platypus.sys-process", State: storage.HostPluginInstalled}))
		return h
	}
	host("present")
	s := &storage.Script{ProjectID: pid, Name: "Tools", Text: "true", Interpreter: "sh", TimeoutSec: 1, UpdatedBy: "u", NewHosts: true}
	must(repo.Create(ctx, s, 9, now))
	want := func(at time.Time, names ...string) {
		t.Helper()
		hosts, err := repo.NewHosts(ctx, s, at)
		must(err)
		var got []string
		for _, h := range hosts {
			got = append(got, h.Hostname)
		}
		if fmt.Sprint(got) != fmt.Sprint(names) {
			t.Errorf("new hosts %v, want %v", got, names)
		}
	}
	n := 0
	run := func(retryOf string, h *storage.Host) (string, error) {
		n++
		id := fmt.Sprint("t", n)
		return id, tasks.Create(ctx, &storage.BulkTask{
			ID: id, ProjectID: pid, Kind: "exec", MaxConcurrency: 1, ScriptID: s.ID, NewHosts: true, RetryOf: retryOf, CreatedAt: now.UnixMilli() + int64(n),
		}, "", []*storage.BulkTaskHost{{HostID: h.ID, AgentID: h.AgentID, Hostname: h.Hostname}})
	}
	settle := func(task, state, code string) {
		t.Helper()
		hosts, err := tasks.Claim(ctx, task, "r", nil, now, now.Add(time.Minute))
		must(err)
		hosts[0].State, hosts[0].Code = state, code
		_, _, err = tasks.Settle(ctx, hosts[0], now)
		must(err)
	}
	want(now)

	h := host("web")
	want(now, "web")
	first, err := run("", h)
	must(err)
	if _, err := run("", h); !errors.Is(err, storage.ErrHostNotNew) {
		t.Errorf("a second run: %v", err)
	}
	settle(first, storage.BulkOffline, "")
	want(now)
	later := now.Add(2 * time.Minute)
	want(later, "web")

	second, err := run("", h)
	must(err)
	settle(second, storage.BulkUnknown, "")
	want(later)
	if failed, err := repo.FailedOnNewHosts(ctx, s.ID); err != nil || len(failed) != 1 || failed[0].Hostname != "web" || failed[0].TaskID != second {
		t.Errorf("failed %+v, %v", failed, err)
	}
	retry, err := run(second, h)
	must(err)
	settle(retry, storage.BulkSucceeded, "")
	if runs, err := repo.RunsOnNewHost(ctx, h.ID); err != nil || len(runs) != 1 || runs[0].TaskID != retry || runs[0].State != storage.BulkSucceeded {
		t.Errorf("runs on the host %+v, %v", runs, err)
	}

	// What a person cancelled stays so; what lost its right does not.
	for code, again := range map[string][]string{storage.BulkCodeCancelled: nil, "forbidden": {"forbidden"}} {
		id, err := run("", host(code))
		must(err)
		_, _, err = tasks.CloseQueued(ctx, storage.AllHosts(), id, storage.BulkCancelled, code, "", "", now)
		must(err)
		want(later, again...)
		must(db.Hosts().Archive(ctx, hostID(t, db, "ag-"+code), fleet.Admin.ID, "", now))
	}

	// Hosts that came while it was off are not new.
	s.NewHosts = false
	must(repo.Update(ctx, s, now))
	host("meanwhile")
	s.NewHosts = true
	must(repo.Update(ctx, s, now))
	want(later)

	// Nor is one that was installed again, whether or not it ever ran there.
	old := host("old")
	again, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: pid, MachineID: old.MachineID, Fingerprint: "again", Hostname: "again", OS: "linux", SeenAt: later, AgentID: "ag-again",
	})
	must(err)
	want(later, "old")
	_, err = db.Hosts().ReplaceWithConflicting(ctx, storage.HostReplace{ConflictingID: again.ID, TargetID: old.ID, ByUser: fleet.Admin.ID, At: later, OnlineSince: later})
	must(err)
	want(later)
}

func hostID(t *testing.T, db *storage.DB, agent string) string {
	t.Helper()
	h, err := db.Hosts().GetByAgentID(t.Context(), agent)
	if err != nil {
		t.Fatal(err)
	}
	return h.ID
}

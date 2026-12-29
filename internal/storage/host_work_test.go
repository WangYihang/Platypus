package storage_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func beginWork(t *testing.T, db *storage.DB, id, kind string, h *storage.Host, u *user.User, at int64) {
	t.Helper()
	err := db.HostWork().Begin(t.Context(), &storage.HostWork{ID: id, ProjectID: h.ProjectID, HostID: h.ID, UserID: u.ID, Kind: kind, StartedAtMs: at})
	if err != nil {
		t.Fatal(err)
	}
}

// Every source is in the list, and only while something is done.
func TestHostWork_List(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	now := time.UnixMilli(1_800_000_000_000).UTC()
	at := func(s int) time.Time { return now.Add(time.Duration(s) * time.Second) }
	u := seedUser(t, db, "lina", user.RoleAdmin)
	p, other := seedProject(t, db, "p", "P", u), seedProject(t, db, "q", "Q", u)
	web, dbHost, elsewhere := seedHost(t, db, p.ID, "web"), seedHost(t, db, p.ID, "db"), seedHost(t, db, other.ID, "else")

	beginWork(t, db, "shell", storage.WorkTerminal, web, u, at(1).UnixMilli())
	beginWork(t, db, "db-shell", storage.WorkTerminal, dbHost, u, at(9).UnixMilli())
	beginWork(t, db, "other", storage.WorkTerminal, elsewhere, u, at(1).UnixMilli())

	for _, id := range []string{"tunnel", "waits"} {
		ok(db.Tunnels().Create(ctx, &storage.Tunnel{ID: id, ProjectID: p.ID, HostID: web.ID, UserID: u.ID, Mode: "ports", CodeHash: "c", CodeExpiresAtMs: at(60).UnixMilli(), CreatedAtMs: now.UnixMilli()}))
	}
	_, err := db.Tunnels().Connect(ctx, "tunnel", "c", at(2))
	ok(err)

	for i, id := range []string{"task", "nightly", "queued"} {
		ok(db.BulkTasks().Create(ctx, &storage.BulkTask{ID: id, ProjectID: p.ID, Kind: "exec", MaxConcurrency: 1, CreatedBy: u.ID, CreatedAt: now.UnixMilli(), Scheduled: id == "nightly"}, "",
			[]*storage.BulkTaskHost{{HostID: web.ID, AgentID: "a", State: storage.BulkQueued}}))
		if id != "queued" {
			_, err := db.BulkTasks().Claim(ctx, id, "r", []string{"a"}, at(3+i), at(60))
			ok(err)
		}
	}

	for id, last := range map[string]time.Time{"upload": at(20), "left": at(0)} {
		ok(db.FileUploads().Create(ctx, &storage.FileTransfer{
			ID: id, ProjectID: p.ID, HostID: web.ID, UserID: u.ID, Direction: storage.TransferDirectionUpload,
			Kind: storage.TransferKindFile, Status: storage.TransferStatusRunning, StartedAt: at(5),
		}, &storage.FileUpload{Keep: time.Hour}, 9, last))
	}

	list := func(host string, limit int) []string {
		t.Helper()
		all, err := db.HostWork().List(ctx, storage.AllHosts(), p.ID, host, at(10), limit)
		ok(err)
		var out []string
		for _, w := range all {
			out = append(out, fmt.Sprintf("%s %s %s %d %s%s %t", w.ID, w.Kind, w.Username, (w.StartedAtMs-now.UnixMilli())/1000, w.TaskID, w.TaskKind, w.Automatic))
		}
		return out
	}
	want := []string{
		"shell terminal lina 1  false",
		"tunnel tunnel lina 2  false",
		"task:0 task lina 3 taskexec false",
		"nightly:0 task lina 4 nightlyexec true",
		"upload upload lina 5  false",
	}
	if got := list(web.ID, 9); !slices.Equal(got, want) {
		t.Errorf("on web:\n%q\nwant\n%q", got, want)
	}
	if got := list("", 9); !slices.Equal(got, append(want, "db-shell terminal lina 9  false")) {
		t.Errorf("in the project: %q", got)
	}
	if got := list(web.ID, 2); !slices.Equal(got, want[:2]) {
		t.Errorf("at most 2: %q", got)
	}
	ok(db.HostWork().End(ctx, "shell"))
	if got := list(web.ID, 9); !slices.Equal(got, want[1:]) {
		t.Errorf("after the end: %q", got)
	}
}

// A restart and the janitor forget what a server that is gone held.
func TestHostWork_Forget(t *testing.T) {
	now := time.Now().UTC()
	since := now.Add(-time.Minute)
	for name, c := range map[string]struct {
		forget func(db *storage.DB) (int64, error)
		stays  []string
	}{
		"a single server starts": {func(db *storage.DB) (int64, error) { return db.HostWork().DeleteHeld(t.Context()) }, nil},
		"replica a starts": {func(db *storage.DB) (int64, error) {
			db.ReplicaID = "a"
			return db.HostWork().DeleteReclaimable(t.Context(), since)
		}, []string{"b"}},
		"the janitor": {func(db *storage.DB) (int64, error) {
			return db.HostWork().DeleteOfDeadReplicas(t.Context(), since)
		}, []string{"a", "b"}},
	} {
		t.Run(name, func(t *testing.T) {
			db := newTestDB(t)
			u := seedUser(t, db, "owner", user.RoleAdmin)
			h := seedHost(t, db, seedProject(t, db, "p", "P", u).ID, "m-1")
			for id, seen := range map[string]time.Time{"a": now, "b": now, "dead": now.Add(-time.Hour)} {
				if err := db.Replicas().Heartbeat(t.Context(), storage.Replica{ID: id, StartedAt: seen, HeartbeatAt: seen}); err != nil {
					t.Fatal(err)
				}
				db.ReplicaID = id
				beginWork(t, db, id, storage.WorkTerminal, h, u, 1)
			}
			if _, err := c.forget(db); err != nil {
				t.Fatal(err)
			}
			left, err := db.HostWork().List(t.Context(), storage.AllHosts(), h.ProjectID, "", now, 9)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, w := range left {
				ids = append(ids, w.ID)
			}
			if !slices.Equal(ids, c.stays) {
				t.Errorf("left: %v, want %v", ids, c.stays)
			}
		})
	}
}

// A user's kept terminals in all projects within reach, with whether somebody has
// them; the list of who works on a host says that too.
func TestHostWork_Kept(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	u, other := seedUser(t, db, "lina", user.RoleAdmin), seedUser(t, db, "wei", user.RoleAdmin)
	p, q := seedProject(t, db, "p", "P", u), seedProject(t, db, "q", "Q", u)
	web, far := seedHost(t, db, p.ID, "web"), seedHost(t, db, q.ID, "far")
	for i, w := range []storage.HostWork{
		{ID: "a", HostID: web.ID, UserID: u.ID, Kept: true, ContainerID: "c1", Container: "redis"},
		{ID: "b", HostID: far.ID, UserID: u.ID, Kept: true}, {ID: "cli", HostID: web.ID, UserID: u.ID}, {ID: "his", HostID: web.ID, UserID: other.ID, Kept: true},
	} {
		w.ProjectID, w.Kind, w.StartedAtMs = p.ID, storage.WorkTerminal, int64(i)
		if w.HostID == far.ID {
			w.ProjectID = q.ID
		}
		if err := db.HostWork().Begin(ctx, &w); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.HostWork().SetKept(ctx, "a", "/bin/bash", "pst_1", 7); err != nil {
		t.Fatal(err)
	}
	if err := db.HostWork().SetTitle(ctx, "a", "top"); err != nil {
		t.Fatal(err)
	}
	kept, err := db.HostWork().Kept(ctx, storage.AllHosts(), u.ID)
	if err != nil || len(kept) != 2 || kept[1].ID != "b" || kept[1].ProjectID != q.ID {
		t.Fatalf("%v, %+v", err, kept)
	}
	if a := kept[0]; a.ID != "a" || a.Host != "host-web" || a.Shell != "/bin/bash" || a.Title != "top" || a.SignIn != "pst_1" || a.DetachedAtMs != 7 || a.ContainerID != "c1" || a.Container != "redis" {
		t.Errorf("%+v", a)
	}
	list, err := db.HostWork().List(ctx, storage.AllHosts(), p.ID, web.ID, time.Now(), 10)
	if err != nil || len(list) != 3 || list[0].DetachedAtMs != 7 || list[1].DetachedAtMs != 0 {
		t.Errorf("%v, %+v", err, list)
	}
}

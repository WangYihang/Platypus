package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
)

func openBulkDB(t *testing.T) (*DB, string) {
	t.Helper()
	t.Setenv(cryptobox.EnvVar, strings.Repeat("5a", 32))
	db := openTestDB(t, filepath.Join(t.TempDir(), "bulk.db"))
	return db, seedProjectForCluster(t, db)
}

func mkBulkTask(t *testing.T, db *DB, projectID, id string, hosts, concurrency int) *BulkTask {
	t.Helper()
	task := &BulkTask{
		ID: id, ProjectID: projectID, Kind: "exec", Title: "echo hunter2", Request: `{"command":"echo hunter2"}`,
		MaxConcurrency: concurrency, CreatedBy: "u1", CreatedAt: time.Now().UnixMilli(),
	}
	rows := make([]*BulkTaskHost, hosts)
	for i := range rows {
		rows[i] = &BulkTaskHost{HostID: fmt.Sprintf("h%d", i), AgentID: fmt.Sprintf("a%d", i), Hostname: fmt.Sprintf("host-%d", i)}
	}
	if err := db.BulkTasks().Create(context.Background(), task, `{"TOKEN":"s3cret"}`, rows); err != nil {
		t.Fatal(err)
	}
	return task
}

func claimAll(t *testing.T, db *DB, id, runner string, agents ...string) []*BulkTaskHost {
	t.Helper()
	now := time.Now()
	hosts, err := db.BulkTasks().Claim(context.Background(), id, runner, agents, now, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	return hosts
}

func bulkState(t *testing.T, db *DB, id string, seq int) string {
	t.Helper()
	h, err := db.BulkTasks().Host(context.Background(), AllHosts(), id, seq)
	if err != nil {
		t.Fatal(err)
	}
	return h.State
}

// The command and the environment are sealed at rest, and the
// environment is gone once the task ends.
func TestBulkTaskSealedAtRest(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo := context.Background(), db.BulkTasks()
	mkBulkTask(t, db, pid, "t1", 1, 1)

	row := func() (all string) {
		var title, request, secrets string
		if err := db.QueryRowContext(ctx, `SELECT title, request, secrets FROM bulk_tasks WHERE id = 't1'`).Scan(&title, &request, &secrets); err != nil {
			t.Fatal(err)
		}
		if title == "" || request == "" {
			t.Fatal("title and request are not stored")
		}
		return title + request + secrets
	}
	for _, plain := range []string{"hunter2", "TOKEN", "s3cret"} {
		if strings.Contains(row(), plain) {
			t.Errorf("%q is stored in clear", plain)
		}
	}
	got, err := repo.Get(ctx, AllHosts(), "t1")
	if err != nil || got.Title != "echo hunter2" || !strings.Contains(got.Request, "hunter2") || got.Counts[BulkQueued] != 1 {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if s, err := repo.Secrets(ctx, "t1"); err != nil || s != `{"TOKEN":"s3cret"}` {
		t.Fatalf("Secrets = %q, %v", s, err)
	}

	h := claimAll(t, db, "t1", "r/1", "a0")[0]
	h.State = BulkSucceeded
	if settled, finished, err := repo.Settle(ctx, h, time.Now()); err != nil || !settled || !finished {
		t.Fatalf("Settle = %v %v %v", settled, finished, err)
	}
	if s, err := repo.Secrets(ctx, "t1"); err != nil || s != "" {
		t.Errorf("secrets of a finished task = %q, %v", s, err)
	}

	// Another key opens nothing, and says so without failing the list.
	t.Setenv(cryptobox.EnvVar, strings.Repeat("6b", 32))
	if got, err := repo.Get(ctx, AllHosts(), "t1"); !errors.Is(err, ErrBulkTaskSealed) || got == nil || got.Request != "" {
		t.Errorf("Get with another key = %+v, %v", got, err)
	}
	if list, _, err := repo.List(ctx, AllHosts(), BulkTaskFilter{ProjectID: pid, Kinds: []string{"exec"}}); err != nil || len(list) != 1 || list[0].Title != "" {
		t.Errorf("List with another key = %+v, %v", list, err)
	}
	t.Setenv(cryptobox.EnvVar, "")
	err = repo.Create(ctx, &BulkTask{ID: "t2", ProjectID: pid, Title: "x", Request: "{}"}, "", []*BulkTaskHost{{}})
	if !errors.Is(err, cryptobox.ErrKEKMissing) {
		t.Errorf("Create without a key = %v, want ErrKEKMissing", err)
	}
}

// Text a host or caller controls is stored on both databases whatever
// bytes it holds.
func TestBulkTaskOddText(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx := context.Background()
	odd := "a\x00b\xff"
	err := db.BulkTasks().Create(ctx, &BulkTask{
		ID: "t", ProjectID: pid, Kind: "exec", Title: odd, Request: "{}", Selector: odd, MaxConcurrency: 1, CreatedBy: "u",
	}, "", []*BulkTaskHost{{HostID: "h", AgentID: "a", Hostname: odd}})
	if err != nil {
		t.Fatal(err)
	}
	h := claimAll(t, db, "t", "r/1", "a")[0]
	h.State, h.Error = BulkFailed, odd
	if _, _, err := db.BulkTasks().Settle(ctx, h, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := db.BulkTasks().Host(ctx, AllHosts(), "t", 0)
	if err != nil || got.Error != "a\uFFFDb\uFFFD" || got.Hostname != got.Error {
		t.Errorf("host = %+v, %v", got, err)
	}
}

// Racing claims never hand out a host twice, nor run more hosts at once
// than the task allows.
func TestBulkClaimRace(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo := context.Background(), db.BulkTasks()
	const hosts, limit = 40, 5
	mkBulkTask(t, db, pid, "t1", hosts, limit)

	var (
		mu               sync.Mutex
		claims           = map[string]int{}
		running, highest int
		finished         int
		wg               sync.WaitGroup
	)
	for w := range 6 {
		wg.Go(func() {
			runner := fmt.Sprintf("r%d/boot", w%2)
			for {
				agents, err := repo.QueuedAgents(ctx, "t1")
				if err != nil {
					t.Error(err)
					return
				}
				if len(agents) == 0 {
					return
				}
				now := time.Now()
				got, err := repo.Claim(ctx, "t1", runner, agents, now, now.Add(time.Minute))
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				for _, h := range got {
					claims[h.AgentID]++
				}
				running += len(got)
				highest = max(highest, running)
				mu.Unlock()
				for _, h := range got {
					h.State = BulkSucceeded
					mu.Lock()
					running-- // before Settle frees the slot
					mu.Unlock()
					_, end, err := repo.Settle(ctx, h, time.Now())
					if err != nil {
						t.Error(err)
					}
					if end {
						mu.Lock()
						finished++
						mu.Unlock()
					}
				}
			}
		})
	}
	wg.Wait()
	if len(claims) != hosts {
		t.Errorf("%d hosts claimed, want %d", len(claims), hosts)
	}
	for a, n := range claims {
		if n != 1 {
			t.Errorf("%s claimed %d times", a, n)
		}
	}
	if highest > limit {
		t.Errorf("%d hosts ran at once, limit %d", highest, limit)
	}
	if finished != 1 {
		t.Errorf("%d writers ended the task, want 1", finished)
	}
}

// Claim takes only the agents it is given, in request order.
func TestBulkClaimNamedAgents(t *testing.T) {
	db, pid := openBulkDB(t)
	mkBulkTask(t, db, pid, "t1", 4, 2)
	if got := claimAll(t, db, "t1", "r/1", "a1", "a2", "a3"); len(got) != 2 || got[0].AgentID == "a3" || got[1].AgentID == "a3" {
		t.Fatalf("claimed %+v, want a1 and a2", got)
	}
	if got := claimAll(t, db, "t1", "r/1", "a3"); got != nil {
		t.Errorf("claimed past the limit: %+v", got)
	}
	if none, err := db.BulkTasks().Claim(context.Background(), "t1", "r/1", []string{}, time.Now(), time.Now()); err != nil || none != nil {
		t.Errorf("claim of no agents = %v, %v", none, err)
	}
	if got, err := db.BulkTasks().Claim(context.Background(), "gone", "r/1", nil, time.Now(), time.Now()); err != nil || got != nil {
		t.Errorf("claim on a missing task = %v, %v", got, err)
	}
}

// A host whose server is gone, or whose deadline passed, becomes
// unknown and stays claimed; its own runner's late answer corrects it.
func TestBulkSettleLost(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo := context.Background(), db.BulkTasks()
	mkBulkTask(t, db, pid, "t1", 4, 4)
	now := time.Now()
	claimAll(t, db, "t1", "self/1", "a0")
	peer := claimAll(t, db, "t1", "peer/1", "a1")[0]
	claimAll(t, db, "t1", "gone/1", "a2")
	if _, err := repo.Claim(ctx, "t1", "self/1", []string{"a3"}, now.Add(-time.Hour), now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	beat := func(id, boot string, at time.Time) {
		if err := db.Replicas().Heartbeat(ctx, Replica{ID: id, BootID: boot, Addr: id, StartedAt: at, HeartbeatAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	beat("peer", "1", now.UTC())
	beat("gone", "2", now.UTC()) // restarted: another boot

	lost, err := repo.SettleLost(ctx, "self/1", now.Add(-time.Minute), now)
	if err != nil || len(lost) != 1 || lost["t1"] {
		t.Fatalf("SettleLost = %v, %v", lost, err)
	}
	want := []string{BulkRunning, BulkRunning, BulkUnknown, BulkUnknown}
	for i, w := range want {
		if got := bulkState(t, db, "t1", i); got != w {
			t.Errorf("host %d = %s, want %s", i, got, w)
		}
	}
	if q, err := repo.QueuedAgents(ctx, "t1"); err != nil || len(q) != 0 {
		t.Errorf("queued again: %v, %v", q, err)
	}

	// A server running alone counts no other process as alive.
	if lost, err = repo.SettleLost(ctx, "self/1", time.Time{}, now); err != nil || len(lost) != 1 {
		t.Fatalf("SettleLost alone = %v, %v", lost, err)
	}
	if got := bulkState(t, db, "t1", 1); got != BulkUnknown {
		t.Errorf("peer's host = %s, want unknown", got)
	}
	// The late answer of its own runner wins, once; nobody else's does.
	other := *peer
	other.Runner, other.State = "self/1", BulkFailed
	if settled, _, err := repo.Settle(ctx, &other, now); err != nil || settled {
		t.Errorf("another runner settled it: %v %v", settled, err)
	}
	peer.State, peer.Result = BulkSucceeded, `{"exit_code":0}`
	if settled, finished, err := repo.Settle(ctx, peer, now); err != nil || !settled || finished {
		t.Errorf("late answer: settled %v finished %v, %v", settled, finished, err)
	}
	peer.State = BulkFailed
	if settled, _, err := repo.Settle(ctx, peer, now); err != nil || settled {
		t.Errorf("settled a second time: %v %v", settled, err)
	}
	if got := bulkState(t, db, "t1", 1); got != BulkSucceeded {
		t.Errorf("peer's host = %s, want succeeded", got)
	}
}

func TestBulkCloseQueuedAndRetryGuard(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo := context.Background(), db.BulkTasks()
	mkBulkTask(t, db, pid, "t1", 3, 1)
	h := claimAll(t, db, "t1", "r/1", "a0")[0]
	n, finished, err := repo.CloseQueued(ctx, AllHosts(), "t1", BulkCancelled, "cancelled", "cancelled", "u2", time.Now())
	if err != nil || n != 2 || finished {
		t.Fatalf("CloseQueued = %d %v %v", n, finished, err)
	}
	if n, _, err := repo.CloseQueued(ctx, AllHosts(), "t1", BulkCancelled, "cancelled", "cancelled", "u3", time.Now()); err != nil || n != 0 {
		t.Errorf("second CloseQueued = %d %v", n, err)
	}
	h.State = BulkSucceeded
	if _, finished, err := repo.Settle(ctx, h, time.Now()); err != nil || !finished {
		t.Fatalf("Settle: %v %v", finished, err)
	}
	got, err := repo.Get(ctx, AllHosts(), "t1")
	if err != nil || got.CancelledBy != "u2" || got.CancelledAt == 0 || got.FinishedAt == 0 || got.Counts[BulkCancelled] != 2 {
		t.Errorf("task = %+v, %v", got, err)
	}

	retry := func(id string) error {
		return repo.Create(ctx, &BulkTask{ID: id, ProjectID: pid, Kind: "exec", Title: "x", Request: "{}", MaxConcurrency: 1, RetryOf: "t1", CreatedBy: "u1"},
			"", []*BulkTaskHost{{HostID: "h", AgentID: "a"}})
	}
	if err := retry("r1"); err != nil {
		t.Fatal(err)
	}
	if err := retry("r2"); !errors.Is(err, ErrBulkTaskRetrying) {
		t.Errorf("second retry = %v, want ErrBulkTaskRetrying", err)
	}
	if _, _, err := repo.CloseQueued(ctx, AllHosts(), "r1", BulkCancelled, "", "", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := retry("r2"); err != nil {
		t.Errorf("retry after the first one ended: %v", err)
	}
}

func TestBulkTaskPaging(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo := context.Background(), db.BulkTasks()
	at := time.Now().UnixMilli()
	for i := range 5 {
		task := &BulkTask{ID: fmt.Sprintf("t%d", i), ProjectID: pid, Kind: "exec", Title: "x", Request: "{}", MaxConcurrency: 9, CreatedBy: "u", CreatedAt: at + int64(i/2)}
		if i == 4 {
			task.Kind = "future"
		}
		hosts := make([]*BulkTaskHost, 5)
		for j := range hosts {
			hosts[j] = &BulkTaskHost{HostID: "h", AgentID: fmt.Sprint(j)}
		}
		if err := repo.Create(ctx, task, "", hosts); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := repo.CloseQueued(ctx, AllHosts(), "t0", BulkCancelled, "", "", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	walk := func(f BulkTaskFilter) (ids []string) {
		for {
			page, next, err := repo.List(ctx, AllHosts(), f)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range page {
				ids = append(ids, x.ID)
				if x.Hosts() != 5 {
					t.Errorf("%s counts %v", x.ID, x.Counts)
				}
			}
			if f.Cursor = next; next == "" {
				return ids
			}
		}
	}
	f := BulkTaskFilter{ProjectID: pid, Kinds: []string{"exec"}, Limit: 2}
	if got := walk(f); !slices.Equal(got, []string{"t3", "t2", "t1", "t0"}) {
		t.Errorf("list = %v", got)
	}
	f.Active = true
	if got := walk(f); !slices.Equal(got, []string{"t3", "t2", "t1"}) {
		t.Errorf("active = %v", got)
	}
	f.Kinds = nil
	if got := walk(f); got != nil {
		t.Errorf("no kinds = %v", got)
	}
	if _, _, err := repo.List(ctx, AllHosts(), BulkTaskFilter{ProjectID: pid, Kinds: []string{"exec"}, Cursor: "?"}); !errors.Is(err, ErrInvalidCursor) {
		t.Errorf("bad cursor = %v", err)
	}
	if ids, err := repo.Claimable(ctx, []string{"exec"}); err != nil || !slices.Equal(ids, []string{"t1", "t2", "t3"}) && !slices.Equal(ids, []string{"t1", "t3", "t2"}) {
		t.Errorf("claimable = %v, %v", ids, err)
	}

	var seqs []int
	p := BulkHostFilter{States: []string{BulkQueued}, Limit: 2}
	for {
		page, next, err := repo.HostsPage(ctx, AllHosts(), "t1", p)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range page {
			seqs = append(seqs, h.Seq)
		}
		if p.Cursor = next; next == "" {
			break
		}
	}
	if !slices.Equal(seqs, []int{0, 1, 2, 3, 4}) {
		t.Errorf("hosts = %v", seqs)
	}
	if page, _, err := repo.HostsPage(ctx, AllHosts(), "t1", BulkHostFilter{States: []string{BulkFailed}}); err != nil || len(page) != 0 {
		t.Errorf("failed hosts = %v, %v", page, err)
	}
}

// Retention removes finished tasks with their hosts, never open ones.
func TestBulkTaskRetention(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo := context.Background(), db.BulkTasks()
	now := time.Now()
	for i, id := range []string{"old", "new", "open"} {
		mkBulkTask(t, db, pid, id, 2, 1)
		if id != "open" {
			if _, _, err := repo.CloseQueued(ctx, AllHosts(), id, BulkCancelled, "", "", "", now.Add(time.Duration(i-1)*48*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}
	n, err := repo.DeleteFinishedOlderThan(ctx, now.Add(-24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	if _, err := repo.Get(ctx, AllHosts(), "old"); !errors.Is(err, ErrNotFound) {
		t.Errorf("old task: %v", err)
	}
	if hosts, err := repo.Hosts(ctx, AllHosts(), "old", BulkHostFilter{}); err != nil || len(hosts) != 0 {
		t.Errorf("hosts of the deleted task: %v, %v", hosts, err)
	}
	for _, id := range []string{"new", "open"} {
		if _, err := repo.Get(ctx, AllHosts(), id); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}

// A host that will not run is stored so at once, and one with unfinished
// work in another task of an exclusive kind is busy; when none is left to
// run the task is born finished.
func TestBulkTaskCreateSkipsHosts(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo := context.Background(), db.BulkTasks()
	create := func(id, kind string, hosts ...*BulkTaskHost) *BulkTask {
		t.Helper()
		task := &BulkTask{
			ID: id, ProjectID: pid, Kind: kind, Title: "x", Request: "{}", BuildKey: "build-" + id, MaxConcurrency: 9,
			CreatedBy: "u", CreatedAt: 1000, Exclusive: "already in",
		}
		if err := repo.Create(ctx, task, "s3cret", hosts); err != nil {
			t.Fatal(err)
		}
		return task
	}
	host := func(agent, state string) *BulkTaskHost {
		return &BulkTaskHost{HostID: "h-" + agent, AgentID: agent, State: state}
	}
	if first := create("t1", "agent_upgrade", host("a", ""), host("b", BulkOffline), host("c", "")); first.FinishedAt != 0 {
		t.Errorf("a task with queued hosts is finished: %+v", first)
	}
	claimAll(t, db, "t1", "r/1", "c")
	create("other", "exec", host("d", ""))

	hosts := []*BulkTaskHost{host("a", ""), host("c", ""), host("b", ""), host("d", "")}
	create("t2", "agent_upgrade", hosts...)
	for i, want := range []string{BulkFailed, BulkFailed, BulkQueued, BulkQueued} {
		h, err := repo.Host(ctx, AllHosts(), "t2", i)
		if err != nil || h.State != want || hosts[i].State != want {
			t.Errorf("host %d = %+v, %v; want %s", i, h, err, want)
		}
		if want == BulkFailed && (h.Code != BulkCodeBusy || h.Error != "already in t1" || h.FinishedAt != 1000) {
			t.Errorf("busy host = %+v", h)
		}
	}

	if born := create("t3", "agent_upgrade", host("a", ""), host("z", BulkOffline)); born.FinishedAt != 1000 {
		t.Errorf("no host left to run, finished at %d", born.FinishedAt)
	}
	got, err := repo.Get(ctx, AllHosts(), "t3")
	if err != nil || got.FinishedAt != 1000 || got.BuildKey != "build-t3" || got.Counts[BulkFailed] != 1 || got.Counts[BulkOffline] != 1 || got.Codes[BulkCodeBusy] != 1 {
		t.Errorf("task = %+v, %v", got, err)
	}
	if page, _, err := repo.HostsPage(ctx, AllHosts(), "t3", BulkHostFilter{States: []string{BulkFailed}, Codes: []string{BulkCodeBusy}}); err != nil || len(page) != 1 || page[0].AgentID != "a" {
		t.Errorf("busy hosts = %+v, %v", page, err)
	}
	for states, want := range map[string]int{
		BulkFailed: 1, BulkFailed + ":" + BulkCodeBusy: 1, BulkFailed + ":!" + BulkCodeBusy: 0, BulkFailed + ":!forbidden": 1,
		BulkOffline + "," + BulkFailed + ":!" + BulkCodeBusy: 1, BulkOffline + "," + BulkFailed + ":" + BulkCodeBusy: 2,
	} {
		f := BulkHostFilter{States: strings.Split(states, ",")}
		page, _, err := repo.HostsPage(ctx, AllHosts(), "t3", f)
		all, allErr := repo.Hosts(ctx, AllHosts(), "t3", f)
		if err != nil || allErr != nil || len(page) != want || len(all) != want {
			t.Errorf("%s: %d and %d hosts, %v, %v; want %d", states, len(page), len(all), err, allErr, want)
		}
	}
	if s, err := repo.Secrets(ctx, "t3"); err != nil || s != "" {
		t.Errorf("secrets of a task born finished = %q, %v", s, err)
	}
	for key, want := range map[string]bool{"build-t3": true, "build-x": false} {
		if used, err := repo.UsesBuild(ctx, key); err != nil || used != want {
			t.Errorf("%s in use = %v, %v", key, used, err)
		}
	}
}

// Progress is stored while its runner's host runs, and not after.
func TestBulkSaveProgress(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo := context.Background(), db.BulkTasks()
	mkBulkTask(t, db, pid, "t1", 1, 1)
	h := claimAll(t, db, "t1", "r/1", "a0")[0]
	save := func(runner, result string) {
		t.Helper()
		other := *h
		other.Runner = runner
		if err := repo.SaveProgress(ctx, &other, result); err != nil {
			t.Fatal(err)
		}
	}
	save("r/1", "half")
	save("r/2", "not mine")
	page, _, err := repo.HostsPage(ctx, AllHosts(), "t1", BulkHostFilter{})
	if err != nil || page[0].Result != "half" {
		t.Errorf("hosts = %+v, %v", page[0], err)
	}
	h.State, h.Result = BulkSucceeded, "done"
	if _, _, err := repo.Settle(ctx, h, time.Now()); err != nil {
		t.Fatal(err)
	}
	save("r/1", "late")
	if got, err := repo.Host(ctx, AllHosts(), "t1", 0); err != nil || got.Result != "done" {
		t.Errorf("host = %+v, %v", got, err)
	}
}

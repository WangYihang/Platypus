package operations

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/cluster"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// aHostWithFiles is host A, which has these files; those with "stays" in the
// name cannot be taken away.
type aHostWithFiles struct {
	*fixture
	links *core.AgentLinkService

	mu    sync.Mutex
	files []string
	asked []string
	// ask is called with each path before it goes, unlocked.
	ask func(path string)
}

func newHostWithFiles(t *testing.T, files ...string) *aHostWithFiles {
	f := &aHostWithFiles{fixture: newFixtureOn(t, storagetest.OpenDB(t)), files: slices.Clone(files), ask: func(string) {}}
	f.links = fakeAgents(t, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		switch p := req.GetPayload().(type) {
		case *v2pb.RpcRequest_Mkdir:
			f.note("mkdir " + p.Mkdir.Path)
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Mkdir{Mkdir: &v2pb.MkdirResponse{}}}
		case *v2pb.RpcRequest_Rename:
			f.note(p.Rename.From + " → " + p.Rename.To)
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Rename{Rename: &v2pb.RenameResponse{Error: f.take(p.Rename.From)}}}
		default:
			d := req.GetDelete()
			f.ask(d.GetPath())
			f.note(d.GetPath())
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Delete{Delete: &v2pb.DeleteResponse{Error: f.take(d.GetPath())}}}
		}
	}, f.hostA.AgentID)
	f.svc = newBulkServer(f.db, f.links, "s/1", "").svc
	return f
}

func (f *aHostWithFiles) note(what string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, what)
}

func (f *aHostWithFiles) take(path string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch i := slices.Index(f.files, path); {
	case i < 0:
		return "remove " + path + ": no such file or directory"
	case strings.Contains(path, "stays"):
		return "remove " + path + ": permission denied"
	default:
		f.files = slices.Delete(f.files, i, i+1)
		return ""
	}
}

func (f *aHostWithFiles) said() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.asked
	f.asked = nil
	return out
}

func (f *aHostWithFiles) remove(paths ...string) *RemovePathsRequest {
	return &RemovePathsRequest{HostTarget: HostTarget{Project: "A", AgentID: f.hostA.AgentID}, Paths: paths, Recursive: true}
}

func (f *aHostWithFiles) end(t *testing.T, id string) *storage.BulkTaskHost {
	t.Helper()
	return ended(t, f.db, id)[f.hostA.AgentID]
}

// Who asked leaves, a second one asks the same, one path stays: the others go
// once, and a retry is for what is left.
func TestDeletePaths_GoesOnToTheEnd(t *testing.T) {
	paths := []string{"/srv/a", "/srv/stays", "/srv/b"}
	f := newHostWithFiles(t, paths...)
	rows := recordActivities(t, f.db)
	first, goOn := f.blockAt("/srv/a")
	admin := f.callers["admin"]
	gone, leave := context.WithCancel(t.Context())
	task, err := f.svc.DeletePaths.Do(gone, admin, f.remove(paths...))
	if err != nil {
		t.Fatal(err)
	}
	<-first
	leave()
	if again, err := f.svc.DeletePaths.Do(t.Context(), admin, f.remove(paths...)); err != nil || again.ID != task.ID {
		t.Errorf("a second click: %+v %v, want the task of the first", again, err)
	}
	close(goOn)
	h := f.end(t, task.ID)
	did := pathsRemovedOf(h)
	if h.State != storage.BulkFailed || h.Code != bulkCodeSomeLeft || did == nil || did.Done != 2 || did.Left != 1 ||
		!slices.Equal(did.Failures, []PathFailure{{Path: "/srv/stays", Error: "remove /srv/stays: permission denied"}}) {
		t.Errorf("the host: %+v, did %+v", h, did)
	}
	if said := f.said(); !slices.Equal(said, paths) {
		t.Errorf("asked for %v", said)
	}
	if r := rows("file.delete", 3); len(r) != 3 || r[0].TargetID != f.hostA.AgentID || r[0].ActorUser != admin.UserID {
		t.Errorf("activity rows %+v", r)
	}
	page, err := f.svc.ListBulkTaskHosts.Do(t.Context(), admin, &ListBulkTaskHostsRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}})
	if err != nil || page.Hosts[0].Removed.Left != 1 || page.Hosts[0].Removed.Failures != nil {
		t.Errorf("the list of hosts: %+v %v", page, err)
	}

	next, err := f.svc.RetryBulkTask.Do(t.Context(), admin, &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}})
	if err != nil {
		t.Fatal(err)
	}
	f.end(t, next.ID)
	if said := f.said(); !slices.Equal(said, []string{"/srv/stays"}) {
		t.Errorf("the retry asked for %v", said)
	}
}

// blockAt has the host wait with the answer for path.
func (f *aHostWithFiles) blockAt(path string) (reached, goOn chan struct{}) {
	reached, goOn = make(chan struct{}), make(chan struct{})
	f.ask = func(p string) {
		if p == path {
			close(reached)
			<-goOn
		}
	}
	return reached, goOn
}

func (f *aHostWithFiles) put(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files = append(f.files, path)
}

func (f *aHostWithFiles) retry(svc *Service, id string, states ...string) (*BulkTaskView, error) {
	return svc.RetryBulkTask.Do(context.Background(), f.callers["admin"], &RetryBulkTaskRequest{
		BulkTaskRequest: BulkTaskRequest{Project: "A", ID: id}, States: states,
	})
}

// The server is killed: it is not known what is gone, so there is no retry,
// which could take a later file of the same name.
func TestDeletePaths_ServerKilled(t *testing.T) {
	f := newHostWithFiles(t, "/srv/a", "/srv/b")
	second, never := f.blockAt("/srv/b")
	defer func() { close(never) }()
	stops := newBulkServer(f.db, f.links, "s/1", "")
	task, err := stops.svc.DeletePaths.Do(t.Context(), f.callers["admin"], f.remove("/srv/a", "/srv/b"))
	if err != nil {
		t.Fatal(err)
	}
	<-second
	stops.kill()
	f.put("/srv/a")
	b := newBulkServer(f.db, f.links, "s/2", "")
	b.run(t)
	if h := f.end(t, task.ID); h.State != storage.BulkUnknown || h.Code != "server_stopped" || pathsRemovedOf(h).Done != 1 {
		t.Errorf("after the restart: %+v", h)
	}
	if v, err := b.svc.bulkTaskNow(t.Context(), storage.AllHosts(), task.ID); err != nil || v.CanRetry {
		t.Errorf("the task: %+v, %v", v, err)
	}
	if next, err := f.retry(b.svc, task.ID, storage.BulkUnknown); KindOf(err) != apierror.CodeConflict {
		t.Errorf("a retry: %+v, %v", next, err)
	}
}

// The server stops in order: the task ends at the next path, and a retry goes
// on from there.
func TestDeletePaths_ServerStops(t *testing.T) {
	f := newHostWithFiles(t, "/srv/a", "/srv/b", "/srv/c")
	second, goOn := f.blockAt("/srv/b")
	stops := newBulkServer(f.db, f.links, "s/1", "")
	stops.svc.bulk.Drain = drain.New()
	task, err := stops.svc.DeletePaths.Do(t.Context(), f.callers["admin"], f.remove("/srv/a", "/srv/b", "/srv/c"))
	if err != nil {
		t.Fatal(err)
	}
	<-second
	stops.svc.bulk.Drain.Begin()
	close(goOn)
	if h := f.end(t, task.ID); h.State != storage.BulkCancelled || h.Code != bulkCodeServerStopped || pathsRemovedOf(h).Done != 2 {
		t.Errorf("after the stop: %+v", h)
	}
	f.put("/srv/a")
	f.said()
	next, err := f.retry(f.svc, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.end(t, next.ID)
	if said := f.said(); !slices.Equal(said, []string{"/srv/c"}) || !slices.Equal(f.files, []string{"/srv/a"}) {
		t.Errorf("the retry asked for %v, still there %v", said, f.files)
	}
}

// Two clicks at the same moment, and one when the retry has ended.
func TestDeletePaths_RetriedOnce(t *testing.T) {
	f := newHostWithFiles(t, "/srv/stays")
	task, err := f.svc.DeletePaths.Do(t.Context(), f.callers["admin"], f.remove("/srv/stays"))
	if err != nil {
		t.Fatal(err)
	}
	f.end(t, task.ID)
	reached, goOn := f.blockAt("/srv/stays")
	type answer struct {
		task *BulkTaskView
		err  error
	}
	answers := make(chan answer, 2)
	for range 2 {
		go func() {
			next, err := f.retry(f.svc, task.ID)
			answers <- answer{next, err}
		}()
	}
	one, two := <-answers, <-answers
	if one.err != nil {
		one, two = two, one
	}
	if one.err != nil || KindOf(two.err) != apierror.CodeConflict {
		t.Fatalf("two at once: %v, %v", one.err, two.err)
	}
	<-reached
	close(goOn)
	f.end(t, one.task.ID)
	f.ask = func(string) {}
	if again, err := f.retry(f.svc, task.ID); KindOf(err) != apierror.CodeConflict {
		t.Errorf("after the retry: %+v, %v", again, err)
	}
	if v, err := f.svc.bulkTaskNow(t.Context(), storage.AllHosts(), task.ID); err != nil || v.CanRetry || v.RetriedAs != one.task.ID {
		t.Errorf("the first: %+v, %v", v, err)
	}
	if next, err := f.retry(f.svc, one.task.ID); err != nil {
		t.Errorf("a retry of the retry: %v", err)
	} else {
		f.end(t, next.ID)
	}
}

func TestDeletePaths_ConnectionLost(t *testing.T) {
	gone := &link.NotSentError{Err: fmt.Errorf("link: CallRPC open: %w", cluster.ErrNotHere)}
	r := &pathRemoval{host: &storage.Host{AgentID: "a"}, did: PathsRemoved{Total: 3, Done: 1}}
	for _, err := range []error{gone, &core.ErrAgentNotConnected{AgentID: "a"}} {
		if out := r.broken(err); out.state != storage.BulkFailed || out.code != bulkCodeConnectionLost || strings.Contains(out.err, "agent") {
			t.Errorf("%v: %+v", err, out)
		}
		first := &pathRemoval{host: r.host, did: PathsRemoved{Total: 3}}
		if out := first.broken(err); out.state != storage.BulkOffline || out.code != "" {
			t.Errorf("before the first path, %v: %+v", err, out)
		}
	}
}

// Who cancels before the first path loses none.
func TestDeletePaths_CancelledAtOnce(t *testing.T) {
	f := newHostWithFiles(t, "/srv/a")
	f.svc.bulk.probe = func(point string) error {
		if point == bulkPointSend {
			_, err := f.db.ExecContext(context.Background(), `UPDATE bulk_tasks SET cancelled_at = 1`)
			return err
		}
		return nil
	}
	task, err := f.svc.DeletePaths.Do(t.Context(), f.callers["admin"], f.remove("/srv/a"))
	if err != nil {
		t.Fatal(err)
	}
	if h := f.end(t, task.ID); h.State != storage.BulkCancelled || len(f.said()) != 0 {
		t.Errorf("%+v, still there %v", h, f.files)
	}
}

// Between two paths it looks whether it was cancelled, and whether who started
// it still may. What is left can be retried.
func TestDeletePaths_StopsInBetween(t *testing.T) {
	for code, stop := range map[string]func(*aHostWithFiles, string) error{
		bulkCodeCancelled: func(f *aHostWithFiles, id string) error {
			v, err := f.svc.CancelBulkTask.Do(context.Background(), f.callers["admin"], &BulkTaskRequest{Project: "A", ID: id})
			if err == nil && (v.CanCancel || v.CancelledAtMs == 0) {
				t.Errorf("after the cancel: %+v", v)
			}
			return err
		},
		bulkCodeForbidden: func(f *aHostWithFiles, _ string) error {
			return f.db.Projects().AddMember(context.Background(), "A", f.callers["admin"].UserID, user.RoleViewer)
		},
	} {
		t.Run(code, func(t *testing.T) {
			f := newHostWithFiles(t, "/srv/a", "/srv/b", "/srv/c")
			f.svc.bulk.stopLook, f.svc.bulk.recheck = 0, 0
			second, goOn := f.blockAt("/srv/b")
			task, err := f.svc.DeletePaths.Do(t.Context(), f.callers["admin"], f.remove("/srv/a", "/srv/b", "/srv/c"))
			if err != nil {
				t.Fatal(err)
			}
			<-second
			err = stop(f, task.ID)
			close(goOn)
			if err != nil {
				t.Fatal(err)
			}
			h := f.end(t, task.ID)
			task, err = f.svc.bulkTaskNow(t.Context(), storage.AllHosts(), task.ID)
			if err != nil || task.Title != "3 in /srv/" || task.Percent == nil || *task.Percent != 67 {
				t.Errorf("the task: %+v, %v", task, err)
			}
			if did := pathsRemovedOf(h); h.State != storage.BulkCancelled || h.Code != code || did == nil || did.Done != 2 || did.Total != 3 {
				t.Errorf("%+v, did %+v", h, did)
			}
			if !slices.Equal(f.files, []string{"/srv/c"}) {
				t.Errorf("still there: %v", f.files)
			}
		})
	}
}

func TestTrashPaths(t *testing.T) {
	paths := []string{"/srv/a", "/etc/a", `D:\old\a`}
	f := newHostWithFiles(t, paths...)
	task, err := f.svc.TrashPaths.Do(t.Context(), f.callers["operator"], f.remove(paths...))
	if err != nil {
		t.Fatal(err)
	}
	if h := f.end(t, task.ID); h.State != storage.BulkSucceeded || pathsRemovedOf(h).Trash != `D:\.platypus-trash` {
		t.Errorf("%+v", h)
	}
	said := f.said()
	want := []string{
		`^mkdir /tmp/\.platypus-trash$`, `^/srv/a → /tmp/\.platypus-trash/\d+-\d+-a$`, `^/etc/a → /tmp/\.platypus-trash/\d+-\d+-a$`,
		`^mkdir D:\\\.platypus-trash$`, `^D:\\old\\a → D:\\\.platypus-trash\\\d+-\d+-a$`,
	}
	for i, w := range want {
		if len(said) != len(want) || !regexp.MustCompile(w).MatchString(said[i]) {
			t.Fatalf("asked for %q, want %q", said, want)
		}
	}
	if said[1][len("/srv/a → "):] == said[2][len("/etc/a → "):] {
		t.Error("two files of one name went to the same place")
	}
}

func TestRemovePaths_Refused(t *testing.T) {
	f := newHostWithFiles(t)
	for _, paths := range [][]string{nil, {"/"}, {"/srv/.."}, {`C:\`}, {""}, make([]string, maxRemovedPaths+1)} {
		if _, err := f.svc.DeletePaths.Do(t.Context(), f.callers["admin"], f.remove(paths...)); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%.40q: %v", paths, err)
		}
	}
	if _, err := f.svc.DeletePaths.Do(t.Context(), f.callers["viewer"], f.remove("/srv/a")); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("a viewer: %v", err)
	}
}

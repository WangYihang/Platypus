package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// onWeb asks as role who works on host A until there are n, and returns them.
func onWeb(t *testing.T, f *fixture, role string, n int) []HostWorkItem {
	t.Helper()
	for {
		got, err := f.svc.ListHostWork.Do(t.Context(), f.callers[role], &HostWorkRequest{HostTarget: HostTarget{HostID: f.hostA.ID}})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Work) == n {
			return got.Work
		}
		select {
		case <-t.Context().Done():
			t.Fatalf("%+v, want %d", got.Work, n)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// A command and what a handle does are there while they run.
func TestHostWork_WhileItRuns(t *testing.T) {
	f := newFixture(t)
	answer := make(chan struct{})
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		<-answer
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{}}}
	}, f.hostA.AgentID)})
	f.svc.workAfter = 0
	web := HostTarget{HostID: f.hostA.ID}

	ran := make(chan error, 1)
	go func() {
		_, err := f.svc.Exec.Do(context.Background(), f.callers["operator"], &ExecRequest{HostTarget: web, Command: "sleep"})
		ran <- err
	}()
	w := onWeb(t, f, "viewer", 1)[0]
	if w.Kind != storage.WorkCommand || w.Username != "a-operator" || w.Mine || w.HostID != f.hostA.ID {
		t.Errorf("a viewer sees %+v", w)
	}
	if !onWeb(t, f, "operator", 1)[0].Mine {
		t.Error("the operator does not see it as their own")
	}
	close(answer)
	if err := <-ran; err != nil {
		t.Fatal(err)
	}
	onWeb(t, f, "viewer", 0)

	term, err := f.svc.OpenTerminal.Do(t.Context(), f.callers["operator"], &TerminalRequest{HostTarget: web})
	if err != nil {
		t.Fatal(err)
	}
	_, closed := term.WatchAccess(t.Context())
	// The parts of an upload are not work of their own.
	part, err := f.svc.FsUpload.Do(t.Context(), f.callers["admin"], &HostFilesRequest{HostTarget: web, GoesOn: true})
	if err != nil {
		t.Fatal(err)
	}
	_, sent := part.WatchAccess(t.Context())
	defer sent()
	if w := onWeb(t, f, "viewer", 1)[0]; w.Kind != storage.WorkTerminal {
		t.Errorf("%+v, want the terminal", w)
	}
	closed()
	onWeb(t, f, "viewer", 0)
}

func TestHostWork_Permissions(t *testing.T) {
	f := newFixture(t)
	if err := f.db.BulkTasks().Create(t.Context(), &storage.BulkTask{ID: "t", ProjectID: "A", Kind: bulkKindExec, MaxConcurrency: 1, CreatedBy: "u-a-operator", CreatedAt: 1, Scheduled: true}, "",
		[]*storage.BulkTaskHost{{HostID: f.hostA.ID, AgentID: "a", State: storage.BulkQueued}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.BulkTasks().Claim(t.Context(), "t", "r", []string{"a"}, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Only who may run commands may open the task of one.
	for role, task := range map[string]string{"viewer": "", "operator": "t"} {
		if w := onWeb(t, f, role, 1)[0]; w.TaskID != task || w.TaskKind != bulkKindExec || !w.Automatic || w.Mine {
			t.Errorf("%s sees %+v", role, w)
		}
	}
	for name, c := range map[string]struct {
		who, project, host string
		want               apierror.Code
	}{
		"not a member":              {"non-member", "A", "", apierror.CodeForbidden},
		"a host of another project": {"viewer", "A", f.hostB.ID, apierror.CodeNotFound},
	} {
		_, err := f.svc.ListHostWork.Do(t.Context(), f.callers[c.who], &HostWorkRequest{HostTarget: HostTarget{Project: c.project, HostID: c.host}})
		if KindOf(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
}

// When access ends, the terminal closes and leaves the list, which its user no
// longer gets.
func TestHostWork_EndsWithTheAccess(t *testing.T) {
	f := newFixture(t)
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, nil, f.hostA.AgentID), AccessRecheck: 5 * time.Millisecond})
	f.svc.workAfter = 0
	as, web := f.callers["operator"], HostTarget{HostID: f.hostA.ID}
	term, err := f.svc.OpenTerminal.Do(t.Context(), as, &TerminalRequest{HostTarget: web})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := term.WatchAccess(t.Context())
	defer stop()
	onWeb(t, f, "viewer", 1)
	m := storage.Membership{ProjectID: "A", Role: user.RoleOperator, EndsAt: time.Now().Add(-time.Second)}
	if err := f.db.Projects().SetMemberKeepAdmin(t.Context(), as.UserID, m, "projects:settings"); err != nil {
		t.Fatal(err)
	}
	onWeb(t, f, "viewer", 0)
	if !AccessEnded(ctx) {
		t.Error("the terminal is still open")
	}
	if _, err := f.svc.ListHostWork.Do(t.Context(), as, &HostWorkRequest{HostTarget: web}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("the list after the end: %v", err)
	}
}

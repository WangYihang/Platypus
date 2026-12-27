package operations

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// askForReport asks for a report on hostA while another one is being made, and
// returns once its task runs. ready lets it go on.
func askForReport(t *testing.T, f *fixture, c *Caller, req CreateHostReportRequest) (task *BulkTaskView, ready func()) {
	t.Helper()
	ready, err := f.svc.reporting.take(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	req.HostTarget = HostTarget{Project: "A", HostID: f.hostA.ID}
	if task, err = f.svc.CreateHostReport.Do(context.Background(), c, &req); err != nil {
		t.Fatal(err)
	}
	within(t, "the task runs", func() bool { return reportHost(t, f, task.ID).State == storage.BulkRunning })
	return task, ready
}

func reportHost(t *testing.T, f *fixture, id string) *storage.BulkTaskHost {
	t.Helper()
	hosts, err := f.db.BulkTasks().Hosts(context.Background(), storage.AllHosts(), id, storage.BulkHostFilter{})
	if err != nil || len(hosts) != 1 {
		t.Fatalf("hosts of the task: %v %v", hosts, err)
	}
	return hosts[0]
}

func reportIDs(t *testing.T, f *fixture) string {
	t.Helper()
	list, err := f.svc.ListHostReports.Do(context.Background(), f.callers["admin"], &ListHostReportsRequest{HostTarget: HostTarget{Host: f.hostA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, r := range list.Reports {
		ids = append(ids, r.ID)
	}
	return fmt.Sprint(ids)
}

// Nobody waits for the report, and asking twice makes one.
func TestHostReportIsATask(t *testing.T) {
	f := reportFixture(t)
	ctx, c := context.Background(), f.callers["viewer"]
	req := CreateHostReportRequest{ID: uuid.NewString(), Commands: true}
	task, ready := askForReport(t, f, c, req)
	if task.ID != req.ID || task.State != bulkTaskRunning || reportIDs(t, f) != "[]" {
		t.Errorf("asked: %+v, reports %s", task, reportIDs(t, f))
	}
	again := func(c *Caller, commands bool) (*BulkTaskView, error) {
		return f.svc.CreateHostReport.Do(ctx, c, &CreateHostReportRequest{Host: f.hostA.ID, ID: req.ID, Commands: commands})
	}
	if v, err := again(c, true); err != nil || v.ID != task.ID || v.State != bulkTaskRunning {
		t.Errorf("a second tap: %+v %v", v, err)
	}
	if _, err := again(c, false); KindOf(err) != apierror.CodeConflict {
		t.Errorf("another request with the id: %v", err)
	}
	if _, err := again(f.callers["admin"], true); KindOf(err) != apierror.CodeConflict {
		t.Errorf("someone else with the id: %v", err)
	}
	ready()
	if err := f.svc.bulk.wait(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if v, err := again(c, true); err != nil || v.State != bulkTaskFinished || v.Counts[storage.BulkSucceeded] != 1 || reportIDs(t, f) != "["+task.ID+"]" {
		t.Errorf("ready: %+v %v, reports %s", v, err, reportIDs(t, f))
	}

	// Who may see the reports of the host may see the task, nobody else.
	for name, want := range map[string]int{"viewer": 1, "other host": 0} {
		host := map[string]string{"viewer": f.hostA.ID, "other host": f.dbA.ID}[name]
		list, err := f.svc.ListBulkTasks.Do(ctx, c, &ListBulkTasksRequest{Project: "A", Kind: bulkKindHostReport, Host: host})
		if err != nil || len(list.Tasks) != want {
			t.Errorf("%s: %+v %v", name, list, err)
		}
	}
	if _, err := f.svc.GetBulkTask.Do(ctx, f.callers["non-member"], &BulkTaskRequest{Project: "A", ID: task.ID}); err == nil {
		t.Error("a non-member sees the task")
	}
}

// The rights count when the report is made.
func TestHostReportRightsLostMeanwhile(t *testing.T) {
	for name, change := range map[string]func(f *fixture, id string) error{
		"left the project": func(f *fixture, id string) error {
			return f.db.Projects().RemoveMember(context.Background(), "A", id)
		},
		"may no longer see values": func(f *fixture, id string) error {
			return f.db.Projects().AddMember(context.Background(), "A", id, user.RoleViewer)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := reportFixture(t)
			c := f.callers["operator"]
			task, ready := askForReport(t, f, c, CreateHostReportRequest{Values: true})
			if err := change(f, c.UserID); err != nil {
				t.Fatal(err)
			}
			ready()
			if err := f.svc.bulk.wait(context.Background(), task.ID); err != nil {
				t.Fatal(err)
			}
			if h := reportHost(t, f, task.ID); h.State != storage.BulkCancelled || h.Code != bulkCodeForbidden || reportIDs(t, f) != "[]" {
				t.Errorf("%+v, reports %s", h, reportIDs(t, f))
			}
		})
	}
}

// A report whose server stopped is not made, says so and can be asked for again.
func TestHostReportServerStopped(t *testing.T) {
	f := reportFixture(t)
	ctx, c := context.Background(), f.callers["admin"]
	old := newBulkServer(f.db, nil, "r/1", bulkPointSend)
	task, err := old.svc.CreateHostReport.Do(ctx, c, &CreateHostReportRequest{Host: f.hostA.ID, Sections: []string{"ssh"}})
	if err != nil {
		t.Fatal(err)
	}
	waitClosed(t, "the server stops", old.killed)
	f.svc = newBulkServer(f.db, nil, "r/2", "").svc
	f.svc.bulk.sweep(ctx)
	if h := reportHost(t, f, task.ID); h.State != storage.BulkUnknown || h.Code != "server_stopped" || h.FinishedAt == 0 {
		t.Errorf("after the restart: %+v", h)
	}
	next, err := f.svc.RetryBulkTask.Do(ctx, c, &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}, States: []string{storage.BulkUnknown}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.bulk.wait(ctx, next.ID); err != nil {
		t.Fatal(err)
	}
	if next.RetryOf != task.ID || reportIDs(t, f) != "["+next.ID+"]" || f.readReport(t, c, next.ID).state("packages") != ReportLeftOut {
		t.Errorf("again: %+v, reports %s", next, reportIDs(t, f))
	}
}

func TestHostReportFailureHasAReason(t *testing.T) {
	_, large := encodeHostReport(&HostReport{}, 1)
	for want, err := range map[string]error{
		bulkCodeReportTooLarge: large,
		bulkCodeReportTimeout:  &Error{Kind: apierror.CodeInternal, Msg: "load", Err: context.DeadlineExceeded},
		bulkCodeReportFailed:   &Error{Kind: apierror.CodeInternal, Msg: "store report", Err: fmt.Errorf("disk full")},
	} {
		if out := reportOutcome(err); out.state != storage.BulkFailed || out.code != want || out.err == "" {
			t.Errorf("%s: %+v", want, out)
		}
	}
}

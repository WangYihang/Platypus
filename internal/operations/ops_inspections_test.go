package operations

import (
	"context"
	"log/slog"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inspections"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func inspectionFields(name string, checks ...storage.InspectionCheck) InspectionFields {
	return InspectionFields{Name: &name, Checks: &checks}
}

// inspected is a project with an inspection of two checks, of which one needs
// inventory:read, that ran once.
func inspected(t *testing.T) (*fixture, *InspectionView, *InspectionRunView) {
	t.Helper()
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	i, err := f.svc.CreateInspection.Do(ctx, f.callers["admin"], &CreateInspectionRequest{
		Project: "A", InspectionFields: inspectionFields(" Baseline ", storage.InspectionCheck{Check: inspections.AllowedPorts}, storage.InspectionCheck{Check: inspections.Sudo}),
	})
	if err != nil || i.Name != "Baseline" || i.Checks[0].Check != inspections.Sudo || i.Checks[0].Severity != "medium" {
		t.Fatalf("created %+v, %v", i, err)
	}
	run, err := f.svc.RunInspection.Do(ctx, f.callers["operator"], &InspectionRequest{Project: "A", ID: i.ID})
	if err != nil || run.State != "running" || run.Checks[0].Counts != nil || run.HostsFailed != nil {
		t.Fatalf("started %+v, %v", run, err)
	}
	if _, err := f.svc.RunInspection.Do(ctx, f.callers["operator"], &InspectionRequest{Project: "A", ID: i.ID}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("a second run: %v", err)
	}
	if err := inspections.NewRunner(f.db, slog.New(slog.DiscardHandler)).Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	return f, i, run
}

func TestInspectionPermissions(t *testing.T) {
	f, i, run := inspected(t)
	ctx := context.Background()
	name := "other"
	calls := map[string]func(c *Caller, project string) error{
		"list": func(c *Caller, p string) error {
			_, err := f.svc.ListInspections.Do(ctx, c, &ListInspectionsRequest{Project: p})
			return err
		},
		"runs": func(c *Caller, p string) error {
			_, err := f.svc.ListInspectionRuns.Do(ctx, c, &ListInspectionRunsRequest{Project: p, InspectionID: i.ID})
			return err
		},
		"run detail": func(c *Caller, p string) error {
			_, err := f.svc.GetInspectionRun.Do(ctx, c, &InspectionRunRequest{Project: p, ID: run.ID})
			return err
		},
		"results": func(c *Caller, p string) error {
			_, err := f.svc.ListInspectionResults.Do(ctx, c, &InspectionResultsRequest{InspectionRunRequest: InspectionRunRequest{Project: p, ID: run.ID}})
			return err
		},
		"export": func(c *Caller, p string) error {
			_, err := f.svc.ExportInspectionResults.Do(ctx, c, &InspectionResultsRequest{InspectionRunRequest: InspectionRunRequest{Project: p, ID: run.ID}})
			return err
		},
		"start": func(c *Caller, p string) error {
			_, err := f.svc.RunInspection.Do(ctx, c, &InspectionRequest{Project: p, ID: i.ID})
			return err
		},
		"update": func(c *Caller, p string) error {
			_, err := f.svc.UpdateInspection.Do(ctx, c, &UpdateInspectionRequest{InspectionRequest: InspectionRequest{Project: p, ID: i.ID}, InspectionFields: InspectionFields{Name: &name}})
			return err
		},
		"create": func(c *Caller, p string) error {
			_, err := f.svc.CreateInspection.Do(ctx, c, &CreateInspectionRequest{Project: p, InspectionFields: inspectionFields("x", storage.InspectionCheck{Check: inspections.Disk})})
			return err
		},
		"delete": func(c *Caller, p string) error {
			_, err := f.svc.DeleteInspection.Do(ctx, c, &InspectionRequest{Project: p, ID: i.ID})
			return err
		},
	}
	reads := []string{"list", "runs", "run detail", "results", "export"}
	for role, may := range map[string][]string{"non-member": nil, "viewer": reads, "operator": append([]string{"start"}, reads...)} {
		for call, do := range calls {
			if err := do(f.callers[role], "A"); (err == nil) != slices.Contains(may, call) || err != nil && KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s of %s: %v", call, role, err)
			}
		}
	}
	for _, call := range []string{"runs", "run detail", "results", "export", "start", "update", "delete"} {
		if err := calls[call](f.callers["global-admin"], "B"); KindOf(err) != apierror.CodeNotFound {
			t.Errorf("%s through another project: %v", call, err)
		}
	}
	for _, call := range []string{"start", "update", "create", "delete"} {
		if err := calls[call](f.callers["admin"], "A"); err != nil {
			// The operator's run goes on: nobody sweeps here.
			if call != "start" || KindOf(err) != apierror.CodeConflict {
				t.Errorf("%s of admin: %v", call, err)
			}
		}
	}
}

// Who may not read what a check judges sees neither its results nor its
// numbers, only that there is one, and may not add it.
func TestInspectionHiddenChecks(t *testing.T) {
	f, i, run := inspected(t)
	ctx := context.Background()
	limited := *f.callers["admin"]
	limited.Token, limited.EnforceScopes, limited.Limits = true, true, &storage.TokenProjects{All: true}
	limited.Scopes = []string{string(authz.HostsRead), string(authz.AlertsManage)}

	for _, tc := range []struct {
		name    string
		caller  *Caller
		checks  int
		results int
	}{{"all", f.callers["viewer"], 2, 2}, {"limited", &limited, 1, 1}} {
		got, err := f.svc.GetInspectionRun.Do(ctx, tc.caller, &InspectionRunRequest{Project: "A", ID: run.ID})
		if err != nil || got.State != "finished" || len(got.Checks) != tc.checks || got.HiddenChecks != 2-tc.checks || (got.HostsFailed != nil) != (tc.checks == 2) {
			t.Fatalf("%s: run %+v, %v", tc.name, got, err)
		}
		if n := *got.Checks[0].Counts; n != (InspectionRunCounts{Unknown: got.Hosts}) || got.Hosts == 0 {
			t.Errorf("%s: counts %+v of %d hosts", tc.name, n, got.Hosts)
		}
		req := &InspectionResultsRequest{InspectionRunRequest: InspectionRunRequest{Project: "A", ID: run.ID}, HostID: f.hostA.ID}
		page, err := f.svc.ListInspectionResults.Do(ctx, tc.caller, req)
		if err != nil || len(page.Results) != tc.results || page.HiddenChecks != 2-tc.checks {
			t.Errorf("%s: results %+v, %v", tc.name, page, err)
		}
		req.Check = inspections.AllowedPorts
		if page, err = f.svc.ListInspectionResults.Do(ctx, tc.caller, req); err != nil || len(page.Results) != tc.results-1 {
			t.Errorf("%s: asks for the ports: %+v, %v", tc.name, page, err)
		}
		exp, err := f.svc.ExportInspectionResults.Do(ctx, tc.caller, &InspectionResultsRequest{InspectionRunRequest: req.InspectionRunRequest})
		if err != nil {
			t.Fatal(err)
		}
		rows, err := exp.Next(ctx)
		if err != nil || len(rows) != tc.checks*got.Hosts || exp.HiddenChecks != 2-tc.checks {
			t.Errorf("%s: exports %d rows, %v", tc.name, len(rows), err)
		}
	}
	update := &UpdateInspectionRequest{InspectionRequest: InspectionRequest{Project: "A", ID: i.ID}, InspectionFields: InspectionFields{Checks: &[]storage.InspectionCheck{{Check: inspections.AllowedPorts}}}}
	if _, err := f.svc.UpdateInspection.Do(ctx, &limited, update); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("adds a check on data it may not read: %v", err)
	}
}

func TestInspectionValues(t *testing.T) {
	f, i, run := inspected(t)
	ctx, admin := context.Background(), f.callers["admin"]
	blank, scope := " ", storage.AlertScope{Tag: "a=b", NotTag: "a=b"}
	for name, fields := range map[string]InspectionFields{
		"nothing": {}, "name": {Name: &blank}, "checks": {Checks: &[]storage.InspectionCheck{}}, "scope": {Scope: &scope},
		"schedule": {Schedule: &storage.InspectionSchedule{Every: storage.EveryDay}},
	} {
		if _, err := f.svc.UpdateInspection.Do(ctx, admin, &UpdateInspectionRequest{InspectionRequest: InspectionRequest{Project: "A", ID: i.ID}, InspectionFields: fields}); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.svc.CreateInspection.Do(ctx, admin, &CreateInspectionRequest{Project: "A"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("neither name nor checks: %v", err)
	}
	for _, req := range []InspectionResultsRequest{{Result: "bad"}, {Check: "bad"}, {Change: "bad"}, {ListPage: ListPage{Cursor: "bad"}}, {ListPage: ListPage{Limit: "bad"}}} {
		req.InspectionRunRequest = InspectionRunRequest{Project: "A", ID: run.ID}
		if _, err := f.svc.ListInspectionResults.Do(ctx, admin, &req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%+v: %v", req, err)
		}
	}
	for range MaxInspections - 1 {
		if _, err := f.svc.CreateInspection.Do(ctx, admin, &CreateInspectionRequest{Project: "A", InspectionFields: inspectionFields("x", storage.InspectionCheck{Check: inspections.Disk})}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.svc.CreateInspection.Do(ctx, admin, &CreateInspectionRequest{Project: "A", InspectionFields: inspectionFields("x", storage.InspectionCheck{Check: inspections.Disk})}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("one too many: %v", err)
	}
	page, err := f.svc.ListInspections.Do(ctx, admin, &ListInspectionsRequest{Project: "A", ListPage: ListPage{Limit: "3"}})
	if err != nil || len(page.Inspections) != 3 || page.NextCursor == "" || page.Inspections[0].LastRun == nil || page.Inspections[1].LastRun != nil {
		t.Errorf("listed %+v, %v", page, err)
	}

	// The checks changed since: the detail of the next run names the one
	// that is gone.
	if _, err := f.svc.UpdateInspection.Do(ctx, admin, &UpdateInspectionRequest{
		InspectionRequest: InspectionRequest{Project: "A", ID: i.ID}, InspectionFields: InspectionFields{Checks: &[]storage.InspectionCheck{{Check: inspections.Sudo}}},
	}); err != nil {
		t.Fatal(err)
	}
	next, err := f.svc.RunInspection.Do(ctx, admin, &InspectionRequest{Project: "A", ID: i.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := inspections.NewRunner(f.db, slog.New(slog.DiscardHandler)).Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.GetInspectionRun.Do(ctx, admin, &InspectionRunRequest{Project: "A", ID: next.ID})
	if err != nil || got.PreviousRunID != run.ID || !slices.Equal(got.GoneChecks, []string{inspections.AllowedPorts}) || got.GoneHostsTotal != 0 {
		t.Errorf("the next run: %+v, %v", got, err)
	}
}

func TestInspectionSchedule(t *testing.T) {
	f, i, run := inspected(t)
	ctx, admin := context.Background(), f.callers["admin"]
	update := func(fields InspectionFields) *InspectionView {
		t.Helper()
		v, err := f.svc.UpdateInspection.Do(ctx, admin, &UpdateInspectionRequest{InspectionRequest: InspectionRequest{Project: "A", ID: i.ID}, InspectionFields: fields})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if i.Schedule != nil || i.NextRunAtMs != 0 || i.OnlyNewFailures || run.StartedBy == "" {
		t.Errorf("by hand: %+v", i)
	}
	nightly := storage.InspectionSchedule{Every: storage.EveryWeek, Weekday: "sunday", At: "03:00"}
	set := update(InspectionFields{Schedule: &nightly, OnlyNewFailures: ptr(true)})
	if set.Schedule == nil || set.Schedule.TimeZone != "UTC" || !set.OnlyNewFailures || set.NextRunAtMs <= f.svc.now().UnixMilli() {
		t.Fatalf("every week: %+v", set)
	}
	if v := update(InspectionFields{Name: ptr("Sundays")}); v.Schedule == nil || v.NextRunAtMs != set.NextRunAtMs || !v.OnlyNewFailures {
		t.Errorf("renaming changed the schedule: %+v", v)
	}
	if v := update(InspectionFields{Schedule: &storage.InspectionSchedule{}}); v.Schedule != nil || v.NextRunAtMs != 0 {
		t.Errorf("by hand again: %+v", v)
	}
}

// The event of a channel counts the results of all checks, so whoever adds
// it has to be allowed to read each.
func TestInspectionEventNeeds(t *testing.T) {
	for _, c := range inspections.Checks {
		if c.Reads != authz.HostsRead && c.Reads != authz.InventoryRead {
			t.Errorf("%s needs %s: have applyEvents ask for it", c.ID, c.Reads)
		}
	}
}

func TestInspectionRunsAreRateLimited(t *testing.T) {
	f, i, _ := inspected(t)
	f.svc = New(Deps{DB: f.db, Limiter: &countingLimiter{}})
	_, err := f.svc.RunInspection.Do(context.Background(), f.callers["operator"], &InspectionRequest{Project: "A", ID: i.ID})
	if KindOf(err) != apierror.CodeRateLimited {
		t.Errorf("run: %v", err)
	}
}

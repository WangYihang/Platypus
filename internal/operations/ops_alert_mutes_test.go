package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestAlertMutes(t *testing.T) {
	f, ids := alertFixture(t)
	ctx := context.Background()
	operator, viewer := f.callers["operator"], f.callers["viewer"]
	end := time.Now().Add(2 * time.Hour).UnixMilli()

	if _, err := f.svc.CreateAlertMute.Do(ctx, viewer, &CreateAlertMuteRequest{Project: "A", EndsAtMs: end}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("a viewer mutes: %v", err)
	}
	m, err := f.svc.CreateAlertMute.Do(ctx, operator, &CreateAlertMuteRequest{Project: "A", HostID: f.hostA.ID, EndsAtMs: end, Reason: " new memory "})
	if err != nil {
		t.Fatal(err)
	}
	if m.Hostname == "" || m.Reason != "new memory" || m.CreatedByName == "" || m.EndsAtMs != end || m.StartsAtMs > time.Now().UnixMilli() {
		t.Errorf("mute %+v", m)
	}
	until := func(kind string) int64 {
		t.Helper()
		a, err := f.svc.GetAlert.Do(ctx, operator, &AlertRequest{Project: "A", ID: ids[kind]})
		if err != nil {
			t.Fatal(err)
		}
		return a.MutedUntilMs
	}
	if until(storage.AlertHostOffline) != end || until(storage.AlertLoginAfterFailures) != 0 {
		t.Errorf("muted until %d and %d, want %d and 0", until(storage.AlertHostOffline), until(storage.AlertLoginAfterFailures), end)
	}

	// A viewer sees the mute, but not one of a rule that it may not read.
	rules, err := f.svc.ListAlertRules.Do(ctx, operator, &ListAlertRulesRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules.Rules {
		if r.Kind == storage.AlertLoginAfterFailures {
			if _, err := f.svc.CreateAlertMute.Do(ctx, operator, &CreateAlertMuteRequest{Project: "A", RuleID: r.ID, EndsAtMs: end}); err != nil {
				t.Fatal(err)
			}
		}
	}
	count := func(c *Caller, req ListAlertMutesRequest) int {
		t.Helper()
		req.Project = "A"
		page, err := f.svc.ListAlertMutes.Do(ctx, c, &req)
		if err != nil {
			t.Fatal(err)
		}
		return len(page.Mutes)
	}
	if o, v := count(operator, ListAlertMutesRequest{}), count(viewer, ListAlertMutesRequest{}); o != 2 || v != 1 {
		t.Errorf("the operator lists %d and the viewer %d, want 2 and 1", o, v)
	}
	if n := count(operator, ListAlertMutesRequest{HostID: "another"}); n != 1 {
		t.Errorf("%d mutes for another host, want 1", n)
	}

	later := end + time.Hour.Milliseconds()
	if m, err = f.svc.MoveAlertMuteEnd.Do(ctx, operator, &MoveAlertMuteEndRequest{Project: "A", ID: m.ID, EndsAtMs: later}); err != nil || m.EndsAtMs != later {
		t.Errorf("moved: %+v, %v", m, err)
	}
	ref := &AlertMuteRequest{Project: "A", ID: m.ID}
	if _, err := f.svc.EndAlertMute.Do(ctx, f.callers["admin"], &AlertMuteRequest{Project: "B", ID: m.ID}); err == nil {
		t.Error("ended through another project")
	}
	if _, err := f.svc.EndAlertMute.Do(ctx, operator, ref); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.EndAlertMute.Do(ctx, operator, ref); KindOf(err) != apierror.CodeConflict {
		t.Errorf("ended twice: %v", err)
	}
	if all, current := count(operator, ListAlertMutesRequest{}), count(operator, ListAlertMutesRequest{Current: true}); all != 2 || current != 1 {
		t.Errorf("%d mutes and %d current, want 2 and 1", all, current)
	}
}

func TestAlertMuteChecks(t *testing.T) {
	f, _ := alertFixture(t)
	now := time.Now()
	at := func(days int) int64 { return now.Add(time.Duration(days)*24*time.Hour + time.Hour).UnixMilli() }
	for name, c := range map[string]struct {
		req  CreateAlertMuteRequest
		want apierror.Code
	}{
		"no end":          {CreateAlertMuteRequest{}, apierror.CodeInvalidArgument},
		"in the past":     {CreateAlertMuteRequest{EndsAtMs: at(-1)}, apierror.CodeInvalidArgument},
		"ends first":      {CreateAlertMuteRequest{StartsAtMs: at(2), EndsAtMs: at(1)}, apierror.CodeInvalidArgument},
		"too long":        {CreateAlertMuteRequest{EndsAtMs: at(30)}, apierror.CodeInvalidArgument},
		"too far ahead":   {CreateAlertMuteRequest{StartsAtMs: at(30), EndsAtMs: at(31)}, apierror.CodeInvalidArgument},
		"host and tag":    {CreateAlertMuteRequest{HostID: f.hostA.ID, Tag: "env", EndsAtMs: at(1)}, apierror.CodeInvalidArgument},
		"another project": {CreateAlertMuteRequest{HostID: f.dbB.ID, EndsAtMs: at(1)}, apierror.CodeNotFound},
		"no such rule":    {CreateAlertMuteRequest{RuleID: "x", EndsAtMs: at(1)}, apierror.CodeNotFound},
	} {
		c.req.Project = "A"
		if _, err := f.svc.CreateAlertMute.Do(context.Background(), f.callers["operator"], &c.req); KindOf(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
}

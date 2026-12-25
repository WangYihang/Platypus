package operations

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestTakeAlerts(t *testing.T) {
	f, ids := alertFixture(t)
	ctx, op, admin := context.Background(), f.callers["operator"], f.callers["admin"]
	finding, login := ids[storage.AlertFindingNew], ids[storage.AlertLoginAfterFailures]
	take := func(c *Caller, over bool, list ...string) (*TakenAlerts, error) {
		return f.svc.TakeAlerts.Do(ctx, c, &TakeAlertsRequest{Project: "A", IDs: list, TakeOver: over})
	}
	if _, err := take(f.callers["viewer"], false, finding); KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("viewer: %v", err)
	}
	if _, err := take(op, false, finding, "no-such"); KindOf(err) != apierror.CodeNotFound {
		t.Fatalf("unknown id: %v", err)
	}
	if got, err := take(op, false, finding, finding); err != nil || got.Taken != 1 || len(got.Others) != 0 {
		t.Fatalf("take: %+v, %v", got, err)
	}
	if got, err := take(op, true, finding); err != nil || got.Taken != 0 {
		t.Fatalf("take again: %+v, %v", got, err)
	}
	got, err := take(admin, false, finding, login)
	if err != nil || got.Taken != 1 || len(got.Others) != 1 || got.Others[0].ID != finding || got.Others[0].TakenByName != "a-operator" {
		t.Fatalf("the second is not told who has it: %+v, %v", got, err)
	}
	if got, err := take(admin, true, finding); err != nil || got.Taken != 1 {
		t.Fatalf("take over: %+v, %v", got, err)
	}
	a, err := f.svc.GetAlert.Do(ctx, op, &AlertRequest{Project: "A", ID: finding})
	if err != nil || a.State != storage.AlertOpen || a.TakenByName != "a-admin" || a.TakenAtMs == 0 {
		t.Fatalf("taken alert: %+v, %v", a, err)
	}
	give := func(c *Caller) int {
		t.Helper()
		got, err := f.svc.ReleaseAlerts.Do(ctx, c, &ReleaseAlertsRequest{Project: "A", IDs: []string{finding}})
		if err != nil {
			t.Fatal(err)
		}
		return got.Released
	}
	if n := give(op); n != 0 {
		t.Fatal("somebody else gave it back")
	}
	if n := give(admin); n != 1 {
		t.Fatal("not given back")
	}
	// One that is acknowledged cannot be taken.
	if _, err := f.svc.AcknowledgeAlerts.Do(ctx, op, &AcknowledgeAlertsRequest{Project: "A", IDs: []string{finding}}); err != nil {
		t.Fatal(err)
	}
	if got, err := take(op, true, finding); err != nil || got.Taken != 0 {
		t.Fatalf("took an acknowledged alert: %+v, %v", got, err)
	}
}

func TestAlertComments(t *testing.T) {
	f, ids := alertFixture(t)
	ctx, op, admin := context.Background(), f.callers["operator"], f.callers["admin"]
	finding := ids[storage.AlertFindingNew]
	write := func(c *Caller, id, body string) (*AlertCommentView, error) {
		return f.svc.CommentAlert.Do(ctx, c, &CommentAlertRequest{Project: "A", ID: id, Body: body})
	}
	remove := func(c *Caller, id string) error {
		_, err := f.svc.DeleteAlertComment.Do(ctx, c, &DeleteAlertCommentRequest{Project: "A", ID: finding, CommentID: id})
		return err
	}
	read := func(id string) *AlertView {
		t.Helper()
		a, err := f.svc.GetAlert.Do(ctx, op, &AlertRequest{Project: "A", ID: id})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	for _, bad := range []string{" \n", strings.Repeat("字", 2001)} {
		if _, err := write(op, finding, bad); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("comment of %d bytes: %v", len(bad), err)
		}
	}
	first, err := write(op, finding, strings.Repeat("字", 2000))
	if err != nil {
		t.Fatal(err)
	}
	second, err := write(admin, finding, "cause\nwhat was done")
	if err != nil || second.UserName != "a-admin" {
		t.Fatalf("%+v, %v", second, err)
	}
	if err := remove(op, second.ID); KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("an operator deletes the comment of an admin: %v", err)
	}
	if err := remove(admin, first.ID); err != nil {
		t.Fatal(err)
	}
	if a := read(finding); len(a.Comments) != 1 || a.Comments[0].Body != "cause\nwhat was done" || a.LastTime != nil {
		t.Fatalf("comments: %+v", a)
	}
	if _, err := f.svc.TakeAlerts.Do(ctx, op, &TakeAlertsRequest{Project: "A", IDs: []string{finding}}); err != nil {
		t.Fatal(err)
	}

	// It ends, and later the same happens again: a new alert shows them.
	old, err := f.db.Alerts().Get(ctx, finding)
	if err != nil {
		t.Fatal(err)
	}
	rule, err := f.db.Alerts().Rule(ctx, old.RuleID)
	if err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Duration(rule.CooldownSec+60) * time.Second)
	for _, change := range []struct {
		storage.AlertChanges
		at time.Time
	}{
		{storage.AlertChanges{Resolve: []storage.AlertResolve{{RuleID: rule.ID, Subject: old.Subject}}}, time.Now()},
		{storage.AlertChanges{Raise: []storage.AlertRaise{{Rule: rule, HostID: old.HostID, Subject: old.Subject, Severity: "high", Title: "again"}}}, later},
	} {
		if err := f.db.Alerts().Apply(ctx, change.AlertChanges, change.at); err != nil {
			t.Fatal(err)
		}
	}
	page, err := f.svc.ListAlerts.Do(ctx, op, &ListAlertsRequest{Project: "A", Kind: storage.AlertFindingNew})
	if err != nil || len(page.Alerts) != 2 || page.Alerts[0].CommentsTotal != 0 || page.Alerts[1].CommentsTotal != 1 || page.Alerts[1].Comments != nil {
		t.Fatalf("list: %+v, %v", page, err)
	}
	a := read(page.Alerts[0].ID)
	if last := a.LastTime; a.TakenBy != "" || last == nil || last.ID != finding || last.TakenByName != "a-operator" || last.FinishedAtMs == 0 || len(last.Comments) != 1 {
		t.Fatalf("last time: %+v", a.LastTime)
	}
	if err := f.db.Alerts().AddComment(ctx, &storage.AlertComment{AlertID: finding, UserID: "u", Body: "x"}, 1, later); err != storage.ErrTooManyComments {
		t.Fatalf("one more than an alert may have: %v", err)
	}
}

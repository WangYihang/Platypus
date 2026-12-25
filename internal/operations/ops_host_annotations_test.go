package operations

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestHostAnnotations_ReadAndEditPermissions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	h := f.hostA

	// A viewer may read annotations (hosts:read), and is told it may
	// not edit them; an admin is told it may.
	for role, want := range map[string]bool{"viewer": false, "operator": false, "admin": true} {
		res, err := f.svc.GetHostAnnotations.Do(ctx, f.callers[role], &HostAnnotationsRequest{Host: h.ID})
		if err != nil {
			t.Fatalf("%s read: %v", role, err)
		}
		if res.CanEdit != want {
			t.Errorf("%s can_edit = %v, want %v", role, res.CanEdit, want)
		}
	}
	// A viewer and an operator may not edit them (needs hosts:annotate).
	// A denial is Forbidden or NotFound (the authz layer may hide the
	// resource rather than admit it exists).
	if k := KindOf(f.svc.SetHostNote.Check(ctx, f.callers["viewer"], &SetHostNoteRequest{Host: h.ID, Note: "x"})); k != apierror.CodeForbidden && k != apierror.CodeNotFound {
		t.Fatalf("viewer set note: kind = %v, want Forbidden or NotFound", k)
	}
	if k := KindOf(f.svc.SetHostTag.Check(ctx, f.callers["operator"], &SetHostTagRequest{Host: h.ID, Key: "role"})); k != apierror.CodeForbidden && k != apierror.CodeNotFound {
		t.Fatalf("operator set tag: kind = %v, want Forbidden or NotFound", k)
	}

	// An admin may edit, and the note then reads back.
	admin := f.callers["admin"]
	if _, err := f.svc.SetHostNote.Do(ctx, admin, &SetHostNoteRequest{Host: h.ID, Note: "do not reboot"}); err != nil {
		t.Fatalf("admin set note: %v", err)
	}
	res, err := f.svc.GetHostAnnotations.Do(ctx, f.callers["viewer"], &HostAnnotationsRequest{Host: h.ID})
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if res.Note.Note != "do not reboot" || res.Note.UpdatedBy != admin.Username {
		t.Fatalf("note = %+v", res.Note)
	}
}

func TestHostAnnotations_TagLifecycleAndFilter(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.callers["admin"]
	h := f.hostA

	if _, err := f.svc.SetHostTag.Do(ctx, admin, &SetHostTagRequest{Host: h.ID, Key: "role", Value: "dc"}); err != nil {
		t.Fatalf("set tag: %v", err)
	}
	// Filter by key=value finds the host.
	got, err := f.svc.ListHostsByTag.Do(ctx, f.callers["viewer"], &HostsByTagRequest{Project: h.ProjectID, Key: "role", Value: "dc"})
	if err != nil {
		t.Fatalf("list by tag: %v", err)
	}
	if len(got.HostIDs) != 1 || got.HostIDs[0] != h.ID {
		t.Fatalf("by tag = %v, want [%s]", got.HostIDs, h.ID)
	}
	// Delete removes it.
	del, err := f.svc.DeleteHostTag.Do(ctx, admin, &DeleteHostTagRequest{Host: h.ID, Key: "role"})
	if err != nil || !del.Removed {
		t.Fatalf("delete tag: removed=%v err=%v", del, err)
	}
	got, _ = f.svc.ListHostsByTag.Do(ctx, admin, &HostsByTagRequest{Project: h.ProjectID, Key: "role"})
	if len(got.HostIDs) != 0 {
		t.Fatalf("after delete, by tag = %v, want none", got.HostIDs)
	}
}

func TestHostAnnotations_Validation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.callers["admin"]
	h := f.hostA
	tt := HostTarget{Host: h.ID}

	if _, err := f.svc.SetHostTag.Do(ctx, admin, &SetHostTagRequest{HostTarget: tt, Key: "bad key!"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("bad key: kind = %v, want apierror.CodeInvalidArgument", KindOf(err))
	}
	if _, err := f.svc.SetHostTag.Do(ctx, admin, &SetHostTagRequest{HostTarget: tt, Key: ""}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("empty key: kind = %v, want apierror.CodeInvalidArgument", KindOf(err))
	}
	if _, err := f.svc.SetHostTag.Do(ctx, admin, &SetHostTagRequest{HostTarget: tt, Key: "ok", Value: "a\nb"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("control value: kind = %v, want apierror.CodeInvalidArgument", KindOf(err))
	}
	big := make([]byte, maxNoteLen+1)
	if _, err := f.svc.SetHostNote.Do(ctx, admin, &SetHostNoteRequest{HostTarget: tt, Note: string(big)}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("huge note: kind = %v, want apierror.CodeInvalidArgument", KindOf(err))
	}
}

// list_hosts filters by tag before paging, so the total and cursors
// count matching hosts only.
func TestListHosts_TagFilter(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin, viewer := f.callers["admin"], f.callers["viewer"]
	pid := f.hostA.ProjectID
	all, err := f.svc.ListHosts.Do(ctx, viewer, &ListHostsRequest{Project: pid})
	if err != nil {
		t.Fatal(err)
	}
	if all.Total < 2 {
		t.Fatalf("fixture has %d hosts in the project; want at least 2", all.Total)
	}
	for _, h := range all.Hosts[:2] {
		if _, err := f.svc.SetHostTag.Do(ctx, admin, &SetHostTagRequest{Host: h.ID, Key: "env", Value: "prod"}); err != nil {
			t.Fatalf("tag %s: %v", h.ID, err)
		}
	}
	if _, err := f.svc.SetHostTag.Do(ctx, admin, &SetHostTagRequest{Host: all.Hosts[0].ID, Key: "role", Value: "dc"}); err != nil {
		t.Fatal(err)
	}

	// One page of one host at a time: the total is the filtered count.
	var seen []string
	req := &ListHostsRequest{Project: pid, Tags: []string{" env =prod"}, Limit: 1}
	for {
		res, err := f.svc.ListHosts.Do(ctx, viewer, req)
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != 2 || len(res.Hosts) != 1 {
			t.Fatalf("page: total %d, %d hosts; want 2 and 1", res.Total, len(res.Hosts))
		}
		if len(res.Hosts[0].Tags) == 0 {
			t.Fatalf("host %s has no tags in the list", res.Hosts[0].ID)
		}
		seen = append(seen, res.Hosts[0].ID)
		if res.NextCursor == "" {
			break
		}
		req.Cursor = res.NextCursor
	}
	if len(seen) != 2 {
		t.Fatalf("paged through %v; want 2 hosts", seen)
	}

	// Two tags mean both; no match is an empty page, not an error.
	res, err := f.svc.ListHosts.Do(ctx, viewer, &ListHostsRequest{Project: pid, Tags: []string{"env=prod", "role=dc"}})
	if err != nil || res.Total != 1 || res.Hosts[0].ID != all.Hosts[0].ID {
		t.Fatalf("env=prod AND role=dc: %+v, %v", res, err)
	}
	res, err = f.svc.ListHosts.Do(ctx, viewer, &ListHostsRequest{Project: pid, Tags: []string{"env=staging"}})
	if err != nil || res.Total != 0 || len(res.Hosts) != 0 {
		t.Fatalf("env=staging: %+v, %v", res, err)
	}
	if _, err := f.svc.ListHosts.Do(ctx, viewer, &ListHostsRequest{Project: pid, Tags: []string{"bad key"}}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("invalid filter: kind = %v, want apierror.CodeInvalidArgument", KindOf(err))
	}
}

func TestParseTagFilters(t *testing.T) {
	got, err := ParseTagFilters([]string{"env", " role = dc", "", "k=a=b", "x="})
	if err != nil {
		t.Fatal(err)
	}
	want := []storage.TagFilter{{Key: "env"}, {Key: "role", Value: " dc"}, {Key: "k", Value: "a=b"}, {Key: "x"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	if _, err := ParseTagFilters([]string{"=v"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("empty key: kind = %v", KindOf(err))
	}
}

func TestBulkTagHosts(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	both := []string{f.hostA.ID, f.dbA.ID, f.hostA.ID} // a repeat counts once
	req := func(ids []string) *BulkTagHostsRequest {
		return &BulkTagHostsRequest{Project: "A", HostIDs: ids, Key: " env ", Value: "prod"}
	}

	// The permission of a single tag write, checked on the project.
	for role, want := range map[string]apierror.Code{"viewer": apierror.CodeForbidden, "operator": apierror.CodeForbidden, "non-member": apierror.CodeForbidden, "admin": ""} {
		if err := f.svc.BulkTagHosts.Check(ctx, f.callers[role], req(both)); (want == "") != (err == nil) {
			t.Errorf("%s: %v", role, err)
		}
	}
	admin := f.callers["admin"]
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	res, err := f.svc.BulkTagHosts.Do(ctx, admin, req(both))
	if err != nil || res.Hosts != 2 || res.Changed != 2 {
		t.Fatalf("add: %+v %v", res, err)
	}
	// One audit row for the call, naming the hosts and the key, not the value.
	meta := auditMeta(t, f, rec, "host.tag.bulk")
	if _, value := meta["value"]; value || meta["key"] != "env" || meta["changed"] != 2.0 || len(meta["host_ids"].([]any)) != 2 {
		t.Fatalf("audit meta = %v", meta)
	}
	activity.SetRecorder(nil)

	tooMany := make([]string, MaxBulkTagHosts+1)
	for i := range tooMany {
		tooMany[i] = strconv.Itoa(i)
	}
	for name, tc := range map[string]struct {
		req  *BulkTagHostsRequest
		want apierror.Code
	}{
		"another project's host": {req([]string{f.dbA.ID, f.dbB.ID}), apierror.CodeNotFound},
		"no host":                {req(nil), apierror.CodeInvalidArgument},
		"too many":               {req(tooMany), apierror.CodeInvalidArgument},
		"bad key":                {&BulkTagHostsRequest{Project: "A", HostIDs: both, Key: "a b"}, apierror.CodeInvalidArgument},
		"remove with a value":    {&BulkTagHostsRequest{Project: "A", HostIDs: both, Key: "env", Value: "x", Remove: true}, apierror.CodeInvalidArgument},
	} {
		if _, err := f.svc.BulkTagHosts.Do(ctx, admin, tc.req); KindOf(err) != tc.want {
			t.Errorf("%s: %v", name, err)
		}
	}

	res, err = f.svc.BulkTagHosts.Do(ctx, admin, &BulkTagHostsRequest{Project: "A", HostIDs: both, Key: "env", Remove: true})
	if err != nil || res.Changed != 2 {
		t.Fatalf("remove: %+v %v", res, err)
	}
	tags, err := f.db.HostAnnotations().TagsByHosts(ctx, both)
	if err != nil || len(tags) != 0 {
		t.Fatalf("tags left: %v %v", tags, err)
	}
}

// A tag that the hosts of a member depend on gives access, so changing it needs
// projects:settings, however it is written, and still when it is.
func TestProtectedTags(t *testing.T) {
	onBothDatabases(t, func(t *testing.T, l *lateChange) {
		ctx := t.Context()
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		l.svc.registerHostAnnotations()
		now := time.Now().UTC()
		check(l.db.Roles().Create(ctx, &storage.Role{Slug: "tagger", Name: "tagger", IsProject: true, CreatedAt: now, UpdatedAt: now},
			[]string{string(authz.HostsRead), string(authz.HostsAnnotate)}))
		tagger, lead := l.signedIn(t, "chen", user.RoleViewer, "tagger"), l.signedIn(t, "lead", user.RoleViewer, user.RoleAdmin)
		host := HostTarget{Project: "A", Host: l.hostA.ID}
		writes := map[string]func(c *Caller, key string) error{
			"set": func(c *Caller, key string) error {
				_, err := l.svc.SetHostTag.Do(ctx, c, &SetHostTagRequest{HostTarget: host, Key: key, Value: "web"})
				return err
			},
			"delete": func(c *Caller, key string) error {
				_, err := l.svc.DeleteHostTag.Do(ctx, c, &DeleteHostTagRequest{HostTarget: host, Key: key})
				return err
			},
			"bulk set": func(c *Caller, key string) error {
				_, err := l.svc.BulkTagHosts.Do(ctx, c, &BulkTagHostsRequest{Project: "A", HostIDs: []string{l.hostA.ID}, Key: key, Value: "db"})
				return err
			},
			"bulk delete": func(c *Caller, key string) error {
				_, err := l.svc.BulkTagHosts.Do(ctx, c, &BulkTagHostsRequest{Project: "A", HostIDs: []string{l.hostA.ID}, Key: key, Remove: true})
				return err
			},
		}
		limit := func() {
			_, err := l.db.ExecContext(ctx, `UPDATE project_members SET host_tags = '["role=web"]' WHERE user_id = 'u-a-viewer'`)
			check(err)
		}
		for name, write := range writes {
			_, err := l.db.ExecContext(ctx, `UPDATE project_members SET host_tags = '' WHERE user_id = 'u-a-viewer'`)
			check(err)
			check(write(tagger, "role"))
			l.between = limit
			if err := write(tagger, " role "); KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s: %v", name, err)
			}
			l.between = nil
			check(write(tagger, "rack"))
			check(write(lead, "role"))
			// The limit comes after the first look at it.
			c := &Call{Spec: &Spec{Action: authz.HostsAnnotate}, Caller: tagger, Resource: authz.Resource{ProjectID: "A"}, tagKey: "role"}
			if err := l.db.HostAnnotations().SetTag(l.svc.checkWrites(ctx, c), l.hostA.ID, "A", "role", "late", "chen", 1); KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s, too late: %v", name, err)
			}
		}
	})
}

package operations

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestStoredHostReportGivesNoMoreThanTheViews(t *testing.T) {
	f := reportFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	row := f.makeReport(t, admin, CreateHostReportRequest{Commands: true, Values: true})

	full := f.readReport(t, admin, row.ID)
	for _, sec := range full.Sections {
		if sec.State != ReportIncluded {
			t.Errorf("admin: %+v", sec)
		}
	}

	viewer := f.readReport(t, f.callers["viewer"], row.ID)
	needs := map[string]string{
		"ssh": "inventory:secrets", "autostart": "inventory:secrets", "containers": "inventory:secrets", "environment": "inventory:secrets",
		"processes": "inventory:secrets", "history": "inventory:history", "logins": "inventory:history",
		"packages": "rpc:invoke", "services": "rpc:invoke", "listeners": "rpc:invoke",
	}
	raw := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(asJSON(viewer)), &raw); err != nil {
		t.Fatal(err)
	}
	for _, sec := range viewer.Sections {
		need := needs[sec.Section]
		if string(sec.Needs) != need || (sec.State == ReportNotPermitted) != (need != "") || (raw[sec.Section] == nil) != (need != "") {
			t.Errorf("viewer: %+v", sec)
		}
		if need != "" && (sec.CollectedAtUnix != 0 || sec.Notes != nil) {
			t.Errorf("viewer sees more than the name of %+v", sec)
		}
	}
	if len(viewer.Alerts.Items) != 10 || viewer.Alerts.Total != 10 || !strings.Contains(asJSON(viewer.Sections), "Not permitted: alerts of the kinds login_after_failures, login_failures.") {
		t.Errorf("viewer's alerts: %s", asJSON(viewer.Alerts))
	}

	// Nor does a model get what the tools mask for it.
	model := *admin
	model.Origin, model.MaskInventoryValues = OriginMCP, true
	for _, sec := range f.readReport(t, &model, row.ID).Sections {
		if masked := sec.Section == "history" || needs[sec.Section] == "inventory:secrets"; (string(sec.Needs) == "inventory:secrets") != masked {
			t.Errorf("model: %+v", sec)
		}
	}

	// Without commands and values the sections need what the views need.
	plain := f.readReport(t, f.callers["viewer"], f.makeReport(t, admin, CreateHostReportRequest{}).ID)
	if plain.SSH == nil || plain.Autostart == nil || plain.Environment == nil || plain.Logins != nil || strings.Contains(asJSON(plain.SSH), "last_login") {
		t.Errorf("viewer: %s", asJSON(plain))
	}

	// What the author could not see stays missing.
	limited := f.makeReport(t, f.callers["viewer"], CreateHostReportRequest{Commands: true})
	r := f.readReport(t, admin, limited.ID)
	if r.state("logins") != ReportNotPermitted || r.Logins != nil || r.state("ssh") != ReportIncluded || len(r.Alerts.Items) != 10 ||
		strings.Count(asJSON(r.Sections), "alerts of the kinds") != 1 {
		t.Errorf("a viewer's report read by an admin: %s", asJSON(r.Sections))
	}
	// Its author can read it too: there was nothing to hide in it.
	if r := f.readReport(t, f.callers["viewer"], limited.ID); r.state("ssh") != ReportIncluded {
		t.Errorf("a viewer's own report: %s", asJSON(r.Sections))
	}

	// Not of another host, and not for someone outside the project.
	for name, tc := range map[string]struct {
		caller *Caller
		host   string
	}{"other host": {admin, f.dbA.ID}, "non-member": {f.callers["non-member"], f.hostA.ID}} {
		req := &StoredHostReportRequest{Host: tc.host, ID: row.ID}
		if _, err := f.svc.GetHostReport.Do(ctx, tc.caller, req); err == nil {
			t.Errorf("%s: read", name)
		}
		if _, err := f.svc.DeleteHostReport.Do(ctx, tc.caller, req); err == nil {
			t.Errorf("%s: deleted", name)
		}
	}
}

func TestListAndDeleteHostReports(t *testing.T) {
	f := newFixture(t)
	ctx, target := context.Background(), HostTarget{Host: f.hostA.ID}
	seedAutostart(t, f, f.hostA, 1)
	byAdmin := f.makeReport(t, f.callers["admin"], CreateHostReportRequest{})
	time.Sleep(2 * time.Millisecond)
	byViewer := f.makeReport(t, f.callers["viewer"], CreateHostReportRequest{Commands: true})
	list := func(c *Caller, page ListPage) *HostReportsPage {
		t.Helper()
		res, err := f.svc.ListHostReports.Do(ctx, c, &ListHostReportsRequest{HostTarget: target, ListPage: page})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	first := list(f.callers["viewer"], ListPage{Limit: "1"})
	if first.Total != 2 || len(first.Reports) != 1 || first.Reports[0].ID != byViewer.ID || !first.Reports[0].CanDelete || !first.Reports[0].Commands ||
		first.Reports[0].CreatedByName != "a-viewer" || first.Reports[0].SizeBytes == 0 || strings.Join(first.Reports[0].Sections, ",") != "Security findings,Alerts,Autostart" {
		t.Fatalf("first page: %+v", first)
	}
	second := list(f.callers["viewer"], ListPage{Limit: "1", Cursor: first.NextCursor})
	if len(second.Reports) != 1 || second.Reports[0].ID != byAdmin.ID || second.Reports[0].CanDelete || second.NextCursor != "" {
		t.Fatalf("second page: %+v", second)
	}

	del := func(c *Caller, id string) error {
		_, err := f.svc.DeleteHostReport.Do(ctx, c, &StoredHostReportRequest{HostTarget: target, ID: id})
		return err
	}
	if err := del(f.callers["viewer"], byAdmin.ID); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("someone else's: %v", err)
	}
	for _, tc := range []struct {
		caller, id string
	}{{"viewer", byViewer.ID}, {"admin", byAdmin.ID}} {
		if err := del(f.callers[tc.caller], tc.id); err != nil {
			t.Errorf("%s: %v", tc.caller, err)
		}
	}
	if err := del(f.callers["admin"], byAdmin.ID); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("deleted twice: %v", err)
	}
	if res := list(f.callers["admin"], ListPage{}); res.Total != 0 || len(res.Reports) != 0 {
		t.Errorf("left: %+v", res)
	}
}

// A report never changes, and an archived or long offline host can still
// have one.
func TestHostReportOfAnArchivedHost(t *testing.T) {
	f := reportFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	before := f.makeReport(t, admin, CreateHostReportRequest{})
	was := asJSON(f.readReport(t, admin, before.ID))
	at := time.Now()
	if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, at.AddDate(0, 0, -90).UTC(), f.hostA.ID); err != nil {
		t.Fatal(err)
	}
	if r := f.report(t, admin, CreateHostReportRequest{}); r.Host.Online || r.Host.ArchivedAtUnix != 0 || r.state("packages") != ReportIncluded {
		t.Errorf("offline: %+v", r.Host)
	}
	if err := f.db.Hosts().Archive(ctx, f.hostA.ID, admin.UserID, "", at); err != nil {
		t.Fatal(err)
	}
	r := f.report(t, admin, CreateHostReportRequest{Values: true})
	if r.Host.ArchivedAtUnix != at.Unix() || r.Host.ArchivedBy != "a-admin" || r.Host.Online {
		t.Errorf("archived: %+v", r.Host)
	}
	for _, sec := range r.Sections {
		if sec.State != ReportIncluded {
			t.Errorf("archived: %+v", sec)
		}
	}
	if now := asJSON(f.readReport(t, admin, before.ID)); now != was {
		t.Errorf("the report changed:\n%s\nwas\n%s", now, was)
	}
}

var updateSample = flag.Bool("update-report-sample", false, "write testdata/host_report_v1.json anew; only before format 1 is released")

// A stored report of every format must open after an upgrade. The sample
// is one of format 1, as a server stored it: never change it, add one for
// the next format.
func TestHostReportFormat1StillOpens(t *testing.T) {
	const path = "testdata/host_report_v1.json"
	f := reportFixture(t)
	admin := f.callers["admin"]
	if *updateSample {
		row := f.makeReport(t, admin, CreateHostReportRequest{Commands: true, Values: true})
		stored, err := f.db.HostReports().Get(context.Background(), f.hostA.ID, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(stored.Payload, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.HostReports().Create(context.Background(), &storage.HostReport{
		ID: "old", ProjectID: "A", HostID: f.hostA.ID, CreatedAtMs: 1, CreatedByName: "someone", Format: 1, Sections: reportSectionNames(), Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	r := f.readReport(t, admin, "old")
	// Nothing of it is lost: a field that was renamed or removed would be.
	var want, got map[string]any
	if err := json.Unmarshal(payload, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(asJSON(r)), &got); err != nil {
		t.Fatal(err)
	}
	if missing := lost("", want, got); len(missing) > 0 {
		t.Errorf("lost: %v", missing)
	}

	if err := f.db.HostReports().Create(context.Background(), &storage.HostReport{
		ID: "new", ProjectID: "A", HostID: f.hostA.ID, Format: hostReportFormat + 1, Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.GetHostReport.Do(context.Background(), admin, &StoredHostReportRequest{Host: f.hostA.ID, ID: "new"}); KindOf(err) != apierror.CodeUnsupported {
		t.Errorf("a newer format: %v", err)
	}
}

func TestHostReportHasASizeLimit(t *testing.T) {
	r := &HostReport{GeneratedBy: strings.Repeat("x", 1<<20)}
	if _, err := encodeHostReport(r, 1<<20); KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(err.Error(), "larger than 1 MiB") {
		t.Errorf("too large: %v", err)
	}
	if _, err := encodeHostReport(r, 2<<20); err != nil {
		t.Error(err)
	}
}

// lost lists what is in want but not in got.
func lost(at string, want, got any) []string {
	switch w := want.(type) {
	case map[string]any:
		g, _ := got.(map[string]any)
		var out []string
		for k, v := range w {
			out = append(out, lost(at+"."+k, v, g[k])...)
		}
		return out
	case []any:
		g, _ := got.([]any)
		if len(g) != len(w) {
			return []string{at}
		}
		var out []string
		for i := range w {
			out = append(out, lost(at, w[i], g[i])...)
		}
		return out
	}
	if want != got {
		return []string{at}
	}
	return nil
}

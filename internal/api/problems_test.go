package api

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestREST_Problems(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := t.Context()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	operator, viewer := seedUserForAPITest(t, db, "operator", user.RoleViewer), seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	for who, role := range map[*user.User]user.Role{operator: user.RoleOperator, viewer: user.RoleViewer} {
		if err := db.Projects().AddMember(ctx, proj.ID, who.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	alpha, beta := seedHostForSecurityTest(t, db, proj, "alpha"), seedHostForSecurityTest(t, db, proj, "beta")
	seedHostForSecurityTest(t, db, proj, "never-checked")
	far := seedHostForSecurityTest(t, db, seedProjectForAPITest(t, db, "secret-project", admin), "secret-host")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET approval_status = 'approved'`); err != nil {
		t.Fatal(err)
	}
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db))

	collected := func(h *storage.Host, at int64, failed string, problems ...storage.Problem) {
		t.Helper()
		save := &storage.AuditSave{Snapshot: &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: at, Payload: []byte(`{}`), ContentHash: "x"}}
		for i := range problems {
			save.Problems = append(save.Problems, &problems[i])
		}
		if err := db.HostAudits(storage.InventoryKindHardware).Rebuild(ctx, h.ID, nil,
			func(*storage.HostSnapshot, []*storage.AuditItem) (*storage.AuditSave, error) { return save, nil }); err != nil {
			t.Fatal(err)
		}
		for _, outcome := range []string{"", failed} {
			if err := db.InventoryStatuses().Record(ctx, h.ID, h.ProjectID, storage.InventoryKindHardware, "schedule", at, outcome, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	raid := func(name, severity string) storage.Problem {
		return storage.Problem{Item: "disk " + name, Name: name, Problem: "raid_degraded", Severity: severity, Title: "A RAID is missing a disk", Detail: "1 missing"}
	}
	now := time.Now().Unix()
	collected(alpha, now-7200, "", raid("md0", "high"))
	collected(alpha, now, "", raid("md0", "high"), raid("md1", "critical"))
	collected(beta, now-3600, "offline", raid("md0", "high"), raid("md2", "low"))
	collected(far, now, "", raid("md0", "high"))

	base := "/api/v1/projects/" + proj.ID + "/problems"
	do := func(who *user.User, method, path string, body any, want int) (out operations.Problems) {
		t.Helper()
		w := probeReqWithPath(r, method, base+path, mintSessionForTest(t, db, who), body)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s; want %d", method, path, w.Code, w.Body, want)
		}
		if strings.Contains(w.Body.String(), "secret") {
			t.Errorf("%s: of another project: %s", path, w.Body)
		}
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	names := func(p operations.Problems) string {
		var out []string
		for _, x := range p.Problems {
			out = append(out, x.Hostname+"/"+x.Name)
		}
		return strings.Join(out, " ")
	}

	// The worst first, and of those the newest.
	all := do(viewer, "GET", "", nil, 200)
	if got := names(all); got != "alpha/md1 beta/md0 alpha/md0 beta/md2" || all.Counts != (storage.SeverityCounts{Critical: 1, High: 2, Low: 1}) || all.Hosts != 2 || all.CanMark {
		t.Errorf("all = %s, %+v", got, all)
	}
	if c := all.Coverage; len(c) != 3 || c[1].Never != 3 || c[2].Never != 0 || c[0] != (operations.ProblemCoverage{Kind: "hardware", Checked: 1, Failed: 1, Never: 1}) {
		t.Errorf("coverage = %+v", c)
	}
	if p := all.Problems[2]; p.FirstSeenUnix != now-7200 || p.CheckedAtUnix != now || !strings.Contains(p.Remediation, "mdadm") {
		t.Errorf("times = %+v", p)
	}
	if err := db.HostAnnotations().SetTag(ctx, beta.ID, proj.ID, "role", "db", "admin", now); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"?severity=critical&severity=low": "alpha/md1 beta/md2", "?kind=hardware&q=md0": "beta/md0 alpha/md0", "?q=BETA": "beta/md0 beta/md2",
		"?tag=role%3Ddb": "beta/md0 beta/md2", "?host_id=" + alpha.ID: "alpha/md1 alpha/md0", "?sort=since": "alpha/md0 beta/md0 beta/md2 alpha/md1", "?q=100%25": "",
		"?q=xyz&problem=hardware.nope": "", "?q=xyz&host_id=" + alpha.ID + "&problem=hardware.nope&problem=hardware.raid_degraded": "alpha/md1 alpha/md0",
	} {
		if got := names(do(viewer, "GET", query, nil, 200)); got != want {
			t.Errorf("%s: %s, want %s", query, got, want)
		}
	}
	for _, sort := range []string{"", "&sort=since&desc=true"} {
		seen, cursor := 0, ""
		for {
			page := do(viewer, "GET", "?limit=1"+sort+"&cursor="+cursor, nil, 200)
			seen += len(page.Problems)
			if cursor = page.NextCursor; cursor == "" || seen > 4 {
				break
			}
		}
		if seen != 4 {
			t.Errorf("%q: %d over all pages", sort, seen)
		}
	}
	for _, bad := range []string{"?kind=nope", "?severity=nope", "?sort=nope", "?cursor=nope", "?limit=ten", "?" + strings.Repeat("&problem=x", 101)} {
		do(viewer, "GET", bad, nil, 400)
	}

	mark := map[string]any{"kind": "hardware", "item": "disk md0", "problem": "raid_degraded", "note": " spare ordered "}
	unmark := "/expected?" + url.Values{"kind": {"hardware"}, "item": {"disk md0"}, "problem": {"raid_degraded"}}.Encode()
	do(viewer, "PUT", "/expected", mark, 403)
	do(viewer, "DELETE", unmark, nil, 403)
	do(operator, "PUT", "/expected", map[string]any{"kind": "hardware"}, 400)
	do(operator, "PUT", "/expected", map[string]any{"kind": "hardware", "item": "disk md0", "problem": "raid_degraded", "note": strings.Repeat("x", 501)}, 400)
	do(operator, "PUT", "/expected", map[string]any{"kind": "hardware", "item": "disk md0", "problem": "raid_degraded", "host_id": far.ID}, 404)
	do(operator, "DELETE", unmark, nil, 404)

	// On all hosts, then on one of them for another reason.
	do(operator, "PUT", "/expected", mark, 204)
	mark["host_id"], mark["note"] = alpha.ID, "test host"
	do(operator, "PUT", "/expected", mark, 204)
	left := do(operator, "GET", "", nil, 200)
	if names(left) != "alpha/md1 beta/md2" || left.Expected != 2 || left.Counts.High != 0 || !left.CanMark {
		t.Errorf("left = %s, %+v", names(left), left)
	}
	shown := do(viewer, "GET", "?expected=true&q=md0", nil, 200)
	if b, a := shown.Problems[0].Expected, shown.Problems[1].Expected; b == nil || a == nil || !b.Everywhere || b.Note != "spare ordered" ||
		b.MarkedBy != "operator" || a.Everywhere || a.Note != "test host" {
		t.Errorf("shown = %+v %+v", b, a)
	}
	// One that got worse is no longer covered.
	collected(beta, now, "", raid("md0", "critical"), raid("md2", "low"))
	if got := names(do(viewer, "GET", "", nil, 200)); !strings.Contains(got, "beta/md0") {
		t.Errorf("worse: %s", got)
	}
	do(operator, "DELETE", unmark+"&host_id="+alpha.ID, nil, 204)
	do(operator, "DELETE", unmark, nil, 204)
	if got := do(viewer, "GET", "", nil, 200); len(got.Problems) != 4 || got.Expected != 0 {
		t.Errorf("unmarked = %+v", got)
	}

	// Where the hardware is not collected, nothing is known, and nothing is said.
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET archived_at = CURRENT_TIMESTAMP WHERE id = ?`, beta.ID); err != nil {
		t.Fatal(err)
	}
	if got := names(do(viewer, "GET", "", nil, 200)); got != "alpha/md1 alpha/md0" {
		t.Errorf("with an archived host: %s", got)
	}
}

package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// reportFixture has data of every section on host web of project A.
func reportFixture(t *testing.T) *fixture {
	t.Helper()
	f, _ := alertFixture(t)
	ctx, h := context.Background(), f.hostA
	seedAutostart(t, f, h, 3)
	seedSSHAudit(t, f, h, 3)
	seedAuthEvents(t, f, h)
	seedLargeInventory(t, f, h, 10, 120)
	for kind, items := range map[string][]inventory.HostListItem{
		storage.HostListPackages:  {{Name: "bash", Value: "5.2"}, {Name: "zsh", Value: "5.9"}},
		storage.HostListServices:  {{Name: "ssh.service", Value: "active"}},
		storage.HostListListeners: {{Name: "22/tcp", Order: 22, Value: "0.0.0.0"}},
	} {
		payload, _ := json.Marshal(inventory.HostList{Source: "dpkg", Items: items})
		if err := f.db.HostLists().Save(ctx, kind, &storage.HostSnapshot{
			HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: time.Now().Unix(), UpdatedAtUnix: 5, ContentHash: "h", Payload: payload,
		}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Unix()
	if err := f.db.SecurityScans().Save(ctx, &storage.SecurityScan{
		ID: "s1", ProjectID: h.ProjectID, HostID: h.ID, StartedAtUnix: now, ChecksJSON: `[{"id":"kernel.cve","status":"error","error":"no data"}]`,
	}, []*storage.SecurityFinding{{
		ID: "f1", ScanID: "s1", HostID: h.ID, ProjectID: h.ProjectID, FindingID: "x", CheckID: "auth.sudoers", Category: "auth",
		Severity: "high", Title: "NOPASSWD", Evidence: "/etc/sudoers:9  bob ALL = NOPASSWD: /bin/x --password=raw-secret", ScannedAtUnix: now,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.ConfigAudits().Save(ctx, &storage.ConfigAudit{ID: "a1", ProjectID: h.ProjectID, HostID: h.ID, StartedAtUnix: now},
		[]*storage.ConfigLeak{{
			ID: "l1", AuditID: "a1", HostID: h.ID, ProjectID: h.ProjectID, LeakID: "y", AuditorID: "env", Category: "env", Risk: "high",
			Title: "Token", Location: "/app/.env:3", MatchRedacted: "tok_matched***", ScannedAtUnix: now,
		}}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) report(t *testing.T, c *Caller, req HostReportRequest) *HostReport {
	t.Helper()
	req.Host = f.hostA.ID
	res, err := f.svc.ExportHostReport.Do(context.Background(), c, &req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (r *HostReport) state(name string) ReportState {
	for _, sec := range r.Sections {
		if sec.Section == name {
			return sec.State
		}
	}
	return ""
}

func asJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func TestHostReportHasEverySection(t *testing.T) {
	f := reportFixture(t)
	r := f.report(t, f.callers["admin"], HostReportRequest{})
	for _, name := range reportSectionNames() {
		if r.state(name) != ReportIncluded {
			t.Errorf("%s is %s", name, r.state(name))
		}
		if !strings.Contains(asJSON(r), `"`+name+`":{`) {
			t.Errorf("no data of %s", name)
		}
	}
	if len(r.Findings.Items) == 0 || r.Findings.Counts.High == 0 || len(r.Alerts.Items) != 5 || r.Alerts.Total != 5 ||
		len(r.Config.Items) != 1 || len(r.SSH.Keys.Items) != 3 || len(r.Autostart.Items) != 3 ||
		len(r.Packages.Items) != 2 || r.Packages.Source != "dpkg" || r.History.Users.Items[0].Commands != 120 || len(r.Logins.LastLogins) == 0 {
		t.Errorf("report: %s", asJSON(r))
	}
	if r.GeneratedBy != "a-admin" || r.Host.Project != "A" || !r.Host.Online {
		t.Errorf("head: %+v", r)
	}
	for _, sec := range r.Sections {
		switch sec.Section {
		case "autostart":
			if !sec.Old || !sec.Incomplete || !slices.Contains(sec.Notes, "why") {
				t.Errorf("autostart: %+v", sec)
			}
		case "findings":
			if sec.Old || !sec.Incomplete || !strings.Contains(asJSON(sec), "kernel.cve failed: no data") {
				t.Errorf("findings: %+v", sec)
			}
		case "packages":
			if sec.Old || sec.Incomplete {
				t.Errorf("packages: %+v", sec)
			}
		}
	}
}

// Commands are in a report only when asked for, and then as the caller
// may see them. Environment values and what may be a password never are.
func TestHostReportSecrets(t *testing.T) {
	f := reportFixture(t)
	secrets := []string{"raw-secret", autostartSecret, sshSecret, "echo 1", "--token="}
	for _, role := range []string{"admin", "operator", "viewer"} {
		raw := asJSON(f.report(t, f.callers[role], HostReportRequest{}))
		for _, secret := range append(secrets, "/bin/x", typedPassword, "tok_matched") {
			if strings.Contains(raw, secret) {
				t.Errorf("%s without commands sees %q", role, secret)
			}
		}
		if !strings.Contains(raw, "/etc/sudoers:9") || !strings.Contains(raw, "API_TOKEN") {
			t.Errorf("%s: places or names are missing", role)
		}
	}

	admin := f.report(t, f.callers["admin"], HostReportRequest{Commands: true})
	raw := asJSON(admin)
	for _, want := range []string{autostartSecret, sshSecret, "/bin/x", "app --token=abc", "echo 1"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the admin's report with commands lacks %q", want)
		}
	}
	if strings.Contains(raw, typedPassword) || strings.Contains(raw, `"V001":"v"`) || len(admin.History.Recent.Items) != maxReportCommands || admin.History.Recent.Total != 120 {
		t.Errorf("report with commands: %s", raw)
	}

	// Without inventory:secrets commands are masked as in the views.
	limited := asJSON(f.report(t, historyReader(t, f), HostReportRequest{Commands: true}))
	for _, secret := range []string{autostartSecret, sshSecret} {
		if strings.Contains(limited, secret) {
			t.Errorf("without inventory:secrets the report has %q", secret)
		}
	}

	// A masked policy applies to everybody.
	if err := f.db.InventoryPolicies().Put(context.Background(), &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked}); err != nil {
		t.Fatal(err)
	}
	masked := f.report(t, f.callers["admin"], HostReportRequest{Commands: true})
	if raw := asJSON(masked.History) + asJSON(masked.Processes) + asJSON(masked.Autostart) + asJSON(masked.SSH); masked.MaskedValues == 0 ||
		strings.Contains(raw, "raw-secret") || strings.Contains(raw, autostartSecret) || strings.Contains(raw, sshSecret) || strings.Contains(raw, "token=abc") {
		t.Errorf("masked policy: %d masked, %s", masked.MaskedValues, raw)
	}
}

func TestHostReportPermissions(t *testing.T) {
	f := reportFixture(t)
	ctx := context.Background()
	r := f.report(t, f.callers["viewer"], HostReportRequest{Sections: []string{"logins", "history", "packages", "ssh", "alerts"}})
	want := map[string]ReportState{
		"logins": ReportNotPermitted, "history": ReportNotPermitted, "packages": ReportNotPermitted, "services": ReportNotPermitted,
		"ssh": ReportIncluded, "alerts": ReportIncluded, "autostart": ReportLeftOut, "findings": ReportLeftOut,
	}
	for name, state := range want {
		if r.state(name) != state {
			t.Errorf("viewer: %s is %s, want %s", name, r.state(name), state)
		}
	}
	if r.Logins != nil || r.History != nil || r.Packages != nil || r.Autostart != nil || r.Findings != nil {
		t.Errorf("viewer's report: %s", asJSON(r))
	}
	if raw := asJSON(r); len(r.Alerts.Items) != 3 || r.Alerts.Total != 3 || !strings.Contains(raw, "Not permitted: alerts of the kinds login_after_failures, login_failures.") ||
		strings.Contains(raw, `"last_login"`) {
		t.Errorf("viewer sees too much: %s", raw)
	}

	for name, c := range map[string]*Caller{"non-member": f.callers["non-member"], "other project": f.callers["viewer"]} {
		host := f.hostA.ID
		if name == "other project" {
			host = f.hostB.ID
		}
		if _, err := f.svc.ExportHostReport.Do(ctx, c, &HostReportRequest{HostTarget: HostTarget{Host: host}}); err == nil {
			t.Errorf("%s got a report", name)
		}
		if _, err := f.svc.HostReportContents.Do(ctx, c, &HostReportContentsRequest{HostTarget: HostTarget{Host: host}}); err == nil {
			t.Errorf("%s got the contents", name)
		}
	}
	if _, err := f.svc.ExportHostReport.Do(ctx, f.callers["admin"], &HostReportRequest{
		HostTarget: HostTarget{Host: f.hostA.ID}, Sections: []string{"ssh", "x"},
	}); KindOf(err) != KindInvalidArgument {
		t.Errorf("unknown section: %v", err)
	}
}

func TestHostReportWithoutData(t *testing.T) {
	f := newFixture(t)
	ctx, c := context.Background(), f.callers["admin"]
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeDisabled}); err != nil {
		t.Fatal(err)
	}
	contents, err := f.svc.HostReportContents.Do(ctx, c, &HostReportContentsRequest{HostTarget: HostTarget{Host: f.hostA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	r := f.report(t, c, HostReportRequest{})
	if asJSON(contents.Sections) != asJSON(r.Sections) {
		t.Errorf("contents %s\nreport %s", asJSON(contents.Sections), asJSON(r.Sections))
	}
	for _, sec := range r.Sections {
		note := map[string]string{
			"findings": "The host was never scanned.", "config": "The configuration files were never checked.",
			"packages": "The list was never read from the host.", "ssh": "It was never collected. Automatic collection is off.",
		}[sec.Section]
		if want := ReportNotCollected; sec.Section != "alerts" && sec.State != want || note != "" && strings.Join(sec.Notes, " ") != note {
			t.Errorf("%+v, want %s %q", sec, want, note)
		}
	}

	// The inventory has findings without a scan, unless its policy is off.
	if err := f.db.InventoryPolicies().Delete(ctx, "A", ""); err != nil {
		t.Fatal(err)
	}
	seedAutostart(t, f, f.hostA, 1)
	r = f.report(t, c, HostReportRequest{})
	if r.state("findings") != ReportIncluded || len(r.Findings.Items) == 0 || !strings.Contains(asJSON(r.Sections[0]), "findings of the inventory only") {
		t.Errorf("findings: %s", asJSON(r))
	}
}

func TestHostReportCutsLists(t *testing.T) {
	f := newFixture(t)
	ctx, h := context.Background(), f.hostA
	seedAutostart(t, f, h, 620)
	seedSSHAudit(t, f, h, 510)
	env, items := map[string]string{}, []inventory.HostListItem{}
	for i := range 700 {
		env[fmt.Sprintf("V%04d", i)] = "v"
	}
	for i := range maxReportPackages + 5 {
		items = append(items, inventory.HostListItem{Name: fmt.Sprintf("p%05d", i), Value: strings.Repeat("1", 3000)})
	}
	f.saveEnv(t, h, 5, inventory.Snapshot{Processes: []inventory.EnvProcess{proc(1, "a", "a", env), proc(2, "kthreadd", "", nil)}})
	payload, _ := json.Marshal(inventory.HostList{Items: items, Total: 9000})
	if err := f.db.HostLists().Save(ctx, storage.HostListPackages, &storage.HostSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 5, ContentHash: "h", Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	r := f.report(t, f.callers["admin"], HostReportRequest{})
	for name, got := range map[string][2]int{
		"autostart": {len(r.Autostart.Items), r.Autostart.Total}, "keys": {len(r.SSH.Keys.Items), r.SSH.Keys.Total},
		"environment": {len(r.Environment.Items), r.Environment.Total}, "packages": {len(r.Packages.Items), r.Packages.Total},
		"processes": {len(r.Processes.Items), r.Processes.Total},
	} {
		want := map[string][2]int{
			"autostart": {500, 620}, "keys": {500, 510}, "environment": {500, 700}, "packages": {maxReportPackages, 9000}, "processes": {1, 1},
		}[name]
		if got != want {
			t.Errorf("%s: %d of %d, want %d of %d", name, got[0], got[1], want[0], want[1])
		}
	}
	if v := r.Packages.Items[0].Value; len(v) > MaxInventoryTextBytes+20 || !strings.HasSuffix(v, "[cut]") {
		t.Errorf("a long value has %d bytes", len(v))
	}
	if !strings.Contains(asJSON(r.Sections), "1 kernel threads are not listed") || !strings.Contains(asJSON(r.Sections), "only 5005 of 9000 packages were read") {
		t.Errorf("sections: %s", asJSON(r.Sections))
	}
}

func TestHostReportGoesOnWhenASectionFails(t *testing.T) {
	f := reportFixture(t)
	if _, err := f.db.ExecContext(context.Background(), `UPDATE host_env_snapshots SET payload = '{', payload_encoding = ''`); err != nil {
		t.Fatal(err)
	}
	r := f.report(t, f.callers["admin"], HostReportRequest{})
	if r.state("environment") != ReportFailed || r.state("processes") != ReportFailed || r.Environment != nil || r.state("packages") != ReportIncluded {
		t.Errorf("report: %s", asJSON(r.Sections))
	}
}

func TestHostReportsWaitForAPlace(t *testing.T) {
	f := newFixture(t)
	defer func(d time.Duration) { placeWait = d }(placeWait)
	placeWait = 10 * time.Millisecond
	for range maxHostReports {
		done, err := f.svc.reporting.take(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer done()
	}
	_, err := f.svc.ExportHostReport.Do(context.Background(), f.callers["admin"], &HostReportRequest{HostTarget: HostTarget{Host: f.hostA.ID}})
	if KindOf(err) != KindUnavailable || !strings.Contains(err.Error(), "other reports, try again") {
		t.Errorf("busy: %v", err)
	}
}

func TestHostReportIsRecorded(t *testing.T) {
	f := reportFixture(t)
	rec := activity.New(f.db)
	defer activity.SetRecorder(nil)
	activity.SetRecorder(rec)
	c := *f.callers["operator"]
	c.Origin = OriginREST
	f.report(t, &c, HostReportRequest{Sections: []string{"history", "ssh"}, Commands: true, Format: "json"})
	meta := auditMeta(t, f, rec, "host.report")
	if meta["format"] != "json" || meta["commands"] != true || meta["redaction"] != "none" || fmt.Sprint(meta["sections"]) != "[ssh history]" ||
		meta["query"] != nil || strings.Contains(asJSON(meta), "secret") {
		t.Errorf("activity: %v", meta)
	}
	if slices.Contains(storage.CoalescibleActions(), "host.report") {
		t.Error("reports share an activity row")
	}
}

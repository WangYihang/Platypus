package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/pkg/version"
)

// reportFixture has data of every section on host web of project A.
func reportFixture(t *testing.T) *fixture {
	t.Helper()
	f, _ := alertFixture(t)
	ctx, h := context.Background(), f.hostA
	seedAutostart(t, f, h, 3)
	seedContainers(t, f, h, 3)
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

func (f *fixture) makeReport(t *testing.T, c *Caller, req CreateHostReportRequest) *HostReportRow {
	t.Helper()
	req.HostTarget = HostTarget{Project: "A", HostID: f.hostA.ID}
	ctx := context.Background()
	task, err := f.svc.CreateHostReport.Do(ctx, c, &req)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.bulk.wait(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	list, err := f.svc.ListHostReports.Do(ctx, c, &ListHostReportsRequest{HostTarget: req.HostTarget})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range list.Reports {
		if row.ID == task.ID {
			return &row
		}
	}
	t.Fatalf("no report: %+v", hostRows(t, f.db, task.ID))
	return nil
}

func (f *fixture) readReport(t *testing.T, c *Caller, id string) *HostReport {
	t.Helper()
	r, err := f.svc.GetHostReport.Do(context.Background(), c, &StoredHostReportRequest{Project: "A", HostID: f.hostA.ID, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// report makes a report and reads it as its author.
func (f *fixture) report(t *testing.T, c *Caller, req CreateHostReportRequest) *HostReport {
	t.Helper()
	return f.readReport(t, c, f.makeReport(t, c, req).ID)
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
	r := f.report(t, f.callers["admin"], CreateHostReportRequest{})
	for _, name := range reportSectionNames() {
		if r.state(name) != ReportIncluded {
			t.Errorf("%s is %s", name, r.state(name))
		}
		if !strings.Contains(asJSON(r), `"`+name+`":{`) {
			t.Errorf("no data of %s", name)
		}
	}
	if len(r.Findings.Items) == 0 || r.Findings.Counts.High == 0 || len(r.Alerts.Items) != 16 || r.Alerts.Total != 16 ||
		len(r.Config.Items) != 1 || len(r.SSH.Keys.Items) != 3 || len(r.Autostart.Items) != 3 || len(r.Containers.Items) != 3 || r.Containers.Images != 3 ||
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
// may see them, with secrets masked also where the policy is full. What
// may be a password never is.
func TestHostReportSecrets(t *testing.T) {
	f := reportFixture(t)
	secrets := []string{"raw-secret", autostartSecret, sshSecret, "hunter2-containers", "token=abc", typedPassword, "tok_matched"}
	for _, role := range []string{"admin", "operator", "viewer"} {
		raw := asJSON(f.report(t, f.callers[role], CreateHostReportRequest{}))
		for _, secret := range append(secrets, "/bin/x", "echo 1", "--token=", "serve --", `"value":"v"`) {
			if strings.Contains(raw, secret) {
				t.Errorf("%s without commands sees %q", role, secret)
			}
		}
		if !strings.Contains(raw, "/etc/sudoers:9") || !strings.Contains(raw, "API_TOKEN") {
			t.Errorf("%s: places or names are missing", role)
		}
	}

	admin := f.report(t, f.callers["admin"], CreateHostReportRequest{Commands: true})
	raw := asJSON(admin)
	for _, want := range []string{"/bin/x", "app --token=", "backup --token=", "serve --token=", "echo 1", inventory.Mask} {
		if !strings.Contains(raw, want) {
			t.Errorf("the admin's report with commands lacks %q", want)
		}
	}
	for _, secret := range secrets {
		if strings.Contains(raw, secret) {
			t.Errorf("the admin's report with commands has %q", secret)
		}
	}
	if strings.Contains(raw, `"value":"v"`) || admin.MaskedValues == 0 || admin.Redaction != inventory.RedactPolicy ||
		len(admin.History.Recent.Items) != maxReportCommands || admin.History.Recent.Total != 120 {
		t.Errorf("report with commands: %d masked, %s", admin.MaskedValues, raw)
	}

	// Without inventory:secrets there are no commands, as in the views.
	limited := f.report(t, historyReader(t, f), CreateHostReportRequest{Commands: true})
	if raw := asJSON(limited); limited.Redaction != inventory.RedactAll || strings.Contains(raw, "backup --token") || strings.Contains(raw, "serve --") {
		t.Errorf("without inventory:secrets: %s", raw)
	}
}

// Values of environment variables need inventory:secrets, and secrets in
// them are masked by the default patterns and the policy's own ones,
// whatever the policy's mode.
func TestHostReportValues(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	env := map[string]string{"LANG": "C", "API_TOKEN": "raw-secret", "LUNCH": "pizza", "URL": "https://bob:hunter2@db/x"}
	f.saveEnv(t, f.hostA, 5, inventory.Snapshot{
		Processes: []inventory.EnvProcess{
			proc(1, "a", "a", env), proc(2, "b", "b", env),
			proc(3, "c", "c --password hunter2", map[string]string{"LANG": "de", "API_TOKEN": "other-secret", "LONG": strings.Repeat("y", 5000)}),
		},
		Files: []inventory.EnvFile{{Path: "/etc/environment", Variables: map[string]string{"LANG": "C"}}},
	})
	for _, mode := range []string{storage.InventoryModeFull, storage.InventoryModeMasked} {
		if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: mode, RedactPatterns: []string{"LUNCH"}}); err != nil {
			t.Fatal(err)
		}
		r := f.report(t, f.callers["admin"], CreateHostReportRequest{Values: true, Commands: true})
		var got []string
		for _, v := range r.Environment.Items {
			got = append(got, fmt.Sprintf("%s=%.20s %d/%d", v.Name, *v.Value, v.Processes, v.Files))
		}
		want := []string{"API_TOKEN=[redacted] 3/0", "LANG=C 2/1", "LANG=de 1/0", "LONG=yyyyyyyyyyyyyyyyyyyy 1/0", "LUNCH=[redacted] 2/0", "URL=https://bob:[redacte 2/0"}
		if !slices.Equal(got, want) || r.MaskedValues == 0 || !r.Values {
			t.Errorf("%s: %d masked, %q", mode, r.MaskedValues, got)
		}
		for _, secret := range []string{"raw-secret", "other-secret", "hunter2", "pizza", strings.Repeat("y", MaxInventoryTextBytes+20)} {
			if strings.Contains(asJSON(r), secret) {
				t.Errorf("%s: the report has %.20q", mode, secret)
			}
		}
	}

	for role, may := range map[string]bool{"admin": true, "operator": true, "viewer": false} {
		target := HostTarget{Host: f.hostA.ID}
		contents, err := f.svc.HostReportContents.Do(ctx, f.callers[role], &HostReportContentsRequest{HostTarget: target})
		if err != nil || contents.CanSeeValues != may {
			t.Errorf("%s: %+v %v", role, contents, err)
		}
		_, err = f.svc.CreateHostReport.Do(ctx, f.callers[role], &CreateHostReportRequest{HostTarget: target, Values: true})
		if (err == nil) != may || !may && KindOf(err) != apierror.CodeForbidden {
			t.Errorf("%s: %v", role, err)
		}
	}
}

func TestHostReportPermissions(t *testing.T) {
	f := reportFixture(t)
	ctx := context.Background()
	r := f.report(t, f.callers["viewer"], CreateHostReportRequest{Sections: []string{"logins", "history", "packages", "ssh", "alerts"}})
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
	if raw := asJSON(r); len(r.Alerts.Items) != 14 || r.Alerts.Total != 14 || !strings.Contains(raw, "Not permitted: alerts of the kinds login_after_failures, login_failures.") ||
		strings.Contains(raw, `"last_login"`) {
		t.Errorf("viewer sees too much: %s", raw)
	}

	for name, c := range map[string]*Caller{"non-member": f.callers["non-member"], "other project": f.callers["viewer"]} {
		host := f.hostA.ID
		if name == "other project" {
			host = f.hostB.ID
		}
		if _, err := f.svc.CreateHostReport.Do(ctx, c, &CreateHostReportRequest{Host: host}); err == nil {
			t.Errorf("%s got a report", name)
		}
		if _, err := f.svc.HostReportContents.Do(ctx, c, &HostReportContentsRequest{Host: host}); err == nil {
			t.Errorf("%s got the contents", name)
		}
	}
	if _, err := f.svc.CreateHostReport.Do(ctx, f.callers["admin"], &CreateHostReportRequest{
		Host: f.hostA.ID, Sections: []string{"ssh", "x"},
	}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("unknown section: %v", err)
	}
}

func TestHostReportWithoutData(t *testing.T) {
	f := newFixture(t)
	ctx, c := context.Background(), f.callers["admin"]
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeDisabled}); err != nil {
		t.Fatal(err)
	}
	contents, err := f.svc.HostReportContents.Do(ctx, c, &HostReportContentsRequest{Host: f.hostA.ID})
	if err != nil {
		t.Fatal(err)
	}
	r := f.report(t, c, CreateHostReportRequest{})
	// The two were made one after the other, perhaps in another second.
	times := regexp.MustCompile(`"collected_at_unix":\d+`)
	if times.ReplaceAllString(asJSON(contents.Sections), "") != times.ReplaceAllString(asJSON(r.Sections), "") {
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
	r = f.report(t, c, CreateHostReportRequest{})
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
	r := f.report(t, f.callers["admin"], CreateHostReportRequest{})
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
	if !strings.Contains(asJSON(r.Sections), "1 kernel threads are not listed") || !strings.Contains(asJSON(r.Sections), "Only 5005 of 9000 were read from the host.") {
		t.Errorf("sections: %s", asJSON(r.Sections))
	}
}

func TestHostReportGoesOnWhenASectionFails(t *testing.T) {
	f := reportFixture(t)
	if _, err := f.db.ExecContext(context.Background(), `UPDATE host_env_snapshots SET payload = '{', payload_encoding = ''`); err != nil {
		t.Fatal(err)
	}
	r := f.report(t, f.callers["admin"], CreateHostReportRequest{})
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
	_, err := f.svc.GetHostReport.Do(context.Background(), f.callers["admin"], &StoredHostReportRequest{Host: f.hostA.ID, ID: "any"})
	if KindOf(err) != apierror.CodeUnavailable || !strings.Contains(err.Error(), "other reports, try again") {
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
	row := f.makeReport(t, &c, CreateHostReportRequest{Sections: []string{"history", "ssh"}, Commands: true})
	stored := StoredHostReportRequest{Host: f.hostA.ID, ID: row.ID}
	f.readReport(t, &c, row.ID)
	stored.Download, stored.Format = true, "json"
	if _, err := f.svc.GetHostReport.Do(context.Background(), &c, &stored); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.DeleteHostReport.Do(context.Background(), &c, &stored); err != nil {
		t.Fatal(err)
	}
	meta := auditMeta(t, f, rec, "host.report.create")
	if meta["report_id"] != row.ID || meta["commands"] != true || meta["values"] != false || meta["redaction"] != "policy" || fmt.Sprint(meta["sections"]) != "[ssh history]" ||
		meta["query"] != nil || strings.Contains(asJSON(meta), "secret") {
		t.Errorf("activity: %v", meta)
	}
	for action, format := range map[string]any{"host.report.view": nil, "host.report.download": "json", "host.report.delete": nil} {
		if meta := auditMeta(t, f, rec, action); meta["report_id"] != row.ID || meta["format"] != format {
			t.Errorf("%s: %v", action, meta)
		}
	}
}

// A report says what made it, and not which plugin collects what the caller
// may not see.
func TestHostReportVersions(t *testing.T) {
	f := reportFixture(t)
	var installed []storage.ReportedPlugin
	for _, id := range []string{"com.platypus.sys-pkg-linux", "com.platypus.sys-security", "com.platypus.sys-config-audit", "com.platypus.sys-files"} {
		installed = append(installed, storage.ReportedPlugin{PluginID: id, Version: "1.2.3", Enabled: true})
	}
	if err := f.db.HostPlugins().ReplaceReported(context.Background(), f.hostA.ID, installed, time.Now()); err != nil {
		t.Fatal(err)
	}
	row := f.makeReport(t, f.callers["admin"], CreateHostReportRequest{})
	sections := func(r *HostReport) string {
		if r.ID != row.ID || r.ServerVersion != version.Version {
			t.Errorf("report %q of server %q", r.ID, r.ServerVersion)
		}
		var out []string
		for _, c := range r.Collectors {
			out = append(out, c.PluginID+" "+c.Version+" "+strings.Join(c.Sections, "+"))
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	const seen = "com.platypus.sys-config-audit 1.2.3 config, "
	if got := sections(f.readReport(t, f.callers["admin"], row.ID)); got != seen+"com.platypus.sys-pkg-linux 1.2.3 packages, com.platypus.sys-security 1.2.3 findings" {
		t.Errorf("admin: %s", got)
	}
	if got := sections(f.readReport(t, historyReader(t, f), row.ID)); got != seen+"com.platypus.sys-security 1.2.3 findings" {
		t.Errorf("without rpc:invoke: %s", got)
	}
}

// What a look-only host refuses is no failure of the collection.
func TestHostReportSaysWhatALookOnlyHostDoesNotGive(t *testing.T) {
	var sec ReportSection
	sec.describeCollection(&InventoryKindStatus{AutoCollect: true, LastError: lookonlyRefusal})
	if !slices.Equal(sec.Notes, []string{"This host is look only and does not provide this."}) {
		t.Errorf("notes: %q", sec.Notes)
	}
	var ssh ReportSection
	ssh.incomplete("root:/root/.ssh/id_ed25519: host_look_only: path not readable on a look-only host for this method")
	if !slices.Equal(ssh.Notes, []string{"root:/root/.ssh/id_ed25519: not read, as the host is look only."}) {
		t.Errorf("notes: %q", ssh.Notes)
	}
}

const lookonlyRefusal = "host_look_only: this host is set to look only, so it answers what looks and refuses this."

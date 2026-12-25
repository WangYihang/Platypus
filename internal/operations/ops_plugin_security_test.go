package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The plugin, marketplace, security-scan and config-audit operations
// addressed the way the REST routes address them:
// plugins by agent id, scans and audits by host id, all in project A.

var pluginScanOps = []string{
	"list_plugins", "plugin_logs", "plugin_compat", "plugin_reports", "uninstall_plugin", "enable_plugin", "install_plugin", "get_plugin_settings", "save_plugin_settings",
	"bulk_install_plugin", "plugin_upgrade_preview", "upgrade_plugin", "bulk_upgrade_plugin", "plugin_updates", "security_scan", "get_security_scan", "list_security_scans", "list_security_checks", "list_security_findings", "security_findings_summary",
	"config_audit", "get_config_audit", "list_config_audits", "list_config_auditors",
	"search_marketplace", "marketplace_versions", "marketplace_status", "refresh_marketplace",
}

var errNoBuild = errors.New("no build in this test")

func (f *fixture) callPluginScanOp(name string, c *Caller, h *storage.Host) error {
	ctx := context.Background()
	byID := HostTarget{Project: "A", HostID: h.ID}
	byAgent := HostTarget{Project: "A", AgentID: h.AgentID}
	var err error
	switch name {
	case "list_plugins":
		_, err = f.svc.ListPlugins.Do(ctx, c, &PluginsRequest{HostTarget: byAgent})
	case "plugin_logs":
		_, err = f.svc.PluginLogs.Do(ctx, c, &PluginLogsRequest{HostTarget: byAgent, PluginID: "p"})
	case "plugin_compat":
		_, err = f.svc.PluginCompat.Do(ctx, c, &PluginsRequest{HostTarget: byAgent})
	case "plugin_reports":
		_, err = f.svc.PluginReports.Do(ctx, c, &PluginsRequest{HostTarget: byAgent})
	case "uninstall_plugin":
		_, err = f.svc.UninstallPlugin.Do(ctx, c, &UninstallPluginRequest{HostTarget: byAgent, PluginID: "p"})
	case "enable_plugin":
		_, err = f.svc.EnablePlugin.Do(ctx, c, &EnablePluginRequest{HostTarget: byAgent, PluginID: "p", Enabled: true})
	case "get_plugin_settings":
		_, err = f.svc.GetPluginSettings.Do(ctx, c, &PluginSettingsRequest{HostTarget: byAgent, PluginID: "p"})
	case "save_plugin_settings":
		_, err = f.svc.SavePluginSettings.Do(ctx, c, &SavePluginSettingsRequest{HostTarget: byAgent, PluginID: "p", Version: "1.0.0"})
	case "install_plugin":
		_, err = f.svc.InstallPlugin.Do(ctx, c, &InstallPluginRequest{
			HostTarget: byAgent, Source: "inline",
			Resolve: func(context.Context) (*PluginBuild, error) { return nil, errNoBuild },
		})
	case "bulk_install_plugin":
		_, err = f.svc.BulkInstallPlugin.Do(ctx, c, &BulkInstallPluginRequest{
			Project: "A", Agents: []string{h.AgentID}, Source: "inline",
			Resolve: func(context.Context) (*PluginBuild, error) { return nil, errNoBuild },
		})
	case "plugin_upgrade_preview":
		_, err = f.svc.PluginUpgradePreview.Do(ctx, c, &PluginUpgradePreviewRequest{
			HostTarget: byAgent, PluginID: "p", Version: "1.0.0",
			Resolve: func(context.Context) (*PluginBuild, error) { return nil, errNoBuild },
		})
	case "upgrade_plugin":
		_, err = f.svc.UpgradePlugin.Do(ctx, c, &UpgradePluginRequest{
			HostTarget: byAgent, PluginID: "p", Version: "1.0.0",
			Resolve: func(context.Context) (*PluginBuild, error) { return nil, errNoBuild },
		})
	case "bulk_upgrade_plugin":
		_, err = f.svc.BulkUpgradePlugin.Do(ctx, c, &BulkUpgradePluginRequest{
			Project: "A", Agents: []string{h.AgentID}, PluginID: "p", Version: "1.0.0",
			Resolve: func(context.Context) (*PluginBuild, error) { return nil, errNoBuild },
		})
	case "plugin_updates":
		_, err = f.svc.PluginUpdates.Do(ctx, c, &PluginUpdatesRequest{Project: "A"})
	case "security_scan":
		_, err = f.svc.SecurityScan.Do(ctx, c, &SecurityScanRequest{HostTarget: byID})
	case "get_security_scan":
		_, err = f.svc.GetSecurityScan.Do(ctx, c, &GetSecurityScanRequest{HostTarget: byID})
	case "list_security_scans":
		_, err = f.svc.ListSecurityScans.Do(ctx, c, &HostHistoryRequest{HostTarget: byID})
	case "list_security_checks":
		_, err = f.svc.ListSecurityChecks.Do(ctx, c, &GetHostRequest{HostTarget: byID})
	case "list_security_findings":
		_, err = f.svc.ListFindings.Do(ctx, c, &ListFindingsRequest{Project: "A"})
	case "security_findings_summary":
		_, err = f.svc.FindingsSummary.Do(ctx, c, &ProjectRequest{Project: "A"})
	case "config_audit":
		_, err = f.svc.ConfigAudit.Do(ctx, c, &ConfigAuditRequest{HostTarget: byID})
	case "get_config_audit":
		_, err = f.svc.GetConfigAudit.Do(ctx, c, &GetConfigAuditRequest{HostTarget: byID})
	case "list_config_audits":
		_, err = f.svc.ListConfigAudits.Do(ctx, c, &HostHistoryRequest{HostTarget: byID})
	case "list_config_auditors":
		_, err = f.svc.ListConfigAuditors.Do(ctx, c, &GetHostRequest{HostTarget: byID})
	case "search_marketplace":
		_, err = f.svc.SearchMarketplace.Do(ctx, c, &SearchMarketplaceRequest{})
	case "marketplace_versions":
		_, err = f.svc.MarketplaceVersions.Do(ctx, c, &MarketplaceVersionsRequest{PluginID: "p"})
	case "marketplace_status":
		_, err = f.svc.MarketplaceStatus.Do(ctx, c, &MarketplaceStatusRequest{})
	case "refresh_marketplace":
		_, err = f.svc.RefreshMarketplace.Do(ctx, c, &RefreshMarketplaceRequest{})
	default:
		panic(name)
	}
	return err
}

func TestPluginScanOperationsAuthorizationMatrix(t *testing.T) {
	f := newFixture(t)
	browse := []string{"search_marketplace", "marketplace_versions", "marketplace_status"}
	reads := append(slices.Clone(browse),
		"get_security_scan", "list_security_scans", "list_security_checks", "list_security_findings", "security_findings_summary",
		"get_config_audit", "list_config_audits", "list_config_auditors")
	operator := append(slices.Clone(reads), "security_scan", "config_audit", "plugin_reports")
	admin := slices.DeleteFunc(slices.Clone(pluginScanOps), func(op string) bool { return op == "refresh_marketplace" })
	want := map[string][]string{
		"viewer":       reads,
		"operator":     operator,
		"admin":        admin,
		"global-admin": pluginScanOps,
		"non-member":   browse,
	}
	for role, ok := range want {
		for _, op := range pluginScanOps {
			err := f.callPluginScanOp(op, f.callers[role], f.dbA)
			if got, exp := authorized(err), slices.Contains(ok, op); got != exp {
				t.Errorf("%s %s: authorized=%v want %v (err %v)", role, op, got, exp, err)
			}
			if !authorized(err) && KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s %s: refusal kind %s (%v)", role, op, KindOf(err), err)
			}
		}
	}
}

// A custom project role holding one permission may run exactly the
// project operations that declare it. refresh_marketplace is global:
// no project role reaches it.
func TestPluginScanOperationsCustomRolePerPermission(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, perm := range []authz.Action{authz.HostsRead, authz.HostsLogs, authz.HostsScan, authz.PluginsRead, authz.PluginsManage} {
		slug := "only-" + strings.ReplaceAll(string(perm), ":", "-")
		if err := f.db.Roles().Create(ctx, &storage.Role{Slug: slug, Name: slug, IsProject: true, CreatedAt: now, UpdatedAt: now},
			[]string{string(perm)}); err != nil {
			t.Fatal(err)
		}
		u := &user.User{ID: "u-" + slug, Username: slug, PasswordHash: "x", Role: user.RoleViewer, CreatedAt: now}
		if err := f.db.Users().Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Projects().AddMember(ctx, "A", u.ID, user.Role(slug)); err != nil {
			t.Fatal(err)
		}
		c := &Caller{UserID: u.ID, Username: slug, Role: user.RoleViewer, Origin: OriginREST}
		for _, op := range pluginScanOps {
			action := specAction(f.svc, op)
			exp := action == authz.Authenticated || (action == perm && op != "refresh_marketplace")
			err := f.callPluginScanOp(op, c, f.dbA)
			if got := authorized(err); got != exp {
				t.Errorf("role with %s, %s: authorized=%v want %v (err %v)", perm, op, got, exp, err)
			}
		}
	}
}

// Plugin operations refuse an agent of another project (they used to
// act on any connected agent under any project the caller could
// manage); scans and audits of a host of another project, and a scan
// id of another host, read as missing.
func TestPluginScanOperationsCrossProject(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.callers["admin"]
	for _, op := range []string{"list_plugins", "plugin_logs", "plugin_compat", "plugin_reports", "uninstall_plugin", "enable_plugin", "install_plugin"} {
		err := f.callPluginScanOp(op, admin, f.dbB)
		if KindOf(err) != apierror.CodeForbidden || err.Error() != "agent not in project" {
			t.Errorf("%s agent of B under A: %v, want agent not in project", op, err)
		}
	}
	for _, op := range []string{"security_scan", "get_security_scan", "list_security_scans", "list_security_checks",
		"config_audit", "get_config_audit", "list_config_audits", "list_config_auditors"} {
		err := f.callPluginScanOp(op, admin, f.dbB)
		if KindOf(err) != apierror.CodeNotFound || err.Error() != "host not found" {
			t.Errorf("%s host of B under A: %v, want host not found", op, err)
		}
	}
	if _, err := f.svc.ListFindings.Do(ctx, admin, &ListFindingsRequest{Project: "B"}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("findings of B by an admin of A: %v, want forbidden", err)
	}
}

func scanReply(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
	if req.GetSecurityScan() == nil {
		return &v2pb.RpcResponse{}
	}
	return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SecurityScan{SecurityScan: &v2pb.SecurityScanResponse{
		StartedAtUnix: time.Now().Unix(),
		Findings: []*v2pb.SecurityFinding{{
			Id: "ssh.permitrootlogin", CheckId: "ssh.config", Category: "ssh", Severity: "high", Title: "Root login",
		}},
		Checks: []*v2pb.CheckResult{{Id: "ssh.config", Category: "ssh", Status: "ok", FindingCount: 1}},
	}}}
}

// A scan stores its rows under the host and project it was addressed
// by, is audited, and its id is not readable through another host.
func TestSecurityScanPersistsAndAudits(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, scanReply, f.dbA.AgentID, f.dbB.AgentID)})
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	res, err := f.svc.SecurityScan.Do(ctx, f.callers["operator"], &SecurityScanRequest{Project: "A", HostID: f.dbA.ID})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scan.HostID != f.dbA.ID || res.Scan.ProjectID != "A" || len(res.Findings) != 1 {
		t.Fatalf("scan rows: %+v, %d findings", res.Scan, len(res.Findings))
	}
	got, err := f.svc.GetSecurityScan.Do(ctx, f.callers["viewer"], &GetSecurityScanRequest{Project: "A", HostID: f.dbA.ID})
	if err != nil || got.Scan.ID != res.Scan.ID {
		t.Fatalf("latest scan: %v, %+v", err, got)
	}
	page, err := f.svc.ListFindings.Do(ctx, f.callers["viewer"], &ListFindingsRequest{Project: "A"})
	if err != nil || len(page.Findings) != 1 {
		t.Fatalf("findings of A: %v, %+v", err, page)
	}

	other, err := f.svc.SecurityScan.Do(ctx, f.callers["global-admin"], &SecurityScanRequest{Project: "B", HostID: f.dbB.ID})
	if err != nil {
		t.Fatal(err)
	}
	// The scan of B's host, asked for by id through A's host.
	_, err = f.svc.GetSecurityScan.Do(ctx, f.callers["admin"], &GetSecurityScanRequest{
		Project: "A", HostID: f.dbA.ID, ScanID: other.Scan.ID,
	})
	if KindOf(err) != apierror.CodeNotFound || err.Error() != "host has never been scanned" {
		t.Fatalf("scan of another host by id: %v, want not found", err)
	}

	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var scans int
	for _, a := range rows {
		if a.Action == "security.scan" {
			scans++
		}
	}
	if scans != 2 {
		t.Fatalf("security.scan audit rows: %d, want 2", scans)
	}
}

// A check that could not run is an error, and leaves the last result alone.
func TestScansThatCouldNotRunAreNotSaved(t *testing.T) {
	f := newFixture(t)
	const missing = CodePluginNotInstalled + ": com.platypus.sys-x"
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		switch req.GetPayload().(type) {
		case *v2pb.RpcRequest_SecurityScan:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SecurityScan{SecurityScan: &v2pb.SecurityScanResponse{Error: missing}}}
		case *v2pb.RpcRequest_ConfigAudit:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConfigAudit{ConfigAudit: &v2pb.ConfigAuditResponse{Error: missing}}}
		case *v2pb.RpcRequest_ListSecurityChecks:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListSecurityChecks{ListSecurityChecks: &v2pb.ListSecurityChecksResponse{Error: missing}}}
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListConfigAuditors{ListConfigAuditors: &v2pb.ListConfigAuditorsResponse{Error: missing}}}
	}, f.dbA.AgentID)})
	for _, op := range []string{"security_scan", "config_audit", "list_security_checks", "list_config_auditors"} {
		if err := f.callPluginScanOp(op, f.callers["operator"], f.dbA); KindOf(err) != apierror.CodePluginNotInstalled {
			t.Errorf("%s: %v, want plugin_not_installed", op, err)
		}
	}
	for _, op := range []string{"get_security_scan", "get_config_audit"} {
		if err := f.callPluginScanOp(op, f.callers["operator"], f.dbA); KindOf(err) != apierror.CodeNotFound {
			t.Errorf("%s: %v, want not_found: nothing was saved", op, err)
		}
	}
}

// Agents with an earlier plugin send command lines with their secrets.
func TestConfigAuditMasksWhatItSaves(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConfigAudit{ConfigAudit: &v2pb.ConfigAuditResponse{
			Auditors: []*v2pb.AuditorResult{{Id: "shell.history", Status: "ok"}},
			Leaks:    []*v2pb.ConfigLeak{{Match: "mysql -h db -u shop -phunter2 shop", Location: "/root/.bash_history:3"}},
		}}}
	}, f.dbA.AgentID)})
	host := HostTarget{Project: "A", HostID: f.dbA.ID}
	res, err := f.svc.ConfigAudit.Do(ctx, f.callers["operator"], &ConfigAuditRequest{HostTarget: host})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := f.svc.GetConfigAudit.Do(ctx, f.callers["viewer"], &GetConfigAuditRequest{HostTarget: host})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*ConfigAuditResult{res, saved} {
		if l := r.Leaks[0]; l.MatchRedacted != "mysql -h db -u shop -p[redacted] shop" || l.Location != "/root/.bash_history:3" {
			t.Errorf("leak: %+v", l)
		}
	}
}

// Without a link service the scan and audit operations answer
// not_configured once authorized.
func TestScanOperationsWithoutLinks(t *testing.T) {
	f := newFixture(t)
	for op, msg := range map[string]string{
		"security_scan": "live security scan not configured", "config_audit": "live config audit not configured",
	} {
		err := f.callPluginScanOp(op, f.callers["operator"], f.dbA)
		if KindOf(err) != apierror.CodeNotConfigured || err.Error() != msg {
			t.Errorf("%s: %v, want not_configured %q", op, err, msg)
		}
	}
}

// What earlier versions stored: only the password goes, and only once.
func TestMaskStoredConfigAudits(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	const clean = `{"leaks":[{"match":"AKIA****WXYZ"}],  "future_field":1}`
	match := map[string]string{
		"mysql -h db-1 -u shop -phunter2 shop":     "mysql -h db-1 -u shop -p[redacted] shop",
		"curl -s -u bob:hunter2 https://shop.test": "curl -s -u [redacted] https://shop.test",
		"mode=0644": "mode=0644",
	}
	var leaks []*storage.ConfigLeak
	for m := range match {
		leaks = append(leaks, &storage.ConfigLeak{ID: m, AuditorID: "shell.history", Risk: "high", Location: "/root/.bash_history:3", MatchRedacted: m, ReferencesJSON: "[]"})
	}
	if err := f.db.ConfigAudits().Save(ctx, &storage.ConfigAudit{ID: "old", ProjectID: "A", HostID: f.dbA.ID, AuditorsJSON: "[]"}, leaks); err != nil {
		t.Fatal(err)
	}
	for id, result := range map[string]string{
		"job":   `{"leaks":[{"match":"mysql -phunter2 shop","location":"/root/.bash_history:3"}],"future_field":1}`,
		"clean": clean, "broken": "hunter2 {",
	} {
		if _, err := f.db.ExecContext(ctx, `INSERT INTO resumable_jobs (id, project_id, host_id, agent_id, plugin_id, method, state, result, next_run_at, created_at, updated_at)
			VALUES (?, 'A', ?, ?, 'com.platypus.sys-config-audit', 'config_audit', 'done', ?, 0, 1, 1)`, id, f.dbA.ID, id, []byte(result)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.db.ExecContext(ctx, `INSERT INTO config_audit_unmasked (source, id)
		SELECT 'leak', id FROM host_config_leaks UNION ALL SELECT 'job', id FROM resumable_jobs`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{3, 0} {
		if n, err := MaskStoredConfigAudits(ctx, f.db); err != nil || n != want {
			t.Fatalf("masked %d, %v; want %d", n, err, want)
		}
	}
	_, got, err := f.db.ConfigAudits().GetAudit(ctx, "old")
	if err != nil || len(got) != len(leaks) {
		t.Fatalf("%d leaks, %v", len(got), err)
	}
	for _, l := range got {
		if l.MatchRedacted != match[l.ID] || l.Location != "/root/.bash_history:3" {
			t.Errorf("%q became %q at %s", l.ID, l.MatchRedacted, l.Location)
		}
	}
	for id, want := range map[string]string{
		"job":   `{"future_field":1,"leaks":[{"location":"/root/.bash_history:3","match":"mysql -p[redacted] shop"}]}`,
		"clean": clean, "broken": "hunter2 {",
	} {
		if job, err := f.db.ResumableJobs().Get(ctx, id); err != nil || string(job.Result) != want {
			t.Errorf("job %s: %s, %v", id, job.Result, err)
		}
	}
}

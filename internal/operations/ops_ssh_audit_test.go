package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const sshSecret = "hunter2-ssh"

// seedSSHAudit stores an audit of accounts u000... with a key each,
// commands that hold a secret, and one finding.
func seedSSHAudit(t *testing.T, f *fixture, h *storage.Host, accounts int) {
	t.Helper()
	seedSSHAuditAt(t, f, h, accounts, 5)
}

func seedSSHAuditAt(t *testing.T, f *fixture, h *storage.Host, accounts int, at int64) {
	t.Helper()
	command := "backup --token=" + sshSecret
	audit := &sshaudit.Audit{UsersTotal: accounts, AuthorizedKeys: accounts, Config: sshaudit.Config{
		Settings:           []sshaudit.Setting{{Keyword: "forcecommand", Value: command}, {Keyword: "port", Value: "2222"}},
		Effective:          sshaudit.Effective{Source: sshaudit.SourceSSHD, Settings: []sshaudit.EffectiveSetting{{Keyword: "subsystem", Value: command}, {Keyword: "forcecommand", Value: "none"}}},
		EffectiveRoot:      sshaudit.Effective{Source: sshaudit.SourceSSHD, Settings: []sshaudit.EffectiveSetting{{Keyword: "authorizedkeyscommand", Value: command}}},
		ExternalKeySources: []sshaudit.KeySource{{Keyword: "authorizedprincipalscommand", Value: command}},
	}}
	var keys []*storage.SSHKey
	for i := range accounts {
		user := fmt.Sprintf("u%03d", i)
		audit.Accounts = append(audit.Accounts, &sshaudit.Account{User: user})
		keys = append(keys, &storage.SSHKey{
			Kind: storage.SSHKeyAuthorized, User: user, Path: "/k", Line: 1, KeyType: "ssh-ed25519", Fingerprint: "SHA256:" + user,
			Comment: user + "@laptop", Options: []storage.SSHKeyOption{{Name: "command", Value: &command, Known: true}, {Name: "restrict", Known: true}},
		})
	}
	if accounts > 0 {
		audit.Accounts[0].User = strings.Repeat("a", 100)
		for i := range 30 {
			audit.Accounts[0].Warnings = append(audit.Accounts[0].Warnings, sshaudit.Warning{Code: "x", Message: fmt.Sprint(i)})
		}
	}
	payload, err := json.Marshal(audit)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.SSHAudits().Save(context.Background(), &storage.HostSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: at, UpdatedAtUnix: at, ContentHash: "h", Payload: payload,
	}, keys, func(storage.SharedKeys) []*storage.AuditFinding {
		return []*storage.AuditFinding{{SecurityFinding: storage.SecurityFinding{
			FindingID: "ssh_audit.permit_tunnel", CheckID: "ssh_audit.permit_tunnel", Category: "ssh", Severity: "low", Title: "Tunnels", Evidence: "/etc/ssh/sshd_config:3",
		}, Confidence: "high"}}
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSSHAuditMasksCommands(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedSSHAudit(t, f, f.dbA, 2)
	target := HostTarget{Host: f.dbA.ID}
	answers := func(c *Caller) (string, inventory.Redaction) {
		t.Helper()
		audit, err := f.svc.GetHostSSHAudit.Do(ctx, c, &HostSSHAuditRequest{HostTarget: target})
		if err != nil {
			t.Fatal(err)
		}
		keys, err := f.svc.ListHostSSHKeys.Do(ctx, c, &HostSSHKeysRequest{HostTarget: target})
		if err != nil {
			t.Fatal(err)
		}
		found, err := f.svc.SearchSSHKeys.Do(ctx, c, &SSHKeySearchRequest{Project: "A", Comment: "LAPTOP"})
		if err != nil || len(found.Keys) != 2 {
			t.Fatalf("search = %+v, %v", found, err)
		}
		if audit.Redaction != keys.Redaction || keys.Redaction != found.Redaction {
			t.Errorf("redaction: %s, %s, %s", audit.Redaction, keys.Redaction, found.Redaction)
		}
		if audit.Config.Settings[1].Value != "2222" || audit.Config.Effective.Settings[1].Value != "none" || len(audit.Findings) != 1 {
			t.Errorf("audit = %+v, findings %+v", audit.Config, audit.Findings)
		}
		raw, err := json.Marshal([]any{audit, keys, found})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw), audit.Redaction
	}

	if raw, red := answers(f.callers["operator"]); strings.Count(raw, sshSecret) != 8 || red != inventory.RedactNone {
		t.Errorf("operator, %s: %s", red, raw)
	}
	for name, c := range map[string]*Caller{"viewer": f.callers["viewer"], "MCP without the flag": masking(f.callers["operator"])} {
		if raw, red := answers(c); strings.Contains(raw, sshSecret) || strings.Contains(raw, "backup") || red != inventory.RedactAll {
			t.Errorf("%s, %s: %s", name, red, raw)
		}
	}
	// A masked policy hides the secret, not the command.
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	if raw, red := answers(f.callers["operator"]); strings.Contains(raw, sshSecret) || strings.Count(raw, "backup") != 8 || red != inventory.RedactPolicy {
		t.Errorf("masked policy, %s: %s", red, raw)
	}
}

func TestSSHAuditPagesAndBounds(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.callers["viewer"]
	target := HostTarget{Host: f.dbA.ID}
	if res, err := f.svc.GetHostSSHAudit.Do(ctx, c, &HostSSHAuditRequest{HostTarget: target}); err != nil || res.Collected || res.Accounts == nil {
		t.Fatalf("never collected: %+v, %v", res, err)
	}
	seedSSHAudit(t, f, f.dbA, 120)

	rest, mcp := *c, *c
	rest.Origin, mcp.Origin = OriginREST, OriginMCP
	for _, caller := range []*Caller{&rest, &mcp} {
		seen, cursor, pages := map[string]bool{}, "", 0
		for {
			res, err := f.svc.GetHostSSHAudit.Do(ctx, caller, &HostSSHAuditRequest{HostTarget: target, ListPage: ListPage{Cursor: cursor}})
			if err != nil {
				t.Fatal(err)
			}
			if (cursor == "") != (res.Config != nil) {
				t.Errorf("page %d: config = %v", pages, res.Config)
			}
			if cursor == "" {
				bounded := caller == &mcp
				first := res.Accounts[0]
				if bounded != (res.Cut != nil && res.Cut.Rows["accounts.warnings"] == 10 && res.Cut.Values == 1) ||
					bounded != (len(first.Warnings) == MaxSSHAccountRows) || bounded != strings.HasSuffix(first.User, "...[cut]") {
					t.Errorf("bounded=%v: cut %+v, %d warnings, user %q", bounded, res.Cut, len(first.Warnings), first.User)
				}
			}
			for _, a := range res.Accounts {
				seen[a.User] = true
			}
			pages++
			if cursor = res.NextCursor; cursor == "" {
				break
			}
		}
		if len(seen) != 120 || pages != 3 {
			t.Errorf("%s: %d accounts in %d pages", caller.Origin, len(seen), pages)
		}
	}

	for name, err := range map[string]error{
		"account cursor": second(f.svc.GetHostSSHAudit.Do(ctx, c, &HostSSHAuditRequest{HostTarget: target, ListPage: ListPage{Cursor: "nope"}})),
		"key cursor":     second(f.svc.ListHostSSHKeys.Do(ctx, c, &HostSSHKeysRequest{HostTarget: target, ListPage: ListPage{Cursor: "nope"}})),
		"kind":           second(f.svc.ListHostSSHKeys.Do(ctx, c, &HostSSHKeysRequest{HostTarget: target, Kind: "nope"})),
	} {
		if KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	// With or without the prefix; another project sees nothing.
	for _, fp := range []string{"u007", "SHA256:u007"} {
		res, err := f.svc.SearchSSHKeys.Do(ctx, c, &SSHKeySearchRequest{Project: "A", Fingerprint: fp})
		if err != nil || len(res.Keys) != 1 || res.Keys[0].User != "u007" {
			t.Errorf("search %s = %+v, %v", fp, res, err)
		}
	}
	res, err := f.svc.SearchSSHKeys.Do(ctx, f.callers["global-admin"], &SSHKeySearchRequest{Project: f.dbB.ProjectID, Fingerprint: "u007"})
	if err != nil || len(res.Keys) != 0 {
		t.Errorf("search in B = %+v, %v", res, err)
	}
}

func second[T any](_ T, err error) error { return err }

// securityView is what each place says about dbA's security.
type securityView struct{ scan, scanChecks, checkList, project []string }

// viewSecurity reads every place that shows dbA's current findings, and
// checks that their counts agree.
func viewSecurity(t *testing.T, f *fixture) securityView {
	t.Helper()
	ctx, admin, target := context.Background(), f.callers["admin"], HostTarget{Host: f.dbA.ID}
	sorted := func(ids []string) []string { slices.Sort(ids); return ids }
	var v securityView

	page, err := f.svc.ListFindings.Do(ctx, admin, &ListFindingsRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range page.Findings {
		v.project = append(v.project, x.CheckID)
	}
	if *page.Total != len(page.Findings) {
		t.Errorf("project total %d of %v", *page.Total, v.project)
	}

	list, err := f.svc.ListSecurityChecks.Do(ctx, admin, &GetHostRequest{HostTarget: target})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list.Checks {
		v.checkList = append(v.checkList, c.GetId())
	}

	var badge *storage.ScanSummary
	hosts, err := f.svc.ListHosts.Do(ctx, admin, &ListHostsRequest{Project: "A", WithSecurity: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hosts.Hosts {
		if h.Row.ID == f.dbA.ID {
			badge = h.Security
		}
	}

	res, err := f.svc.GetSecurityScan.Do(ctx, admin, &GetSecurityScanRequest{HostTarget: target})
	if KindOf(err) == apierror.CodeNotFound {
		if badge != nil {
			t.Errorf("badge %+v without a result", badge)
		}
	} else {
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range res.Findings {
			v.scan = append(v.scan, x.CheckID)
		}
		var rows []scanCheckRow
		if err := json.Unmarshal([]byte(res.Scan.ChecksJSON), &rows); err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			v.scanChecks = append(v.scanChecks, r.ID)
		}
		n := res.Scan.SeverityCounts
		if badge == nil || badge.Counts != n || badge.ScanID != res.Scan.ID || badge.StartedAtUnix != res.Scan.StartedAtUnix {
			t.Errorf("badge %+v, scan %q %+v", badge, res.Scan.ID, n)
		}
		if n.High+n.Low != len(res.Findings) {
			t.Errorf("counts %+v of %v", n, v.scan)
		}
	}
	return securityView{sorted(v.scan), sorted(v.scanChecks), sorted(v.checkList), sorted(v.project)}
}

// TestSSHAuditInSecurityResults: an audit replaces ssh.config only while
// the policy keeps it current and it is not stale, everywhere alike.
func TestSSHAuditInSecurityResults(t *testing.T) {
	const scanAt = 10_000_000
	limit := int64(storage.SSHAuditStaleAfter.Seconds())
	const ssh = "ssh_audit.permit_tunnel"
	plain := []string{"kernel.version", "ssh.config"}
	replaced := []string{"kernel.version", ssh}
	both := []string{"kernel.version", "ssh.config", ssh}
	skip := map[string]bool{storage.InventoryKindSSHAudit: true}
	full, disabled := storage.InventoryModeFull, storage.InventoryModeDisabled
	project := func(mode string, skip map[string]bool) storage.InventoryPolicy {
		return storage.InventoryPolicy{ProjectID: "A", Mode: mode, Skip: skip}
	}
	host := func(id, mode string, skip map[string]bool) storage.InventoryPolicy {
		return storage.InventoryPolicy{ProjectID: "A", HostID: id, Mode: mode, Skip: skip}
	}
	f := newFixture(t)
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListSecurityChecks{ListSecurityChecks: &v2pb.ListSecurityChecksResponse{
			Checks: []*v2pb.AvailableSecurityCheck{{Id: "ssh.config"}, {Id: "kernel.version"}},
		}}}
	}, f.dbA.AgentID)})
	ctx, id := context.Background(), f.dbA.ID

	if v := viewSecurity(t, f); v.scan != nil || v.project != nil {
		t.Fatalf("nothing collected: %+v", v)
	}
	// An audit and no scan: the findings show on the host as well.
	seedSSHAuditAt(t, f, f.dbA, 1, scanAt)
	only := []string{ssh}
	if v := viewSecurity(t, f); !slices.Equal(v.scan, only) || !slices.Equal(v.project, only) || !slices.Equal(v.scanChecks, only) || !slices.Equal(v.checkList, both) {
		t.Fatalf("audit without a scan: %+v", v)
	}
	if _, err := f.svc.GetSecurityScan.Do(ctx, f.callers["admin"], &GetSecurityScanRequest{HostTarget: HostTarget{Host: id}, ScanID: "s1"}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("unknown scan id: %v", err)
	}

	if err := f.db.SecurityScans().Save(ctx, &storage.SecurityScan{
		ID: "s1", ProjectID: "A", HostID: id, StartedAtUnix: scanAt,
		ChecksJSON: `[{"id":"ssh.config","status":"ok","finding_count":1},{"id":"kernel.version","status":"ok","finding_count":1}]`,
	}, []*storage.SecurityFinding{
		{ID: "f1", FindingID: "ssh.root", CheckID: storage.SSHConfigCheckID, Severity: "high", Title: "t", ReferencesJSON: "[]"},
		{ID: "f2", FindingID: "k", CheckID: "kernel.version", Severity: "high", Title: "t", ReferencesJSON: "[]"},
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name     string
		age      int64
		policies []storage.InventoryPolicy
		want     []string
	}{
		{"fresh", 0, nil, replaced},
		{"at the limit", limit, nil, replaced},
		{"stale", limit + 1, nil, both},
		{"project off", 0, []storage.InventoryPolicy{project(full, skip)}, plain},
		{"project disabled", 0, []storage.InventoryPolicy{project(disabled, nil)}, plain},
		{"host off", 0, []storage.InventoryPolicy{project(full, nil), host(id, full, skip)}, plain},
		{"host on in a project that is off", 0, []storage.InventoryPolicy{project(disabled, skip), host(id, full, nil)}, replaced},
		{"another host off", 0, []storage.InventoryPolicy{host("other", full, skip)}, replaced},
		{"off and stale", limit + 1, []storage.InventoryPolicy{project(full, skip)}, plain},
	} {
		t.Run(c.name, func(t *testing.T) {
			seedSSHAuditAt(t, f, f.dbA, 1, scanAt-c.age)
			for _, p := range c.policies {
				if err := f.db.InventoryPolicies().Put(ctx, &p); err != nil {
					t.Fatal(err)
				}
				defer func() { _ = f.db.InventoryPolicies().Delete(ctx, p.ProjectID, p.HostID) }()
			}
			v := viewSecurity(t, f)
			for place, got := range map[string][]string{"scan": v.scan, "its checks": v.scanChecks, "check list": v.checkList, "project": v.project} {
				if !slices.Equal(got, c.want) {
					t.Errorf("%s: %v; want %v", place, got, c.want)
				}
			}
			// The audit stays readable, with its time.
			audit, err := f.svc.GetHostSSHAudit.Do(ctx, f.callers["viewer"], &HostSSHAuditRequest{HostTarget: HostTarget{Host: id}})
			if err != nil || audit.CollectedAtUnix != scanAt-c.age || len(audit.Findings) != 1 {
				t.Errorf("audit = %+v, %v", audit, err)
			}
			// A scan asked for by id is shown as it was.
			past, err := f.svc.GetSecurityScan.Do(ctx, f.callers["viewer"], &GetSecurityScanRequest{HostTarget: HostTarget{Host: id}, ScanID: "s1"})
			if err != nil || len(past.Findings) != 2 || past.Scan.SeverityCounts.High != 2 {
				t.Errorf("by id: %+v, %v", past, err)
			}
		})
	}
}

// TestSetInventoryPolicyKeepsUnnamedKinds: a client that only knows the
// first two kinds does not switch the SSH audit back on.
func TestSetInventoryPolicyKeepsUnnamedKinds(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	set := func(collect map[string]bool) *InventoryPolicyView {
		t.Helper()
		pv, err := f.svc.SetInventoryPolicy.Do(ctx, f.callers["admin"], &SetInventoryPolicyRequest{
			InventoryPolicyRequest: InventoryPolicyRequest{Project: "A"}, Mode: storage.InventoryModeFull, Collect: collect,
		})
		if err != nil {
			t.Fatal(err)
		}
		return pv
	}
	old := map[string]bool{storage.InventoryKindEnv: true, storage.InventoryKindHistory: false}
	if pv := set(old); !pv.Collect[storage.InventoryKindSSHAudit] {
		t.Fatalf("on by default: %+v", pv.Collect)
	}
	set(map[string]bool{storage.InventoryKindSSHAudit: false})
	if pv := set(old); pv.Collect[storage.InventoryKindSSHAudit] || !pv.Collect[storage.InventoryKindEnv] {
		t.Fatalf("switched back on: %+v", pv.Collect)
	}
}

func TestInventoryStatusSaysCollectorMissing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.db.InventoryStatuses().Record(ctx, f.dbA.ID, "A", storage.InventoryKindSSHAudit,
		storage.InventoryTriggerConnect, 1000, "plugin_not_installed", nil); err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.GetInventoryStatus.Do(ctx, f.callers["viewer"], &InventoryStatusRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range res.Kinds {
		if k.CollectorMissing != (k.Kind == storage.InventoryKindSSHAudit) {
			t.Errorf("%s: collector_missing = %v", k.Kind, k.CollectorMissing)
		}
	}
}

// A plugin installed without what it asks for reads nothing and does not say
// so: the status and the report do.
func TestInventoryStatusSaysMissingPermissions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	target := HostTarget{Host: f.dbA.ID}
	const now = 1000
	if err := f.db.InventoryStatuses().Record(ctx, f.dbA.ID, "A", storage.InventoryKindEnv, storage.InventoryTriggerManual, now, "", nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ granted, missing []string }{
		{nil, []string{"fs.read", "sysinfo"}},
		{[]string{"sysinfo"}, []string{"fs.read"}},
		{[]string{"fs.read", "sysinfo"}, nil},
	} {
		if err := f.db.HostPlugins().ReplaceReported(ctx, f.dbA.ID, []storage.ReportedPlugin{{
			PluginID: inventory.EnvPluginFor(f.dbA.OS), Version: "1.0.0", Granted: tc.granted, Enabled: true,
			Scopes: []pluginbundle.CapabilityScope{{Family: "log"}, {Family: "fs.read"}, {Family: "sysinfo"}},
		}}, time.Now()); err != nil {
			t.Fatal(err)
		}
		res, err := f.svc.GetInventoryStatus.Do(ctx, f.callers["viewer"], &InventoryStatusRequest{HostTarget: target})
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range res.Kinds {
			want := tc.missing
			if k.Kind != storage.InventoryKindEnv {
				want = nil
			}
			if !slices.Equal(k.MissingPermissions, want) {
				t.Errorf("granted %v, %s: missing %v, want %v", tc.granted, k.Kind, k.MissingPermissions, want)
			}
			sec := ReportSection{}
			sec.describeCollection(&k)
			if sec.Incomplete != (want != nil) {
				t.Errorf("granted %v, %s: section incomplete = %v, %q", tc.granted, k.Kind, sec.Incomplete, sec.Notes)
			}
		}
	}
}

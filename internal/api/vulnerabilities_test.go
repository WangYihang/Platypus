package api

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestREST_Vulnerabilities(t *testing.T) {
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	_, db := hostsTestSetup(t)
	ctx, repo := t.Context(), db.Vulnerabilities()
	admin, viewer := seedUserForAPITest(t, db, "admin", user.RoleAdmin), seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer))
	alpha, beta := seedHostForSecurityTest(t, db, proj, "alpha"), seedHostForSecurityTest(t, db, proj, "beta")
	far := seedHostForSecurityTest(t, db, seedProjectForAPITest(t, db, "secret-project", admin), "secret-host")
	_, err := db.ExecContext(ctx, `UPDATE hosts SET approval_status = 'approved'`)
	must(err)
	_, err = db.ExecContext(ctx, `UPDATE hosts SET agent_id = 'agent-a' WHERE id = ?`, alpha.ID)
	must(err)
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(fakePluginAgent(t, "agent-a", func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		return &v2pb.PluginCallResponse{Payload: []byte(`{"backend":"dpkg","packages":[{"name":"libssl3","version":"3.0.1-1+b1","source":"openssl","sourceVersion":"3.0.1-1"}]}`)}
	})))
	do := func(who *user.User, method, path string, want int, out, body any) {
		t.Helper()
		w := probeReqWithPath(r, method, "/api/v1/projects/"+proj.ID+path, mintSessionForTest(t, db, who), body)
		if w.Code != want || strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("%s %s: %d %s; want %d", method, path, w.Code, w.Body, want)
		}
		if out != nil {
			must(json.Unmarshal(w.Body.Bytes(), out))
		}
	}
	list := func(who *user.User, query string) (out operations.Vulnerabilities) {
		t.Helper()
		do(who, "GET", "/vulnerabilities"+query, 200, &out, nil)
		return out
	}

	refresh := "/hosts/" + alpha.ID + "/vulnerabilities/refresh"
	if got := list(viewer, ""); got.Enabled || got.Vulnerabilities == nil {
		t.Errorf("off = %+v", got)
	}
	do(admin, "POST", refresh, 409, nil, nil)
	must(settings.New(db, nil).Set(ctx, settings.KeyVulnerabilitiesEnabled, "true", admin.ID))
	var check operations.HostVulnerabilityCheck
	do(viewer, "POST", refresh, 403, nil, nil)
	if do(admin, "POST", refresh, 200, &check, nil); check.State != storage.VulnerabilitiesNever {
		t.Errorf("refreshed = %+v", check)
	}
	stored, err := db.HostLists().Get(ctx, storage.HostListPackages, alpha.ID)
	must(err)
	var packages inventory.HostList
	must(json.Unmarshal(stored.Payload, &packages))
	if p := packages.Items; len(p) != 1 || p[0] != (inventory.HostListItem{Name: "libssl3", Value: "3.0.1-1+b1", Source: "openssl", SourceVersion: "3.0.1-1"}) {
		t.Errorf("packages = %+v", p)
	}

	ssl := &storage.VulnerablePackage{ID: "a", Package: "openssl", Installed: "3.0.1-1", Found: []storage.PackageVulnerability{
		{ID: "CVE-1", Severity: "critical", Fixed: "3.0.2-1"}, {ID: "CVE-2", Severity: "low", Pro: "3.0.3-1"},
	}}
	for _, h := range []*storage.Host{alpha, beta, far} {
		must(repo.SaveHost(ctx, &storage.VulnerabilityCheck{HostID: h.ID, ProjectID: h.ProjectID, State: "compared", Packages: 1, JudgedAt: 7}, []*storage.VulnerablePackage{ssl}))
	}
	must(repo.SaveSource(ctx, &storage.VulnerabilitySource{ID: "debian", Releases: []string{"12"}, ImportedAt: 5, Error: "through 10.0.0.1"}))
	all := list(viewer, "?host_id="+alpha.ID)
	if v := all.Vulnerabilities; len(v) != 2 || v[0].ID != "CVE-1" || v[0].Hosts != 1 || v[1].Pro != "3.0.3-1" || v[1].OnlyPro != 1 || all.Total != 2 || all.Counts.Low != 1 ||
		all.States["compared"] != 2 || all.Host.State != "compared" || all.Packages[0].Total != 2 || all.CanMark {
		t.Errorf("list = %+v", all)
	}
	if s := all.Sources; len(s) != 1 || s[0].Name != "Debian" || !s[0].Failed || s[0].Error != "" || list(admin, "").Sources[0].Error == "" {
		t.Errorf("sources = %+v", s)
	}
	if got := list(viewer, "?host_id="+far.ID); len(got.Vulnerabilities) != 0 || got.Host != nil {
		t.Errorf("a host of another project = %+v", got)
	}
	if got := list(viewer, "?repaired=true&no_kernel=true&severity=critical&severity=high"); got.Total != 1 || got.Vulnerabilities[0].Hosts != 2 {
		t.Errorf("repaired = %+v", got)
	}
	do(viewer, "GET", "/vulnerabilities?severity=x", 400, nil, nil)
	do(viewer, "GET", "/vulnerabilities?sort=x", 400, nil, nil)

	of := "/vulnerabilities/hosts?" + url.Values{"vulnerability": {"CVE-1"}, "package": {"openssl"}}.Encode()
	do(admin, "PUT", "/problems/expected", 204, nil, map[string]any{"kind": "vulnerabilities", "item": "openssl", "problem": "CVE-1", "host_id": beta.ID, "note": "behind a proxy"})
	var hosts operations.VulnerableHosts
	if do(viewer, "GET", of, 200, &hosts, nil); len(hosts.Hosts) != 2 || hosts.Hosts[0].Expected != nil || hosts.Hosts[1].Expected.Note != "behind a proxy" || hosts.Hosts[0].Fixed != "3.0.2-1" {
		t.Errorf("hosts = %+v", hosts)
	}
	if v := list(viewer, "").Vulnerabilities[0]; v.ExpectedHosts != 1 || v.Expected != nil {
		t.Errorf("marked on one = %+v", v)
	}
	do(viewer, "GET", "/vulnerabilities/hosts?package=openssl", 400, nil, nil)
}

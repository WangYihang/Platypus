package inventory

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func credentialFile(user, path string, flags ...string) item {
	return item{"item": "file", "kind": "git", "user": user, "path": path, "certain": true, "owner": user, "uid": 7, "gid": 7,
		"mode": 0o644, "size": 9, "mtime_unix": 5, "closed_by": "", "dirs_unknown": false, "flags": append([]string{}, flags...)}
}

// auditAgent serves the pages of a kind in order; a nil page fails.
func auditAgent(kind *auditKind, pages ...item) func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	n := 0
	return func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetPluginId() != kind.plugins[""] || pc.GetMethod() != kind.method || n >= len(pages) || pages[n] == nil {
			return &v2pb.PluginCallResponse{Error: "plugin timed out"}
		}
		n++
		page := item{"next_cursor": fmt.Sprint(n), "done": n == len(pages)}
		for k, v := range pages[n-1] {
			page[k] = v
		}
		return pluginResp(page)
	}
}

func TestCollectCredentialFiles(t *testing.T) {
	ctx := context.Background()
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-files"
	repo := db.HostAudits(storage.InventoryKindCredentialFiles)
	collect := func(limits auditLimits, pages ...item) (*hostaudit.Audit, error) {
		t.Helper()
		return credentialFiles.collect(ctx, fakePluginAgent(t, host.AgentID, auditAgent(credentialFiles, pages...)), db, host, limits)
	}
	stored := func() []*storage.AuditItem {
		t.Helper()
		items, _, _, err := repo.List(ctx, storage.AuditItemFilter{HostID: host.ID}, storage.PageOpts{})
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	audit, err := collect(credentialFiles.limits,
		item{"items": []item{
			credentialFile("ann", "/home/ann/.netrc", "readable_by_everyone"), {"item": "count", "name": "empty_files", "value": 2},
			{"item": "warning", "code": "denied", "path": "/home/bob", "line": 0, "message": "permission denied"},
		}},
		item{"owner_missing": true, "items": []item{
			credentialFile("ann", "/home/ann/.netrc", "readable_by_everyone"), credentialFile("", "/etc/krb5.keytab"), {"item": "count", "name": "empty_files", "value": 1},
		}})
	if err != nil {
		t.Fatal(err)
	}
	if audit.Incomplete || audit.ItemsTotal != 2 || audit.Types["git"] != 2 || audit.Counts["empty_files"] != 3 || !audit.OwnersMissing ||
		len(audit.Warnings) != 1 || !slices.Equal(audit.Users, []string{"ann"}) {
		t.Fatalf("audit = %+v", audit)
	}
	if items := stored(); len(items) != 2 || items[0].Name != "/home/ann/.netrc" || items[1].User != "" {
		t.Errorf("items = %+v", items)
	}
	if found, err := repo.Findings(ctx, host.ID); err != nil || len(found) != 1 || found[0].CheckID != "credential_files.readable_by_everyone" {
		t.Errorf("findings = %v, %v", found, err)
	}

	// A call that fails keeps all of it, and is in the status.
	svc := fakePluginAgent(t, host.AgentID, auditAgent(credentialFiles, item{"items": []item{credentialFile("x", "/x")}}, nil))
	if _, _, err := RefreshAudit(ctx, svc, db, host, storage.InventoryKindCredentialFiles, storage.InventoryTriggerManual); err == nil || len(stored()) != 2 {
		t.Errorf("a failed call: %v, %d stored", err, len(stored()))
	}
	if status, err := db.InventoryStatuses().ListByHost(ctx, host.ID); err != nil || len(status) != 1 || status[storage.InventoryKindCredentialFiles] == nil {
		t.Errorf("status = %v, %v", status, err)
	}
	if _, _, err := RefreshAudit(ctx, svc, db, host, "nope", storage.InventoryTriggerManual); err == nil {
		t.Error("an unknown kind: no error")
	}

	// Every limit keeps what there is and says what is missing.
	page := item{"items": []item{
		credentialFile("ann", "/a"), credentialFile("ann", "/b"), credentialFile("bob", "/c"), credentialFile("", "/d"), credentialFile("", "/e"), {"item": "hologram"},
	}}
	audit, err = collect(auditLimits{gatherLimits{warnings: 1, bytes: 1 << 20, pages: 1, budget: defaultGatherLimits.budget}, 3, 1}, page, page)
	want := []string{
		"stopped after 1 pages: the files that come after /d are missing", "1 files left out, over 3 on the host",
		`1 files of "ann" left out, over 1 for one user`, "the collector returned hologram items, which this server does not know",
	}
	if err != nil || audit.ItemsTotal != 3 || !slices.Equal(audit.IncompleteReasons, want) {
		t.Errorf("limits: %+v, %v", audit, err)
	}
	if w := credentialFiles.statusWarnings(audit); len(w) != len(want) || w[0] != want[0] {
		t.Errorf("status = %q", w)
	}
}

// The firewall comes from another plugin; without it the rest is kept.
func TestCollectNetworkSecurity(t *testing.T) {
	ctx := context.Background()
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-network"
	page := item{"items": []item{
		{"item": "listener", "proto": "tcp", "address": "0.0.0.0", "port": 22, "programs": []item{{"name": "sshd", "user": "root"}}}, {"item": "count", "name": "trusted_authorities", "value": 7},
	}}
	for name, c := range map[string]struct {
		firewall *v2pb.PluginCallResponse
		types    int
		missing  []string
		finding  string
	}{
		"known":   {pluginResp(item{"families": []item{{"family": "ipv4", "state": "open"}, {"family": "ipv6", "state": "open"}}}), 2, nil, "network_security.no_firewall"},
		"too old": {&v2pb.PluginCallResponse{Error: "no such method"}, 0, []string{"the state of the firewall is not known: no such method"}, ""},
	} {
		answer := auditAgent(networkSecurity, page)
		svc := fakePluginAgent(t, host.AgentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
			if pc.GetPluginId() == firewallPluginID && pc.GetMethod() == "firewall_state" {
				return c.firewall
			}
			return answer(pc)
		})
		audit, _, err := RefreshAudit(ctx, svc, db, host, storage.InventoryKindNetworkSecurity, storage.InventoryTriggerManual)
		if err != nil {
			t.Fatal(err)
		}
		if audit.Types["firewall"] != c.types || audit.Types["listener"] != 1 || audit.ItemsTotal != c.types+1 || !slices.Equal(audit.IncompleteReasons, c.missing) {
			t.Errorf("%s: %+v", name, audit)
		}
		found, err := db.HostAudits(storage.InventoryKindNetworkSecurity).Findings(ctx, host.ID)
		if err != nil || len(found) > 1 || (len(found) == 1) != (c.finding != "") || c.finding != "" && found[0].CheckID != c.finding {
			t.Errorf("%s: findings %v, %v", name, found, err)
		}
	}
}

// What the package manager says comes from another plugin; without it the
// updates are not known, not none, and the rest is kept.
func TestCollectPackageAudit(t *testing.T) {
	ctx := context.Background()
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-packages"
	page := item{"items": []item{{"item": "restart", "required": true}, {"item": "count", "name": "keys_left_out", "value": 7}}}
	for name, c := range map[string]struct {
		pending  *v2pb.PluginCallResponse
		missing  []string
		findings int
	}{
		"known":    {pluginResp(item{"manager": "apt", "updates_total": 1, "security_total": 1}), nil, 2},
		"no lists": {pluginResp(item{"manager": "apt", "unknown": "no lists"}), []string{"the pending updates are not known: no lists"}, 1},
		"too old": {&v2pb.PluginCallResponse{Error: "no such method"}, []string{
			"the pending updates are not known: the plugin sys-pkg-linux did not answer: no such method",
		}, 1},
	} {
		answer := auditAgent(packageAudit, page)
		svc := fakePluginAgent(t, host.AgentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
			if pc.GetPluginId() == packagesPluginID && pc.GetMethod() == "pending_updates" {
				if pc.GetTimeoutMs() <= pluginCallTimeoutMS {
					t.Errorf("%s: only %d ms to think", name, pc.GetTimeoutMs())
				}
				return c.pending
			}
			return answer(pc)
		})
		audit, _, err := RefreshAudit(ctx, svc, db, host, storage.InventoryKindPackageAudit, storage.InventoryTriggerManual)
		if err != nil {
			t.Fatal(err)
		}
		if audit.Types["updates"] != 1 || audit.Types["restart"] != 1 || !slices.Equal(audit.IncompleteReasons, c.missing) {
			t.Errorf("%s: %+v", name, audit)
		}
		if found, err := db.HostAudits(storage.InventoryKindPackageAudit).Findings(ctx, host.ID); err != nil || len(found) != c.findings {
			t.Errorf("%s: findings %v, %v", name, found, err)
		}
	}
}

// On Windows one plugin answers all, with more time for a page, and the package
// manager of Linux is not asked.
func TestPackageAuditOfWindows(t *testing.T) {
	ctx := context.Background()
	db, host := newInventoryTestDB(t)
	host.AgentID, host.OS = "agent-windows", "windows"
	svc := fakePluginAgent(t, host.AgentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetPluginId() != PackageAuditWindowsPluginID || pc.GetTimeoutMs() <= pluginCallTimeoutMS {
			t.Errorf("%s asked, %d ms", pc.GetPluginId(), pc.GetTimeoutMs())
		}
		return pluginResp(item{"done": true, "items": []item{
			{"item": "restart", "required": true, "reliable": true, "running": "Windows 20348.587"},
			{"item": "pending", "manager": "windows", "updates_total": 1, "security_total": 1, "updates": []item{{"name": "Fix", "security": "yes", "advisory": "KB1"}}},
		}})
	})
	audit, _, err := RefreshAudit(ctx, svc, db, host, storage.InventoryKindPackageAudit, storage.InventoryTriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	if audit.Types["update"] != 1 || audit.Types["restart"] != 1 || audit.Incomplete {
		t.Errorf("%+v", audit)
	}
	if found, err := db.HostAudits(storage.InventoryKindPackageAudit).Findings(ctx, host.ID); err != nil || len(found) != 2 {
		t.Errorf("findings %v, %v", found, err)
	}
}

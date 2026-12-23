package operations

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Every method in the manifest of every bundled system plugin has a rule,
// and every rule a method: a new one is refused until someone says what it
// needs, and this test says so first.
func TestSystemPluginRulesCoverManifests(t *testing.T) {
	var files []string
	for _, pattern := range []string{
		"../../examples/plugins/system/*/plugin.yaml",
		"../server/sysplugins/embedded/system-plugins/*/*/plugin.yaml",
	} {
		found, err := filepath.Glob(pattern)
		if err != nil || len(found) == 0 {
			t.Fatalf("no manifests in %s: %v", pattern, err)
		}
		files = append(files, found...)
	}
	seen := map[string][]string{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			ID  string `yaml:"id"`
			RPC []struct {
				Name string `yaml:"name"`
			} `yaml:"rpc"`
		}
		if err := yaml.Unmarshal(data, &m); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if !strings.HasPrefix(m.ID, systemPluginPrefix) {
			t.Errorf("%s: id %q does not begin with %s, so it would count as third-party", file, m.ID, systemPluginPrefix)
		}
		for _, r := range m.RPC {
			seen[m.ID] = append(seen[m.ID], r.Name)
			if _, ok := systemPluginRules[m.ID][r.Name]; !ok {
				t.Errorf("%s: method %s has no rule in systemPluginRules", m.ID, r.Name)
			}
		}
	}
	for id, methods := range systemPluginRules {
		for method := range methods {
			if !slices.Contains(seen[id], method) {
				t.Errorf("systemPluginRules has %s of %s, which no manifest declares", method, id)
			}
		}
	}
}

// roleCaller is a member of project A whose custom role holds perms.
func (f *fixture) roleCaller(t *testing.T, name string, perms ...authz.Action) *Caller {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	slugs := make([]string, len(perms))
	for i, p := range perms {
		slugs[i] = string(p)
	}
	if err := f.db.Roles().Create(ctx, &storage.Role{Slug: name, Name: name, IsProject: true, CreatedAt: now, UpdatedAt: now}, slugs); err != nil {
		t.Fatal(err)
	}
	u := &user.User{ID: "u-" + name, Username: name, PasswordHash: "x", Role: user.RoleViewer, CreatedAt: now}
	if err := f.db.Users().Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().AddMember(ctx, "A", u.ID, user.Role(name)); err != nil {
		t.Fatal(err)
	}
	return &Caller{Principal: authz.Principal{UserID: u.ID, Username: name, Role: user.RoleViewer}, Origin: OriginREST}
}

// The three ways to name a plugin method.
func (f *jobFixture) genericCalls(c *Caller, pluginID, method string) map[string]error {
	ctx := context.Background()
	_, bulk := f.svc.BulkPluginCall.Do(ctx, c, &BulkPluginCallRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: []string{f.dbA.AgentID}}, PluginID: pluginID, Method: method,
	})
	_, job := f.svc.StartResumableJob.Do(ctx, c, &StartResumableJobRequest{Project: "A", AgentID: f.dbA.AgentID, PluginID: pluginID, Method: method})
	_, sched := f.svc.CreateResumableSchedule.Do(ctx, c, &CreateResumableScheduleRequest{
		Project: "A", AgentID: f.dbA.AgentID, PluginID: pluginID, Method: method, Every: "daily",
	})
	return map[string]error{"call": bulk, "job": job, "schedule": sched}
}

func TestGenericPluginCallNeedsTheMethodsPermission(t *testing.T) {
	for _, tc := range []struct {
		plugin, method string
		need           authz.Action
	}{
		{"com.platypus.sys-process", "exec", authz.HostsExec},
		{"com.platypus.sys-systemd-linux", "unit_action", authz.HostsExec},
		{"com.platypus.sys-files-read", "list_dir", authz.FilesRead},
		{"com.platypus.sys-files-write", "chmod", authz.FilesWrite},
		{"com.platypus.sys-files-write", "delete", authz.FilesDelete},
		{"com.platypus.sys-config-audit", "config_audit", authz.HostsScan},
		{"com.platypus.sys-procs-linux", "process_list", authz.HostsRead},
		{"com.platypus.sys-pkg-linux", "pending_updates", authz.InventoryRead},
	} {
		f := newJobFixture(t)
		// Every permission but the one, then only the two it takes.
		all := []authz.Action{authz.RPCInvoke, authz.HostsRead, authz.HostsExec, authz.FilesRead, authz.FilesWrite, authz.FilesDelete, authz.HostsScan, authz.InventoryRead}
		without := f.roleCaller(t, "without", slices.DeleteFunc(slices.Clone(all), func(a authz.Action) bool { return a == tc.need })...)
		with := f.roleCaller(t, "with", authz.RPCInvoke, tc.need)
		noRPC := f.roleCaller(t, "no-rpc", tc.need)
		token := patCaller(f.callers["operator"], authz.ScopesEverywhere, OriginREST, string(authz.RPCInvoke))
		scoped := patCaller(f.callers["operator"], authz.ScopesEverywhere, OriginREST, string(authz.RPCInvoke), string(tc.need))
		for name, c := range map[string]*Caller{"without": without, "no-rpc": noRPC, "token": token, "viewer": f.callers["viewer"]} {
			for via, err := range f.genericCalls(c, tc.plugin, tc.method) {
				if !Refused(err) || KindOf(err) != apierror.CodeForbidden {
					t.Errorf("%s/%s as %s by %s: %v, want forbidden", tc.plugin, tc.method, via, name, err)
				}
			}
		}
		for name, c := range map[string]*Caller{"with": with, "scoped token": scoped, "operator": f.callers["operator"], "admin": f.callers["global-admin"]} {
			for via, err := range f.genericCalls(c, tc.plugin, tc.method) {
				if Refused(err) {
					t.Errorf("%s/%s as %s by %s: %v, want allowed", tc.plugin, tc.method, via, name, err)
				}
			}
		}
	}
}

// Masked, server-only and unknown methods are refused for everyone.
func TestGenericPluginCallRefusedForEveryone(t *testing.T) {
	f := newJobFixture(t)
	for _, tc := range [][2]string{
		{"com.platypus.sys-env-linux", "collect_env"},
		{"com.platypus.sys-command-history-linux", "collect_history"},
		{"com.platypus.sys-systemd-linux", "show_unit"},
		{"com.platypus.sys-hardware-linux", "collect_hardware"},
		{"com.platypus.sys-credential-files-linux", "collect_credential_files"},
		{"com.platypus.sys-net-security-linux", "collect_network_security"},
		{"com.platypus.sys-devtools-linux", "collect_devtools"},
		{"com.platypus.sys-git-repos-linux", "collect_git_repos"},
		{"com.platypus.sys-pkg-audit-linux", "collect_package_audit"},
		{"com.platypus.sys-pkg-audit-windows", "collect_package_audit"},
		{"com.platypus.sys-home-proof", "write_proof"},
		{"com.platypus.sys-process", "open"},
		{"com.platypus.sys-brand-new", "anything"},
	} {
		for _, role := range []string{"operator", "admin", "global-admin"} {
			for via, err := range f.genericCalls(f.callers[role], tc[0], tc[1]) {
				if !Refused(err) || KindOf(err) != apierror.CodeForbidden || !strings.Contains(err.Error(), tc[1]) {
					t.Errorf("%v as %s by %s: %v, want forbidden", tc, via, role, err)
				}
			}
		}
	}
	// A masked answer may be asked for, but not stored by a job.
	for plugin, method := range map[string]string{"com.platypus.sys-cron-linux": "list_cron_jobs", "com.platypus.sys-net-linux": "list_listeners"} {
		errs := f.genericCalls(f.callers["operator"], plugin, method)
		if Refused(errs["call"]) || !Refused(errs["job"]) || !Refused(errs["schedule"]) {
			t.Errorf("%s: %v", method, errs)
		}
	}
}

// What the views of the host page and a third-party plugin need: rpc:invoke.
func TestGenericPluginCallsOfTheHostViews(t *testing.T) {
	f := newJobFixture(t)
	only := f.roleCaller(t, "rpc-only", authz.RPCInvoke)
	for plugin, methods := range map[string][]string{
		"com.platypus.sys-systemd-linux":    {"list_units"},
		"com.platypus.sys-services-darwin":  {"list_units"},
		"com.platypus.sys-services-windows": {"list_units"},
		"com.platypus.sys-pkg-linux":        {"list_installed", "list_upgradable"},
		"com.platypus.sys-net-linux":        {"list_listeners", "list_connections"},
		"com.platypus.sys-disk-linux":       {"list_filesystems"},
		"com.platypus.sys-mounts-linux":     {"list_mounts"},
		"com.platypus.sys-firewall-linux":   {"list_firewall_rules"},
		"com.platypus.sys-file-caps-linux":  {"list_file_caps"},
		"com.platypus.sys-users-linux":      {"list_users"},
		"com.platypus.sys-cron-linux":       {"list_cron_jobs"},
		"com.platypus.sys-tasks-windows":    {"list_tasks"},
		"com.platypus.sys-journald-linux":   {"query"},
		"com.example.third-party":           {"anything"},
	} {
		for _, m := range methods {
			for name, c := range map[string]*Caller{
				"rpc-only": only, "operator": f.callers["operator"], "admin": f.callers["admin"],
				"token": patCaller(f.callers["operator"], authz.ScopesEverywhere, OriginREST, string(authz.RPCInvoke)),
			} {
				if err := f.genericCalls(c, plugin, m)["call"]; Refused(err) {
					t.Errorf("%s/%s by %s: %v", plugin, m, name, err)
				}
			}
			if err := f.genericCalls(f.callers["viewer"], plugin, m)["call"]; !Refused(err) {
				t.Errorf("%s/%s by viewer: allowed", plugin, m)
			}
		}
	}
}

// Command lines in an answer are masked as in the autostart inventory.
func TestGenericPluginCallMasksCommands(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	const secret = "backup --password=hunter2 --all"
	answer := pluginReply(map[string]any{"jobs": []map[string]any{{"user": "root", "command": secret, "lineNo": 12345678901234567}}})
	logLine := pluginReply(map[string]any{"entries": []map[string]any{{"message": "ran " + secret}}})
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		switch req.GetPluginCall().GetMethod() {
		case "list_cron_jobs":
			return answer
		case "query":
			return logLine
		case "list_listeners":
			return netAgent("", req)
		case "config_audit":
			return pluginReply(map[string]any{"leaks": []map[string]any{{"match": "mysql -phunter2", "location": "/root/.bash_history:3"}}})
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{Payload: []byte("not json")}}}
	}, f.dbA.AgentID)})
	call := func(c *Caller, plugin, method string) BulkReply {
		t.Helper()
		res, err := f.svc.BulkPluginCall.Do(ctx, c, &BulkPluginCallRequest{
			BulkRequest: BulkRequest{Project: "A", Agents: []string{f.dbA.AgentID}}, PluginID: plugin, Method: method,
		})
		if err != nil {
			t.Fatal(err)
		}
		return res.Replies[0]
	}
	cron := func(c *Caller) string {
		return string(call(c, "com.platypus.sys-cron-linux", "list_cron_jobs").Resp.GetPluginCall().GetPayload())
	}
	journal := func(c *Caller) string {
		return string(call(c, "com.platypus.sys-journald-linux", "query").Resp.GetPluginCall().GetPayload())
	}
	listeners := func(c *Caller) string {
		res, err := f.svc.BulkPluginCall.Do(ctx, c, &BulkPluginCallRequest{
			BulkRequest: BulkRequest{Project: "A", Agents: []string{f.dbA.AgentID}},
			PluginID:    "com.platypus.sys-net-linux", Method: "list_listeners", Payload: []byte(`{"offset":2}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(res.Replies[0].Resp.GetPluginCall().GetPayload())
	}
	only := f.roleCaller(t, "rpc-only", authz.RPCInvoke)
	operator := f.callers["operator"]

	if got := cron(operator); !strings.Contains(got, secret) {
		t.Errorf("operator, full policy: %s", got)
	}
	if got := cron(only); strings.Contains(got, "backup") || !strings.Contains(got, `"user":"root"`) || !strings.Contains(got, "12345678901234567") {
		t.Errorf("without inventory:secrets: %s", got)
	}
	if got := journal(only); !strings.Contains(got, secret) {
		t.Errorf("journal, full policy: %s", got)
	}
	// As list_host_listeners: only the policy masks the arguments.
	if got := listeners(only); !strings.Contains(got, `["app","--token","hunter2","--port=9000"]`) {
		t.Errorf("listeners, full policy: %s", got)
	}
	// Masked whatever the policy.
	if got := string(call(operator, "com.platypus.sys-config-audit", "config_audit").Resp.GetPluginCall().GetPayload()); strings.Contains(got, "hunter2") || !strings.Contains(got, "/root/.bash_history:3") {
		t.Errorf("config audit: %s", got)
	}
	if r := call(only, "com.platypus.sys-users-linux", "list_users"); r.Err == "" || r.Resp != nil {
		t.Errorf("an answer that cannot be masked: %+v", r)
	}

	if _, err := f.svc.SetInventoryPolicy.Do(ctx, f.callers["admin"], &SetInventoryPolicyRequest{
		InventoryPolicyRequest: InventoryPolicyRequest{Project: "A"}, Mode: storage.InventoryModeMasked,
	}); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]string{"cron": cron(operator), "journal": journal(operator)} {
		if strings.Contains(got, "hunter2") || !strings.Contains(got, "backup --password=[redacted] --all") {
			t.Errorf("%s, masked policy: %s", name, got)
		}
	}
	for _, c := range []*Caller{only, operator} {
		if got := listeners(c); !strings.Contains(got, `["app","--token","[redacted]","--port=9000"]`) || !strings.Contains(got, `"name":"app"`) {
			t.Errorf("listeners, masked policy: %s", got)
		}
	}
}

func TestGenericPluginCallAudit(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	payload, _ := json.Marshal(map[string]any{"command": "id", "args": []string{"-u"}, "env": map[string]string{"K": "envvalue"}})
	bulk := func(role, plugin, method string) {
		_, _ = f.svc.BulkPluginCall.Do(ctx, f.callers[role], &BulkPluginCallRequest{
			BulkRequest: BulkRequest{Project: "A", Agents: []string{f.dbA.AgentID}}, PluginID: plugin, Method: method, Payload: payload,
		})
	}
	bulk("operator", "com.platypus.sys-process", "exec")
	bulk("viewer", "com.platypus.sys-process", "exec")
	bulk("admin", "com.platypus.sys-env-linux", "collect_env")
	if _, err := f.svc.StartResumableJob.Do(ctx, f.callers["operator"], &StartResumableJobRequest{
		Project: "A", AgentID: f.dbA.AgentID, PluginID: "com.platypus.sys-process", Method: "exec", Request: payload,
	}); err != nil {
		t.Fatal(err)
	}
	rec.Close()
	pid := "A"
	rows, _, err := f.db.Activities().List(ctx, storage.ActivityFilter{ProjectID: &pid})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, r := range rows {
		got[strings.Join([]string{r.Category, r.Action, r.ActorUser, r.Outcome}, " ")]++
		if !strings.Contains(r.Meta, `"plugin_id":"com.platypus.sys-`) || !strings.Contains(r.Meta, `"method":"`) {
			t.Errorf("%s does not name the plugin and method: %s", r.Action, r.Meta)
		}
		if strings.HasPrefix(r.Action, "command.exec") && (!strings.Contains(r.Meta, `"command":"id"`) || !strings.Contains(r.Meta, `"args":["-u"]`)) {
			t.Errorf("%s does not name the command: %s", r.Action, r.Meta)
		}
		if strings.Contains(r.Meta, "envvalue") {
			t.Errorf("%s records the environment: %s", r.Action, r.Meta)
		}
	}
	for _, want := range []string{
		"command command.exec.bulk u-a-operator error", // no agent links here
		"command command.exec.bulk u-a-viewer denied",
		"command command.exec u-a-operator success",
		"agent plugin.call.bulk u-a-admin denied",
	} {
		if got[want] != 1 {
			t.Errorf("no row %q in %v", want, got)
		}
	}
}

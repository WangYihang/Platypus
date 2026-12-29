package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Calls that name a plugin and a method, one-shot (bulk_plugin_call), as a
// resumable job or its schedule. A third-party plugin needs rpc:invoke; a
// method of a system plugin also what systemPluginRules says, which is decided
// only here.
//
// A method of a system plugin that is not in the table is refused for
// everyone: nobody has said yet what it does, whether its answer must be
// masked or how to log it, and no permission makes up for that.

// systemPluginPrefix is what the id of every system plugin begins with,
// and no other plugin's may.
const systemPluginPrefix = "com.platypus.sys-"

// PluginRef names the plugin method a request calls, with its payload.
type PluginRef struct {
	PluginID string
	Method   string
	// Payload is the plugin's request as JSON.
	Payload []byte
	// Job: the call runs as a resumable job, which stores its result.
	Job bool
}

// pluginRule is what a generic call of one system plugin method needs.
type pluginRule struct {
	// needs are the permissions beside rpc:invoke.
	needs []authz.Action
	// refused, when set, says why no generic call may name the method.
	refused string
	// commands are the fields of the answer that hold command lines. They
	// are masked as in the autostart inventory: in full without
	// inventory:secrets, by the host's policy otherwise. text are fields
	// that only the policy masks, and argv arguments of processes, which
	// it masks one by one as in the environment view.
	commands, text, argv []string
	// strict: the text is masked for everyone and under any policy, in a
	// job too, whose adapter does it before the result is stored.
	strict bool
	// category and action are what the activity row records in place of a
	// plugin call, with the fields of the payload that describe it.
	category, action string
	describe         []string
}

func (r pluginRule) masks() bool { return len(r.commands)+len(r.text)+len(r.argv) > 0 }

const (
	refusedMasked     = "its result is masked by the inventory policy; use the operation of that inventory"
	refusedServerOnly = "only the server calls it"
	refusedCollector  = "the server collects and judges its result; use the operation of that inventory"
)

// systemPluginRules has every method of every system plugin, by plugin id
// and method. TestSystemPluginRulesCoverManifests holds it to the manifests.
var systemPluginRules = func() map[string]map[string]pluginRule {
	rules := map[string]map[string]pluginRule{}
	add := func(methods map[string]pluginRule, names ...string) {
		for _, n := range names {
			rules[systemPluginPrefix+n] = methods
		}
	}
	perOS := func(name string) []string { return []string{name + "-linux", name + "-darwin", name + "-windows"} }
	needs := func(a ...authz.Action) pluginRule { return pluginRule{needs: a} }
	file := func(a authz.Action, action string, describe ...string) pluginRule {
		return pluginRule{needs: []authz.Action{a}, category: storage.CategoryFile, action: action, describe: describe}
	}
	masked, serverOnly := pluginRule{refused: refusedMasked}, pluginRule{refused: refusedServerOnly}
	control := pluginRule{
		needs: []authz.Action{authz.HostsExec}, category: storage.CategoryCommand, action: "service.control",
		describe: []string{"name", "action"},
	}
	// Live lists no operation of their own offers.
	list := pluginRule{}

	add(map[string]pluginRule{"exec": {
		needs: []authz.Action{authz.HostsExec}, category: storage.CategoryCommand, action: actionExec,
		describe: []string{"command", "args", "cwd"},
	}}, "process")
	add(map[string]pluginRule{
		"list_dir": file(authz.FilesRead, "file.list", "path"),
		"stat":     file(authz.FilesRead, "file.stat", "path"),
		// Of the watched files, which have operations.
		"hash_files": {refused: refusedCollector}, "file_contents": {refused: refusedCollector},
		// For the backup checks.
		"newest_files": {refused: refusedCollector},
	}, "files-read")
	add(map[string]pluginRule{
		"mkdir":  file(authz.FilesWrite, "file.mkdir", "path", "mode", "mkdirs"),
		"chmod":  file(authz.FilesWrite, "file.chmod", "path", "mode"),
		"rename": file(authz.FilesWrite, "file.rename", "from", "to"),
		"delete": file(authz.FilesDelete, "file.delete", "path", "recursive"),
	}, "files-write")
	add(map[string]pluginRule{"sys_info": needs(authz.HostsRead)}, "info")
	add(map[string]pluginRule{"process_list": needs(authz.HostsRead)}, perOS("procs")...)
	add(map[string]pluginRule{
		"security_scan": needs(authz.HostsScan), "list_security_checks": needs(authz.HostsRead),
	}, "security", "security-windows")
	add(map[string]pluginRule{
		"config_audit": {needs: []authz.Action{authz.HostsScan}, text: []string{"match", "location"}, strict: true}, "list_config_auditors": needs(authz.HostsRead),
	}, "config-audit")

	add(map[string]pluginRule{"collect_env": masked, "collect_env_files": masked}, perOS("env")...)
	add(map[string]pluginRule{"collect_history": masked}, perOS("command-history")...)
	add(map[string]pluginRule{"collect_ssh_config": masked, "collect_ssh_keys": masked}, "ssh-audit-linux")
	add(map[string]pluginRule{"collect_auth_events": masked}, "logins-linux")
	add(map[string]pluginRule{"collect_autostart": masked}, "autostart-linux")
	add(map[string]pluginRule{"collect_containers": masked}, "containers-linux")
	// Serial numbers.
	add(map[string]pluginRule{"collect_hardware": masked}, "hardware-linux")
	add(map[string]pluginRule{"collect_credential_files": masked}, "credential-files-linux")
	add(map[string]pluginRule{"collect_network_security": masked}, "net-security-linux")
	add(map[string]pluginRule{"collect_devtools": masked}, "devtools-linux")
	add(map[string]pluginRule{"collect_git_repos": masked}, "git-repos-linux")
	add(map[string]pluginRule{"collect_package_audit": {refused: refusedCollector}}, "pkg-audit-linux", "pkg-audit-windows")
	add(map[string]pluginRule{"write_proof": serverOnly}, "home-proof")
	add(map[string]pluginRule{"install_reboot": serverOnly}, "cron-reboot-linux")

	// show_unit answers with the unit's environment.
	add(map[string]pluginRule{"list_units": list, "show_unit": masked, "unit_action": control, "collect_services": {refused: refusedCollector}}, "systemd-linux")
	add(map[string]pluginRule{"list_units": list, "unit_action": control}, "services-darwin", "services-windows")
	add(map[string]pluginRule{"list_installed": list, "list_upgradable": list}, "pkg-darwin", "pkg-windows")
	// pending_updates is a part of the package audit and takes what that takes.
	// changed_files, which reads every installed file, has an operation.
	add(map[string]pluginRule{
		"list_installed": list, "list_upgradable": list, "pending_updates": needs(authz.InventoryRead),
		"changed_files": {refused: refusedCollector}, "config_checksums": {refused: refusedCollector},
	}, "pkg-linux")
	// The processes behind a listener come with their arguments.
	add(map[string]pluginRule{"list_listeners": {argv: []string{"args"}}, "list_connections": list}, perOS("net")...)
	add(map[string]pluginRule{"list_filesystems": list}, perOS("disk")...)
	add(map[string]pluginRule{"list_mounts": list}, perOS("mounts")...)
	add(map[string]pluginRule{"list_firewall_rules": list, "firewall_state": list}, "firewall-linux")
	add(map[string]pluginRule{"list_firewall_rules": list}, "firewall-darwin", "firewall-windows")
	add(map[string]pluginRule{"list_file_caps": list}, "file-caps-linux")
	add(map[string]pluginRule{"report": list}, "databases-linux", "web-servers-linux")
	// What cron, scheduled tasks and sudo may run is what the autostart
	// inventory masks.
	add(map[string]pluginRule{"list_users": {commands: []string{"how"}}}, perOS("users")...)
	add(map[string]pluginRule{"list_cron_jobs": {commands: []string{"command"}}}, "cron-linux")
	add(map[string]pluginRule{"list_tasks": {commands: []string{"execute", "arguments"}}}, "tasks-windows")
	add(map[string]pluginRule{"query": {text: []string{"message"}}}, "journald-linux", "log-darwin", "log-windows")
	return rules
}()

// systemPluginRule is the rule of a system plugin's method; ok is false for
// a third-party plugin. A method nobody listed has a rule that refuses it.
func systemPluginRule(pluginID, method string) (rule pluginRule, ok bool) {
	methods, listed := systemPluginRules[pluginID]
	if !listed && !strings.HasPrefix(pluginID, systemPluginPrefix) {
		return pluginRule{}, false
	}
	if rule, listed = methods[method]; !listed {
		return pluginRule{refused: "this server does not know what it needs"}, true
	}
	return rule, true
}

// pluginCallNeeds are the permissions a generic call needs, or the refusal
// of one nobody may make.
func pluginCallNeeds(ref *PluginRef) ([]authz.Action, error) {
	needs := []authz.Action{authz.RPCInvoke}
	rule, system := systemPluginRule(ref.PluginID, ref.Method)
	if !system {
		return needs, nil
	}
	reason := rule.refused
	if reason == "" && ref.Job && rule.masks() && !rule.strict {
		reason = "its result is masked for each reader, and a job stores it as it is; call it directly"
	}
	if reason != "" {
		return nil, Errorf(apierror.CodeForbidden, "%s of %s cannot be called generically: %s", ref.Method, ref.PluginID, reason)
	}
	return append(needs, rule.needs...), nil
}

// refusedWithHostUser says whether ref is refused to somebody whose role names a
// user of the hosts although rpc:invoke is enough for others: a plugin that is
// not a system plugin may do anything as the agent, and the system log is not
// for every user of a host.
func refusedWithHostUser(ref *PluginRef) bool {
	_, system := systemPluginRule(ref.PluginID, ref.Method)
	return !system || ref.Method == "query" && slices.Contains(systemLogPlugins, ref.PluginID)
}

// systemLogPlugins answer query with the system log.
var systemLogPlugins = []string{systemPluginPrefix + "journald-linux", systemPluginPrefix + "log-darwin", systemPluginPrefix + "log-windows"}

// authorizePluginCall checks that the caller may make the generic call ref
// on the call's resource, and then the arguments that the server checks.
func (s *Service) authorizePluginCall(ctx context.Context, c *Call, ref *PluginRef) error {
	needs, err := pluginCallNeeds(ref)
	if err != nil {
		return err
	}
	for _, action := range needs {
		may, err := s.authz.Authorize(ctx, &c.Caller.Principal, action, c.Resource)
		as := may.As
		if err == nil && as.Name() != "" && (action != authz.RPCInvoke || refusedWithHostUser(ref)) {
			// The plugin does it with the rights of the agent.
			err = authz.NotAsHostUser(as)
		}
		if err != nil {
			return fromAuthz(err)
		}
	}
	if err := core.CheckPluginCall(ref.PluginID, ref.Method, ref.Payload); err != nil {
		return &Error{Kind: apierror.CodeInvalidArgument, Msg: err.Error(), Err: err}
	}
	return nil
}

// describePluginCall names the plugin and method in the activity row, and
// records a method that runs a command or touches a file as that. It runs
// before the authorization, so a refused call is described too.
func describePluginCall(c *Call, ref *PluginRef) {
	c.setMeta("plugin_id", TruncateForAudit(ref.PluginID, 256))
	c.setMeta("method", TruncateForAudit(ref.Method, 256))
	rule, _ := systemPluginRule(ref.PluginID, ref.Method)
	if rule.action == "" {
		return
	}
	for name, v := range rule.described(ref.Payload) {
		c.setMeta(name, v)
	}
	if rule.action == actionExec {
		fields := payloadFields(ref.Payload)
		command, _ := fields["command"].(string)
		args, _ := fields["args"].([]any)
		c.keepCommand(command, auditArgs(args))
	}
	// A schedule only names what its firings will do.
	if c.Spec.Name != "create_resumable_schedule" {
		c.category, c.action = rule.category, rule.action
		if !ref.Job {
			c.action += ".bulk"
		}
	}
}

func payloadFields(payload []byte) map[string]any {
	var fields map[string]any
	_ = json.Unmarshal(payload, &fields)
	return fields
}

// described are the fields of payload that r.describe names, as the activity
// row shows them.
func (r pluginRule) described(payload []byte) map[string]any {
	fields, out := payloadFields(payload), map[string]any{}
	for _, name := range r.describe {
		if v, ok := auditField(name, fields[name]); ok {
			out[name] = v
		}
	}
	return out
}

func auditArgs(vs []any) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = fmt.Sprint(v)
	}
	return out
}

func auditField(name string, v any) (any, bool) {
	switch v := v.(type) {
	case string:
		if name == "cwd" {
			return TruncateForAudit(v, maxFolderBytes), true
		}
		return TruncateForAudit(v, shortTextBytes), true
	case float64, bool:
		return v, true
	case []any:
		return truncateArgsForAudit(auditArgs(v)), true
	}
	return nil, false
}

// maskPluginReplies masks the replies to a generic call, one per host of
// the call, for this caller and under each host's policy. A reply that
// cannot be read, so not masked either, becomes an error.
func (s *Service) maskPluginReplies(ctx context.Context, c *Call, ref *PluginRef, replies []BulkReply) error {
	rule, _ := systemPluginRule(ref.PluginID, ref.Method)
	if !rule.masks() {
		return nil
	}
	reds, err := s.valueRedactors(ctx, c)
	if err != nil {
		return err
	}
	for i := range replies {
		pc := replies[i].Resp.GetPluginCall()
		if len(pc.GetPayload()) == 0 {
			continue
		}
		red := inventory.NewRedactor(inventory.StrictPolicy(nil), true)
		if !rule.strict {
			if red, err = reds.get(ctx, c.Hosts[i]); err != nil {
				return err
			}
		}
		if red.Level() == inventory.RedactNone {
			continue
		}
		if pc.Payload, err = rule.mask(red, pc.Payload); err != nil {
			replies[i].Err, replies[i].Resp = "the plugin's answer could not be masked", nil
		}
	}
	c.setMeta("redaction", string(reds.level))
	c.setMeta("masked_values", reds.masked())
	return nil
}

func (r pluginRule) mask(red *inventory.Redactor, payload []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(r.maskValue(red, "", v))
}

// maskValue masks v, the value of field, and everything below it.
func (r pluginRule) maskValue(red *inventory.Redactor, field string, v any) any {
	switch v := v.(type) {
	case string:
		switch {
		case slices.Contains(r.commands, field):
			return maskCommand(red, field, v)
		case slices.Contains(r.text, field):
			return red.Command(v)
		}
	case []any:
		if slices.Contains(r.argv, field) {
			return maskArgs(red, v)
		}
		for i := range v {
			v[i] = r.maskValue(red, field, v[i])
		}
	case map[string]any:
		for k := range v {
			v[k] = r.maskValue(red, k, v[k])
		}
	}
	return v
}

func maskArgs(red *inventory.Redactor, v []any) []string {
	args := make([]string, len(v))
	for i, a := range v {
		args[i] = fmt.Sprint(a)
	}
	return red.Cmdline(args)
}

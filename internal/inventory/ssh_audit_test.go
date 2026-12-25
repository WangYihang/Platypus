package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

type item = map[string]any

func sshUser(name string) item {
	return item{"kind": "user", "user": name, "uid": 1000, "gid": 1000, "home": "/home/" + name, "shell": "/bin/sh", "login_shell": true,
		"source": "passwd", "home_dir": item{"status": "ok", "mode": 0o750, "uid": 1000, "gid": 1000}, "ssh_dir": item{"status": "missing", "mode": nil}}
}

func sshAuthorized(user string, line int) item {
	return item{"kind": "authorized_key", "user": user, "file": "/home/" + user + "/.ssh/authorized_keys", "line": line, "key_type": "ssh-ed25519",
		"bits": 256, "fingerprint": fmt.Sprintf("SHA256:%s-%d", user, line), "comment": "c", "truncated": false,
		"options": []item{{"name": "command", "value": "run --token hunter2", "known": true}}}
}

func sshNote(user, message string) item {
	return item{"kind": "warning", "user": user, "code": "x", "path": "/p", "line": 0, "message": message}
}

// sshAgent is a collector that serves users, one list of items per
// account in name order, itemsPerPage at a time.
type sshAgent struct {
	users   [][]item
	perPage int
	config  item
	errors  []string
	// emptyPage makes every other page an empty one.
	emptyPage bool
	// stuck repeats the cursor of the second page.
	stuck bool
	// ignoreSkip behaves like a collector without skip_user.
	ignoreSkip bool
	failAt     int
	calls      []map[string]any
}

func (a *sshAgent) handle(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	if pc.GetPluginId() != SSHAuditPluginID {
		return &v2pb.PluginCallResponse{Error: "unexpected plugin"}
	}
	if pc.GetMethod() == sshConfigMethod {
		if a.config == nil {
			return pluginResp(item{"sshd": item{"path": "/usr/sbin/sshd"}, "effective": item{"source": "none"}})
		}
		return pluginResp(a.config)
	}
	var req struct {
		Cursor   string `json:"cursor"`
		SkipUser string `json:"skip_user"`
	}
	_ = json.Unmarshal(pc.GetPayload(), &req)
	a.calls = append(a.calls, item{"cursor": req.Cursor, "skip_user": req.SkipUser})
	if a.failAt > 0 && len(a.calls) == a.failAt {
		return &v2pb.PluginCallResponse{Error: "plugin timed out"}
	}
	var u, i, empty int
	_, _ = fmt.Sscanf(req.Cursor, "%d:%d:%d", &u, &i, &empty)
	if !a.ignoreSkip && req.SkipUser != "" && u < len(a.users) && a.users[u][0]["user"] == req.SkipUser {
		u, i = u+1, 0
	}
	resp := item{"items": []item{}, "users_total": len(a.users), "errors": a.errors, "truncated": false}
	if a.emptyPage && empty == 0 {
		resp["next_cursor"] = fmt.Sprintf("%d:%d:1", u, i)
		return pluginResp(resp)
	}
	var items []item
	for len(items) < a.perPage && u < len(a.users) {
		if i == len(a.users[u]) {
			u, i = u+1, 0
			continue
		}
		items = append(items, a.users[u][i])
		i++
	}
	resp["items"] = items
	resp["done"] = u >= len(a.users) || (u == len(a.users)-1 && i == len(a.users[u]))
	resp["next_cursor"] = fmt.Sprintf("%d:%d:0", u, i)
	if a.stuck && len(a.calls) > 1 {
		resp["next_cursor"] = req.Cursor
	}
	return pluginResp(resp)
}

func collectFrom(t *testing.T, a *sshAgent, limits func(*sshAuditLimits)) (*storage.DB, *storage.Host, *sshaudit.Audit, error) {
	t.Helper()
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-ssh"
	l := defaultSSHAuditLimits
	if limits != nil {
		limits(&l)
	}
	audit, err := collectSSHAudit(context.Background(), fakePluginAgent(t, host.AgentID, a.handle), db, host, l)
	return db, host, audit, err
}

func storedKeys(t *testing.T, db *storage.DB, host *storage.Host) map[string]int {
	t.Helper()
	keys, _, err := db.SSHAudits().Keys(context.Background(), storage.AllHosts(), storage.SSHKeyFilter{ProjectID: host.ProjectID, HostID: host.ID}, storage.PageOpts{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, k := range keys {
		out[k.User]++
	}
	return out
}

func manyKeys(user string, n int) []item {
	out := []item{sshUser(user)}
	for i := range n {
		out = append(out, sshAuthorized(user, i+1))
	}
	return out
}

func TestCollectSSHAudit_Pages(t *testing.T) {
	a := &sshAgent{
		perPage: 3, emptyPage: true, errors: []string{"/home: permission denied"},
		config: item{
			"sshd": item{"path": "/usr/sbin/sshd", "installed": true, "version": "OpenSSH_9.6", "config_present": true},
			"effective": item{"source": "sshd", "settings": []item{
				{"keyword": "forcecommand", "value": "run --token hunter2", "origin": "sshd"}, {"keyword": "passwordauthentication", "value": "yes", "origin": "sshd"},
			}},
			"host_keys": []item{{"path": "/etc/ssh/ssh_host_ed25519_key.pub", "type": "ssh-ed25519", "bits": 256, "fingerprint": "SHA256:host"}},
			"warnings":  []item{{"code": "unknown_keyword", "path": "/etc/ssh/sshd_config", "line": 3, "message": "not known"}},
		},
		users: [][]item{
			{sshNote("", "2 lines not used")}, append(manyKeys("ann", 4), sshNote("ann", "odd")),
			{sshUser("bob"), item{"kind": "private_key", "user": "bob", "path": "/home/bob/.ssh/id", "mode": 0o600, "uid": 1000, "encrypted": false},
				item{"kind": "known_hosts", "user": "bob", "path": "/home/bob/.ssh/known_hosts", "size": 9, "mode": 0o644, "total": 3, "hashed": 1, "truncated": false},
				item{"kind": "client_config", "user": "bob", "path": "/home/bob/.ssh/config", "size": 9, "mode": 0o644, "hosts": 1},
				item{"kind": "client_host", "user": "bob", "file": "/home/bob/.ssh/config", "block": "host", "line": 1, "patterns": []string{"db"}, "remote_user": "root", "dropped": item{"proxycommand": 1}},
				item{"kind": "invalid_key_lines", "user": "bob", "file": "/f", "line": 1, "last_line": 1, "count": 1, "reason": "no key"},
				item{"kind": "authorized_keys_file", "user": "bob", "path": "/f", "size": 1, "mode": 0o600}},
		},
	}
	db, host, audit, err := collectFrom(t, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	if audit.Incomplete || audit.UsersTotal != 3 || len(audit.Accounts) != 2 || audit.AuthorizedKeys != 4 {
		t.Fatalf("audit = %+v", audit)
	}
	if !slices.Equal(audit.Errors, a.errors) || len(audit.Warnings) != 1 {
		t.Errorf("errors = %v, warnings = %v", audit.Errors, audit.Warnings)
	}
	ann, bob := audit.Accounts[0], audit.Accounts[1]
	if ann.User != "ann" || ann.AuthorizedKeys != 4 || len(ann.Warnings) != 1 || *ann.UID != 1000 || ann.HomeDir.Mode != 0o750 || ann.SSHDir.Status != "missing" {
		t.Errorf("ann = %+v", ann)
	}
	if len(bob.PrivateKeys) != 1 || *bob.PrivateKeys[0].Encrypted || bob.KnownHosts[0].Total != 3 || bob.KnownHosts[0].Path == "" ||
		bob.ClientConfigs[0].Hosts != 1 || *bob.ClientHosts[0].RemoteUser != "root" || bob.ClientHosts[0].Dropped["proxycommand"] != 1 ||
		len(bob.InvalidKeyLines) != 1 || bob.AuthorizedKeysFiles[0].Mode != 0o600 {
		t.Errorf("bob = %+v", bob)
	}
	if got := storedKeys(t, db, host); got["ann"] != 4 || got[""] != 1 {
		t.Errorf("keys = %v", got)
	}

	ctx := context.Background()
	snap, err := db.SSHAudits().Get(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	var stored sshaudit.Audit
	if err := json.Unmarshal(snap.Payload, &stored); err != nil || len(stored.Accounts) != 2 {
		t.Fatalf("stored = %+v, %v", stored, err)
	}
	findings, _, err := db.SSHAudits().Findings(ctx, storage.AllHosts(), host.ID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range findings {
		ids = append(ids, strings.TrimPrefix(f.CheckID, sshaudit.CheckPrefix))
		if strings.Contains(f.Evidence, "hunter2") {
			t.Errorf("%s shows a command", f.CheckID)
		}
	}
	if !slices.Equal(ids, []string{"password_authentication", "unencrypted_private_key", "invalid_key_lines"}) {
		t.Errorf("findings = %v", ids)
	}
	want := []string{"/home: permission denied", "/etc/ssh/sshd_config:3: not known", "/p: 2 lines not used", "ann:/p: odd"}
	if got := sshStatusWarnings(audit); !slices.Equal(got, want) {
		t.Errorf("status warnings = %q", got)
	}
}

// An account over its cap does not hide the ones after it, and each
// account that lost something is named.
func TestCollectSSHAudit_KeyCaps(t *testing.T) {
	for _, ignoreSkip := range []bool{false, true} {
		a := &sshAgent{perPage: 4, ignoreSkip: ignoreSkip, users: [][]item{manyKeys("big", 100), manyKeys("mid", 3), manyKeys("root", 3)}}
		db, host, audit, err := collectFrom(t, a, func(l *sshAuditLimits) { l.keysPerUser, l.keys = 5, 9 })
		if err != nil {
			t.Fatal(err)
		}
		if got := storedKeys(t, db, host); got["big"] != 5 || got["mid"] != 3 || got["root"] != 1 {
			t.Errorf("keys = %v", got)
		}
		if !audit.Incomplete || !slices.Equal(audit.MissingUsers, []string{"big", "root"}) || audit.MissingUsersTotal != 2 || len(audit.IncompleteReasons) != 2 {
			t.Errorf("incomplete = %v %v %v", audit.Incomplete, audit.MissingUsers, audit.IncompleteReasons)
		}
		if len(audit.Accounts) != 3 || !audit.Accounts[0].Incomplete || audit.Accounts[1].Incomplete {
			t.Errorf("accounts = %+v", audit.Accounts)
		}
		if !ignoreSkip && len(a.calls) > 6 {
			t.Errorf("%d pages: the rest of big was not skipped", len(a.calls))
		}
		if got := sshStatusWarnings(audit); len(got) != 3 || got[2] != "not collected in full: big, root" {
			t.Errorf("status warnings = %q", got)
		}
	}
}

func TestCollectSSHAudit_SizeCaps(t *testing.T) {
	long := strings.Repeat("x", 300)
	users := [][]item{
		{sshUser("a"), sshNote("a", long), sshNote("a", long), sshNote("a", long)},
		{sshUser("b"), sshNote("b", long)}, {sshUser("c"), sshNote("c", long)}, append(manyKeys("d", 1), sshNote("d", long)),
	}
	db, host, audit, err := collectFrom(t, &sshAgent{perPage: 2, users: users}, func(l *sshAuditLimits) { l.accountBytes, l.totalBytes = 1000, 2000 })
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(audit.MissingUsers, []string{"a", "d"}) || len(audit.Accounts) != 4 || len(audit.Accounts[0].Warnings) != 2 {
		t.Errorf("missing = %v, accounts = %d", audit.MissingUsers, len(audit.Accounts))
	}
	if got := storedKeys(t, db, host); got["d"] != 1 {
		t.Errorf("keys = %v; the size cap is not about keys", got)
	}
}

func TestCollectSSHAudit_StopsEarly(t *testing.T) {
	users := [][]item{manyKeys("a", 2), manyKeys("b", 2), manyKeys("c", 2)}
	for name, c := range map[string]struct {
		agent  *sshAgent
		limits func(*sshAuditLimits)
		want   string
	}{
		"pages":        {&sshAgent{perPage: 2, users: users}, func(l *sshAuditLimits) { l.pages = 2 }, `stopped after 2 pages: 2 of 3 accounts collected, those after "b" in name order are missing`},
		"time":         {&sshAgent{perPage: 2, users: users}, func(l *sshAuditLimits) { l.budget = 0 }, "stopped after 0s: 0 of 0 accounts collected, none was reached"},
		"stuck cursor": {&sshAgent{perPage: 2, users: users, stuck: true}, nil, `the collector's cursor did not move: 2 of 3 accounts collected, those after "b" in name order are missing`},
	} {
		_, _, audit, err := collectFrom(t, c.agent, c.limits)
		if err != nil {
			t.Fatal(name, err)
		}
		if !audit.Incomplete || !slices.Contains(audit.IncompleteReasons, c.want) {
			t.Errorf("%s: reasons = %q", name, audit.IncompleteReasons)
		}
	}
}

// A call that fails half way keeps the audit of before.
func TestCollectSSHAudit_FailureKeepsThePrevious(t *testing.T) {
	a := &sshAgent{perPage: 2, users: [][]item{manyKeys("a", 3)}}
	db, host := newInventoryTestDB(t)
	setAgent(t, db, host, "agent-ssh")
	svc := fakePluginAgent(t, host.AgentID, a.handle)
	ctx := context.Background()
	refresh := func() (*storage.InventoryStatus, error) {
		err := Refresh(ctx, svc, db, host, storage.InventoryKindSSHAudit, storage.InventoryTriggerSchedule)
		st, stErr := db.InventoryStatuses().ListByHost(ctx, host.ID)
		if stErr != nil {
			t.Fatal(stErr)
		}
		return st[storage.InventoryKindSSHAudit], err
	}
	if st, err := refresh(); err != nil || st.LastSuccessUnix == 0 {
		t.Fatalf("status = %+v, %v", st, err)
	}
	a.users = [][]item{manyKeys("a", 1), manyKeys("b", 9)}
	a.calls, a.failAt = nil, 2
	if st, err := refresh(); err == nil || st.LastError != "plugin timed out" || st.ConsecutiveFailures != 1 {
		t.Fatalf("status = %+v, %v", st, err)
	}
	if got := storedKeys(t, db, host); got["a"] != 3 || got["b"] != 0 {
		t.Errorf("keys = %v", got)
	}
}

// An agent without the collector: older than it, on another OS, or
// connected to a server without the staged plugin.
func TestCollectSSHAudit_NotInstalled(t *testing.T) {
	db, host := newInventoryTestDB(t)
	setAgent(t, db, host, "agent-old")
	svc := fakePluginAgent(t, host.AgentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		return &v2pb.PluginCallResponse{Error: "plugin_not_installed: " + pc.GetPluginId()}
	})
	ctx := context.Background()
	err := Refresh(ctx, svc, db, host, storage.InventoryKindSSHAudit, storage.InventoryTriggerConnect)
	if !PluginUnavailable(err) {
		t.Fatalf("err = %v", err)
	}
	st, _ := db.InventoryStatuses().ListByHost(ctx, host.ID)
	if s := st[storage.InventoryKindSSHAudit]; s == nil || !PluginUnavailable(errors.New(s.LastError)) {
		t.Errorf("status = %+v", s)
	}
	if _, err := db.SSHAudits().Get(ctx, host.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("an audit was stored: %v", err)
	}
	if _, err := collectSSHAudit(ctx, svc, db, &storage.Host{}, defaultSSHAuditLimits); !errors.Is(err, ErrNoAgent) {
		t.Errorf("no agent: %v", err)
	}
}

// A newer collector's item kinds are reported, and its unchanged result
// is not written again.
func TestCollectSSHAudit_NewerCollector(t *testing.T) {
	a := &sshAgent{perPage: 5, users: [][]item{{sshUser("a"), {"kind": "passkey", "user": "a"}}, {{"kind": "moon", "user": ""}}}}
	db, host, audit, err := collectFrom(t, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !audit.Incomplete || len(audit.IncompleteReasons) != 2 || !slices.Equal(audit.MissingUsers, []string{"a"}) {
		t.Errorf("audit = %+v", audit)
	}
	later := *audit
	later.CollectedAtUnix += int64(time.Hour.Seconds())
	if err := saveSSHAudit(context.Background(), db, host, &later, nil); err != nil {
		t.Fatal(err)
	}
	snap, err := db.SSHAudits().Get(context.Background(), host.ID)
	if err != nil || snap.CollectedAtUnix != later.CollectedAtUnix || !strings.Contains(string(snap.Payload), fmt.Sprint(audit.CollectedAtUnix)) {
		t.Errorf("snapshot = %+v, %v", snap, err)
	}
}

func TestSSHStatusWarnings_SaysHowManyAreLeft(t *testing.T) {
	a := &sshaudit.Audit{}
	for i := range 50 {
		a.Warnings = append(a.Warnings, sshaudit.Warning{Message: fmt.Sprint(i)})
	}
	if got := sshStatusWarnings(a); len(got) != storage.InventoryWarningsMax || got[len(got)-1] != "... and 31 more, see the SSH audit" {
		t.Errorf("%d warnings, last %q", len(got), got[len(got)-1])
	}
}

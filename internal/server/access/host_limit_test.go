package access

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
)

// hidden is in the name of the second host of a project, in the ids and names of
// its objects and in every row about it. Nothing that Li, who may only see hosts
// with the tag role=web, gets may have it.
const hidden = "zzhidden"

// limitScene is project here with the host of the fixture, which Li sees, and
// one that Li does not see, if there is one.
type limitScene struct {
	*accessServer
	hidden *accessProject // nil in the scene without
	li     string
	// marks are the ids that belong to the hidden host.
	marks []string
}

func newLimitScene(t *testing.T, withHidden bool) *limitScene {
	t.Helper()
	s := &limitScene{accessServer: newAccessServer(t)}
	must(t, s.db.HostAnnotations().SetTag(t.Context(), s.here.host.ID, s.here.id, "role", "web", "root", 1))
	s.fillTables(t, s.here)
	if withHidden {
		h, err := s.db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
			ProjectID: s.here.id, MachineID: "m-" + hidden, Hostname: "host-" + hidden, OS: "linux", AgentID: "agent-" + hidden,
			PrimaryIP: "203.0.113.77", SeenAt: time.Now().UTC(),
		})
		must(t, err)
		s.hidden = &accessProject{id: s.here.id, host: h, mark: hidden, objects: map[string]string{}}
		s.addObjects(t, pki.New(s.db), s.hidden)
		s.fillTables(t, s.hidden)
		s.marks = []string{hidden, h.ID, "203.0.113.77"}
		for key, id := range s.hidden.objects {
			if key != "members/:uid" && len(id) > 8 && id != s.here.objects[key] {
				s.marks = append(s.marks, id)
			}
		}
	}
	if !withHidden {
		s.session(t, "author-second", "admin", s.here.id, "admin")
		must(t, s.db.Users().Create(t.Context(), &user.User{ID: "members-of-second", Username: "member-second", Role: user.RoleViewer, PasswordHash: "x", CreatedAt: time.Now().UTC()}))
		must(t, s.db.Projects().AddMember(t.Context(), s.here.id, "members-of-second", user.RoleViewer))
	}
	s.li = s.session(t, "li", "viewer", "", "")
	must(t, s.db.Projects().InsertMember(t.Context(), "u-li", storage.Membership{ProjectID: s.here.id, Role: "admin", Hosts: storage.HostLimit{"role=web"}}))
	return s
}

// noHostRow are the tables that name a host and have no row for each: why.
var noHostRow = map[string]string{
	"agent_link_presence":     "only while an agent is connected",
	"channel_events":          "a message between servers",
	"host_addresses":          "from the columns of hosts, by a trigger",
	"host_notices":            "waiting messages, which no route reads",
	"host_inventory_findings": "one table for all kinds, no route reads it without a kind that has its own row",
}

// fillTables writes a row about the host of p into every table that has none
// yet, so that a new table is in the test from its first day.
func (s *accessServer) fillTables(t *testing.T, p *accessProject) {
	t.Helper()
	exec := func(q string, args ...any) {
		_, err := s.db.ExecContext(t.Context(), q, args...)
		must(t, err)
	}
	exec(`INSERT INTO vulnerable_packages (id, package, installed) VALUES (?, ?, '1.0')`, p.mark+"-package", p.mark+"-openssl")
	exec(`INSERT INTO package_vulnerabilities (package_id, vulnerability, package, severity, severity_rank) VALUES (?, 'CVE-2026-1', ?, 'high', 3)`, p.mark+"-package", p.mark+"-openssl")
	for _, table := range s.hostTables(t) {
		if noHostRow[table.name] != "" {
			continue
		}
		column, id := "host_id", p.host.ID
		if !slices.Contains(table.columns, column) {
			column, id = "agent_id", p.host.AgentID
		}
		var n int
		must(t, s.db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM "+table.name+" WHERE "+column+" = ?", id).Scan(&n))
		if n > 0 {
			continue
		}
		var args []any
		for i, c := range table.columns {
			args = append(args, s.cell(p, table.name, c, table.types[i]))
		}
		_, err := s.db.ExecContext(t.Context(), "INSERT INTO "+table.name+` ("`+strings.Join(table.columns, `", "`)+`") VALUES (?`+strings.Repeat(", ?", len(args)-1)+")", args...)
		if err != nil {
			t.Errorf("%s: %v: give cell the values that this table needs", table.name, err)
		}
	}
}

type hostTable struct {
	name           string
	columns, types []string
}

// hostTables are the tables that name a host or an agent.
func (s *accessServer) hostTables(t *testing.T) []hostTable {
	t.Helper()
	q := `SELECT m.name, p.name, p.type FROM sqlite_master m, pragma_table_info(m.name) p WHERE m.type = 'table' ORDER BY m.name, p.cid`
	if pgtest.Enabled() {
		q = `SELECT table_name, column_name, data_type FROM information_schema.columns WHERE table_schema = current_schema() ORDER BY table_name, ordinal_position`
	}
	rows, err := s.db.QueryContext(t.Context(), q)
	must(t, err)
	defer func() { _ = rows.Close() }()
	var all []hostTable
	for rows.Next() {
		var table, column, typ string
		must(t, rows.Scan(&table, &column, &typ))
		if len(all) == 0 || all[len(all)-1].name != table {
			all = append(all, hostTable{name: table})
		}
		last := &all[len(all)-1]
		last.columns, last.types = append(last.columns, column), append(last.types, strings.ToLower(typ))
	}
	must(t, rows.Err())
	// The scans come before what they found.
	slices.SortStableFunc(all, func(a, b hostTable) int { return cmp.Compare(depth(a.name), depth(b.name)) })
	return slices.DeleteFunc(all, func(h hostTable) bool {
		return !slices.Contains(h.columns, "host_id") && !slices.Contains(h.columns, "agent_id")
	})
}

func depth(table string) int {
	if table == "host_security_scans" || table == "host_config_audits" {
		return 0
	}
	return 1
}

// parents are columns with the id of an object of the fixture.
var parents = map[string]string{
	"backup_files.check_id": "backups/:cid", "inspection_hosts.run_id": "inspection_runs/:id", "inspection_results.run_id": "inspection_runs/:id",
	"script_new_hosts.script_id": "scripts/:id", "script_new_hosts.task_id": "bulk_tasks/:id",
}

// cells are the values of columns that cannot be just any, by table and column
// or by column.
var cells = map[string]any{
	"severity": "high", "severity_rank": 3, "payload": []byte(`{"kinds":{},"counts":{}}`), "payload_encoding": "json", "level": "warn", "outcome": "success",
	"disconnected_at": nil, "finished_at": nil, "ended_by": nil, "dup_of": "", "host_user": "", "replica_id": "", "tag": "",
	"disks": "{}", "services": "{}", "state": "active", "references_json": "[]", "error": "", "flags": "", "details": "{}", "missing": "[]",
	"host_ssh_keys.options": "[]", "host_inventory_changes.details": "[]", "inspection_results.findings": "[]", "reason_text": "",
	"collected": "{}", "granted_capabilities": "[]", "declared_scopes": "[]", "config_resolved": "{}", "host_plugins.version": "1.0.0",
	"host_plugins.state": "installed", "success": true,
}

func (s *accessServer) cell(p *accessProject, table, column, typ string) any {
	now := time.Now().UTC().Add(-time.Hour)
	switch column {
	case "host_id", "last_host_id":
		return p.host.ID
	case "agent_id":
		return p.host.AgentID
	case "project_id":
		return p.id
	case "user_id", "created_by", "started_by":
		return s.root.ID
	}
	if route := parents[table+"."+column]; route != "" {
		return p.objects[route]
	}
	if of := map[string]string{"scan_id": "host_security_scans-id", "audit_id": "host_config_audits-id", "package_id": "package"}[column]; of != "" {
		return p.mark + "-" + of
	}
	if v, ok := cells[table+"."+column]; ok {
		return v
	}
	if v, ok := cells[column]; ok {
		return v
	}
	switch {
	case strings.Contains(typ, "bool"):
		return false
	case strings.Contains(typ, "time"):
		return now
	case strings.Contains(typ, "blob"), strings.Contains(typ, "bytea"):
		return []byte(p.mark)
	case strings.Contains(typ, "int"):
		switch {
		case strings.HasSuffix(column, "_us"):
			return now.UnixMicro()
		case strings.HasSuffix(column, "_unix"):
			return now.Unix()
		case column == "at", strings.HasSuffix(column, "_at"), strings.HasSuffix(column, "_ms"):
			return now.UnixMilli()
		}
		return 1
	case strings.Contains(typ, "real"), strings.Contains(typ, "double"):
		return 1.5
	}
	return p.mark + "-" + table + "-" + column
}

// gone are parts of an answer that differ from server to server.
var gone = []*regexp.Regexp{
	regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`),
	regexp.MustCompile(`\d{4}-\d\d-\d\dT[0-9:.]+(Z|\+00:00)`),
	regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d[0-9:.]*`),
	regexp.MustCompile(`\b\d{10}(\d{3}){0,2}\b`),
	regexp.MustCompile(`"(goroutines|duration_ms|mem_alloc_bytes|cpu_percent|size_bytes)":[0-9.]+`),
	regexp.MustCompile(`"(token|token_id|ticket|secret)":"[^"]*"`),
	regexp.MustCompile(`"id":\d+`),
	regexp.MustCompile(`secret=\w+`),
}

func sameEverywhere(body string) string {
	for _, r := range gone {
		body = r.ReplaceAllString(body, "~")
	}
	return body
}

// notCompared are routes whose answer is made anew each time.
func notCompared(name string) bool {
	return strings.Contains(name, "crl") || strings.HasSuffix(name, "/metrics")
}

// Every route, called by Li: nothing of the hidden host may be in an answer, the
// answer is the one of a project that never had such a host, and what names the
// hidden host or something of it is answered as what does not exist.
func TestNothingOfAHiddenHost(t *testing.T) {
	ask := func(s *limitScene) map[string]string {
		answers := map[string]string{}
		rules := parseRules(t, routeRules)
		for _, name := range routeOrder(rules) {
			if need := rules[name]; need == needNothing || need == needAgentCert || strings.HasSuffix(name, "/auth/logout") || notCompared(name) {
				continue
			}
			code, body := s.call(t, name, s.here.id, s.here.objects, s.li)
			if code == http.StatusInternalServerError {
				t.Errorf("%s: %d %s", name, code, body)
			}
			answers[name] = fmt.Sprint(code, " ", body)
		}
		return answers
	}
	compareScenes(t, ask)
}

// compareScenes asks the same with a hidden host and without. The servers run
// one after the other, as the record of activity is one for the process.
func compareScenes(t *testing.T, ask func(*limitScene) map[string]string) {
	t.Helper()
	with := newLimitScene(t, true)
	answers := ask(with)
	wants := ask(newLimitScene(t, false))
	for _, name := range slices.Sorted(maps.Keys(answers)) {
		got, want := answers[name], sameEverywhere(wants[name])
		if m := with.found(got); m != "" {
			t.Errorf("%s shows %s: %.4s%s", name, m, got, short(got, m))
		}
		if got = sameEverywhere(got); got != want {
			t.Errorf("%s tells that there is another host: %.4s%s\nwithout it: %.4s%s", name, got, difference(got, want), want, difference(want, got))
		}
	}
}

func (s *limitScene) found(body string) string {
	for _, m := range s.marks {
		if strings.Contains(body, m) {
			return m
		}
	}
	return ""
}

// short is body around mark.
func short(body, mark string) string {
	i := strings.Index(body, mark)
	return body[max(0, i-120):min(len(body), i+120)]
}

// difference is a from where it differs from b.
func difference(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	return a[max(0, i-80):min(len(a), i+160)]
}

func TestHiddenObjectsAreNotThere(t *testing.T) {
	s := newLimitScene(t, true)
	before := s.state(t, s.hidden)
	for _, name := range routeOrder(parseRules(t, routeRules)) {
		_, route, _ := strings.Cut(name, " ")
		if rest, ok := strings.CutPrefix(route, "/api/v1/projects/:pid/"); !ok || !strings.Contains(rest, ":") {
			continue
		}
		ghosts := map[string]string{}
		for k, v := range s.hidden.objects {
			ghosts[k] = ghostOf(k, v)
		}
		code, body := s.call(t, name, s.here.id, s.hidden.objects, s.li)
		ghostCode, ghostBody := s.call(t, name, s.here.id, ghosts, s.li)
		if code != ghostCode || withoutIDs(body, s.hidden.objects) != withoutIDs(ghostBody, ghosts) {
			t.Errorf("%s: %d %.300s\nfor what does not exist: %d %.300s", name, code, body, ghostCode, ghostBody)
		}
	}
	for name, now := range s.state(t, s.hidden) {
		if now != before[name] {
			t.Errorf("the hidden host changed: %s\n%.600s\nwas\n%.600s", name, now, before[name])
		}
	}
}

// The same with the MCP tools.
func TestToolsTellNothingOfAHiddenHost(t *testing.T) {
	compareScenes(t, func(s *limitScene) map[string]string {
		answers := map[string]string{}
		tools := s.tools(t)
		for _, name := range slices.Sorted(maps.Keys(tools)) {
			tl := tools[name]
			answers[name] = s.callTool(t, tl, s.here.id, s.here.host.ID, s.here.objects, s.li)
		}
		return answers
	})
}

func TestToolsOnAHiddenHost(t *testing.T) {
	with := newLimitScene(t, true)
	for name, tl := range with.tools(t) {
		for _, host := range []string{with.hidden.host.ID, with.hidden.host.Hostname} {
			for _, project := range []string{"", with.here.id} {
				text := with.callTool(t, tl, project, host, with.hidden.objects, with.li)
				ghost := with.callTool(t, tl, project, "ghost", nil, with.li)
				if strings.ReplaceAll(text, host, "ghost") != ghost {
					t.Errorf("%s on the hidden host: %.300s\nfor no host: %.300s", name, text, ghost)
				}
			}
		}
	}
}

// What is about the whole project is not for Li, although the role has it.
func TestALimitTakesWhatIsAboutTheProject(t *testing.T) {
	s := newLimitScene(t, true)
	var access struct{ Permissions []string }
	s.get(t, "/api/v1/account/permissions?project="+s.here.id, s.li, &access)
	for _, p := range []authz.Action{authz.ProjectsSettings, authz.ProjectsSecrets, authz.ProjectsPKI, authz.HostsEnroll, authz.InventoryPolicy, authz.AlertsManage} {
		if slices.Contains(access.Permissions, string(p)) {
			t.Errorf("Li has %s", p)
		}
	}
	if !slices.Contains(access.Permissions, string(authz.HostsExec)) {
		t.Errorf("Li lost hosts:exec: %v", access.Permissions)
	}
	if b, err := json.Marshal(access); err != nil || len(b) == 0 {
		t.Fatal(fmt.Sprint(err))
	}
}

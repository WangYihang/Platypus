package access

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/settings"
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

// scenes counts them. Each has its own project and its own Li, so that nothing
// that an earlier test writes late is about them. sameEverywhere takes the
// number out.
var (
	scenes    atomic.Int32
	sceneName = regexp.MustCompile(`scene\d{4}`)
)

func newLimitScene(t *testing.T, withHidden bool) *limitScene {
	t.Helper()
	name := fmt.Sprintf("scene%04d", scenes.Add(1))
	s := &limitScene{accessServer: newAccessServerWith(t, name)}
	must(t, s.db.AdminSettings().Upsert(t.Context(), settings.KeyVulnerabilitiesEnabled, "true", s.root.ID, time.Now()))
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
		must(t, s.db.Hosts().SetAgentSupport(t.Context(), h.AgentID, &plugincompat.Advertisement{Features: []string{plugincompat.FeatureLookOnly}}))
		must(t, s.db.InventoryStatuses().Record(t.Context(), h.ID, h.ProjectID, storage.InventoryKindEnv, storage.InventoryTriggerConnect, time.Now().Unix(), "", nil))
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
	if withHidden {
		s.lateRow()
	}
	s.nameTheOther(t)
	_, err := s.db.ExecContext(t.Context(), `UPDATE hosts SET approval_status = 'approved' WHERE project_id = ?`, s.here.id)
	must(t, err)
	if withHidden {
		s.hideMore(t)
	}
	s.li = s.session(t, "li-"+name, "viewer", "", "")
	must(t, s.db.Projects().InsertMember(t.Context(), "u-li-"+name, storage.Membership{ProjectID: s.here.id, Role: "admin", Hosts: storage.HostLimit{"role=web"}}))
	return s
}

// lateRow is what the end of a WebSocket of an earlier test writes: it is in one
// scene only, and must not make a difference.
func (s *limitScene) lateRow() {
	project, li, root := "p-here", "u-li", s.root.ID
	for _, actor := range []*string{&li, &root} {
		in := activity.Input{ProjectID: &project, ActorType: "user", ActorUser: *actor, Category: storage.CategorySession, Action: "desktop.leave"}
		in.TargetType, in.TargetID, in.Outcome = "agent", "agent-here", storage.OutcomeSuccess
		activity.Record(in)
	}
}

// hideMore adds a hidden host that waits for approval and an archived one.
func (s *limitScene) hideMore(t *testing.T) {
	t.Helper()
	for _, state := range []string{"pending", "archived"} {
		h, err := s.db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
			ProjectID: s.here.id, MachineID: "m-" + hidden + state, Hostname: "host-" + hidden + state, OS: "linux", AgentID: "agent-" + hidden + state,
			SeenAt: time.Now().UTC(),
		})
		must(t, err)
		s.marks = append(s.marks, h.ID)
		if state == "archived" {
			must(t, s.db.Hosts().Archive(t.Context(), h.ID, s.root.ID, "", time.Now()))
		}
	}
	must(t, s.db.HostAnnotations().SetTag(t.Context(), s.hidden.host.ID, s.here.id, "role", "db", "root", 1))
}

// nameTheOther writes what the server stores of the hidden host in the rows of
// the one that Li sees. Without a hidden host it is about nothing.
func (s *limitScene) nameTheOther(t *testing.T) {
	t.Helper()
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := s.db.ExecContext(t.Context(), q, args...)
		must(t, err)
	}
	var other any
	name := "another"
	if s.hidden != nil {
		other, name = s.hidden.host.ID, s.hidden.host.Hostname
		// The neighbour that this host saw is the hidden one.
		exec(`INSERT INTO host_addresses (host_id, address) SELECT ?, mac FROM network_machines WHERE last_host_id = ?`, other, s.here.host.ID)
	}
	exec(`UPDATE hosts SET machine_id = NULL, conflict_host_id = ?, conflict_kept_host_id = ? WHERE id = ?`, other, other, s.here.host.ID)
	task, now := s.here.objects["bulk_tasks/:id"], time.Now().UnixMilli()
	exec(`UPDATE bulk_task_hosts SET state = 'succeeded', started_at = ?, finished_at = ? WHERE task_id = ?`, now, now, task)
	exec(`UPDATE bulk_tasks SET finished_at = ?, script_id = ? WHERE id = ?`, now, s.here.objects["scripts/:id"], task)
	if other != nil {
		// It has not begun there, after somebody cancelled a part, and a later run
		// was there alone.
		exec(`UPDATE bulk_tasks SET finished_at = NULL, cancelled_at = ?, cancelled_by = 'u-root' WHERE id = ?`, now, task)
		exec(`INSERT INTO bulk_task_hosts (task_id, seq, host_id, agent_id, hostname, state) VALUES (?, 1, ?, ?, ?, 'queued')`, task, other, s.hidden.host.AgentID, name)
		later := &storage.BulkTask{ID: hidden + "-later", ProjectID: s.here.id, Kind: "exec", Title: hidden, Request: `{"command":"id"}`, MaxConcurrency: 1, CreatedBy: s.root.ID,
			CreatedAt: now + 1, ScriptID: s.here.objects["scripts/:id"]}
		must(t, s.db.BulkTasks().Create(t.Context(), later, "", []*storage.BulkTaskHost{{HostID: s.hidden.host.ID, AgentID: s.hidden.host.AgentID, Hostname: name}}))
		exec(`UPDATE inspection_runs SET hosts = 2`)
		exec(`UPDATE hosts SET conflict_field = 'fingerprint', conflict_kept_field = 'hardware' WHERE id = ?`, s.here.host.ID)
	}
	// It is connected through the hidden host.
	next, through := "agent-gone", sentence.Of("indirect_through", "It is connected through %s. Without a host that connects it, it goes offline.", "host", name).
		And(sentence.Of("offline_behind", "Hosts that reached the server through it and are offline too: %d.", "count", 7))
	if other != nil {
		next = s.hidden.host.AgentID
	}
	exec(`DELETE FROM host_relay WHERE host_id = ?`, s.here.host.ID)
	exec(`INSERT INTO host_relay (host_id, next_agent_id, since_unix) VALUES (?, ?, 1)`, s.here.host.ID, next)
	via := other
	if via == nil {
		via = next
	}
	exec(`INSERT INTO sessions (id, project_id, ingress_addr, host_id, group_dispatch, connected_at, via_host_id) VALUES ('the-way', ?, '', ?, ?, ?, ?)`,
		s.here.id, s.here.host.ID, false, time.Now().UTC(), via)
	texts, err := sentence.Store(storage.AlertTexts{Title: sentence.Of("indirect", "Host does not reach the server directly"), Detail: through})
	must(t, err)
	exec(`UPDATE alerts SET detail = ?, texts = ? WHERE host_id = ?`, through[:1].String(), texts, s.here.host.ID)
	// The order of findings is by their time, in seconds.
	exec(`UPDATE host_security_findings SET scanned_at_unix = ?`, time.Now().Unix())
	exec(`UPDATE host_ssh_findings SET scanned_at_unix = (SELECT MAX(scanned_at_unix) FROM host_security_findings)`)
	exec(`UPDATE host_ssh_findings SET check_id = 'ssh_audit.shared_host_key', evidence = ? WHERE host_id = ?`,
		"/etc/ssh/key: SHA256:x is also on 1 other host(s), such as "+name, s.here.host.ID)
	// Somebody who sees both made the report.
	s.here.objects["reports/:rid"] = s.makeReport(t, s.here, s.sessionOf(t, s.root.ID))
}

// routeQueries are what a route shows nothing without.
var routeQueries = map[string]string{
	"hosts/by-tag":          "?key=role",
	"script_hosts":          "?interpreter=sh",
	"vulnerabilities/hosts": "?vulnerability=CVE-2026-1&package=" + hidden + "-openssl",
}

func (s *limitScene) call(t *testing.T, name, project string, objects map[string]string, token string) (int, string) {
	t.Helper()
	route, get := strings.CutPrefix(name, "GET ")
	query := routeQueries[strings.TrimPrefix(route, "/api/v1/projects/:pid/")]
	if !get || query == "" {
		return s.accessServer.call(t, name, project, objects, token)
	}
	w := s.do(http.MethodGet, pathOf(t, route, project, objects)+query, token, "")
	return w.Code, w.Body.String()
}

// noHostRow are the tables that name a host and have no row for each: why.
var noHostRow = map[string]string{
	"agent_link_presence":     "only while an agent is connected",
	"channel_events":          "a message between servers",
	"host_addresses":          "from the columns of hosts, by a trigger",
	"host_notices":            "waiting messages, which no route reads",
	"join_uses":               "which request a join key was used for, no route reads it",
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
	"host_ssh_keys.options": "[]", "host_inventory_changes.details": "[]", "inspection_results.findings": "[]", "reason_text": "", "sessions.ended_by": "",
	"collected": "{}", "granted_capabilities": "[]", "declared_scopes": "[]", "config_resolved": "{}", "host_plugins.version": "1.0.0",
	"host_plugins.state": "installed", "success": true, "host_plugin_settings.settings": "{}", "host_plugin_settings.may_do": "{}",
	"host_preparations.kind": "first", "host_preparations.body": `{"plugins":[{"id":"p","version":"1","started_at":1,"ended_at":1,"code":"other"}]}`,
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
	sceneName,
	regexp.MustCompile(`\d{8}T\d{6}Z`), // in the name of a file
	regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`),
	regexp.MustCompile(`\d{4}-\d\d-\d\dT[0-9:.]+(Z|\+00:00)`),
	regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d[0-9:.]*`),
	regexp.MustCompile(`"(goroutines|duration_ms|mem_alloc_bytes|cpu_percent|size_bytes)":[0-9.]+`),
	regexp.MustCompile(`\b\d{10}(\d{3}){0,2}\b`),
	regexp.MustCompile(`"(token|token_id|ticket|secret|confirmation)":"[^"]*"`),
	regexp.MustCompile(`"id":\d+`),
	regexp.MustCompile(`secret=\w+`),
}

// ownExport is the row of an export: it is stored while the export runs, so it
// may be in it.
var ownExport = regexp.MustCompile(`\{[^\n]*"action":"activities\.export"[^\n]*\n`)

// askedAt is the time of the request itself.
var askedAt = regexp.MustCompile(`"at_ms":\d+`)

// lastUse of a session is stored beside the call, so it may not be there yet.
var lastUse = regexp.MustCompile(`,"last_used_at":"[^"]*","last_used_ip":"[^"]*"`)

func sameEverywhere(body string) string {
	body = lastUse.ReplaceAllString(ownExport.ReplaceAllString(body, ""), "")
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
			settle(s)
			var w *httptest.ResponseRecorder
			body := patiently(func() string {
				w = s.answer(t, name, s.here.id, s.here.objects, s.li)
				return w.Body.String()
			})
			if w.Code == http.StatusInternalServerError {
				t.Errorf("%s: %d %s", name, w.Code, body)
			}
			// The ETag of a list moves with the project. That is accepted.
			h := w.Header().Clone()
			for _, own := range []string{"Etag", "Date", "Content-Length"} {
				h.Del(own)
			}
			answers[name] = fmt.Sprint(w.Code, " ", body, h)
		}
		return answers
	}
	compareScenes(t, ask)
}

// refusedReads are what a limit takes away of a project, as it is about all hosts.
var refusedReads = strings.Fields(`
	alert_channels alert_channels/:id/deliveries alert_rules
	ca certs crl displays enrollment-presets enrollment-presets/:rid install-artifacts install-artifacts/:did join-keys pat-tokens pat-tokens/:tid
	inventory/policy secrets
	`)

// What else Li reads has the hosts that Li sees, instead of a refusal.
func TestReadsThatALimitRefuses(t *testing.T) {
	s := newLimitScene(t, true)
	for _, name := range routeOrder(parseRules(t, routeRules)) {
		route, ok := strings.CutPrefix(name, "GET /api/v1/projects/:pid/")
		if !ok {
			continue
		}
		body := patiently(func() string {
			_, body := s.call(t, name, s.here.id, s.here.objects, s.li)
			return body
		})
		if refused := strings.Contains(body, "you see only some of the hosts"); refused != slices.Contains(refusedReads, route) {
			t.Errorf("%s: refused %v: %.300s", route, refused, body)
		}
	}
}

// settle waits until the activity of the calls before is stored.
func settle(s *limitScene) {
	activity.GetRecorder().Close()
	activity.SetRecorder(activity.New(s.db))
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
		if rest, ok := strings.CutPrefix(route, "/api/v1/projects/:pid/"); !ok || !strings.Contains(rest, ":") || s.ofProject(rest) {
			continue
		}
		ghosts := map[string]string{}
		for k, v := range s.hidden.objects {
			ghosts[k] = ghostOf(k, v)
		}
		code, body := s.call(t, name, s.here.id, s.hidden.objects, s.li)
		ghostCode, ghostBody := s.call(t, name, s.here.id, ghosts, s.li)
		body, ghostBody = askedAt.ReplaceAllString(body, ""), askedAt.ReplaceAllString(ghostBody, "")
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

// ofProject reports whether a route names only objects of the project, which Li
// sees.
func (s *limitScene) ofProject(route string) bool {
	parts := strings.Split(route, "/")
	for i := 1; i < len(parts); i++ {
		if key := parts[i-1] + "/" + parts[i]; strings.HasPrefix(parts[i], ":") && !slices.Contains(projectObjects, key) {
			return false
		}
	}
	return true
}

// A hidden host that a query or a body names is answered as one that does not
// exist, and nothing happens to it.
func TestAHiddenHostInAQueryOrABody(t *testing.T) {
	s := newLimitScene(t, true)
	before, docs, rules := s.rowsOf(t, s.hidden), documentedRoutes(t), parseRules(t, routeRules)
	hidden := exampleHosts{agent: s.hidden.host.AgentID, host: s.hidden.host.ID, optional: true}
	none := exampleHosts{agent: "agent-ghost", host: "3f2b8c1d-0000-4e0f-9b7a-2d1c6e8f4a53", optional: true}
	for _, name := range routeOrder(rules) {
		op, ok := docs[name]
		if !ok || rules[name] == needNothing || rules[name] == needAgentCert {
			continue
		}
		method, _, _ := strings.Cut(name, " ")
		ask := func(on exampleHosts) (answer string, namesIt bool) {
			target, body := s.exampleOn(t, name, op, on)
			if !strings.Contains(target+body, on.host) && !strings.Contains(target+body, on.agent) {
				return "", false
			}
			settle(s)
			answer = patiently(func() string {
				w := s.do(method, target, s.li, body)
				return fmt.Sprint(w.Code, " ", w.Body)
			})
			return sameEverywhere(strings.NewReplacer(on.host, "HOST", on.agent, "AGENT").Replace(answer)), true
		}
		for _, other := range []string{"", s.here.host.ID} {
			hidden.other, none.other = cmp.Or(other, hidden.host), cmp.Or(other, none.host)
			got, asked := ask(hidden)
			if !asked {
				continue
			}
			if want, _ := ask(none); got != want {
				t.Errorf("%s with the hidden host: %.300s\nwith none: %.300s", name, got, want)
			}
		}
	}
	for table, now := range s.rowsOf(t, s.hidden) {
		if now != before[table] {
			t.Errorf("the hidden host changed in %s: %.600s\nwas %.600s", table, now, before[table])
		}
	}
}

// rowsOf are the rows about the host of p, by table.
func (s *accessServer) rowsOf(t *testing.T, p *accessProject) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range append(s.hostTables(t), hostTable{name: "hosts", columns: []string{"id"}}) {
		column, id := table.columns[0], p.host.ID
		switch {
		case slices.Contains(table.columns, "host_id"):
			column = "host_id"
		case slices.Contains(table.columns, "agent_id"):
			column, id = "agent_id", p.host.AgentID
		}
		rows, err := s.db.QueryContext(t.Context(), "SELECT * FROM "+table.name+" WHERE "+column+" = ?", id)
		must(t, err)
		names, err := rows.Columns()
		must(t, err)
		for rows.Next() {
			row := make([]any, len(names))
			for i := range row {
				row[i] = new(any)
			}
			must(t, rows.Scan(row...))
			for i := range row {
				out[table.name] += fmt.Sprint(names[i], "=", *row[i].(*any), " ")
			}
		}
		must(t, errors.Join(rows.Err(), rows.Close()))
	}
	return out
}

// sameWithAnotherHost are the routes that tell nothing of any host, the
// comparisons, which TestAHiddenHostInAQueryOrABody asks for, the export of what
// a search shows, and those that need a connected agent or a newer release.
var sameWithAnotherHost = strings.Fields(`
	desktop_policy direct_policy displays join_policy members ssh_policy tunnel_policy roles ready_scripts inventory/file-watch inventory/policy
	inventory/compare inventory/compare/export
	inventory/env/export
	agent_upgrades/summary topology/traffic
	`)

// Without a limit a second host is in the answers: else the tests above would
// find nothing on a route that shows nothing at all.
func TestWithoutALimitTheOtherHostIsSeen(t *testing.T) {
	compare := func(s *limitScene) map[string]string {
		all := s.session(t, "all", "viewer", "", "")
		must(t, s.db.Projects().InsertMember(t.Context(), "u-all", storage.Membership{ProjectID: s.here.id, Role: "admin"}))
		answers := map[string]string{}
		for _, name := range routeOrder(parseRules(t, routeRules)) {
			route, ok := strings.CutPrefix(name, "GET /api/v1/projects/:pid/")
			if !ok || !s.ofProject(route) || strings.HasSuffix(route, "/ws") || notCompared(name) {
				continue
			}
			settle(s)
			body := patiently(func() string {
				_, body := s.call(t, name, s.here.id, s.here.objects, all)
				return body
			})
			answers[route] = sameEverywhere(body)
		}
		return answers
	}
	with, without := compare(newLimitScene(t, true)), compare(newLimitScene(t, false))
	for route, answer := range with {
		if same := answer == without[route]; same != slices.Contains(sameWithAnotherHost, route) {
			t.Errorf("%s: the same with another host: %v: %.300s", route, same, answer)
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
			settle(s)
			answers[name] = s.callTool(t, tl, s.here.id, s.here.host.ID, s.here.objects, s.li)
		}
		return answers
	})
}

func TestToolsOnAHiddenHost(t *testing.T) {
	with := newLimitScene(t, true)
	objects := map[string]string{} // those that Li sees
	for _, route := range projectObjects {
		objects[route] = with.here.objects[route]
	}
	for name, tl := range with.tools(t) {
		for _, host := range []string{with.hidden.host.ID, with.hidden.host.Hostname} {
			for _, project := range []string{"", with.here.id} {
				text := with.callTool(t, tl, project, host, with.hidden.objects, with.li)
				ghost := with.callTool(t, tl, project, "ghost", objects, with.li)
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

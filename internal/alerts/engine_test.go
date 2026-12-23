package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/autostart"
	"github.com/WangYihang/Platypus/internal/containers"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// The suite runs on SQLite, then on PostgreSQL (see pgtest).
func TestMain(m *testing.M) { pgtest.Main(m) }

// world is a project with hosts, an engine and a clock.
type world struct {
	*testing.T
	db    *storage.DB
	e     *Engine
	now   time.Time
	fleet *storagetest.Fleet
	host  *storage.Host
	kills int // stored so far
}

func newWorld(t *testing.T, hosts int) *world {
	db := storagetest.OpenDB(t)
	w := &world{T: t, db: db, now: time.Now().UTC().Truncate(time.Second), fleet: storagetest.SeedFleet(t, db, 1, hosts)}
	w.host = w.fleet.Hosts[0][0]
	w.e = w.engine()
	w.must(w.e.Timer(t.Context()))
	return w
}

// engine is another server's engine on the same database and clock.
func (w *world) engine() *Engine {
	e := NewEngine(w.db, slog.New(slog.DiscardHandler))
	e.now = func() time.Time { return w.now }
	return e
}

func (w *world) must(err error) {
	w.Helper()
	if err != nil {
		w.Fatal(err)
	}
}

func (w *world) poll() {
	w.Helper()
	w.now = w.now.Add(time.Minute)
	w.must(w.e.Poll(w.Context()))
	if left, err := w.db.Alerts().PendingSources(w.Context(), nil, 10); err != nil || len(left) > 0 {
		w.Fatalf("still pending after a poll: %v, %v", left, err)
	}
}

func (w *world) alerts(states ...string) []*storage.Alert {
	w.Helper()
	all := []string{}
	for _, k := range Kinds {
		all = append(all, k.Name)
	}
	out, _, err := w.db.Alerts().List(w.Context(), storage.AlertFilter{
		ProjectID: w.host.ProjectID, Kinds: all, States: states, PageOpts: storage.PageOpts{Limit: 200},
	})
	w.must(err)
	return out
}

// titles are the titles of the alerts in these states, sorted.
func (w *world) titles(states ...string) []string {
	w.Helper()
	out := []string{}
	for _, a := range w.alerts(states...) {
		out = append(out, a.Title)
	}
	slices.Sort(out)
	return out
}

func (w *world) want(got []string, want ...string) {
	w.Helper()
	slices.Sort(want)
	if !slices.Equal(got, want) {
		w.Fatalf("alerts = %q, want %q", got, want)
	}
}

func (w *world) rule(kind string) *storage.AlertRule {
	w.Helper()
	rules, _, err := w.db.Alerts().RulesPage(w.Context(), w.host.ProjectID, []string{kind}, storage.PageOpts{})
	w.must(err)
	return rules[0]
}

func (w *world) enable(kind string, on bool) {
	w.Helper()
	w.change(w.rule(kind), func(r *storage.AlertRule) { r.Enabled = on })
}

func (w *world) change(r *storage.AlertRule, fn func(r *storage.AlertRule)) {
	w.Helper()
	fn(r)
	w.must(w.db.Alerts().UpdateRule(w.Context(), r, nil, "u-scale", w.now))
}

func (w *world) ack(alerts []*storage.Alert) {
	w.Helper()
	ids := []string{}
	for _, a := range alerts {
		ids = append(ids, a.ID)
	}
	n, err := w.db.Alerts().Acknowledge(w.Context(), w.host.ProjectID, []string{alerts[0].Kind}, ids, "u-scale", w.now)
	if err != nil || n != int64(len(ids)) {
		w.Fatalf("acknowledged %d, %v", n, err)
	}
}

// recorded is what the inventory writes when a collection has ended.
func (w *world) recorded(kind string) {
	w.Helper()
	w.must(w.db.InventoryStatuses().Record(w.Context(), w.host.ID, w.host.ProjectID, kind, storage.InventoryTriggerSchedule, w.now.Unix(), "", nil))
}

// audit is an SSH audit: the keys of each account and the findings.
type audit struct {
	keys     map[string][]string
	findings map[string]string // check -> severity
	missing  []string
	unread   int // accounts the audit did not get to
	warnings map[string]string
	version  int
}

func (w *world) sshAudit(a audit) {
	w.Helper()
	version := max(a.version, 1)
	doc := sshaudit.Audit{RulesVersion: version, MissingUsers: a.missing, MissingUsersTotal: len(a.missing), Incomplete: len(a.missing) > 0 || a.unread > 0}
	var keys []*storage.SSHKey
	for user, fps := range a.keys {
		acc := &sshaudit.Account{User: user}
		if code := a.warnings[user]; code != "" {
			acc.Warnings = []sshaudit.Warning{{Code: code, Message: "m"}}
		}
		doc.Accounts = append(doc.Accounts, acc)
		for _, fp := range fps {
			keys = append(keys, &storage.SSHKey{Kind: storage.SSHKeyAuthorized, User: user, Path: "/k", KeyType: "ssh-ed25519", Fingerprint: fp, Comment: "private comment"})
		}
	}
	doc.UsersTotal = len(doc.Accounts) + a.unread
	payload, err := json.Marshal(doc)
	w.must(err)
	var findings []*storage.AuditFinding
	for check, severity := range a.findings {
		findings = append(findings, &storage.AuditFinding{SecurityFinding: storage.SecurityFinding{CheckID: check, Severity: severity, Title: check, Evidence: "private evidence"}})
	}
	w.must(w.db.SSHAudits().Save(w.Context(), &storage.HostSnapshot{
		HostID: w.host.ID, ProjectID: w.host.ProjectID, CollectedAtUnix: w.now.Unix(), Payload: payload, ContentHash: fmt.Sprint(a),
	}, keys, func(storage.SharedKeys) []*storage.AuditFinding { return findings }))
	w.recorded(storage.InventoryKindSSHAudit)
	w.poll()
}

func TestNewSSHKey(t *testing.T) {
	w := newWorld(t, 1)
	w.sshAudit(audit{keys: map[string][]string{"root": {"A"}}})
	w.want(w.titles()) // the baseline
	w.sshAudit(audit{keys: map[string][]string{"root": {"A", "B"}, "web": {"A"}}})
	w.want(w.titles(storage.AlertOpen), "New SSH key for root", "New SSH key for web")
	for _, a := range w.alerts() {
		if strings.Contains(a.Title+a.Detail, "private") {
			t.Errorf("alert quotes the key's comment: %+v", a)
		}
	}
	// Removing the key ends nothing: an intruder may do it too.
	w.sshAudit(audit{keys: map[string][]string{"root": {"A"}, "web": {"A"}}})
	if n := len(w.alerts(storage.AlertOpen)); n != 2 {
		t.Fatalf("%d open alerts after the key was removed, want 2", n)
	}
	// It is back while its alert is open: the same alert.
	w.sshAudit(audit{keys: map[string][]string{"root": {"A", "B"}, "web": {"A"}}})
	if all := w.alerts(); len(all) != 2 || all[0].Count != 2 {
		t.Fatalf("after a repeat: %d alerts, the last seen has count %d", len(all), all[0].Count)
	}
	// Acknowledging finishes it, and within the cooldown it opens again.
	w.ack(w.alerts(storage.AlertOpen))
	w.sshAudit(audit{keys: map[string][]string{"root": {"A"}, "web": {"A"}}})
	w.sshAudit(audit{keys: map[string][]string{"root": {"A", "B"}, "web": {"A"}}})
	if open := w.alerts(storage.AlertOpen); len(open) != 1 || open[0].Count != 3 || open[0].AcknowledgedAt != 0 || len(w.alerts()) != 2 {
		t.Fatalf("within the cooldown: %+v", open)
	}
	// Later it is an alert of its own.
	w.ack(w.alerts(storage.AlertOpen))
	w.sshAudit(audit{keys: map[string][]string{"root": {"A"}, "web": {"A"}}})
	w.now = w.now.Add(2 * time.Hour)
	w.sshAudit(audit{keys: map[string][]string{"root": {"A", "B"}, "web": {"A"}}})
	if open := w.alerts(storage.AlertOpen); len(open) != 1 || open[0].Count != 1 || len(w.alerts()) != 3 {
		t.Fatalf("after the cooldown: %+v", open)
	}
}

// An audit that could not read everything takes no key as removed, so the
// next complete one does not report the old keys as new.
func TestIncompleteAuditLosesNoKeys(t *testing.T) {
	full := map[string][]string{"alice": {"A"}, "bob": {"B1", "B2"}, "root": {"R"}}
	for name, partial := range map[string]audit{
		"account cut short":     {keys: map[string][]string{"alice": {"A"}, "bob": {"B1"}, "root": {"R"}}, missing: []string{"bob"}},
		"accounts not reached":  {keys: map[string][]string{"alice": {"A"}}, unread: 2},
		"key file not readable": {keys: map[string][]string{"alice": {"A"}, "bob": {}, "root": {"R"}}, warnings: map[string]string{"bob": "permission_denied"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, 1)
			w.sshAudit(audit{keys: full})
			w.sshAudit(partial)
			w.sshAudit(partial)
			w.sshAudit(audit{keys: full})
			w.want(w.titles())
			// The gap hides no key that is new after it.
			w.sshAudit(audit{keys: map[string][]string{"alice": {"A"}, "bob": {"B1", "B2", "B3"}, "root": {"R"}}})
			w.want(w.titles(), "New SSH key for bob")
		})
	}
	t.Run("never read before", func(t *testing.T) {
		w := newWorld(t, 1)
		w.sshAudit(audit{keys: map[string][]string{"alice": {"A"}}, unread: 2})
		w.sshAudit(audit{keys: full})
		w.want(w.titles(), "SSH key of bob seen for the first time", "SSH key of bob seen for the first time", "SSH key of root seen for the first time")
	})
	t.Run("findings", func(t *testing.T) {
		w := newWorld(t, 1)
		w.sshAudit(audit{})
		w.sshAudit(audit{keys: full, findings: map[string]string{"ssh_audit.x": "high"}})
		w.ack(w.byKind(storage.AlertFindingNew))
		w.sshAudit(audit{keys: map[string][]string{"alice": {"A"}}, unread: 2})
		if a := w.byKind(storage.AlertFindingNew); len(a) != 1 || a[0].State != storage.AlertAcknowledged {
			t.Fatalf("an incomplete audit ended the finding: %+v", a[0])
		}
	})
}

func (w *world) byKind(kind string) []*storage.Alert {
	return slices.DeleteFunc(w.alerts(), func(a *storage.Alert) bool { return a.Kind != kind })
}

// scan stores a security scan: checks by status, findings by check.
func (w *world) scan(checks map[string]string, findings map[string]map[string]string) {
	w.Helper()
	rows := []scanCheck{}
	for id, status := range checks {
		rows = append(rows, scanCheck{id, status})
	}
	raw, _ := json.Marshal(rows)
	id := fmt.Sprintf("scan-%d", w.now.UnixNano())
	var out []*storage.SecurityFinding
	for check, found := range findings {
		for fid, severity := range found {
			out = append(out, &storage.SecurityFinding{ID: id + fid, FindingID: fid, CheckID: check, Severity: severity, Title: fid, Evidence: "private evidence"})
		}
	}
	w.must(w.db.SecurityScans().Save(w.Context(), &storage.SecurityScan{
		ID: id, HostID: w.host.ID, ProjectID: w.host.ProjectID, StartedAtUnix: w.now.Unix(), ChecksJSON: string(raw),
	}, out))
	w.poll()
}

type found = map[string]map[string]string

func TestNewFinding(t *testing.T) {
	w := newWorld(t, 1)
	ok := map[string]string{"k": "ok", "s": "ok"}
	w.scan(ok, found{"k": {"k.old": "critical"}})
	w.want(w.titles()) // the baseline
	w.scan(ok, found{"k": {"k.old": "critical", "k.a": "high", "k.low": "medium"}, "s": {"s.a": "medium"}})
	w.want(w.titles(storage.AlertOpen), "k.a")
	// Acknowledged, it stays so, until it gets worse.
	w.ack(w.alerts(storage.AlertOpen))
	w.scan(ok, found{"k": {"k.old": "critical", "k.a": "high"}, "s": {"s.a": "medium"}})
	w.want(w.titles(storage.AlertAcknowledged), "k.a")
	w.scan(ok, found{"k": {"k.old": "critical", "k.a": "critical"}, "s": {"s.a": "high"}})
	w.want(w.titles(storage.AlertOpen), "k.a", "s.a")
	// A check that failed says nothing about its findings, and one that
	// had not run before is no news.
	w.scan(map[string]string{"k": "error", "s": "ok", "new": "ok"}, found{"s": {"s.a": "high"}, "new": {"new.a": "critical"}})
	w.want(w.titles(storage.AlertOpen), "k.a", "s.a")
	// Gone, or below what the rule wants.
	w.scan(map[string]string{"k": "ok", "s": "ok", "new": "ok"}, found{"s": {"s.a": "low"}, "new": {"new.a": "critical", "new.b": "high"}})
	w.want(w.titles(storage.AlertOpen), "new.b")
	for _, a := range w.alerts(storage.AlertResolved) {
		if want := map[string]string{"k.a": "The finding is gone.", "s.a": "The finding is only low now."}[a.Title]; a.ResolvedReason != want {
			t.Errorf("%s resolved: %q, want %q", a.Title, a.ResolvedReason, want)
		}
	}
	for _, a := range w.alerts() {
		if strings.Contains(a.Detail, "private") {
			t.Errorf("alert quotes evidence: %+v", a)
		}
	}
}

// Once the SSH audit judges the SSH configuration, the scan's findings on
// it end, also when that check failed.
func TestSSHAuditTakesOver(t *testing.T) {
	for _, status := range []string{"ok", "error"} {
		w := newWorld(t, 1)
		checks := map[string]string{storage.SSHConfigCheckID: "ok", "k": "ok"}
		ssh := map[string]string{"ssh.root": "high"}
		w.scan(checks, nil)
		w.scan(checks, found{storage.SSHConfigCheckID: ssh, "k": {"k.a": "high"}})
		w.want(w.titles(storage.AlertOpen), "k.a", "ssh.root")
		w.sshAudit(audit{findings: map[string]string{"ssh_audit.root": "high"}})
		checks[storage.SSHConfigCheckID] = status
		w.scan(checks, found{storage.SSHConfigCheckID: ssh, "k": {"k.a": "high"}})
		w.want(w.titles(storage.AlertOpen), "k.a")
	}
}

// Findings that new SSH rules bring open no alerts; keys still do.
func TestNewSSHRules(t *testing.T) {
	w := newWorld(t, 1)
	keys := map[string][]string{"root": {"A"}}
	w.sshAudit(audit{keys: keys, findings: map[string]string{"ssh_audit.a": "medium"}})
	keys = map[string][]string{"root": {"A", "B"}}
	w.sshAudit(audit{keys: keys, version: 2, findings: map[string]string{"ssh_audit.a": "high", "ssh_audit.b": "critical"}})
	w.want(w.titles(), "New SSH key for root")
	w.sshAudit(audit{keys: keys, version: 2, findings: map[string]string{"ssh_audit.a": "high", "ssh_audit.b": "critical", "ssh_audit.c": "high"}})
	w.want(w.titles(), "New SSH key for root", "ssh_audit.c")
}

// collect stores a collection of a kind with findings, by check.
func (w *world) collect(kind string, head kindHead, findings map[string]string) {
	w.Helper()
	// The heads as the collections write them.
	var cover hostaudit.Coverage
	for _, reason := range head.IncompleteReasons {
		cover.Missing(reason)
	}
	var audit any = containers.Audit{Coverage: cover, RulesVersion: head.RulesVersion, Runtimes: head.Runtimes}
	switch kind {
	case storage.InventoryKindAutostart:
		audit = autostart.Audit{Coverage: cover, RulesVersion: head.RulesVersion, OwnersMissing: head.OwnersMissing}
	case storage.InventoryKindCredentialFiles, storage.InventoryKindHardware, storage.InventoryKindGitRepositories, storage.InventoryKindNetworkSecurity:
		audit = hostaudit.Audit{Coverage: cover, RulesVersion: head.RulesVersion, OwnersMissing: head.OwnersMissing}
	}
	payload, err := json.Marshal(audit)
	w.must(err)
	var rows []*storage.AuditFinding
	for check, severity := range findings {
		rows = append(rows, &storage.AuditFinding{SecurityFinding: storage.SecurityFinding{CheckID: check, Severity: severity, Title: check, Evidence: "private evidence"}})
	}
	snap := &storage.HostSnapshot{
		HostID: w.host.ID, ProjectID: w.host.ProjectID, CollectedAtUnix: w.now.Unix(), Payload: payload, ContentHash: fmt.Sprint(head, findings),
	}
	switch kind {
	case storage.InventoryKindAutostart:
		w.must(w.db.Autostart().Save(w.Context(), snap, nil, rows))
	case storage.InventoryKindCredentialFiles, storage.InventoryKindHardware, storage.InventoryKindGitRepositories, storage.InventoryKindNetworkSecurity:
		w.must(w.db.HostAudits(kind).Save(w.Context(), snap, nil, rows))
	default:
		w.must(w.db.Containers().Save(w.Context(), snap, nil, nil, rows))
	}
	w.recorded(kind)
	w.poll()
}

func TestKindFindings(t *testing.T) {
	v1 := kindHead{RulesVersion: 1}
	partial := kindHead{RulesVersion: 1, IncompleteReasons: []string{"entries left out"}}
	for _, kind := range []string{storage.InventoryKindAutostart, storage.InventoryKindContainers, storage.InventoryKindCredentialFiles, storage.InventoryKindGitRepositories} {
		t.Run(kind, func(t *testing.T) {
			w := newWorld(t, 1)
			w.collect(kind, v1, map[string]string{"old": "critical"})
			w.want(w.titles()) // the baseline
			w.collect(kind, v1, map[string]string{"old": "critical", "a": "high", "low": "medium"})
			w.want(w.titles(storage.AlertOpen), "a")
			if a := w.alerts()[0]; a.Detail != "Found by the collection of "+strings.ReplaceAll(kind, "_", " ")+"." {
				t.Fatalf("detail = %q", a.Detail)
			}
			w.ack(w.alerts())
			// The same again, incomplete, and complete once more: neither
			// gone nor new.
			w.collect(kind, v1, map[string]string{"old": "critical", "a": "high", "low": "medium"})
			w.collect(kind, partial, nil)
			w.collect(kind, partial, map[string]string{"a": "low"})
			w.collect(kind, v1, map[string]string{"old": "critical", "a": "high"})
			w.want(w.titles(storage.AlertAcknowledged), "a")
			w.want(w.titles(storage.AlertOpen, storage.AlertResolved))
			w.collect(kind, v1, map[string]string{"old": "critical"})
			w.want(w.titles(storage.AlertResolved), "a")
			// Other rules: nothing they bring is news, what comes later is.
			v2 := kindHead{RulesVersion: 2}
			w.collect(kind, v2, map[string]string{"old": "critical", "b": "critical"})
			w.want(w.titles(storage.AlertOpen))
			w.collect(kind, v2, map[string]string{"old": "critical", "b": "critical", "c": "high"})
			w.want(w.titles(storage.AlertOpen), "c")
		})
	}
}

// Findings about health are for rules of their own, which are off at first.
func TestHealthFindings(t *testing.T) {
	w := newWorld(t, 1)
	head := kindHead{RulesVersion: 1}
	w.collect(storage.InventoryKindHardware, head, nil)
	w.collect(storage.InventoryKindHardware, head, map[string]string{"a": "critical"})
	w.want(w.titles())
	w.change(w.rule(storage.AlertHostHealth), func(r *storage.AlertRule) { r.Enabled = true })
	w.collect(storage.InventoryKindHardware, head, map[string]string{"a": "critical", "b": "high", "c": "medium"})
	w.want(w.titles(storage.AlertOpen), "b")
	if a := w.alerts()[0]; a.Kind != storage.AlertHostHealth || a.Severity != "high" || a.Detail != "Found by the collection of hardware." {
		t.Fatalf("alert = %+v", a)
	}
	for kind, want := range map[string]int{storage.AlertHostHealth: 2, storage.AlertFindingNew: 0} {
		p := Params{MinSeverity: "high"}
		got, err := PreviewRule(w.Context(), w.db, storage.AlertRule{ProjectID: w.host.ProjectID, Kind: kind, Params: p.JSON()}, w.now, time.Minute)
		if err != nil || got.Found != want || len(got.Examples) != want {
			t.Errorf("preview of %s: %+v, %v; want %d", kind, got, err, want)
		}
	}
	w.collect(storage.InventoryKindHardware, head, nil)
	w.want(w.titles(storage.AlertResolved), "b")
}

// What an incomplete first collection left out may be older, and what an
// agent reports only after an upgrade is no news.
func TestKindFindingsFirstSeen(t *testing.T) {
	w := newWorld(t, 1)
	w.collect(storage.InventoryKindContainers, kindHead{RulesVersion: 1, IncompleteReasons: []string{"entries left out"}}, nil)
	w.collect(storage.InventoryKindContainers, kindHead{RulesVersion: 1}, map[string]string{"a": "high"})
	if a := w.alerts(); len(a) != 1 || !strings.Contains(a[0].Detail, "may be older") {
		t.Fatalf("alerts = %+v", a)
	}
	w.collect(storage.InventoryKindAutostart, kindHead{RulesVersion: 1, OwnersMissing: true}, nil)
	w.collect(storage.InventoryKindAutostart, kindHead{RulesVersion: 1}, map[string]string{"owner": "high"})
	w.want(w.titles(), "a")
}

// A runtime that never answers does not keep the findings of the others,
// one that stops answering does.
func TestSilentRuntime(t *testing.T) {
	w := newWorld(t, 1)
	runtimes := func(docker, podman string, more ...string) kindHead {
		h := kindHead{RulesVersion: 1, IncompleteReasons: more, Runtimes: []containers.Runtime{
			{Runtime: "docker", Status: docker}, {Runtime: "podman", Status: podman}, {Runtime: "cri", Status: "stopped"},
		}}
		for _, r := range h.Runtimes {
			if r.Unanswered() {
				h.IncompleteReasons = append(h.IncompleteReasons, r.Runtime+" does not answer")
			}
		}
		return h
	}
	a := map[string]string{"a": "high"}
	collect := func(h kindHead, findings map[string]string, states ...string) {
		t.Helper()
		w.collect(storage.InventoryKindContainers, h, findings)
		got := []string{}
		for _, al := range w.alerts() {
			got = append(got, al.State)
		}
		w.want(got, states...)
	}
	collect(runtimes("ok", "ok"), nil)
	collect(runtimes("ok", "ok"), a, storage.AlertOpen)
	if d := w.alerts()[0].Detail; strings.Contains(d, "may be older") {
		t.Fatalf("detail = %q: cri is as silent as before", d)
	}
	// Docker may have it still, also the second time; then it has not.
	collect(runtimes("denied", "ok"), nil, storage.AlertOpen)
	collect(runtimes("denied", "ok", "left out"), nil, storage.AlertOpen)
	collect(runtimes("denied", "ok"), map[string]string{"a": "low"}, storage.AlertOpen)
	collect(runtimes("ok", "denied"), nil, storage.AlertOpen)
	collect(runtimes("ok", "ok"), nil, storage.AlertResolved)
	// Seen while Docker is silent, so it is not Docker's.
	w.now = w.now.Add(2 * time.Hour)
	collect(runtimes("denied", "ok"), a, storage.AlertResolved, storage.AlertOpen)
	collect(runtimes("denied", "ok", "left out"), nil, storage.AlertResolved, storage.AlertOpen)
	collect(runtimes("denied", "ok"), nil, storage.AlertResolved, storage.AlertResolved)
	// Docker is back with one that may be older.
	collect(runtimes("ok", "ok"), map[string]string{"b": "high"}, storage.AlertResolved, storage.AlertResolved, storage.AlertOpen)
	if d := w.alerts(storage.AlertOpen)[0].Detail; !strings.Contains(d, "may be older") {
		t.Fatalf("detail = %q", d)
	}
}

// The kinds do not touch each other's findings.
func TestKindsApart(t *testing.T) {
	w := newWorld(t, 1)
	w.collect(storage.InventoryKindAutostart, kindHead{}, nil)
	w.collect(storage.InventoryKindContainers, kindHead{}, nil)
	w.sshAudit(audit{})
	w.collect(storage.InventoryKindAutostart, kindHead{}, map[string]string{"autostart.a": "high"})
	w.collect(storage.InventoryKindContainers, kindHead{}, map[string]string{"containers.a": "high"})
	w.sshAudit(audit{findings: map[string]string{"ssh_audit.a": "high"}})
	w.collect(storage.InventoryKindContainers, kindHead{}, nil)
	w.want(w.titles(storage.AlertOpen), "autostart.a", "ssh_audit.a")
	w.want(w.titles(storage.AlertResolved), "containers.a")
}

// The kinds of host_audits share a table.
func TestAuditKindsApart(t *testing.T) {
	w := newWorld(t, 1)
	kinds := []string{storage.InventoryKindNetworkSecurity, storage.InventoryKindGitRepositories, storage.InventoryKindCredentialFiles}
	for _, kind := range kinds {
		w.collect(kind, kindHead{}, map[string]string{kind + ".old": "high"})
	}
	want := []string{}
	for _, kind := range kinds {
		w.collect(kind, kindHead{}, map[string]string{kind + ".old": "high", kind + ".new": "high"})
		want = append(want, kind+".new")
	}
	w.want(w.titles(storage.AlertOpen), want...)
}

type attempt struct {
	ago   time.Duration
	ip    string
	ok    bool
	times int64
}

// logins stores login attempts, as collected now.
func (w *world) logins(attempts ...attempt) {
	w.Helper()
	var events []*storage.AuthEvent
	for i, a := range attempts {
		e := &storage.AuthEvent{
			EventKey: fmt.Sprintf("%d-%d", w.now.UnixNano(), i), Source: storage.AuthSourceJournal, Kind: storage.AuthKindLoginFailed,
			TsUs: w.now.Add(-a.ago).UnixMicro() + int64(i), User: "hunter2", RemoteIP: a.ip, Success: &a.ok, Count: a.times,
		}
		if a.ok {
			e.Kind, e.User = storage.AuthKindLogin, "root"
		}
		events = append(events, e)
	}
	if _, err := w.db.AuthEvents().Insert(w.Context(), w.host.ID, w.host.ProjectID, events, w.now.Unix()); err != nil {
		w.Fatal(err)
	}
	w.recorded(storage.InventoryKindAuthEvents)
	w.poll()
}

func TestLoginAfterFailures(t *testing.T) {
	w := newWorld(t, 1)
	const ip, other = "203.0.113.7", "198.51.100.9"
	w.logins(attempt{ago: 2 * time.Minute, ip: ip, times: 20}, attempt{ago: time.Minute, ip: ip, ok: true})
	w.want(w.titles()) // the baseline
	w.now = w.now.Add(3 * time.Hour)
	w.logins(attempt{ago: 5 * time.Minute, ip: ip, times: 9}, attempt{ago: 4 * time.Minute, ip: ip, ok: true},
		attempt{ago: 3 * time.Minute, ip: other, times: 30})
	w.want(w.titles()) // too few from that address

	// The failures of another log come later, and count.
	w.logins(attempt{ago: 6 * time.Minute, ip: ip, times: 1})
	w.want(w.titles(storage.AlertOpen), "root logged in from 203.0.113.7 after 10 failed logins")
	// Read again with the overlap, it is not reported twice.
	w.recorded(storage.InventoryKindAuthEvents)
	w.poll()
	if a := w.alerts(); len(a) != 1 || a[0].Count != 1 {
		t.Fatalf("reported again: %+v", a[0])
	}
	// The window is an hour.
	w.now = w.now.Add(3 * time.Hour)
	w.logins(attempt{ago: 90 * time.Minute, ip: other, times: 50}, attempt{ago: 5 * time.Minute, ip: other, ok: true})
	if n := len(w.alerts()); n != 1 {
		t.Fatalf("%d alerts, want 1", n)
	}
	for _, a := range w.alerts() {
		if strings.Contains(a.Title+a.Detail, "hunter2") {
			t.Errorf("alert quotes a name typed in a failed login: %+v", a)
		}
	}
}

func TestFailedLogins(t *testing.T) {
	w := newWorld(t, 1)
	w.logins()
	w.now = w.now.Add(time.Hour)
	w.logins(attempt{ago: time.Minute, ip: "198.51.100.1", times: 500})
	w.want(w.titles()) // the rule is off

	w.enable(storage.AlertLoginFailures, true)
	w.logins()
	w.want(w.titles()) // and does not report what was before
	w.now = w.now.Add(time.Hour)
	var burst []attempt
	for i := range 7 {
		burst = append(burst, attempt{ago: time.Minute, ip: fmt.Sprintf("198.51.100.%d", i+1), times: int64(10 + i)})
	}
	w.logins(burst...)
	open := w.alerts(storage.AlertOpen)
	if len(open) != 1 || open[0].Title != "91 failed logins within 10 minutes" ||
		!strings.Contains(open[0].Detail, "Busiest addresses: 198.51.100.7 (16), 198.51.100.6 (15), 198.51.100.5 (14), 198.51.100.4 (13), 198.51.100.3 (12) and 2 more.") {
		t.Fatalf("burst: %+v", open)
	}
	// Turning the rule off resolves its alert.
	w.enable(storage.AlertLoginFailures, false)
	if a := w.alerts(storage.AlertResolved); len(a) != 1 || a[0].ResolvedReason != "The rule was turned off." {
		t.Fatalf("rule turned off: %+v", a)
	}
}

func (w *world) seen(h *storage.Host, at time.Time) {
	w.Helper()
	_, err := w.db.ExecContext(w.Context(), `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, at.UTC(), h.ID)
	w.must(err)
}

func (w *world) timer(after time.Duration) {
	w.Helper()
	w.now = w.now.Add(after)
	w.must(w.e.Timer(w.Context()))
}

func TestHostOffline(t *testing.T) {
	w := newWorld(t, 3)
	hosts := w.fleet.Hosts[0]
	w.seen(hosts[1], w.now.Add(-time.Hour)) // offline before the rule was on
	w.enable(storage.AlertHostOffline, true)
	w.timer(14 * time.Minute)
	w.want(w.titles())
	w.seen(hosts[2], w.now)
	w.timer(2 * time.Minute)
	w.timer(time.Minute)
	if a := w.alerts(); len(a) != 1 || a[0].HostID != hosts[0].ID || a[0].State != storage.AlertOpen || a[0].Count != 1 {
		t.Fatalf("offline: %d alerts", len(a))
	}
	// It flaps: one alert.
	w.seen(hosts[0], w.now)
	w.seen(hosts[2], w.now.Add(time.Hour))
	w.timer(time.Minute)
	if a := w.alerts(storage.AlertResolved); len(a) != 1 || a[0].ResolvedReason != "The host is back online." {
		t.Fatalf("back online: %+v", a)
	}
	w.timer(20 * time.Minute)
	if a := w.alerts(); len(a) != 1 || a[0].State != storage.AlertOpen || a[0].Count != 2 {
		t.Fatalf("offline again: %+v", a[0])
	}
	w.must(w.db.Hosts().Archive(w.Context(), hosts[0].ID, "u-scale", "", w.now))
	w.timer(time.Minute)
	if a := w.alerts(storage.AlertResolved); len(a) != 1 || a[0].ResolvedReason != "The host was archived." {
		t.Fatalf("archived: %+v", a)
	}
	// A new leader gives the agents time to reconnect.
	next := w.engine()
	next.offlineFrom = w.now.Add(settle)
	w.now = w.now.Add(settle - time.Second)
	w.seen(hosts[2], w.now.Add(-16*time.Minute))
	w.must(next.Timer(t.Context()))
	w.want(w.titles(storage.AlertOpen))
	w.now = w.now.Add(time.Second)
	w.must(next.Timer(t.Context()))
	w.want(w.titles(storage.AlertOpen), "Host is offline")
}

// Each round that changes alerts is announced once per project, and none
// that does not.
func TestOnChange(t *testing.T) {
	w := newWorld(t, 3)
	var told []string
	w.e.OnChange = func(id string) { told = append(told, id) }
	round := func(what string, after time.Duration, want int) {
		t.Helper()
		told = nil
		w.now = w.now.Add(after)
		w.e.report(t.Context(), "timer", w.e.Timer(t.Context()))
		if len(told) != want || want > 0 && told[0] != w.host.ProjectID {
			t.Fatalf("%s: told of %v, want %d", what, told, want)
		}
	}
	w.enable(storage.AlertHostOffline, true)
	round("nothing yet", time.Minute, 0)
	round("three hosts offline", 20*time.Minute, 1)
	round("still offline", time.Minute, 0)
	w.seen(w.host, w.now)
	round("one is back", time.Minute, 1)
	w.must(w.db.Hosts().Archive(t.Context(), w.fleet.Hosts[0][1].ID, "u-scale", "", w.now))
	round("one was archived", time.Minute, 1)
	round("nothing more", time.Minute, 0)
}

// A rule covers the hosts of its scope.
func TestScope(t *testing.T) {
	w := newWorld(t, 2)
	_, err := w.db.ExecContext(t.Context(), `UPDATE alert_rules SET scope = ?`, `{"tag":"env=prod","not_tag":"alerts=off"}`)
	w.must(err)
	w.enable(storage.AlertHostOffline, true)
	tag := func(key, value string) {
		w.must(w.db.HostAnnotations().SetTag(t.Context(), w.host.ID, w.host.ProjectID, key, value, "u-scale", 1))
	}
	fps := []string{"A"}
	next := func() {
		fps = append(fps, fmt.Sprint("K", len(fps)))
		w.sshAudit(audit{keys: map[string][]string{"root": fps}})
	}
	next()
	next()
	w.want(w.titles())
	tag("env", "prod")
	next()
	w.want(w.titles(), "New SSH key for root")
	w.timer(time.Hour)
	w.want(w.titles(), "New SSH key for root", "Host is offline")
	tag("alerts", "off")
	next()
	w.want(w.titles(), "New SSH key for root", "Host is offline")
}

// Turning a rule on reports nothing that was there by then.
func TestRuleTurnedOnLater(t *testing.T) {
	w := newWorld(t, 1)
	w.enable(storage.AlertSSHKeyAdded, false)
	w.sshAudit(audit{keys: map[string][]string{"root": {"A"}}})
	w.sshAudit(audit{keys: map[string][]string{"root": {"A", "B"}}})
	w.enable(storage.AlertSSHKeyAdded, true)
	w.sshAudit(audit{keys: map[string][]string{"root": {"A", "B"}}, version: 2})
	w.want(w.titles())
}

// prepare leaves one evaluation to do, which opens one alert.
func (w *world) prepare() storage.AlertSource {
	w.Helper()
	w.sshAudit(audit{keys: map[string][]string{"root": {"A"}}})
	real := w.e
	w.e = w.engine()
	defer func() { w.e = real }()
	_, err := w.db.ExecContext(w.Context(), `UPDATE host_ssh_audits SET content_hash = 'next'`)
	w.must(err)
	_, err = w.db.ExecContext(w.Context(), `INSERT INTO host_ssh_keys (host_id, seq, project_id, kind, username, path, key_type, fingerprint)
		VALUES (?, 99, ?, 'authorized', 'root', '/k', 'ssh-rsa', 'B')`, w.host.ID, w.host.ProjectID)
	w.must(err)
	w.recorded(storage.InventoryKindSSHAudit)
	src, err := w.db.Alerts().PendingSources(w.Context(), nil, 10)
	if err != nil || len(src) != 1 {
		w.Fatalf("pending: %v, %v", src, err)
	}
	return src[0]
}

// A server that stops before its commit leaves nothing behind, and the
// next one does the work.
func TestStopBeforeCommit(t *testing.T) {
	w := newWorld(t, 1)
	src := w.prepare()
	before, err := w.db.Alerts().Baseline(t.Context(), src)
	w.must(err)
	// The transaction fails at its last statement.
	rename := func(from, to string) {
		_, err := w.db.ExecContext(t.Context(), `ALTER TABLE `+from+` RENAME TO `+to)
		w.must(err)
	}
	rename("alerts", "alerts_away")
	err = w.e.evaluate(t.Context(), src, w.projectRules())
	rename("alerts_away", "alerts")
	if err == nil {
		t.Fatal("the evaluation did not fail")
	}
	if after, err := w.db.Alerts().Baseline(t.Context(), src); err != nil || after != before {
		t.Fatalf("the failed evaluation left a trace: %q, %v", after, err)
	}
	next := w.engine()
	w.must(next.Poll(t.Context()))
	w.must(next.Poll(t.Context()))
	if a := w.alerts(); len(a) != 1 || a[0].Count != 1 {
		t.Fatalf("%d alerts, want 1 seen once", len(a))
	}
}

func (w *world) projectRules() []rule {
	w.Helper()
	rules, err := w.e.rules(w.Context())
	w.must(err)
	return rules[w.host.ProjectID]
}

// A server that was the leader and still works on what it read is told.
func TestOverlappingLeaders(t *testing.T) {
	w := newWorld(t, 1)
	src := w.prepare()
	w.must(w.engine().Poll(t.Context()))
	if err := w.e.db.Alerts().CommitSource(t.Context(), src, nil, storage.AlertChanges{}, w.now); !errors.Is(err, storage.ErrAlertSourceMoved) {
		t.Fatalf("late commit = %v, want ErrAlertSourceMoved", err)
	}
	if err := w.e.evaluate(t.Context(), src, w.projectRules()); !errors.Is(err, storage.ErrAlertSourceMoved) {
		t.Fatalf("late evaluation = %v, want ErrAlertSourceMoved", err)
	}
	if a := w.alerts(); len(a) != 1 || a[0].Count != 1 {
		t.Fatalf("%d alerts, want 1 seen once", len(a))
	}
}

// Several leaders at once, on every host: each alert once.
func TestLeadersAtOnce(t *testing.T) {
	const hosts = 20
	w := newWorld(t, hosts)
	w.enable(storage.AlertHostOffline, true)
	for round := range 3 {
		for _, h := range w.fleet.Hosts[0] {
			w.host = h
			w.scanOnly(round)
		}
		var wg sync.WaitGroup
		for range 4 {
			e := w.engine()
			wg.Go(func() {
				if err := errors.Join(e.Poll(context.Background()), e.Timer(context.Background())); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		w.now = w.now.Add(time.Hour)
	}
	kinds := map[string]int{}
	for _, a := range w.alerts() {
		kinds[a.Kind]++
		if a.Count != 1 {
			t.Errorf("%s on %s counted %d times", a.Title, a.Hostname, a.Count)
		}
	}
	if kinds[storage.AlertFindingNew] != 2*hosts || kinds[storage.AlertHostOffline] != hosts {
		t.Fatalf("alerts by kind = %v", kinds)
	}
}

// scanOnly stores a scan with n findings and does not evaluate it.
func (w *world) scanOnly(n int) {
	w.Helper()
	id := fmt.Sprintf("%s-%d", w.host.ID, n)
	var findings []*storage.SecurityFinding
	for i := range n {
		fid := fmt.Sprintf("f%d", i)
		findings = append(findings, &storage.SecurityFinding{ID: id + fid, FindingID: fid, CheckID: "k", Severity: "high", Title: fid})
	}
	w.must(w.db.SecurityScans().Save(w.Context(), &storage.SecurityScan{
		ID: id, HostID: w.host.ID, ProjectID: w.host.ProjectID, StartedAtUnix: w.now.Unix(), ChecksJSON: `[{"id":"k","status":"ok"}]`,
	}, findings))
}

// Writes during an evaluation make the host due again; those of a server
// that knows nothing of alerts do too, as the triggers count them.
func TestWrittenDuringEvaluation(t *testing.T) {
	w := newWorld(t, 1)
	src := w.prepare()
	_, err := w.db.ExecContext(t.Context(), `UPDATE host_inventory_status SET last_attempt_unix = last_attempt_unix + 1`)
	w.must(err)
	w.must(w.e.evaluate(t.Context(), src, w.projectRules()))
	left, err := w.db.Alerts().PendingSources(t.Context(), nil, 10)
	if err != nil || len(left) != 1 || left[0].Rev != src.Rev+1 || left[0].EvaluatedRev != src.Rev {
		t.Fatalf("pending after a write in between: %+v, %v", left, err)
	}
	w.must(w.e.Poll(t.Context()))
	if a := w.alerts(); len(a) != 1 || a[0].Count != 1 {
		t.Fatalf("%d alerts, want 1 seen once", len(a))
	}
}

// A collection that failed before any succeeded is no baseline, and a
// source that cannot be read does not keep the others from their turn.
func TestNoDataAndBadData(t *testing.T) {
	w := newWorld(t, 2)
	w.recorded(storage.InventoryKindSSHAudit)
	w.poll()
	w.sshAudit(audit{keys: map[string][]string{"root": {"A"}}})
	w.want(w.titles())

	good := w.fleet.Hosts[0][1]
	bad := w.host
	w.scan(map[string]string{"k": "ok"}, nil)
	_, err := w.db.ExecContext(t.Context(), `UPDATE host_security_scans SET checks_json = 'x'`)
	w.must(err)
	_, err = w.db.ExecContext(t.Context(), `UPDATE host_security_latest_scans SET started_at_unix = started_at_unix`)
	w.must(err)
	w.host = good
	w.scanOnly(0)
	w.must(w.e.Poll(t.Context()))
	left, err := w.db.Alerts().PendingSources(t.Context(), nil, 10)
	if err != nil || len(left) != 1 || left[0].HostID != bad.ID {
		t.Fatalf("pending: %+v, %v", left, err)
	}
}

func TestRetention(t *testing.T) {
	w := newWorld(t, 1)
	ok := map[string]string{"k": "ok"}
	w.scan(ok, nil)
	w.scan(ok, found{"k": {"gone": "high", "stays": "high"}})
	w.scan(ok, found{"k": {"stays": "high"}})
	if n, err := w.db.Alerts().DeleteFinishedOlderThan(t.Context(), w.now.Add(time.Hour)); err != nil || n != 1 {
		t.Fatalf("deleted %d, %v; want the resolved one", n, err)
	}
	w.want(w.titles(), "stays")
}

// Changing a rule leaves its alerts, and they still end; deleting it
// resolves them.
func TestChangedRule(t *testing.T) {
	w := newWorld(t, 1)
	w.scan(map[string]string{"k": "ok"}, nil)
	w.scan(map[string]string{"k": "ok"}, map[string]map[string]string{"k": {"a": "high", "b": "critical"}})
	w.want(w.titles(storage.AlertOpen), "a", "b")
	w.change(w.rule(storage.AlertFindingNew), func(r *storage.AlertRule) { r.Params = Params{MinSeverity: storage.SeverityCritical}.JSON() })
	w.want(w.titles(storage.AlertOpen), "a", "b")
	w.scan(map[string]string{"k": "ok"}, map[string]map[string]string{"k": {"b": "critical", "c": "high"}})
	w.want(w.titles(storage.AlertOpen), "b")

	own := NewRule(w.host.ProjectID, KindOf(storage.AlertHostOffline), Params{OfflineMin: 5}, storage.AlertScope{})
	own.Enabled = true
	w.must(w.db.Alerts().CreateRule(t.Context(), &own, nil, 20, "u-scale", w.now))
	w.seen(w.host, w.now)
	w.timer(6 * time.Minute)
	w.want(w.titles(storage.AlertOpen), "Host is offline", "b")
	w.must(w.db.Alerts().DeleteRule(t.Context(), own.ID, w.now))
	w.want(w.titles(storage.AlertOpen), "b")
	w.want(w.titles(storage.AlertResolved), "Host is offline", "a")
	// The engine read the rule before it was deleted.
	stale := storage.AlertChanges{Raise: []storage.AlertRaise{{Rule: &own, HostID: w.host.ID, Subject: w.host.ID, Severity: "low", Title: "late"}}}
	w.must(w.db.Alerts().Apply(t.Context(), stale, w.now))
	w.want(w.titles(storage.AlertOpen), "b")
}

func TestPreview(t *testing.T) {
	w := newWorld(t, 3)
	hosts := w.fleet.Hosts[0]
	preview := func(kind string, p Params, scope storage.AlertScope) *Preview {
		t.Helper()
		k := KindOf(kind)
		p, err := k.Check(p)
		w.must(err)
		out, err := PreviewRule(t.Context(), w.db, NewRule(w.host.ProjectID, k, p, scope), w.now, time.Minute)
		w.must(err)
		return out
	}
	const ip = "203.0.113.9"
	w.logins(attempt{ago: 8 * 24 * time.Hour, ip: ip, times: 40}, attempt{ago: 8*24*time.Hour - time.Minute, ip: ip, ok: true},
		attempt{ago: 49 * time.Hour, ip: ip, times: 12}, attempt{ago: 48*time.Hour + 30*time.Minute, ip: ip, ok: true})
	got := preview(storage.AlertLoginAfterFailures, Params{}, storage.AlertScope{})
	if got.Found != 1 || got.Hosts != 1 || got.HostsInScope != 3 || got.HostsChecked != 3 || got.Truncated || !strings.Contains(got.Examples[0].Title, "after 12 failed logins") {
		t.Fatalf("logins after failures: %+v", got)
	}
	if got := preview(storage.AlertLoginAfterFailures, Params{Failures: 13}, storage.AlertScope{}); got.Found != 0 || got.Examples == nil {
		t.Fatalf("a higher threshold: %+v", got)
	}
	if got := preview(storage.AlertLoginFailures, Params{Failures: 12}, storage.AlertScope{Tag: "no=such"}); got.Found+got.HostsInScope != 0 {
		t.Fatalf("no host in scope: %+v", got)
	}
	defer func(n int) { previewEvents = n }(previewEvents)
	previewEvents = 1
	if got := preview(storage.AlertLoginFailures, Params{Failures: 12}, storage.AlertScope{}); !got.Truncated || got.HostsChecked == 3 {
		t.Fatalf("too many events: %+v", got)
	}

	w.seen(hosts[0], w.now)
	w.seen(hosts[1], w.now.Add(-20*time.Minute))
	w.seen(hosts[2], w.now.Add(-24*time.Hour))
	if got := preview(storage.AlertHostOffline, Params{}, storage.AlertScope{}); got.Found != 2 || got.Hosts != 2 || len(got.Examples) != 2 {
		t.Fatalf("offline: %+v", got)
	}

	w.scan(map[string]string{"k": "ok"}, map[string]map[string]string{"k": {"a": "high", "b": "critical", "c": "low"}})
	got = preview(storage.AlertFindingNew, Params{}, storage.AlertScope{})
	if got.Found != 2 || got.Hosts != 1 || got.Examples[0].Title != "b" || got.Examples[0].Detail != "critical" {
		t.Fatalf("findings: %+v", got)
	}
	w.sshAudit(audit{keys: map[string][]string{"root": {"a", "b"}, "ada": {"a"}}})
	if got := preview(storage.AlertSSHKeyAdded, Params{}, storage.AlertScope{}); got.Found != 3 || got.Hosts != 1 || len(got.Examples) != 0 {
		t.Fatalf("keys: %+v", got)
	}
	w.want(w.titles(storage.AlertOpen))
}

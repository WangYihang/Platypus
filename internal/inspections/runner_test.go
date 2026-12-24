package inspections

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/networksecurity"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

type world struct {
	testing.TB
	db    *storage.DB
	now   time.Time
	hosts []*storage.Host
}

func newWorld(tb testing.TB, hosts int) *world {
	db := storagetest.OpenDB(tb)
	return &world{TB: tb, db: db, now: time.Now().UTC().Truncate(time.Second), hosts: storagetest.SeedFleet(tb, db, 1, hosts).Hosts[0]}
}

func (w *world) must(err error) {
	w.Helper()
	if err != nil {
		w.Fatal(err)
	}
}

// snapshot is a collection of one kind on a host, now.
type snapshot struct {
	kind       string
	findings   map[string]string // rule -> severity
	incomplete string
	listeners  []networksecurity.Listener
	updates    *packageaudit.Updates
	files      *packageaudit.FileCheck
}

func (w *world) collected(h *storage.Host, s snapshot) {
	w.Helper()
	ctx := w.Context()
	doc := map[string]any{}
	if s.incomplete != "" {
		doc["incomplete"], doc["incomplete_reasons"] = true, []string{s.incomplete, "another"}
	}
	payload, err := json.Marshal(doc)
	w.must(err)
	snap := &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: w.now.Unix(), Payload: payload}
	var findings []*storage.AuditFinding
	for id, severity := range s.findings {
		findings = append(findings, &storage.AuditFinding{SecurityFinding: storage.SecurityFinding{CheckID: id, Severity: severity, Title: "title of " + id, Evidence: "private evidence"}})
	}
	switch s.kind {
	case storage.InventoryKindSSHAudit:
		err = w.db.SSHAudits().Save(ctx, snap, nil, func(storage.SharedKeys) []*storage.AuditFinding { return findings })
	case storage.InventoryKindAutostart:
		err = w.db.Autostart().Save(ctx, snap, nil, findings)
	case storage.InventoryKindContainers:
		err = w.db.Containers().Save(ctx, snap, nil, nil, findings)
	default:
		var items []*storage.AuditItem
		for i := range s.listeners {
			items = append(items, &storage.AuditItem{Seq: int64(i), Type: networksecurity.TypeListener, Item: networksecurity.Item{Type: networksecurity.TypeListener, Listener: &s.listeners[i]}})
		}
		if s.updates != nil {
			items = append(items, &storage.AuditItem{Type: packageaudit.TypeUpdates, Item: packageaudit.Item{Type: packageaudit.TypeUpdates, Updates: s.updates}})
		}
		if s.files != nil {
			items = append(items, &storage.AuditItem{Type: packageaudit.TypeFileCheck, Item: packageaudit.Item{Type: packageaudit.TypeFileCheck, FileCheck: s.files}})
		}
		err = w.db.HostAudits(s.kind).Save(ctx, snap, items, findings)
	}
	w.must(err)
	w.attempted(h, s.kind, "")
}

func (w *world) attempted(h *storage.Host, kind, problem string) {
	w.Helper()
	w.must(w.db.InventoryStatuses().Record(w.Context(), h.ID, h.ProjectID, kind, storage.InventoryTriggerSchedule, w.now.Unix(), problem, nil))
}

func (w *world) inspection(checks ...storage.InspectionCheck) *storage.Inspection {
	w.Helper()
	checks, err := Normalize(checks)
	w.must(err)
	i := &storage.Inspection{ProjectID: w.hosts[0].ProjectID, Name: "nightly", Checks: checks}
	w.must(w.db.Inspections().Create(w.Context(), i, 20, "u-scale", w.now))
	return i
}

func (w *world) runner() *Runner {
	r := NewRunner(w.db, slog.New(slog.DiscardHandler))
	r.now = func() time.Time { return w.now }
	return r
}

// run runs i to its end.
func (w *world) run(i *storage.Inspection) *storage.InspectionRun {
	w.Helper()
	w.now = w.now.Add(time.Second)
	run, err := w.db.Inspections().StartRun(w.Context(), i, "u-scale", w.now)
	w.must(err)
	w.must(w.runner().Sweep(w.Context()))
	return w.reload(run)
}

func (w *world) reload(run *storage.InspectionRun) *storage.InspectionRun {
	w.Helper()
	run, err := w.db.Inspections().Run(w.Context(), run.ID)
	w.must(err)
	return run
}

// results are those of run by "host check".
func (w *world) results(run *storage.InspectionRun, f storage.InspectionFilter) map[string]*storage.InspectionResultRow {
	w.Helper()
	if f.Checks == nil {
		f.Checks = IDs()
	}
	// Small pages, to go through the cursor.
	f.Limit = 2
	out := map[string]*storage.InspectionResultRow{}
	for {
		rows, next, err := w.db.Inspections().Results(w.Context(), run, f)
		w.must(err)
		for _, r := range rows {
			key := strings.TrimLeft(strings.TrimPrefix(r.Hostname, "host-"), "0") + " " + r.Check
			if out[key] != nil {
				w.Errorf("%s is listed twice", key)
			}
			out[key] = r
		}
		if next == "" {
			return out
		}
		f.Cursor = next
	}
}

func (w *world) want(got map[string]*storage.InspectionResultRow, want map[string]string) {
	w.Helper()
	for key, r := range got {
		s := r.Result
		if r.Change != "" {
			s += " " + r.Change
		}
		if s != want[key] {
			w.Errorf("%s: %q (%s), want %q", key, s, r.Reason, want[key])
		}
	}
	if len(got) != len(want) {
		w.Errorf("%d results, want %d", len(got), len(want))
	}
}

func TestResults(t *testing.T) {
	w := newWorld(t, 9)
	check := storage.InspectionCheck{Check: Sudo}
	kind := storage.InventoryKindAutostart
	all, no := "autostart.sudo_all_without_password", "autostart.reverse_shell"
	// Host 1 (named so, as TrimLeft leaves nothing of 0) and so on.
	h := func(i int) *storage.Host { return w.hosts[i] }
	w.collected(h(1), snapshot{kind: kind, findings: map[string]string{no: "critical"}}) // of another check
	w.collected(h(2), snapshot{kind: kind, findings: map[string]string{all: "high", "autostart.sudo_everyone": "low"}})
	w.collected(h(3), snapshot{kind: kind, findings: map[string]string{all: "low"}})
	w.collected(h(4), snapshot{kind: kind, incomplete: "sudoers not readable"})
	w.collected(h(5), snapshot{kind: kind, incomplete: "sudoers not readable", findings: map[string]string{all: "medium"}})
	w.attempted(h(6), kind, "agent is offline")
	_, err := w.db.ExecContext(t.Context(), `UPDATE hosts SET os = 'windows' WHERE id = ?`, h(7).ID)
	w.must(err)
	w.collected(h(8), snapshot{kind: kind})
	w.must(w.db.InventoryPolicies().Put(t.Context(), &storage.InventoryPolicy{ProjectID: h(6).ProjectID, HostID: h(6).ID, Mode: storage.InventoryModeDisabled}))

	run := w.run(w.inspection(check))
	got := w.results(run, storage.InspectionFilter{})
	w.want(got, map[string]string{
		" sudo": "unknown", "1 sudo": "passed", "2 sudo": "failed", "3 sudo": "warning", "4 sudo": "unknown", "5 sudo": "failed",
		"6 sudo": "unknown", "7 sudo": "not_applicable", "8 sudo": "passed",
	})
	for key, want := range map[string]string{
		" sudo": "Never collected.", "4 sudo": "The last collection was incomplete: sudoers not readable", "5 sudo": "The last collection was incomplete: sudoers not readable",
		"6 sudo": "Never collected: agent is offline Automatic collection is switched off for this host.", "8 sudo": "",
	} {
		if got[key].Reason != want {
			t.Errorf("%s: reason %q, want %q", key, got[key].Reason, want)
		}
	}
	if r := got["2 sudo"]; r.Total != 2 || !reflect.DeepEqual(r.Findings[0], storage.InspectionFinding{ID: all, Severity: "high", Title: "title of " + all}) || r.Collected[kind] != h8time(w) {
		t.Errorf("host 2: %+v", r)
	}
	n := run.Counts[Sudo]
	if run.Hosts != 9 || run.HostsFailed != 2 || n != (storage.InspectionCounts{Failed: 2, Warning: 1, Unknown: 3, NotApplicable: 1}) || run.FinishedAt == 0 || run.Error != "" {
		t.Errorf("run: %+v", run)
	}

	// Two days later nothing is known any more, except for what failed.
	w.now = w.now.Add(49 * time.Hour)
	w.attempted(h(8), kind, "agent is offline")
	got = w.results(w.run(w.inspection(check)), storage.InspectionFilter{})
	w.want(got, map[string]string{
		" sudo": "unknown", "1 sudo": "unknown", "2 sudo": "failed", "3 sudo": "unknown", "4 sudo": "unknown", "5 sudo": "failed",
		"6 sudo": "unknown", "7 sudo": "not_applicable", "8 sudo": "unknown",
	})
	if want := "Collected 49 hours ago, the check allows 48. Last attempt: agent is offline"; got["8 sudo"].Reason != want {
		t.Errorf("host 8: %q", got["8 sudo"].Reason)
	}
	if codes := got["8 sudo"].ReasonText; len(codes) != 2 || codes[0].Code != "too_old" || codes[0].Values["hours"] != "49" || codes[1].Values["error"] != "agent is offline" {
		t.Errorf("host 8 by code: %+v", codes)
	}
	if r := got["3 sudo"]; r.Total != 1 {
		t.Errorf("host 3 lost its finding: %+v", r)
	}
}

func h8time(w *world) int64 { return w.now.Add(-time.Second).Unix() }

func TestFindingsAreCut(t *testing.T) {
	w := newWorld(t, 1)
	findings := map[string]string{}
	for _, rule := range strings.Fields(restRules[Persistence]) {
		findings["autostart."+rule] = "high"
	}
	w.collected(w.hosts[0], snapshot{kind: storage.InventoryKindAutostart, findings: findings})
	r := w.results(w.run(w.inspection(storage.InspectionCheck{Check: Persistence})), storage.InspectionFilter{})[" persistence"]
	if len(r.Findings) != maxFindings || r.Total != len(findings) {
		t.Errorf("%d of %d findings, want %d of %d", len(r.Findings), r.Total, maxFindings, len(findings))
	}
}

// What a host chooses the length of is kept in part.
func TestResultTextsAreCut(t *testing.T) {
	w := newWorld(t, 1)
	long := strings.Repeat("é", 50_000)
	w.collected(w.hosts[0], snapshot{kind: storage.InventoryKindNetworkSecurity, incomplete: long, listeners: []networksecurity.Listener{
		{Proto: "tcp", Address: "0.0.0.0" + long, Port: 4444, Scope: networksecurity.ScopeAll},
	}})
	r := w.results(w.run(w.inspection(storage.InspectionCheck{Check: AllowedPorts, Ports: []string{"22"}})), storage.InspectionFilter{})[" "+AllowedPorts]
	if r == nil || len(r.Findings) != 1 {
		t.Fatalf("result: %+v", r)
	}
	if len(r.Reason) > maxText+3 || len(r.Findings[0].Title) > maxText+3 || !strings.HasPrefix(r.Findings[0].Title, "tcp 0.0.0.0") {
		t.Errorf("reason of %d bytes, title of %d", len(r.Reason), len(r.Findings[0].Title))
	}
}

func TestAllowedPortsAndDisk(t *testing.T) {
	w := newWorld(t, 3)
	listener := func(proto, scope string, port uint16) networksecurity.Listener {
		return networksecurity.Listener{Proto: proto, Address: "0.0.0.0", Port: port, Scope: scope}
	}
	w.collected(w.hosts[0], snapshot{kind: storage.InventoryKindNetworkSecurity, listeners: []networksecurity.Listener{
		listener("tcp", networksecurity.ScopeAll, 22), listener("tcp6", networksecurity.ScopeAll, 22), listener("udp", networksecurity.ScopeAll, 53),
		listener("tcp", networksecurity.ScopeAll, 8010), listener("tcp", networksecurity.ScopeLoopback, 5432),
	}})
	w.collected(w.hosts[1], snapshot{kind: storage.InventoryKindNetworkSecurity, listeners: []networksecurity.Listener{
		listener("tcp", networksecurity.ScopeAll, 53), listener("tcp", networksecurity.ScopePrivate, 5432), listener("tcp6", networksecurity.ScopeAll, 5432),
	}})
	disks := func(h *storage.Host, disks map[string]float64) {
		w.must(w.db.HostUsage().Insert(t.Context(), storage.UsageMinutes, []storage.UsageRow{{HostID: h.ID, HostUsage: storage.HostUsage{At: w.now.Truncate(time.Minute), Disks: disks}}}))
	}
	disks(w.hosts[0], map[string]float64{"/": 89.9})
	disks(w.hosts[1], map[string]float64{"/": 90, "/data": 97.4, "/boot": 5})
	got := w.results(w.run(w.inspection(storage.InspectionCheck{Check: AllowedPorts, Ports: []string{"22", "53/udp", "8000-8100"}}, storage.InspectionCheck{Check: Disk})), storage.InspectionFilter{})
	w.want(got, map[string]string{
		" allowed_ports": "passed", "1 allowed_ports": "failed", "2 allowed_ports": "unknown", " disk": "passed", "1 disk": "failed", "2 disk": "unknown",
	})
	title := func(key string) string {
		var out []string
		for _, f := range got[key].Findings {
			out = append(out, f.Title)
		}
		return strings.Join(out, "; ")
	}
	if s := title("1 allowed_ports"); s != "tcp 0.0.0.0:53; tcp 0.0.0.0:5432" {
		t.Errorf("ports: %s", s)
	}
	if text := got["1 disk"].Findings[0].TitleText; len(text) != 1 || text[0].Code != "mount_full" || text[0].Values["mount"] != "/data" || text[0].Values["percent"] != "97" {
		t.Errorf("disk by code: %+v", text)
	}
	if s := title("1 disk"); s != "/data is 97% full; / is 90% full" {
		t.Errorf("disks: %s", s)
	}
}

// A check that passed has no row, which must not look like a check that the
// run did not have, now or before.
// A host passes only when it is known that no security update is pending.
func TestUpdates(t *testing.T) {
	w := newWorld(t, 7)
	refreshed := w.now.Unix()
	none, two := 0, 2
	const pending = "package_audit.security_updates_pending"
	for i, s := range []snapshot{
		{updates: &packageaudit.Updates{Total: &two, Security: packageaudit.Known, SecurityTotal: &none, RefreshedUnix: refreshed}},
		{updates: &packageaudit.Updates{Total: &two, Security: packageaudit.Known, SecurityTotal: &two, RefreshedUnix: refreshed}, findings: map[string]string{pending: "medium"}},
		{updates: &packageaudit.Updates{Total: &two, Security: packageaudit.NotKnown, SecurityReason: "pacman does not say", RefreshedUnix: refreshed}},
		{updates: &packageaudit.Updates{Total: &two, Security: packageaudit.PartlyKnown, SecurityTotal: &none, NotMarked: 2, RefreshedUnix: refreshed}},
		{updates: &packageaudit.Updates{Total: &none, Security: packageaudit.Known, SecurityTotal: &none}},
		{},
	} {
		s.kind = storage.InventoryKindPackageAudit
		w.collected(w.hosts[i], s)
	}
	got := w.results(w.run(w.inspection(storage.InspectionCheck{Check: Updates}, storage.InspectionCheck{Check: PackageSources})), storage.InspectionFilter{})
	w.want(got, map[string]string{
		" updates": "passed", "1 updates": "failed", "2 updates": "unknown", "3 updates": "unknown", "4 updates": "unknown", "5 updates": "unknown", "6 updates": "unknown",
		" package_sources": "passed", "1 package_sources": "passed", "2 package_sources": "passed", "3 package_sources": "passed", "4 package_sources": "passed",
		"5 package_sources": "passed", "6 package_sources": "unknown",
	})
	if r := got["2 updates"]; !strings.HasSuffix(r.Reason, "a security flaw: pacman does not say") {
		t.Errorf("reason: %q", r.Reason)
	}
}

// The age of the check of the files counts, not that of the collection, and a
// host passes only when every file was looked at.
func TestChangedFiles(t *testing.T) {
	w := newWorld(t, 7)
	check := func(daysAgo, changed, notRead int) *packageaudit.FileCheck {
		return &packageaudit.FileCheck{CheckedUnix: w.now.AddDate(0, 0, -daysAgo).Unix(), ChangedTotal: changed, NotRead: notRead}
	}
	found := map[string]string{"package_audit.files_changed": "medium"}
	none := 0
	updates := &packageaudit.Updates{Total: &none, Security: packageaudit.Known, SecurityTotal: &none, RefreshedUnix: w.now.Unix()}
	for i, s := range []snapshot{
		{files: check(20, 0, 0), incomplete: "the updates are not known"},
		{files: check(1, 3, 0), findings: found, updates: updates},
		{updates: updates},
		{files: check(31, 0, 0)},
		{files: check(1, 0, 2)},
		{files: check(40, 3, 2), findings: found},
	} {
		s.kind = storage.InventoryKindPackageAudit
		w.collected(w.hosts[i], s)
	}
	got := w.results(w.run(w.inspection(storage.InspectionCheck{Check: Updates}, storage.InspectionCheck{Check: ChangedFiles})), storage.InspectionFilter{})
	w.want(got, map[string]string{
		" updates": "unknown", "1 updates": "passed", "2 updates": "passed", "3 updates": "unknown", "4 updates": "unknown", "5 updates": "unknown", "6 updates": "unknown",
		" changed_files": "passed", "1 changed_files": "failed", "2 changed_files": "unknown", "3 changed_files": "unknown", "4 changed_files": "unknown",
		"5 changed_files": "failed", "6 changed_files": "unknown",
	})
	for key, want := range map[string]string{"2": "Nobody has asked", "3": "744 hours ago, the check allows 720", "4": "could not read: 2", "5": "960 hours ago", "6": "Never collected"} {
		if r := got[key+" changed_files"]; !strings.Contains(r.Reason, want) {
			t.Errorf("%s: %q, want %q", key, r.Reason, want)
		}
	}
}

func TestComparison(t *testing.T) {
	w := newWorld(t, 6)
	kind, bad := storage.InventoryKindAutostart, map[string]string{"autostart.sudo_everyone": "high"}
	for i, f := range []map[string]string{nil, bad, bad, nil, nil} {
		w.collected(w.hosts[i], snapshot{kind: kind, findings: f})
	}
	i := w.inspection(storage.InspectionCheck{Check: Sudo}, storage.InspectionCheck{Check: Containers})
	first := w.run(i)
	if first.PreviousID != "" || first.Counts[Sudo].NewlyFailed != 0 {
		t.Errorf("the first run is compared: %+v", first)
	}
	for key, r := range w.results(first, storage.InspectionFilter{}) {
		if r.Change != "" || r.Previous != "" {
			t.Errorf("%s in the first run: %+v", key, r)
		}
	}

	// Host 0 fails now, 1 is fixed, 2 still fails, 3 is no longer known,
	// 4 stays, 5 is gone; Containers makes way for Persistence.
	w.collected(w.hosts[0], snapshot{kind: kind, findings: bad})
	w.collected(w.hosts[1], snapshot{kind: kind})
	w.collected(w.hosts[3], snapshot{kind: kind, incomplete: "x"})
	_, err := w.db.ExecContext(t.Context(), `DELETE FROM hosts WHERE id = ?`, w.hosts[5].ID)
	w.must(err)
	i.Checks, err = Normalize([]storage.InspectionCheck{{Check: Sudo}, {Check: Persistence}})
	w.must(err)
	w.must(w.db.Inspections().Update(t.Context(), i, "u-scale", w.now))
	second := w.run(i)
	if second.PreviousID != first.ID {
		t.Fatalf("compared with %q", second.PreviousID)
	}
	all := w.results(second, storage.InspectionFilter{})
	w.want(all, map[string]string{
		" sudo": "failed newly_failed", "1 sudo": "passed fixed", "2 sudo": "failed still_failing", "3 sudo": "unknown no_longer_known", "4 sudo": "passed",
		" persistence": "passed first", "1 persistence": "passed first", "2 persistence": "passed first", "3 persistence": "unknown first", "4 persistence": "passed first",
	})
	if r := all["4 sudo"]; r.Previous != "passed" {
		t.Errorf("host 4 passed before too, not %q", r.Previous)
	}
	if n := second.Counts[Sudo]; n != (storage.InspectionCounts{Failed: 2, Unknown: 1, NewlyFailed: 1, StillFailing: 1, Fixed: 1}) {
		t.Errorf("counts: %+v", n)
	}
	// The first run still has what it had, though the inspection changed.
	if got := w.results(first, storage.InspectionFilter{Checks: []string{Containers}}); len(got) != 6 || got["5 containers"].Result != storage.InspectionUnknown {
		t.Errorf("the first run now has %d results on containers", len(got))
	}
	if got := w.results(second, storage.InspectionFilter{Checks: []string{Containers}}); len(got) != 0 {
		t.Errorf("the second run has results on a check it had not: %v", got)
	}
	names, n, err := w.db.Inspections().GoneHosts(t.Context(), second, 5)
	if err != nil || n != 1 || !slices.Equal(names, []string{"host-00005"}) {
		t.Errorf("gone hosts: %v, %d, %v", names, n, err)
	}

	for name, tc := range map[string]struct {
		f    storage.InspectionFilter
		want int
	}{
		"result":  {storage.InspectionFilter{Results: []string{"passed"}}, 6},
		"change":  {storage.InspectionFilter{Changes: []string{"fixed", "newly_failed"}}, 2},
		"host":    {storage.InspectionFilter{HostID: w.hosts[3].ID}, 2},
		"name":    {storage.InspectionFilter{Query: "HOST-00004"}, 2},
		"nothing": {storage.InspectionFilter{Query: "_"}, 0},
	} {
		if got := w.results(second, tc.f); len(got) != tc.want {
			t.Errorf("by %s: %d results, want %d", name, len(got), tc.want)
		}
	}

	// Without the run before, nothing is compared, also not all as new.
	_, err = w.db.ExecContext(t.Context(), `DELETE FROM inspection_runs WHERE id = ?`, first.ID)
	w.must(err)
	for key, r := range w.results(second, storage.InspectionFilter{}) {
		if r.Change != "" {
			t.Errorf("%s is still %s", key, r.Change)
		}
	}
}

func TestOneRunAtATimeAndLimit(t *testing.T) {
	w := newWorld(t, 1)
	i := w.inspection(storage.InspectionCheck{Check: Sudo})
	repo := w.db.Inspections()
	run, err := repo.StartRun(t.Context(), i, "", w.now)
	w.must(err)
	if _, err := repo.StartRun(t.Context(), i, "", w.now); !errors.Is(err, storage.ErrInspectionRunning) {
		t.Errorf("a second run: %v", err)
	}
	w.must(w.runner().Sweep(t.Context()))
	if again := w.run(i); again.PreviousID != run.ID {
		t.Errorf("after it: %+v", again)
	}
	other := &storage.Inspection{ProjectID: i.ProjectID, Name: "x", Checks: i.Checks}
	if err := repo.Create(t.Context(), other, 1, "", w.now); !errors.Is(err, storage.ErrTooManyInspections) {
		t.Errorf("one too many: %v", err)
	}
}

// A server that stops leaves the hosts it has done; the next one does the
// rest.
func TestContinue(t *testing.T) {
	w := newWorld(t, 2*batch+20)
	i := w.inspection(storage.InspectionCheck{Check: Sudo})
	repo := w.db.Inspections()
	run, err := repo.StartRun(t.Context(), i, "", w.now)
	w.must(err)

	judged := make([]storage.InspectionHost, 0, batch)
	hosts, err := repo.InspectedHosts(t.Context(), i.ProjectID, i.Scope, storage.InspectionNeeds{}, "", batch)
	w.must(err)
	for _, h := range hosts {
		judged = append(judged, storage.InspectionHost{HostID: h.ID, Hostname: h.Hostname})
	}
	w.must(repo.AddHosts(t.Context(), run.ID, judged))
	if err := repo.AddHosts(t.Context(), run.ID, judged[:1]); !errors.Is(err, storage.ErrInspectionTaken) {
		t.Errorf("the same host again: %v", err)
	}
	if got := w.reload(run); got.Hosts != batch || got.FinishedAt != 0 {
		t.Errorf("half way: %+v", got)
	}
	w.must(w.runner().Sweep(t.Context()))
	got := w.reload(run)
	if got.Hosts != len(w.hosts) || got.FinishedAt == 0 || got.Counts[Sudo].Unknown != batch+20 {
		t.Errorf("continued: %+v", got)
	}
	if err := repo.AddHosts(t.Context(), run.ID, judged); !errors.Is(err, storage.ErrInspectionTaken) {
		t.Errorf("a late server adds to a run that ended: %v", err)
	}
}

func TestScopeAndGone(t *testing.T) {
	w := newWorld(t, 3)
	for i, state := range []storage.HostApprovalStatus{storage.HostApprovalPending, storage.HostApprovalApproved} {
		_, err := w.db.ExecContext(t.Context(), `UPDATE hosts SET approval_status = ? WHERE id = ?`, state, w.hosts[i].ID)
		w.must(err)
	}
	i := w.inspection(storage.InspectionCheck{Check: Sudo})
	i.Scope = storage.AlertScope{Tag: "env=prod"}
	w.must(w.db.Inspections().Update(t.Context(), i, "", w.now))
	if run := w.run(i); run.Hosts != 0 || run.FinishedAt == 0 {
		t.Errorf("no host has the tag: %+v", run)
	}
	i.Scope = storage.AlertScope{NotTag: "env=prod"}
	run := w.run(i)
	if run.Hosts != 2 {
		t.Errorf("%d hosts, want the 2 approved ones", run.Hosts)
	}

	// Old runs go with their results, and those that go on stay.
	open, err := w.db.Inspections().StartRun(t.Context(), i, "", w.now)
	w.must(err)
	if n, err := w.db.Inspections().DeleteRunsOlderThan(t.Context(), w.now.Add(time.Hour)); err != nil || n != 2 {
		t.Errorf("deleted %d runs, %v", n, err)
	}
	w.reload(open)
	w.must(w.db.Inspections().Delete(t.Context(), i.ID))
	for _, table := range []string{"inspections", "inspection_runs", "inspection_hosts", "inspection_results"} {
		var n int
		w.must(w.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM `+table).Scan(&n))
		if n != 0 {
			t.Errorf("%s has %d rows left", table, n)
		}
	}
}

// A run that keeps failing ends, so that the inspection can run again, and
// is not what later runs are compared with.
func TestGiveUp(t *testing.T) {
	w := newWorld(t, 1)
	i := w.inspection(storage.InspectionCheck{Check: Sudo})
	good := w.run(i)
	w.collected(w.hosts[0], snapshot{kind: storage.InventoryKindAutostart})
	_, err := w.db.ExecContext(t.Context(), `UPDATE host_autostart SET payload = 'not json'`)
	w.must(err)
	run, err := w.db.Inspections().StartRun(t.Context(), i, "", w.now)
	w.must(err)
	if err := w.runner().Sweep(t.Context()); err == nil || w.reload(run).FinishedAt != 0 {
		t.Errorf("at first: %v", err)
	}
	w.now = w.now.Add(2 * time.Hour)
	_ = w.runner().Sweep(t.Context())
	if got := w.reload(run); got.FinishedAt == 0 || !strings.HasPrefix(got.Error, "Given up after an hour: ") {
		t.Errorf("after two hours: %+v", got)
	}
	_, err = w.db.ExecContext(t.Context(), `UPDATE host_autostart SET payload = '{}'`)
	w.must(err)
	if next := w.run(i); next.PreviousID != good.ID || next.Error != "" {
		t.Errorf("the next run: %+v", next)
	}
}

// What a run costs, on both databases (PLATYPUS_TEST_DB=postgres):
//
//	go test ./internal/inspections -run '^$' -bench . -benchtime 1x
//
// Every host has all the data, and fails two checks.
func BenchmarkRun(b *testing.B) {
	for _, n := range []int{1000, 5000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) { benchRun(b, n) })
	}
}

func benchRun(b *testing.B, n int) {
	w := newWorld(b, n)
	listeners := make([]networksecurity.Listener, 15)
	for i := range listeners {
		listeners[i] = networksecurity.Listener{Proto: "tcp", Address: "0.0.0.0", Port: uint16(20 + i), Scope: networksecurity.ScopeLoopback}
	}
	var usage []storage.UsageRow
	for _, h := range w.hosts {
		w.collected(h, snapshot{kind: storage.InventoryKindSSHAudit, findings: map[string]string{
			"ssh_audit.root_login": "high", "ssh_audit.weak_macs": "low", "ssh_audit.max_auth_tries": "low", "ssh_audit.shared_authorized_key_hosts": "low",
		}})
		w.collected(h, snapshot{kind: storage.InventoryKindAutostart, findings: map[string]string{"autostart.sudo_all_without_password": "high", "autostart.hidden_path": "low"}})
		w.collected(h, snapshot{kind: storage.InventoryKindContainers})
		w.collected(h, snapshot{kind: storage.InventoryKindCredentialFiles})
		w.collected(h, snapshot{kind: storage.InventoryKindNetworkSecurity, listeners: listeners})
		for m := range 60 {
			usage = append(usage, storage.UsageRow{HostID: h.ID, HostUsage: storage.HostUsage{At: w.now.Truncate(time.Minute).Add(time.Duration(-m) * time.Minute), Disks: map[string]float64{"/": 50, "/data": 20}}})
		}
		if len(usage) >= 6000 {
			w.must(w.db.HostUsage().Insert(b.Context(), storage.UsageMinutes, usage))
			usage = nil
		}
	}
	w.must(w.db.HostUsage().Insert(b.Context(), storage.UsageMinutes, usage))
	var checks []storage.InspectionCheck
	for _, c := range Checks {
		checks = append(checks, storage.InspectionCheck{Check: c.ID})
	}
	i := w.inspection(checks...)
	w.run(i)

	b.ResetTimer()
	var run *storage.InspectionRun
	for range b.N {
		run = w.run(i)
	}
	b.StopTimer()
	if run.Hosts != n || run.HostsFailed != n || run.Error != "" {
		b.Fatalf("run: %+v", run)
	}
	for name, f := range map[string]storage.InspectionFilter{
		"page_ms":        {},
		"page_failed_ms": {Results: []string{"failed"}},
		"page_none_ms":   {Changes: []string{"newly_failed"}},
	} {
		begin := time.Now()
		f.Checks = IDs()
		_, _, err := w.db.Inspections().Results(b.Context(), run, f)
		w.must(err)
		b.ReportMetric(float64(time.Since(begin).Microseconds())/1000, name)
	}
	begin := time.Now()
	w.must(w.db.Inspections().Delete(b.Context(), i.ID))
	b.ReportMetric(float64(time.Since(begin).Milliseconds())/2, "delete_run_ms")
}

func (w *world) runs(i *storage.Inspection) []*storage.InspectionRun {
	w.Helper()
	runs, _, err := w.db.Inspections().Runs(w.Context(), i.ID, storage.PageOpts{Limit: 50})
	w.must(err)
	return runs
}

func (w *world) again(i *storage.Inspection) *storage.Inspection {
	w.Helper()
	i, err := w.db.Inspections().Get(w.Context(), i.ID)
	w.must(err)
	return i
}

func TestSchedule(t *testing.T) {
	w := newWorld(t, 1)
	i := w.inspection(storage.InspectionCheck{Check: Sudo})
	repo, changed := w.db.Inspections(), 0
	r := w.runner()
	r.OnChange = func(string) { changed++ }
	set := func() {
		t.Helper()
		next, err := Next(i.Schedule, w.now)
		w.must(err)
		i.NextRunAt = next.UnixMilli()
		w.must(repo.Update(t.Context(), i, "u-scale", w.now))
	}
	w.must(r.Sweep(t.Context()))
	if len(w.runs(i)) != 0 {
		t.Fatal("ran without a schedule")
	}
	i.Schedule = storage.InspectionSchedule{Every: storage.EveryDay, At: w.now.UTC().Add(time.Hour).Format(timeOfDay), TimeZone: "UTC"}
	set()
	w.must(r.Sweep(t.Context()))
	if len(w.runs(i)) != 0 {
		t.Fatal("ran before its time")
	}

	// Down for more than three days: one run, and the next one is ahead.
	w.now = w.now.Add(80 * time.Hour)
	stale := w.again(i)
	w.must(r.Sweep(t.Context()))
	w.must(r.Sweep(t.Context()))
	runs := w.runs(i)
	if len(runs) != 1 || runs[0].FinishedAt == 0 || runs[0].StartedBy != "" || changed != 2 {
		t.Fatalf("after three days: %d runs, %d changes, %+v", len(runs), changed, runs)
	}
	moved := w.again(i)
	if wait := time.UnixMilli(moved.NextRunAt).Sub(w.now); wait <= 0 || wait > 24*time.Hour {
		t.Errorf("the next one is in %s", wait)
	}

	// Another server that saw it due as well, and a user who changes the
	// name of what they read before.
	if started, err := repo.StartDue(t.Context(), stale, w.now.Add(time.Hour), w.now); err != nil || started {
		t.Errorf("started twice: %v, %v", started, err)
	}
	stale.Name = "renamed"
	w.must(repo.Update(t.Context(), stale, "u-scale", w.now))
	if got := w.again(i); got.NextRunAt != moved.NextRunAt || got.Name != "renamed" {
		t.Errorf("renaming moved the next run: %+v", got)
	}

	// One that is not finished stands for the one that is due.
	i = w.again(i)
	w.now = time.UnixMilli(i.NextRunAt)
	_, err := repo.StartRun(t.Context(), i, "u-scale", w.now)
	w.must(err)
	w.must(r.Sweep(t.Context()))
	w.must(r.Sweep(t.Context()))
	if got := w.runs(i); len(got) != 2 || w.again(i).NextRunAt <= w.now.UnixMilli() {
		t.Errorf("while one ran: %d runs", len(got))
	}

	i.Schedule = storage.InspectionSchedule{}
	i.NextRunAt = 0
	w.must(repo.Update(t.Context(), i, "u-scale", w.now))
	w.now = w.now.Add(80 * time.Hour)
	w.must(r.Sweep(t.Context()))
	if got := w.runs(i); len(got) != 2 {
		t.Errorf("by hand only: %d runs", len(got))
	}
}

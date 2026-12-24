package alerts

import (
	"fmt"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostbackups"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostservices"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// broken stores a collection of the hardware that found problems, their
// severity by thing. An older release also has findings.
func (w *world) broken(rules int, missing string, problems map[string]string, perCheck ...*storage.AuditFinding) {
	w.Helper()
	audit := hostaudit.Audit{RulesVersion: rules}
	if missing != "" {
		audit.Missing(missing)
	}
	save := &storage.AuditSave{Snapshot: w.snapshot(audit, problems), Findings: perCheck}
	for item, severity := range problems {
		save.Problems = append(save.Problems, &storage.Problem{
			Item: "disk " + item, Name: item, Problem: "raid_degraded", Severity: severity, Title: "Degraded", Detail: "1 missing",
		})
	}
	w.save(storage.InventoryKindHardware, save)
}

func (w *world) save(kind string, save *storage.AuditSave) {
	w.Helper()
	w.must(w.db.HostAudits(kind).Rebuild(w.Context(), w.host.ID, nil,
		func(*storage.HostSnapshot, []*storage.AuditItem) (*storage.AuditSave, error) { return save, nil }))
	w.recorded(kind)
	w.poll()
}

// services stores a collection of services, by name what is wrong with each.
func (w *world) services(problems map[string]string) {
	w.Helper()
	var items []*storage.AuditItem
	for name, active := range problems {
		s := &hostservices.Service{State: hostservices.State{Name: name, Active: active}}
		if active == "looping" {
			s.LoopingSinceUnix = 1
		}
		items = append(items, &storage.AuditItem{Name: name, Item: s})
	}
	w.save(storage.InventoryKindServices, &storage.AuditSave{
		Snapshot: w.snapshot(hostaudit.Audit{RulesVersion: hostservices.RulesVersion}, problems), Problems: hostservices.Problems(items, nil),
	})
}

func TestFailedServices(t *testing.T) {
	w := newWorld(t, 1)
	// What has failed when the server is upgraded is no news.
	w.services(map[string]string{"old.service": "failed"})
	w.want(w.titles())
	w.services(map[string]string{"old.service": "failed", "db.service": "failed", "web.service": "looping"})
	w.want(w.titles(storage.AlertOpen), "Service failed: db.service", "Service keeps restarting: web.service")
	for _, a := range w.alerts() {
		if a.Kind != storage.AlertServiceFailed {
			t.Errorf("alert = %+v", a)
		}
	}
	p, err := PreviewRule(w.Context(), w.db, *w.rule(storage.AlertServiceFailed), w.now, 0)
	if err != nil || p.Found != 3 {
		t.Errorf("preview = %+v, %v", p, err)
	}
	w.services(map[string]string{"old.service": "active", "db.service": "active", "web.service": "looping"})
	w.want(w.titles(storage.AlertOpen), "Service keeps restarting: web.service")
	// The same service again is a new alert.
	w.services(map[string]string{"old.service": "failed"})
	w.want(w.titles(storage.AlertOpen), "Service failed: old.service")
}

func (w *world) md(item string) storage.ProblemRef {
	return storage.ProblemRef{ProjectID: w.host.ProjectID, HostID: w.host.ID, Kind: storage.InventoryKindHardware, Item: "disk " + item, Problem: "raid_degraded"}
}

type disks = map[string]string

func TestProblems(t *testing.T) {
	w := newWorld(t, 1)
	w.broken(1, "", disks{"md0": "high"})
	w.want(w.titles()) // the baseline
	// Each has its own alert; what is below the rule's severity has none.
	w.broken(1, "", disks{"md0": "high", "md1": "high", "md2": "critical", "md3": "low"})
	w.want(w.titles(storage.AlertOpen), "Degraded: md1", "Degraded: md2")
	if a := w.alerts()[0]; a.Kind != storage.AlertHostHealth || a.Detail != "1 missing. Found by the collection of hardware." {
		t.Errorf("alert = %+v", a)
	}
	// What was not read is not repaired.
	w.broken(1, "not all disks were read", disks{"md0": "high"})
	w.want(w.titles(storage.AlertResolved))
	w.broken(1, "", disks{"md0": "high", "md2": "critical"})
	w.want(w.titles(storage.AlertResolved), "Degraded: md1")
	// One that gets worse is news, also from the baseline.
	w.broken(1, "", disks{"md0": "critical"})
	w.want(w.titles(storage.AlertOpen), "Degraded: md0")

	p, err := PreviewRule(w.Context(), w.db, *w.rule(storage.AlertHostHealth), w.now, 0)
	if err != nil || p.Found != 1 || p.Hosts != 1 || len(p.Examples) != 1 || p.Examples[0].Title != "Degraded: md0" {
		t.Errorf("preview = %+v, %v", p, err)
	}
}

func TestManyProblemsAreOneAlert(t *testing.T) {
	w := newWorld(t, 1)
	w.broken(1, "", nil)
	all := disks{}
	for i := range 12 {
		all[fmt.Sprintf("md%02d", i)] = "high"
	}
	w.broken(1, "", all)
	w.want(w.titles(storage.AlertOpen), "12 new problems")
	if a := w.alerts()[0]; a.Detail != "md00, md01, md02 and 9 more." || a.Count != 12 {
		t.Errorf("alert = %+v", a)
	}
	w.broken(1, "", disks{"md05": "high"})
	w.want(w.titles(storage.AlertOpen), "12 new problems")
	w.broken(1, "", nil)
	w.want(w.titles(storage.AlertOpen))
}

func TestExpectedProblems(t *testing.T) {
	w := newWorld(t, 1)
	repo := w.db.Problems()
	w.broken(1, "", nil)
	w.broken(1, "", disks{"md0": "high", "md1": "high"})
	// Marking ends the alert without waiting for a collection.
	w.must(repo.Expect(w.Context(), w.md("md0"), "a spare is ordered", "ann", w.now))
	w.poll()
	w.want(w.titles(storage.AlertOpen), "Degraded: md1")
	if a := w.alerts(storage.AlertResolved)[0]; a.ResolvedReason != "It was marked as expected." {
		t.Errorf("alert = %+v", a)
	}
	w.broken(1, "", disks{"md0": "high", "md1": "high"})
	w.want(w.titles(storage.AlertOpen), "Degraded: md1")
	// It does not cover what is worse than it was.
	w.broken(1, "", disks{"md0": "critical", "md1": "high"})
	w.want(w.titles(storage.AlertOpen), "Degraded: md0", "Degraded: md1")
	// A mark for all hosts, and taking it back.
	everywhere := w.md("md1")
	everywhere.HostID = ""
	w.must(repo.Expect(w.Context(), everywhere, "", "ann", w.now))
	w.poll()
	w.want(w.titles(storage.AlertOpen), "Degraded: md0")
	w.must(repo.Unexpect(w.Context(), everywhere))
	w.poll()
	w.want(w.titles(storage.AlertOpen), "Degraded: md0", "Degraded: md1")
}

// A release before had one alert for each check, whatever it was about.
func TestProblemsAfterUpgrade(t *testing.T) {
	w := newWorld(t, 1)
	degraded := &storage.AuditFinding{SecurityFinding: storage.SecurityFinding{CheckID: "hardware.raid_degraded", Severity: "high", Title: "A RAID is missing a disk"}}
	w.broken(1, "", nil)
	r := w.rule(storage.AlertHostHealth)
	in := &input{host: w.host}
	w.must(w.db.Alerts().Apply(w.Context(), storage.AlertChanges{Raise: []storage.AlertRaise{
		in.raise(rule{r, Params{}}, "hardware.raid_degraded", "high", sentence.Finding(degraded.CheckID, degraded.Title), nil),
	}}, w.now))
	w.exec(`UPDATE alert_sources SET baseline = '{"hash":"x","rules_version":1,"findings":{"hardware.raid_degraded":"high"}}' WHERE source = 'hardware'`)
	// What that release collected says nothing about the parts.
	w.broken(1, "", nil, degraded)
	w.want(w.titles(storage.AlertOpen), "A RAID is missing a disk")
	// Then its alert ends, and what is there joins the baseline.
	w.broken(2, "", disks{"md0": "high"}, degraded)
	w.want(w.titles(storage.AlertOpen))
	w.broken(2, "", disks{"md0": "high", "md1": "high"}, degraded)
	w.want(w.titles(storage.AlertOpen), "Degraded: md1")
}

func TestBackupProblems(t *testing.T) {
	w := newWorld(t, 1)
	repo := w.db.Backups()
	check := &storage.BackupCheck{ProjectID: w.host.ProjectID, Name: "Database dump", Path: "/backup/*", MaxAgeSec: 3600, MinSize: 10}
	w.must(repo.Save(w.Context(), check))
	at := w.now.Unix()
	found := func(files ...hostbackups.NewestFile) {
		t.Helper()
		b := hostbackups.New(check, at).OfFiles(&hostbackups.NewestFiles{Status: hostbackups.NewestOK, Files: files}, nil)
		b.Judge(nil)
		items := []*storage.AuditItem{b.Item()}
		w.save(storage.InventoryKindBackups, &storage.AuditSave{
			Snapshot: w.snapshot(hostaudit.Audit{RulesVersion: hostbackups.RulesVersion}, b), Items: items, Problems: hostbackups.Problems(items, nil),
		})
	}
	// Somebody just asked for the check, so its first result counts.
	found()
	w.want(w.titles(storage.AlertOpen), "Backup missing: Database dump")
	if a := w.alerts()[0]; a.Kind != storage.AlertBackupProblem || a.Severity != storage.SeverityHigh {
		t.Errorf("alert = %+v", a)
	}
	found(hostbackups.NewestFile{Path: "/backup/a", Size: 99, MtimeUnix: at - 60})
	w.want(w.titles(storage.AlertOpen))
	found(hostbackups.NewestFile{Path: "/backup/a", Size: 1, MtimeUnix: at - 1800})
	w.want(w.titles(storage.AlertOpen), "Backup empty or too small: Database dump")
	p, err := PreviewRule(w.Context(), w.db, *w.rule(storage.AlertBackupProblem), w.now, 0)
	if err != nil || p.Found != 1 {
		t.Errorf("preview = %+v, %v", p, err)
	}
	// Its alert ends with the check, without a collection.
	w.must(repo.Delete(w.Context(), check.ProjectID, check.ID))
	w.poll()
	w.want(w.titles(storage.AlertOpen))
}

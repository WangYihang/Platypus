package alerts

import (
	"fmt"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// known is a vulnerability, by "package id".
type known struct {
	severity, fixed string
	since           int64
}

// vulnerable stores a comparison of the host that found these.
func (w *world) vulnerable(state string, found map[string]known) {
	w.Helper()
	var packages []*storage.VulnerablePackage
	for key, v := range found {
		var name, id string
		_, _ = fmt.Sscan(key, &name, &id)
		packages = append(packages, &storage.VulnerablePackage{ID: fmt.Sprint(key, v), Package: name, Installed: "1", Found: []storage.PackageVulnerability{
			{ID: id, Severity: v.severity, Fixed: v.fixed, Since: v.since},
		}})
	}
	w.must(w.db.Vulnerabilities().SaveHost(w.Context(), &storage.VulnerabilityCheck{HostID: w.host.ID, ProjectID: w.host.ProjectID, State: state}, packages))
	w.poll()
}

func TestVulnerabilities(t *testing.T) {
	w := newWorld(t, 1)
	on, off := storage.VulnerabilitiesCompared, storage.VulnerabilitiesOff
	found := map[string]known{"openssl CVE-1": {"critical", "2", 0}}
	w.vulnerable(on, found)
	w.want(w.titles()) // the baseline

	// What is not severe enough or has no repair opens nothing.
	found["openssl CVE-2"], found["curl CVE-3"], found["curl CVE-4"] = known{"high", "2", 10}, known{"medium", "2", 10}, known{"critical", "", 10}
	w.vulnerable(on, found)
	w.want(w.titles(storage.AlertOpen), "New vulnerability in openssl")
	if a := w.alerts()[0]; a.Severity != "high" || a.Detail != "CVE-2. An update of the package repairs it." {
		t.Errorf("alert = %+v", a)
	}
	w.vulnerable(on, found)
	if a := w.alerts(); len(a) != 1 || a[0].Count != 1 {
		t.Errorf("the same again: %+v", a[0])
	}
	// It got a repair; and a package came with an old one.
	found["curl CVE-4"], found["bash CVE-5"] = known{"critical", "2", 20}, known{"high", "2", 0}
	w.vulnerable(on, found)
	w.want(w.titles(storage.AlertOpen), "New vulnerability in bash", "New vulnerability in curl", "New vulnerability in openssl")
	p, err := PreviewRule(w.Context(), w.db, *w.rule(storage.AlertVulnerabilityNew), w.now, 0)
	if err != nil || p.Found != 4 || p.Hosts != 1 || p.Examples[0].Title != "Vulnerabilities in curl" {
		t.Errorf("preview = %+v, %v", p, err)
	}

	// Repaired, and expected.
	delete(found, "bash CVE-5")
	w.vulnerable(on, found)
	w.must(w.db.Problems().Expect(w.Context(), storage.ProblemRef{ProjectID: w.host.ProjectID, Kind: storage.InventoryKindVulnerabilities, Item: "curl", Problem: "CVE-4"}, "", "ann", w.now))
	w.poll()
	w.want(w.titles(storage.AlertOpen), "New vulnerability in openssl")

	// Many at once are one alert.
	for i := range 11 {
		found[fmt.Sprintf("p%02d CVE-6", i)] = known{"high", "2", 30}
	}
	w.vulnerable(on, found)
	w.want(w.titles(storage.AlertOpen), "New vulnerabilities in 11 packages", "New vulnerability in openssl")

	// Turned off, and on again: nothing of it is new.
	w.vulnerable(off, nil)
	w.want(w.titles(storage.AlertOpen))
	w.vulnerable(on, found)
	w.want(w.titles(storage.AlertOpen))
}

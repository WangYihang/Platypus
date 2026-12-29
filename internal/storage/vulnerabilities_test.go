package storage_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// vulnerable is a package with vulnerabilities, each as "id severity fixed".
func vulnerable(name, installed string, found ...string) *storage.VulnerablePackage {
	p := &storage.VulnerablePackage{ID: fmt.Sprint(name, installed, found), Package: name, Installed: installed}
	for i, f := range found {
		var v storage.PackageVulnerability
		_, _ = fmt.Sscan(f, &v.ID, &v.Severity, &v.Fixed)
		v.Since = int64(i)
		p.Found = append(p.Found, v)
	}
	return p
}

func TestVulnerabilities(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	fleet := storagetest.SeedFleet(t, db, 2, 4)
	hosts, repo := fleet.Hosts[0], db.Vulnerabilities()
	project := hosts[0].ProjectID
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	save := func(h *storage.Host, packages ...*storage.VulnerablePackage) {
		t.Helper()
		must(repo.SaveHost(ctx, &storage.VulnerabilityCheck{HostID: h.ID, ProjectID: h.ProjectID, State: storage.VulnerabilitiesCompared, Packages: 9, Basis: "a"}, packages))
	}
	ssl := vulnerable("openssl", "3.0.1", "CVE-1 critical 3.0.2", "CVE-2 low 3.0.2")
	save(hosts[0], ssl, vulnerable("linux", "6.1", "CVE-3 high 6.2"))
	save(hosts[1], ssl)
	save(hosts[2], vulnerable("openssl", "3.0.9", "CVE-1 high"), vulnerable("curl", "8", "CVE-1 high 9"))
	save(fleet.Hosts[1][0], ssl)

	for _, h := range hosts[:2] {
		must(db.HostAnnotations().SetTag(ctx, h.ID, project, "role", "web", "ann", 1))
	}
	all := storage.VulnerabilityFilter{ProjectID: project}
	list := func(f storage.VulnerabilityFilter, expected bool) string {
		t.Helper()
		var out []string
		for cursor := ""; ; {
			page, next, err := repo.List(ctx, storage.AllHosts(), f, expected, storage.PageOpts{Limit: 1, Cursor: cursor})
			must(err)
			for _, v := range page {
				out = append(out, fmt.Sprintf("%s/%s:%d", v.ID, v.Package, v.Hosts))
			}
			if cursor = next; next == "" || len(out) > 9 {
				break
			}
		}
		counts, err := repo.Count(ctx, storage.AllHosts(), f)
		must(err)
		if n := len(out); !expected && n != counts.Total {
			t.Errorf("%d in the list, %d counted", n, counts.Total)
		}
		return strings.Join(out, " ")
	}
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	check("all", list(all, false), "CVE-1/openssl:3 CVE-1/curl:1 CVE-3/linux:1 CVE-2/openssl:2")
	for want, f := range map[string]storage.VulnerabilityFilter{
		"CVE-1/openssl:2 CVE-3/linux:1 CVE-2/openssl:2":              {Repaired: true, Scope: storage.AlertScope{Tag: "role=web"}},
		"CVE-1/openssl:1 CVE-2/openssl:1":                            {HostID: hosts[0].ID, NoKernel: true},
		"CVE-1/curl:1":                                               {Query: "URL"},
		"CVE-1/curl:1 CVE-1/openssl:1 CVE-3/linux:1":                 {Severities: []string{"high"}},
		"CVE-1/openssl:3 CVE-2/openssl:2 CVE-3/linux:1 CVE-1/curl:1": {SortOpts: storage.SortOpts{Sort: "hosts", Desc: true}},
	} {
		f.ProjectID = project
		check(fmt.Sprintf("%+v", f), list(f, false), want)
	}
	page, _, err := repo.List(ctx, storage.AllHosts(), all, false, storage.PageOpts{Limit: 1})
	must(err)
	if v := page[0]; v.Versions != 2 || v.Fixes != 1 || v.Fixed != "3.0.2" || v.Unfixed != 1 || v.Severity != "critical" {
		t.Errorf("versions = %+v", v)
	}

	// Marks: on one host, then on all; the first does not cover the others.
	problems := db.Problems()
	ref := storage.ProblemRef{ProjectID: project, Kind: storage.InventoryKindVulnerabilities, Item: "openssl", Problem: "CVE-2"}
	on := ref
	on.HostID = hosts[0].ID
	must(problems.Expect(ctx, on, "test host", "ann", time.Unix(5, 0)))
	marks := func() (out []string) {
		found, _, err := repo.Hosts(ctx, storage.AllHosts(), storage.VulnerabilityFilter{ProjectID: project, Package: "openssl", Vulnerability: "CVE-2"}, storage.PageOpts{})
		must(err)
		for _, h := range found {
			out = append(out, h.Hostname+":"+cmp.Or(h.Expected, &storage.ExpectedProblem{}).Note)
		}
		return out
	}
	if got := marks(); !slices.Equal(got, []string{hosts[0].Hostname + ":test host", hosts[1].Hostname + ":"}) {
		t.Errorf("hosts = %v", got)
	}
	check("marked on one", list(all, false), "CVE-1/openssl:3 CVE-1/curl:1 CVE-3/linux:1 CVE-2/openssl:2")
	check("of that host", list(storage.VulnerabilityFilter{ProjectID: project, HostID: hosts[0].ID}, false), "CVE-1/openssl:1 CVE-3/linux:1")
	must(problems.Expect(ctx, ref, "not used", "ann", time.Unix(6, 0)))
	check("marked on all", list(all, false), "CVE-1/openssl:3 CVE-1/curl:1 CVE-3/linux:1")
	page, _, err = repo.List(ctx, storage.AllHosts(), all, true, storage.PageOpts{})
	must(err)
	if v := page[3]; v.Expected != 2 || v.Mark == nil || v.Mark.Note != "not used" {
		t.Errorf("mark = %+v", v)
	}
	of, err := repo.OfHost(ctx, hosts[0].ID)
	must(err)
	check("of the host for alerts", fmt.Sprint(of), "[{openssl CVE-1 critical 0} {linux CVE-3 high 0}]")
	if err := problems.Expect(ctx, storage.ProblemRef{ProjectID: project, Kind: ref.Kind, Item: "openssl", Problem: "CVE-9"}, "", "ann", time.Now()); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("one that is not there: %v", err)
	}
	examples, total, on2, err := repo.OnHosts(ctx, storage.AllHosts(), storage.VulnerabilityFilter{ProjectID: project, Repaired: true, Severities: []string{"critical", "high"}}, 1)
	must(err)
	if len(examples) != 1 || examples[0].Package != "openssl" || examples[0].HostID != hosts[0].ID || total != 4 || on2 != 3 {
		t.Errorf("on hosts = %+v, %d on %d", examples, total, on2)
	}

	// Where the policy turns it off, nothing is said.
	must(db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: project, HostID: hosts[2].ID, Mode: storage.InventoryModeFull, Skip: map[string]bool{storage.InventoryKindVulnerabilities: true}}))
	check("without a host", list(all, false), "CVE-1/openssl:2 CVE-3/linux:1")
	states, err := repo.States(ctx, storage.AllHosts(), project)
	must(err)
	check("states", fmt.Sprint(states), "map[compared:2 never:1]")
	compared, err := repo.ComparedHosts(ctx)
	must(err)
	if i := slices.IndexFunc(compared, func(h storage.ComparedHost) bool { return h.Off }); len(compared) != 8 || compared[i].HostID != hosts[2].ID {
		t.Errorf("compared = %+v", compared)
	}

	save(hosts[0])
	save(hosts[1])
	must(repo.DeleteUnused(ctx))
	count := func(table string) (n int) {
		must(db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n))
		return n
	}
	if p, v := count("vulnerable_packages"), count("package_vulnerabilities"); p != 3 || v != 4 {
		t.Errorf("%d packages with %d are left", p, v)
	}
	must(repo.TurnOff(ctx))
	c, err := repo.Check(ctx, hosts[0].ID)
	must(err)
	if p, m := count("vulnerable_packages"), count("expected_problems"); p != 0 || m != 2 || c.State != storage.VulnerabilitiesOff || c.Basis != "" {
		t.Errorf("turned off: %d packages, %d marks, %+v", p, m, c)
	}
}

// What an update repaired stays with the host until its restart, but raises no
// alert.
func TestVulnerabilityWaits(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	repo := db.Vulnerabilities()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	save := func(packages ...*storage.VulnerablePackage) {
		t.Helper()
		must(repo.SaveHost(ctx, &storage.VulnerabilityCheck{HostID: h.ID, ProjectID: h.ProjectID, State: storage.VulnerabilitiesCompared, Packages: 9, Basis: "a"}, packages))
	}
	booted := func(at int64) {
		t.Helper()
		_, err := db.ExecContext(ctx, `UPDATE hosts SET boot_time_unix = ? WHERE id = ?`, at, h.ID)
		must(err)
		h, err = db.Hosts().GetByID(ctx, h.ID)
		must(err)
	}
	want := func(what, wanted string) {
		t.Helper()
		list, _, err := repo.List(ctx, storage.AllHosts(), storage.VulnerabilityFilter{ProjectID: h.ProjectID}, false, storage.PageOpts{})
		must(err)
		var got []string
		for _, v := range list {
			got = append(got, fmt.Sprintf("%s:%d/%d", v.ID, v.Waiting, v.Hosts))
		}
		of, err := repo.OfHost(ctx, h.ID)
		must(err)
		if all := fmt.Sprint(got, " ", len(of)); all != wanted {
			t.Errorf("%s: %s, want %s", what, all, wanted)
		}
	}
	old, wait := vulnerable("openssl", "1", "CVE-1 high 2"), storage.VulnerabilityWait{Waits: storage.WaitsForServices, Services: []string{"my app", "ssh"}}
	left := vulnerable("openssl", "2", "CVE-2 low 3")
	old.ID = "waits"
	save(left)
	must(repo.SaveWait(ctx, h, []string{"openssl"}, []*storage.VulnerablePackage{old}, wait))
	want("waits", "[CVE-1:1/1 CVE-2:0/1] 1")
	booted(1000)
	must(repo.EndWaits(ctx))
	want("the boot time was not known before", "[CVE-1:1/1 CVE-2:0/1] 1")
	found, _, err := repo.Hosts(ctx, storage.AllHosts(), storage.VulnerabilityFilter{ProjectID: h.ProjectID, Package: "openssl", Vulnerability: "CVE-1"}, storage.PageOpts{})
	must(err)
	if len(found) != 1 || fmt.Sprint(found[0].Wait) != fmt.Sprint(wait) || found[0].Installed != "1" {
		t.Errorf("hosts = %+v", found)
	}
	save(left)
	booted(1030)
	must(repo.EndWaits(ctx))
	want("a clock that was set, and a new comparison", "[CVE-1:1/1 CVE-2:0/1] 1")
	booted(1100)
	must(repo.EndWaits(ctx))
	want("restarted", "[CVE-2:0/1] 1")

	must(repo.SaveWait(ctx, h, []string{"openssl"}, []*storage.VulnerablePackage{old}, wait))
	save(vulnerable("openssl", "1", "CVE-1 high 2"))
	want("the old version is installed again", "[CVE-1:0/1] 1")
}

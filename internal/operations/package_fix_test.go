package operations

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/vulnerabilities"
)

type offline struct{}

func (offline) VulnerabilitiesEnabled() bool  { return true }
func (offline) VulnerabilitiesDownload() bool { return false }

// know stores what Debian says about openssl and linux: CVE-1 is repaired in
// version 2, CVE-3 only in 3.
func (f *updating) know(t *testing.T) *vulnerabilities.Updater {
	t.Helper()
	dir := t.TempDir()
	file, err := os.Create(filepath.Join(dir, vulnerabilities.SourceOf("debian").File()))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(file)
	for id, fixed := range map[string]string{"CVE-1": "2", "CVE-3": "3"} {
		w, _ := z.Create("DEBIAN-" + id + ".json")
		affected := func(name string) string {
			return fmt.Sprintf(`{"package":{"ecosystem":"Debian:12","name":%q},"ranges":[{"events":[{"introduced":"0"},{"fixed":%q}]}]}`, name, fixed)
		}
		_, _ = fmt.Fprintf(w, `{"id":"DEBIAN-%s","upstream":[%q],"affected":[%s,%s]}`, id, id, affected("openssl"), affected("linux"))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return vulnerabilities.NewUpdater(f.db, offline{}, http.DefaultClient, dir, nil)
}

// has stores the packages of a host as its agent would send them.
func (f *updating) has(h *storage.Host, version string) error {
	raw, _ := json.Marshal(map[string]any{"items": []vulnerabilities.Package{
		{Name: "libssl3", Version: version, Source: "openssl"}, {Name: "linux-image-1", Version: version, Source: "linux"},
	}})
	return f.db.HostLists().Save(context.Background(), storage.HostListPackages, &storage.HostSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, Payload: raw, ContentHash: h.ID + version, CollectedAtUnix: 1, UpdatedAtUnix: 1,
	})
}

func newFixing(t *testing.T) *updating {
	t.Helper()
	f := newUpdating(t)
	ctx := context.Background()
	for _, h := range f.hosts {
		if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET platform = 'debian', platform_version = '12.5', boot_time_unix = 1000 WHERE id = ?`, h.ID); err != nil {
			t.Fatal(err)
		}
		if err := f.has(h, "1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.know(t).Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	f.svc.bulk.compared = func(ctx context.Context, h *storage.Host) error {
		return vulnerabilities.Compare(ctx, f.db, h.ID)
	}
	return f
}

func (f *updating) fix(t *testing.T, cve, name string) *BulkTaskView {
	t.Helper()
	v, err := f.svc.CheckPackages.Do(context.Background(), f.callers["operator"], &CheckPackagesRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: agentsOf(f.hosts[:1])}, Vulnerability: cve, Packages: []string{name},
	})
	return f.wait(t, v, err)
}

// waiting returns what the hosts with CVE-1 wait for.
func (f *updating) waiting(t *testing.T) (out []string) {
	t.Helper()
	v, err := f.svc.ListVulnerabilityHosts.Do(context.Background(), f.callers["operator"], &VulnerabilityHostsRequest{Project: "A", Vulnerability: "CVE-1", Package: "openssl"})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range v.Hosts {
		out = append(out, h.Waits+fmt.Sprint(h.Services))
	}
	return out
}

const libssl2 = "code 0\nmanager apt\nplan Inst libssl3 [1] (2 Debian:12 [amd64])\nsource libssl3 2 openssl\n"

func TestPackageFixCheck(t *testing.T) {
	f := newFixing(t)
	agent := f.hosts[0].AgentID
	for name, c := range map[string]struct {
		cve, of, report string
		want            string
		fix             PackageFix
	}{
		"repairs it":       {"CVE-1", "openssl", libssl2, "succeeded updatable", PackageFix{From: "1", To: "2"}},
		"not new enough":   {"CVE-3", "openssl", libssl2, "failed no_repair", PackageFix{From: "1", To: "2", Fixed: "3"}},
		"held":             {"CVE-1", "openssl", "code 0\npinned libssl3\n", "failed held", PackageFix{From: "1", To: "1", Fixed: "2", InTheWay: []string{"libssl3"}}},
		"blocked":          {"CVE-1", "openssl", "code 100\nblocker billing-agent\n", "failed blocked", PackageFix{InTheWay: []string{"billing-agent"}}},
		"other failure":    {"CVE-1", "openssl", "code 100\nlog\nE: broken\n", "failed exit_nonzero", PackageFix{}},
		"kernel of source": {"CVE-1", "linux", "code 0\nplan Inst linux-image-2 (2 Debian:12 [amd64])\nsource linux-image-2 2 linux\n", "succeeded updatable", PackageFix{From: "1", To: "2"}},
		"kernel by hand":   {"CVE-1", "linux", "code 0\nnote no_kernel_package\n", "failed no_kernel_package", PackageFix{From: "1", To: "1", Fixed: "2"}},
	} {
		f.reports = map[string]string{agent: c.report}
		got := f.host(t, f.fix(t, c.cve, c.of).ID, 0)
		c.fix.Vulnerability, c.fix.Package = c.cve, c.of
		if got.State+" "+got.Code != c.want || got.Packages == nil || got.Packages.Fix == nil || fmt.Sprint(*got.Packages.Fix) != fmt.Sprint(c.fix) {
			t.Errorf("%s: %s %s %+v, want %s %+v", name, got.State, got.Code, got.Packages.Fix, c.want, c.fix)
		}
	}
	if last := f.starts[len(f.starts)-1]; last != agent+" check packages" {
		t.Errorf("start %q", last)
	}
}

func TestPackageFixInstall(t *testing.T) {
	f := newFixing(t)
	ctx, h := context.Background(), f.hosts[0]
	f.reports = map[string]string{h.AgentID: libssl2}
	check := f.fix(t, "CVE-1", "openssl")
	if check.Title != "CVE-1" {
		t.Errorf("title %q", check.Title)
	}
	// The services still use the old version: the host keeps it, and waits.
	if err := f.has(h, "2"); err != nil {
		t.Fatal(err)
	}
	f.reports[h.AgentID] = "code 0\nmanager apt\n- libssl3 1\n+ libssl3 2\nuses nginx\nuses ssh\n"
	done := f.install(t, InstallPackagesRequest{CheckID: check.ID})
	if got := f.host(t, done.ID, 0); got.Code != fixRestartServices || fmt.Sprint(*got.Packages.Fix) != fmt.Sprint(PackageFix{Vulnerability: "CVE-1", Package: "openssl", From: "1", To: "2", Services: []string{"nginx", "ssh"}}) || f.boots[h.AgentID] != 0 {
		t.Fatalf("install %+v %+v", got, got.Packages.Fix)
	}
	if got := f.waiting(t); len(got) != 3 || !slices.Contains(got, "services[nginx ssh]") {
		t.Fatalf("waiting %q", got)
	}
	of, err := f.db.Vulnerabilities().OfHost(ctx, h.ID)
	if err != nil || slices.ContainsFunc(of, func(v storage.HostVulnerability) bool { return v.Package == "openssl" && v.ID == "CVE-1" }) {
		t.Errorf("alerts would say %+v, %v", of, err)
	}

	// A new check finds that they were restarted.
	f.reports[h.AgentID] = "code 0\nmanager apt\n"
	if got := f.host(t, f.fix(t, "CVE-1", "openssl").ID, 0); got.Code != fixRepaired || len(f.waiting(t)) != 2 {
		t.Fatalf("check %+v, %q", got, f.waiting(t))
	}

	// A kernel: the audit says what runs. Restarted when that is asked for.
	if err := f.has(h, "1"); err != nil {
		t.Fatal(err)
	}
	f.reports[h.AgentID] = "code 0\nmanager apt\nplan Inst linux-image-2 (2 Debian:12 [amd64])\nsource linux-image-2 2 linux\n"
	check = f.fix(t, "CVE-1", "linux")
	if err := f.has(h, "2"); err != nil {
		t.Fatal(err)
	}
	f.restart = packageaudit.Needed
	done = f.install(t, InstallPackagesRequest{CheckID: check.ID})
	if got := f.host(t, done.ID, 0); got.Code != fixRestartHost {
		t.Fatalf("kernel %+v", got)
	}
	f.svc.bulk.packages = func(context.Context, *storage.Host) string {
		return map[bool]string{true: packageaudit.NotNeeded, false: packageaudit.Needed}[f.boots[h.AgentID] > 0]
	}
	done = f.install(t, InstallPackagesRequest{CheckID: check.ID, Restart: true})
	if got := f.host(t, done.ID, 0); got.Code != fixRepaired || got.Packages.Restart != "done" || f.boots[h.AgentID] != 1 {
		t.Fatalf("restarted %+v", got)
	}
}

func TestPackageFixRefused(t *testing.T) {
	f := newUpdating(t)
	for name, req := range map[string]CheckPackagesRequest{
		"without packages": {Vulnerability: "CVE-1"},
		"without its id":   {Packages: []string{"openssl"}},
		"an option":        {Vulnerability: "CVE-1", Packages: []string{"--allow-remove"}},
		"two in one":       {Vulnerability: "CVE-1", Packages: []string{"a b"}},
	} {
		req.BulkRequest = BulkRequest{Project: "A", Agents: agentsOf(f.hosts)}
		if _, err := f.svc.CheckPackages.Do(context.Background(), f.callers["operator"], &req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
}

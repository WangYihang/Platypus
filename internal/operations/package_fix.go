package operations

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/vulnerabilities"
)

// Updates of the packages with a known vulnerability (#700,
// docs/design/fix-vulnerability.md).

// Codes of a host that a check or an install for a vulnerability was done on.
const (
	fixUpdatable       = "updatable"
	fixRepaired        = "repaired"
	fixRestartHost     = "needs_restart"
	fixRestartServices = "needs_service_restart"
	fixStillThere      = "still_there"
	fixNotKnown        = "not_known"
)

// Codes of a host that cannot be updated.
const (
	fixHeld      = "held"
	fixBlocked   = "blocked"
	fixNeedsPro  = "needs_pro"
	fixNoRepair  = "no_repair"
	fixNoKernel  = "no_kernel_package"
	fixPackages  = 20
	fixNameBytes = 100
)

// PackageFix is what became of the vulnerability that a task is for.
type PackageFix struct {
	Vulnerability string `json:"vulnerability" example:"CVE-2026-1234"`
	// Package is what has it, From its version before.
	Package string `json:"package" example:"openssl"`
	From    string `json:"from,omitempty"`
	// To is the version that the host would get, or has now.
	To string `json:"to,omitempty"`
	// Fixed is the version that repairs it, when To does not.
	Fixed string `json:"fixed,omitempty"`
	// InTheWay are the packages that keep it from being updated: held back, or to
	// be removed.
	InTheWay []string `json:"in_the_way,omitempty"`
	// Services still use the old version, or other programs.
	Services []string `json:"services,omitempty"`
}

var (
	packageName     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._-]*$`)
	vulnerabilityID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.:_-]*$`)
	kernelSource    = regexp.MustCompile(`^(linux|kernel)(-|$)`)
)

// checkFix refuses names that go to a host as arguments of its package manager
// and are none.
func (t *packageTask) checkFix() error {
	bad := func(name string, of *regexp.Regexp) bool { return len(name) > fixNameBytes || !of.MatchString(name) }
	switch {
	case (t.Vulnerability == "") != (len(t.Packages) == 0):
		return Errorf(apierror.CodeInvalidArgument, "vulnerability and packages belong together")
	case len(t.Packages) > fixPackages:
		return Errorf(apierror.CodeInvalidArgument, "at most %d packages", fixPackages)
	case t.Vulnerability != "" && bad(t.Vulnerability, vulnerabilityID):
		return Errorf(apierror.CodeInvalidArgument, "vulnerability is not an id, such as CVE-2026-1234")
	}
	for _, name := range t.Packages {
		if bad(name, packageName) {
			return Errorf(apierror.CodeInvalidArgument, "%q is not the name of a package", name)
		}
	}
	return nil
}

func (t *packageTask) kernel() bool {
	return slices.ContainsFunc(t.Packages, func(name string) bool { return kernelSource.MatchString(name) && name != "linux-firmware" })
}

// find returns the package of found that has the vulnerability, and it.
func (t *packageTask) find(found []*storage.VulnerablePackage) (*storage.VulnerablePackage, *storage.PackageVulnerability) {
	for _, p := range found {
		if !slices.Contains(t.Packages, p.Package) {
			continue
		}
		for i := range p.Found {
			if p.Found[i].ID == t.Vulnerability {
				return p, &p.Found[i]
			}
		}
	}
	return nil, nil
}

// compareNow reads the packages of a host again and compares them.
func (b *BulkTasks) compareNow(ctx context.Context, h *storage.Host) error {
	pol, err := b.db.InventoryPolicies().Effective(ctx, h.ProjectID, h.ID)
	if err != nil {
		return err
	}
	if policyMode(pol) == storage.InventoryModeDisabled || !inventory.Wanted(ctx, b.db, h.ID, storage.InventoryKindVulnerabilities) {
		return vulnerabilities.ErrNotCompared
	}
	cctx, cancel := context.WithTimeout(ctx, inventory.Timeout)
	defer cancel()
	if err := inventory.Refresh(cctx, b.links, b.db, h, storage.InventoryKindVulnerabilities, storage.InventoryTriggerManual); err != nil {
		return err
	}
	return vulnerabilities.Compare(ctx, b.db, h.ID)
}

// compared reads and compares the packages; false, with the reason in the log,
// when that did not work.
func (u *hostUpdate) compared(ctx context.Context) bool {
	err := u.b.compared(ctx, u.host)
	if err != nil && !errors.Is(err, vulnerabilities.ErrNotCompared) {
		log.Warn("package updates: compare the packages of host %s: %v", u.host.ID, err)
	}
	return err == nil
}

// fixChecked says what a check found out about the vulnerability.
func (u *hostUpdate) fixChecked(ctx context.Context) bulkOutcome {
	u.in("collecting")
	done := func(code string) bulkOutcome { return bulkOutcome{state: storage.BulkSucceeded, code: code} }
	if !u.compared(ctx) {
		return done(u.unjudged())
	}
	found, wait, err := u.b.db.Vulnerabilities().HostPackages(ctx, u.host.ID, u.req.Packages)
	if err != nil {
		return done(u.unjudged())
	}
	then, err := vulnerabilities.Expect(ctx, u.b.db, u.host.ID, u.changed)
	if err != nil {
		return done(u.unjudged())
	}
	had, _ := u.req.find(found)
	still, v := u.req.find(then.Found)
	u.Fix.To = then.Versions[u.Fix.Package]
	if had != nil {
		u.Fix.Package, u.Fix.From, u.Fix.To = had.Package, had.Installed, then.Versions[had.Package]
	}
	switch {
	case still != nil:
		u.Fix.To, u.Fix.Fixed = still.Installed, v.Fixed
		return u.fixCannot(v)
	case had != nil:
		return done(fixUpdatable)
	case !u.req.kernel():
		// Of a kernel only the restart of the host tells.
		*wait = u.report.wait()
		u.saveWait(ctx, nil, *wait)
	}
	return done(u.waitsFor(*wait))
}

// unjudged: nobody knows whether the update repairs it.
func (u *hostUpdate) unjudged() string {
	if len(u.Changes) > 0 {
		return fixUpdatable
	}
	return fixNotKnown
}

// fixCannot says why the update would not repair v.
func (u *hostUpdate) fixCannot(v *storage.PackageVulnerability) bulkOutcome {
	switch {
	case len(u.report.pinned) > 0:
		return u.inTheWay(fixHeld, u.report.pinned)
	case u.report.noKernel:
		return updateFailed(fixNoKernel, "no installed package brings new kernels, such as linux-image-amd64 or linux-image-generic")
	case v.Fixed == "" && v.Pro != "":
		u.Fix.Fixed = v.Pro
		return updateFailed(fixNeedsPro, "the repair needs Ubuntu Pro, which this host does not have")
	}
	return updateFailed(fixNoRepair, "the repositories of the host do not have the repair")
}

func (u *hostUpdate) inTheWay(code string, names []string) bulkOutcome {
	u.Fix.InTheWay = names
	list := strings.Join(names, ", ")
	if code == fixHeld {
		return updateFailed(code, "held back on the host: "+list)
	}
	return updateFailed(code, "the update would have to remove "+list)
}

// fixFailed names the packages that made the package manager give up.
func (u *hostUpdate) fixFailed(failed bulkOutcome) bulkOutcome {
	switch {
	case failed.code != bulkCodeExitNonzero:
	case len(u.report.pinned) > 0:
		return u.inTheWay(fixHeld, u.report.pinned)
	case len(u.report.blockers) > 0:
		return u.inTheWay(fixBlocked, u.report.blockers)
	}
	return failed
}

// fixInstalled compares the host after an install, which had the packages before,
// and returns the code of the result. What was repaired waits for a restart if the
// old version still runs.
func (u *hostUpdate) fixInstalled(ctx context.Context, before []*storage.VulnerablePackage) (code string, waits bool) {
	if p, _ := u.req.find(before); p != nil {
		u.Fix.Package, u.Fix.From = p.Package, p.Installed
	}
	if !u.compared(ctx) {
		return fixNotKnown, false
	}
	after, _, err := u.b.db.Vulnerabilities().HostPackages(ctx, u.host.ID, u.req.Packages)
	if err != nil {
		return fixNotKnown, false
	}
	now, err := vulnerabilities.Expect(ctx, u.b.db, u.host.ID, func(p []vulnerabilities.Package) []vulnerabilities.Package { return p })
	if err != nil {
		return fixNotKnown, false
	}
	u.Fix.To = now.Versions[u.Fix.Package]
	wait, known := u.report.wait(), true
	if u.req.kernel() {
		known = u.Restart != packageaudit.NotKnown
		if wait = (storage.VulnerabilityWait{}); u.Restart == packageaudit.Needed {
			wait.Waits = storage.WaitsForHost
		}
	}
	u.saveWait(ctx, repairedBy(before, after), wait)
	if _, v := u.req.find(after); v != nil {
		u.Fix.Fixed = cmp.Or(v.Fixed, v.Pro)
		return fixStillThere, wait.Waits != ""
	}
	if !known {
		return fixNotKnown, false
	}
	return u.waitsFor(wait), wait.Waits != ""
}

func (u *hostUpdate) waitsFor(w storage.VulnerabilityWait) string {
	u.Fix.Services = w.Services
	switch w.Waits {
	case storage.WaitsForHost:
		return fixRestartHost
	case storage.WaitsForServices:
		return fixRestartServices
	}
	return fixRepaired
}

func (u *hostUpdate) saveWait(ctx context.Context, repaired []*storage.VulnerablePackage, w storage.VulnerabilityWait) {
	// It may have been restarted since the task began.
	host, err := u.b.db.Hosts().GetByID(ctx, u.host.ID)
	if err == nil {
		err = u.b.db.Vulnerabilities().SaveWait(ctx, host, u.req.Packages, repaired, w)
	}
	if err != nil {
		log.Warn("package updates: store what host %s waits for: %v", u.host.ID, err)
	}
}

// repairedBy returns the packages of before with the vulnerabilities that they no
// longer have after.
func repairedBy(before, after []*storage.VulnerablePackage) []*storage.VulnerablePackage {
	left := map[[2]string]bool{}
	for _, p := range after {
		for _, v := range p.Found {
			left[[2]string{p.Package, v.ID}] = true
		}
	}
	var out []*storage.VulnerablePackage
	for _, p := range before {
		gone := &storage.VulnerablePackage{Package: p.Package, Installed: p.Installed}
		for _, v := range p.Found {
			if !left[[2]string{p.Package, v.ID}] && v.Fixed != "" {
				gone.Found = append(gone.Found, v)
			}
		}
		if gone.Found == nil {
			continue
		}
		sum := sha256.Sum256(fmt.Appendf(nil, "waits %+v", *gone))
		gone.ID = hex.EncodeToString(sum[:16])
		out = append(out, gone)
	}
	return out
}

// changed is list as it would be after the update that the check worked out.
func (u *hostUpdate) changed(list []vulnerabilities.Package) []vulnerabilities.Package {
	list = slices.Clone(list)
	for _, c := range u.Changes {
		name := plainName(c.Name)
		is := func(p vulnerabilities.Package) bool { return p.Name == name }
		if c.To == "" {
			list = slices.DeleteFunc(list, is)
			continue
		}
		// Of several architectures all are updated together, but a kernel is added
		// beside the one before.
		at, from := slices.IndexFunc(list, is), 0
		if at < 0 || c.From == "" {
			added := vulnerabilities.Package{Name: name}
			if at >= 0 {
				added = list[at]
			}
			from, list = len(list), append(list, added)
		}
		u.update(list[from:], name, strings.TrimPrefix(c.To, "0:"))
	}
	return list
}

// update gives the packages of a name their new version and source.
func (u *hostUpdate) update(list []vulnerabilities.Package, name, to string) {
	source, known := u.report.sources[name]
	for i := range list {
		if list[i].Name != name {
			continue
		}
		list[i].Version = to
		if known {
			list[i].Source, list[i].SourceVersion = source.Source, source.SourceVersion
		}
	}
}

// plainName is the name of a package without its architecture.
func plainName(name string) string {
	if i := strings.LastIndexByte(name, '.'); i > 0 && rpmArch.MatchString(name[i+1:]) {
		name = name[:i]
	}
	name, _, _ = strings.Cut(name, ":")
	return name
}

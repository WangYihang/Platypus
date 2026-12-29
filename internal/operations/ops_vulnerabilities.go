package operations

import (
	"context"
	"errors"
	"strings"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/vulnerabilities"
)

// Known vulnerabilities of the installed packages (#603). Marks are those of
// ops_problems.go, with the kind vulnerabilities.

// maxVulnerablePackages is how many packages a list counts one by one.
const maxVulnerablePackages = 100

func (s *Service) registerVulnerabilities() {
	spec := func(name, action string, reach ReachRule) Spec {
		return Spec{Name: name, Action: authz.InventoryRead, Reach: reach, Audit: &AuditSpec{
			Category: storage.CategoryProject, Action: "vulnerabilities." + action, Target: TargetProject, Reads: true,
		}}
	}
	s.ListVulnerabilities = define(s, spec("list_vulnerabilities", "list", ReachFiltered), s.listVulnerabilities)
	s.ListVulnerabilityHosts = define(s, spec("list_vulnerability_hosts", "hosts", ReachFiltered), s.listVulnerabilityHosts)
	s.RefreshHostVulnerabilities = define(s, auditRefreshSpec(storage.InventoryKindVulnerabilities), s.refreshHostVulnerabilities)
}

// VulnerabilitiesRequest pages the vulnerabilities of a project's hosts.
type VulnerabilitiesRequest struct {
	Project    string   `json:"project"`
	HostID     string   `json:"host_id,omitempty" jsonschema:"Only those of this host."`
	Package    string   `json:"package,omitempty" jsonschema:"Only in this package: the source package where the distribution has them."`
	Severities []string `json:"severities,omitempty" jsonschema:"Only these severities: critical, high, medium, low. Omit for all, also those that the distribution did not rate."`
	Repaired   bool     `json:"repaired,omitempty" jsonschema:"Only those that a version of the distribution repairs, so that an update helps."`
	NoKernel   bool     `json:"no_kernel,omitempty" jsonschema:"Leave out the Linux kernel, which has more than all the rest."`
	Tag        string   `json:"tag,omitempty" jsonschema:"Only hosts with this tag: a key, or key=value."`
	Query      string   `json:"query,omitempty" jsonschema:"Case-insensitive part of the CVE or the package."`
	Expected   bool     `json:"expected,omitempty" jsonschema:"Also those that somebody marked as expected on every host that has them."`
	SortBy
	ListPage
}

func (r *VulnerabilitiesRequest) scope() Scope { return Scope{Project: r.Project} }

// Vulnerability is a CVE in a package, on all hosts that have it.
type Vulnerability struct {
	ID      string `json:"id" jsonschema:"CVE, or the distribution's id where there is none."`
	Package string `json:"package"`
	// Severity is that of the distribution, the worst when its releases differ.
	Severity string `json:"severity,omitempty" enums:"critical,high,medium,low" jsonschema:"Missing: the distribution did not rate it."`
	Hosts    int    `json:"hosts"`
	// Installed is one of Versions, Fixed one of Fixes.
	Installed string `json:"installed" jsonschema:"An installed version; versions says how many there are."`
	Versions  int    `json:"versions"`
	Fixed     string `json:"fixed,omitempty" jsonschema:"A version that repairs it; fixes says how many there are, one for each release."`
	Fixes     int    `json:"fixes"`
	Unfixed   int    `json:"unfixed" jsonschema:"Number of hosts for which no version repairs it yet."`
	// Pro is a repair that only customers of Ubuntu Pro get.
	Pro     string `json:"pro,omitempty" jsonschema:"A version that repairs it, but only with Ubuntu Pro."`
	OnlyPro int    `json:"only_pro,omitempty" jsonschema:"How many of the unfixed have a repair with Ubuntu Pro."`
	Waiting int    `json:"waiting,omitempty" jsonschema:"How many of the hosts have the repair installed, but need a restart for it to take effect."`
	// SinceUnix is when the server learned of it, or of its repair.
	SinceUnix int64 `json:"since_unix,omitempty" jsonschema:"Missing: it was known when the server first looked."`
	// ExpectedHosts have it marked as expected; Expected is the mark for all, or
	// for the host that was asked for.
	ExpectedHosts int              `json:"expected_hosts"`
	Expected      *ProblemExpected `json:"expected,omitempty"`
}

// VulnerablePackage is how many a package has.
type VulnerablePackage struct {
	Package string                 `json:"package"`
	Total   int                    `json:"total"`
	Counts  storage.SeverityCounts `json:"counts"`
}

// VulnerabilitySource is where what is known of a distribution comes from.
type VulnerabilitySource struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Releases []string `json:"releases"`
	// ReadUnix is when a new file was last read, CheckedUnix when the server last
	// asked for one.
	ReadUnix    int64 `json:"read_unix,omitempty"`
	CheckedUnix int64 `json:"checked_unix,omitempty"`
	Failed      bool  `json:"failed" jsonschema:"The last download or the file did not work: what is listed is of read_unix."`
	// Error is for those who can change the settings of the server.
	Error string `json:"error,omitempty"`
}

// HostVulnerabilityCheck is how the comparison of a host went.
type HostVulnerabilityCheck struct {
	State string `json:"state" enums:"compared,old_plugin,no_data,not_loaded,off,never"`
	// Packages are installed, of which Unknown could not be compared.
	Packages     int   `json:"packages"`
	Unknown      int   `json:"unknown"`
	ComparedUnix int64 `json:"compared_unix,omitempty"`
	// ListUnix is when the packages were last read from the host.
	ListUnix int64 `json:"list_unix,omitempty"`
}

// Vulnerabilities is one page of them, the worst first.
type Vulnerabilities struct {
	// Enabled: an admin turned the comparison on. Else the rest is empty.
	Enabled         bool             `json:"enabled"`
	Vulnerabilities []*Vulnerability `json:"vulnerabilities"`
	// Counts, Total and Packages are over all pages and without what is expected.
	Counts   storage.SeverityCounts `json:"counts"`
	Total    int                    `json:"total"`
	Expected int                    `json:"expected" jsonschema:"Number that somebody marked as expected on every host; in none of the other numbers."`
	Packages []VulnerablePackage    `json:"packages" jsonschema:"The up to 100 packages with the worst, and how many each has."`
	// States counts all hosts of the project.
	States  map[string]int          `json:"states" jsonschema:"Hosts by how the comparison went: compared; old_plugin (its sys-pkg plugin does not say what packages were built from, so little could be compared); no_data (nobody publishes data for its system); not_loaded (the server has no file yet); never (its packages were not read). Only for compared does an empty list mean that nothing is known."`
	Host    *HostVulnerabilityCheck `json:"host,omitempty" jsonschema:"With host_id: how its comparison went."`
	Sources []VulnerabilitySource   `json:"sources"`
	CanMark bool                    `json:"can_mark"`

	NextCursor string `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
}

func (s *Service) listVulnerabilities(ctx context.Context, c *Call, req *VulnerabilitiesRequest) (*Vulnerabilities, error) {
	reach := c.visible()
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	if err := allIn("severity", req.Severities, alerts.Severities); err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{
		"severities": strings.Join(req.Severities, ","), "package": req.Package, "tag": req.Tag, "query": req.Query, "host_id": req.HostID,
	})
	out := &Vulnerabilities{
		Enabled: settings.New(s.db, nil).VulnerabilitiesEnabled(), Vulnerabilities: []*Vulnerability{}, Packages: []VulnerablePackage{},
		States: map[string]int{}, Sources: []VulnerabilitySource{},
	}
	if !out.Enabled {
		return out, nil
	}
	repo, project := s.db.Vulnerabilities(), c.Resource.ProjectID
	f := storage.VulnerabilityFilter{
		ProjectID: project, HostID: req.HostID, Package: req.Package, Query: req.Query, Severities: req.Severities,
		Repaired: req.Repaired, NoKernel: req.NoKernel, Scope: storage.AlertScope{Tag: req.Tag}, SortOpts: req.opts(),
	}
	found, next, err := repo.List(ctx, reach, f, req.Expected, page)
	if err != nil {
		return nil, listError("list vulnerabilities", err)
	}
	for _, v := range found {
		out.Vulnerabilities = append(out.Vulnerabilities, &Vulnerability{
			ID: v.ID, Package: v.Package, Severity: v.Severity, Hosts: v.Hosts, Installed: v.Installed, Versions: v.Versions, Fixed: v.Fixed, Fixes: v.Fixes,
			Unfixed: v.Unfixed, Pro: v.Pro, OnlyPro: v.OnlyPro, Waiting: v.Waiting, SinceUnix: v.Since, ExpectedHosts: v.Expected, Expected: expectedView(v.Mark),
		})
	}
	out.NextCursor = next
	counts, err := repo.Count(ctx, reach, f)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count vulnerabilities", Err: err}
	}
	out.Counts, out.Total, out.Expected = counts.Severities, counts.Total, counts.Expected
	for _, p := range counts.Packages[:min(len(counts.Packages), maxVulnerablePackages)] {
		out.Packages = append(out.Packages, VulnerablePackage{Package: p.Package, Total: p.Total, Counts: p.Severities})
	}
	if out.States, err = repo.States(ctx, reach, project); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count the hosts", Err: err}
	}
	if out.Host, err = s.hostVulnerabilityCheck(ctx, reach, project, req.HostID); err != nil {
		return nil, err
	}
	if out.Sources, err = s.vulnerabilitySources(ctx, c); err != nil {
		return nil, err
	}
	if out.CanMark, err = s.authz.Can(ctx, &c.Caller.Principal, authz.InventoryAccept, c.Resource); err != nil {
		return nil, err
	}
	c.setMeta("returned", len(found))
	return out, nil
}

// hostVulnerabilityCheck is nil without a host, or for one of another project.
func (s *Service) hostVulnerabilityCheck(ctx context.Context, reach storage.HostReach, projectID, hostID string) (*HostVulnerabilityCheck, error) {
	if hostID == "" {
		return nil, nil
	}
	seen, err := s.db.Hosts().Reached(ctx, reach, hostID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "host lookup", Err: err}
	}
	check, err := s.db.Vulnerabilities().Check(ctx, hostID)
	if errors.Is(err, storage.ErrNotFound) || !seen[hostID] {
		return &HostVulnerabilityCheck{State: storage.VulnerabilitiesNever}, nil
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the comparison", Err: err}
	}
	if check.ProjectID != projectID {
		return nil, nil
	}
	out := &HostVulnerabilityCheck{State: check.State, Packages: check.Packages, Unknown: check.Unknown, ComparedUnix: check.JudgedAt}
	list, err := s.db.HostLists().Get(ctx, storage.HostListPackages, hostID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the packages", Err: err}
	}
	if err == nil {
		out.ListUnix = list.UpdatedAtUnix
	}
	return out, nil
}

// vulnerabilitySources are those that hosts of the server need.
func (s *Service) vulnerabilitySources(ctx context.Context, c *Call) ([]VulnerabilitySource, error) {
	stored, err := s.db.Vulnerabilities().Sources(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the sources", Err: err}
	}
	admin, err := s.authz.Can(ctx, &c.Caller.Principal, authz.AdminSettings, authz.Resource{Server: true})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	out := []VulnerabilitySource{}
	for _, of := range vulnerabilities.Sources {
		at := stored[of.ID]
		if at == nil {
			continue
		}
		view := VulnerabilitySource{ID: of.ID, Name: of.Name, Releases: at.Releases, ReadUnix: at.ImportedAt, CheckedUnix: at.CheckedAt, Failed: at.Error != ""}
		if admin {
			view.Error = at.Error
		}
		out = append(out, view)
	}
	return out, nil
}

// VulnerabilityHostsRequest pages the hosts with a vulnerability.
type VulnerabilityHostsRequest struct {
	Project       string `json:"project"`
	Vulnerability string `json:"vulnerability" jsonschema:"Id from list_vulnerabilities."`
	Package       string `json:"package" jsonschema:"Package from list_vulnerabilities."`
	Tag           string `json:"tag,omitempty" jsonschema:"Only hosts with this tag: a key, or key=value."`
	ListPage
}

func (r *VulnerabilityHostsRequest) scope() Scope { return Scope{Project: r.Project} }

// VulnerableHost is a host with a vulnerability.
type VulnerableHost struct {
	HostID    string `json:"host_id"`
	Hostname  string `json:"hostname"`
	Installed string `json:"installed"`
	Fixed     string `json:"fixed,omitempty" jsonschema:"The version that repairs it; missing: there is none yet."`
	Pro       string `json:"pro,omitempty" jsonschema:"The version that repairs it, but only with Ubuntu Pro."`
	Severity  string `json:"severity,omitempty" enums:"critical,high,medium,low"`
	SinceUnix int64  `json:"since_unix,omitempty"`
	// Waits: installed is the version before the update.
	Waits    string           `json:"waits,omitempty" enums:"host,services" jsonschema:"The repair is installed and takes effect once this was restarted: the host, or the services that use the old version. installed is that old version."`
	Services []string         `json:"services,omitempty" jsonschema:"With waits: the services, or other programs, that use the old version."`
	Expected *ProblemExpected `json:"expected,omitempty"`
}

// VulnerableHosts is one page of them, by name.
type VulnerableHosts struct {
	Hosts      []VulnerableHost `json:"hosts"`
	NextCursor string           `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
}

func (s *Service) listVulnerabilityHosts(ctx context.Context, c *Call, req *VulnerabilityHostsRequest) (*VulnerableHosts, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	if req.Vulnerability == "" || req.Package == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "vulnerability and package are required")
	}
	setSearchMeta(c, map[string]string{"vulnerability": req.Vulnerability, "package": req.Package, "tag": req.Tag})
	found, next, err := s.db.Vulnerabilities().Hosts(ctx, c.visible(), storage.VulnerabilityFilter{
		ProjectID: c.Resource.ProjectID, Vulnerability: req.Vulnerability, Package: req.Package, Scope: storage.AlertScope{Tag: req.Tag},
	}, page)
	if err != nil {
		return nil, listError("list the hosts", err)
	}
	out := &VulnerableHosts{Hosts: make([]VulnerableHost, len(found)), NextCursor: next}
	for i, h := range found {
		out.Hosts[i] = VulnerableHost{
			HostID: h.HostID, Hostname: h.Hostname, Installed: h.Installed, Fixed: h.Fixed, Pro: h.Pro, Severity: h.Severity, SinceUnix: h.Since,
			Expected: expectedView(h.Expected), Waits: h.Wait.Waits, Services: h.Wait.Services,
		}
	}
	c.setMeta("returned", len(found))
	return out, nil
}

func (s *Service) refreshHostVulnerabilities(ctx context.Context, c *Call, _ *RefreshRequest) (*HostVulnerabilityCheck, error) {
	kind := storage.InventoryKindVulnerabilities
	if !inventory.Wanted(ctx, s.db, c.Host.ID, kind) {
		return nil, errVulnerabilitiesOff
	}
	if err := s.collectTarget(ctx, c, kind); err != nil {
		return nil, err
	}
	err := s.collect(ctx, c, kind, func(ctx context.Context) error {
		return inventory.Refresh(ctx, s.links, s.db, c.Host, kind, storage.InventoryTriggerManual)
	})
	if err != nil {
		return nil, s.collectFailure(ctx, c, kind, err)
	}
	return s.hostVulnerabilityCheck(ctx, c.visible(), c.Host.ProjectID, c.Host.ID)
}

var errVulnerabilitiesOff = Errorf(apierror.CodeConflict, "the comparison with known vulnerabilities is turned off in the settings of the server")

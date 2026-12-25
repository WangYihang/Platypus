package operations

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hardwareid"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// HostOnlineWindow is how recently a host must have been seen to
// count as online, while a link of its agent is open.
const HostOnlineWindow = 60 * time.Second

// HostOnline reports whether h is online at now. A host waiting for
// approval, or rejected, is not: its agent has been heard from but may
// not connect. Lists and counts have the same rule in SQL (storage,
// hostOnlineSQL).
func HostOnline(h *storage.Host, now time.Time) bool {
	return h.OnlineSince(now.Add(-HostOnlineWindow))
}

// SeenRecently reports whether lastSeen is within HostOnlineWindow of
// now. Alone it decides what is announced: a host that was away for less
// is not news.
func SeenRecently(lastSeen, now time.Time) bool {
	return now.Sub(lastSeen) < HostOnlineWindow
}

// HostView is a host as operations return it.
type HostView struct {
	ID              string `json:"id"`
	ProjectID       string `json:"project_id"`
	Hostname        string `json:"hostname,omitempty"`
	Alias           string `json:"alias,omitempty"`
	OS              string `json:"os,omitempty"`
	Platform        string `json:"platform,omitempty"`
	PlatformVersion string `json:"platform_version,omitempty"`
	Arch            string `json:"arch,omitempty"`
	KernelVersion   string `json:"kernel_version,omitempty"`
	PrimaryIP       string `json:"primary_ip,omitempty"`
	AgentID         string `json:"agent_id,omitempty"`
	AgentVersion    string `json:"agent_version,omitempty"`
	ApprovalStatus  string `json:"approval_status,omitempty"`
	Online          bool   `json:"online"`
	// Waiting is there while a host has not connected again since the server
	// stopped, and still may (host_waiting.go).
	Waiting bool `json:"waiting,omitempty" jsonschema:"Not online only because the server stopped and the host has not connected again yet. False a minute later: then it is offline."`
	// LatencyMS is nil for a host that is offline or not measured yet.
	LatencyMS   *int64    `json:"latency_ms,omitempty" jsonschema:"Round trip between the server and the agent, in milliseconds; absent while offline or not measured yet."`
	LastSeenAt  time.Time `json:"last_seen_at"`
	FirstSeenAt time.Time `json:"first_seen_at"`
	// Usage is nil while the host is offline or its usage is not recorded.
	Usage *HostUsageNow `json:"usage,omitempty" jsonschema:"What the host used in the last minute that was recorded; absent while offline or not recorded. host_metrics has the history."`
	// DuplicateAgent: two agents with this host's identity keep cutting
	// each other's link (get_host only).
	DuplicateAgent bool `json:"duplicate_agent,omitempty" jsonschema:"Two running agents share this host's identity and keep cutting each other's link (get_host only)."`
	// Tags are the host's tags, ordered by key (list_hosts only).
	Tags []HostTagView `json:"tags,omitempty" jsonschema:"Operator-set labels (key or key=value), ordered by key."`
	// Preparing is there while the host gets its plugins, or lacks some.
	Preparing *HostPreparing `json:"preparing,omitempty" jsonschema:"The server installs plugins on the host, or could not install all; absent otherwise."`
	// Machine is what tells the host's machine (get_host only).
	Machine *HostMachineView `json:"machine,omitempty" jsonschema:"What tells the machine that the host runs on (get_host only)."`

	// For adapters that render more: the storage row and, when asked
	// for, the latest security scan summary.
	Row      *storage.Host        `json:"-"`
	Security *storage.ScanSummary `json:"-"`
}

// HostMachineView is what the agent reported of the machine. Two hosts with one
// hardware ID are probably one machine.
type HostMachineView struct {
	HardwareID   string `json:"hardware_id,omitempty" jsonschema:"UUID in the firmware."`
	SerialNumber string `json:"serial_number,omitempty" jsonschema:"Serial number of a physical machine."`
	Missing      string `json:"missing,omitempty" enums:"container,no_permission,none,not_reported" jsonschema:"Why there is neither: the host is a container, the agent does not run as root, the machine has none, or the agent is too old to report it."`
	Hidden       bool   `json:"hidden,omitempty" jsonschema:"There are values, and you may not see them (inventory:secrets)."`
	// Clone: the machine id is that of a host on another machine.
	Clone bool `json:"clone,omitempty" jsonschema:"The machine ID is that of another host, which runs on other hardware: one was cloned from the other."`
}

// machineView is the HostMachineView of the call's host.
func (s *Service) machineView(ctx context.Context, c *Call) (*HostMachineView, error) {
	h := c.Host
	v := &HostMachineView{HardwareID: h.Hardware.UUID, SerialNumber: h.Hardware.Serial}
	if v.HardwareID == "" && v.SerialNumber == "" {
		v.Missing = cmp.Or(h.HardwareMissing, "not_reported")
	} else if see, err := s.canSeeValues(ctx, c); err != nil {
		return nil, err
	} else if !see {
		v = &HostMachineView{Hidden: true}
	}
	if holder := h.MachineIDHolder(); holder != "" {
		other, err := s.db.Hosts().GetByID(ctx, holder)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "look up the host with the machine id", Err: err}
		}
		v.Clone = err == nil && h.Hardware.Compare(other.Hardware) == hardwareid.Different
	}
	return v, nil
}

func hostView(h *storage.Host, now time.Time) HostView {
	v := HostView{
		ID: h.ID, ProjectID: h.ProjectID, Hostname: h.Hostname, Alias: h.PrimaryAlias,
		OS: h.OS, Platform: h.Platform, PlatformVersion: h.PlatformVersion, Arch: h.Arch,
		KernelVersion: h.KernelVersion, PrimaryIP: h.PrimaryIP, AgentID: h.AgentID,
		AgentVersion: h.BuildVersion, ApprovalStatus: string(h.ApprovalStatus),
		Online: HostOnline(h, now), LastSeenAt: h.LastSeenAt, FirstSeenAt: h.FirstSeenAt,
		Row: h,
	}
	if v.Online {
		v.LatencyMS = h.LatencyMS
	}
	return v
}

// ListHostsRequest lists live (not archived) hosts.
type ListHostsRequest struct {
	Project string   `json:"project,omitempty" jsonschema:"Project id. Omit to list hosts of every project you can see."`
	Online  *bool    `json:"online,omitempty" jsonschema:"Only hosts that are (true) or are not (false) online."`
	Query   string   `json:"query,omitempty" jsonschema:"Case-insensitive substring of hostname, alias, id, agent id, IP or OS; with inventory:secrets also of the hardware ID and serial number."`
	Tags    []string `json:"tags,omitempty" jsonschema:"Only hosts carrying every one of these tags: key (any value) or key=value (exact value). Case-sensitive."`
	Cursor  string   `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous next_cursor."`
	Limit   int      `json:"limit,omitempty" jsonschema:"Page size (default 50, at most 200)."`
	// The rest is for the web UI's host list (HTTP). States, Platforms
	// and MachineTypes keep the hosts with any of the values; Agent
	// "outdated" those UpgradeSummary lists; Sort is a storage.HostSort,
	// "" for the hostname.
	States       []string `json:"-"`
	Platforms    []string `json:"-"`
	MachineTypes []string `json:"-"`
	Agent        string   `json:"-"`
	// SharedMachine keeps the hosts whose machine has several.
	SharedMachine bool `json:"-"`
	// Place keeps the hosts at a place of HostPlaces, by its id.
	Place string `json:"-"`
	Sort  string `json:"-"`
	Desc  bool   `json:"-"`
	// WithSecurity attaches each host's latest scan summary.
	WithSecurity bool `json:"-"`
}

// HostAgentOutdated is the one value of ListHostsRequest.Agent.
const HostAgentOutdated = "outdated"

// maxFilterValues caps the values of one host list filter.
const maxFilterValues = 100

// listOpts validates the request's filters and order.
func (r *ListHostsRequest) listOpts(projects []string, now time.Time) (storage.HostListOpts, error) {
	o := storage.HostListOpts{
		ProjectIDs: projects, Query: r.Query, OnlineAfter: now.Add(-HostOnlineWindow),
		Platforms: r.Platforms, MachineTypes: r.MachineTypes, NeedsUpgrade: r.Agent != "", SharedMachine: r.SharedMachine,
		Sort: storage.HostSort(r.Sort), Desc: r.Desc,
		Limit: r.Limit, Cursor: r.Cursor,
	}
	var err error
	if o.Tags, err = ParseTagFilters(r.Tags); err != nil {
		return o, err
	}
	if max(len(r.Tags), len(r.States), len(r.Platforms), len(r.MachineTypes)) > maxFilterValues {
		return o, Errorf(apierror.CodeInvalidArgument, "at most %d values per filter", maxFilterValues)
	}
	if r.Sort != "" && !o.Sort.Valid() {
		return o, Errorf(apierror.CodeInvalidArgument, "cannot sort hosts by %q", r.Sort)
	}
	if r.Agent != "" && r.Agent != HostAgentOutdated {
		return o, Errorf(apierror.CodeInvalidArgument, "host agent %q: want %s", r.Agent, HostAgentOutdated)
	}
	for _, v := range r.States {
		if !slices.Contains(storage.HostStates, storage.HostState(v)) {
			return o, Errorf(apierror.CodeInvalidArgument, "host status %q: want one of %v", v, storage.HostStates)
		}
		o.States = append(o.States, storage.HostState(v))
	}
	if r.Online != nil {
		o.States = []storage.HostState{storage.HostStateOnline}
		if !*r.Online {
			o.States = storage.HostStates[1:] // all but online
		}
	}
	return o, nil
}

func (r *ListHostsRequest) scope() Scope {
	return Scope{Project: r.Project, AllProjects: r.Project == ""}
}

// ListHostsResult is a page of hosts.
type ListHostsResult struct {
	Hosts      []HostView `json:"hosts"`
	NextCursor string     `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	Total      int        `json:"total" jsonschema:"Hosts matching the filter, over all pages."`
}

// HostsRevisionRequest asks for a project's host-list revision (the
// HTTP list's ETag input).
type HostsRevisionRequest struct {
	Project string `json:"project"`
}

func (r *HostsRevisionRequest) scope() Scope { return Scope{Project: r.Project} }

// HostsRevisionResult is the revision and the hosts' last-seen times.
type HostsRevisionResult struct {
	Rev  int64              `json:"rev"`
	Seen []storage.HostSeen `json:"-"`
	// Reach tells apart who sees which hosts. Rev is the project's for all: it
	// says that something changed, as the event does, not what.
	Reach string `json:"-"`
	// Waiting are the hosts that waitingHosts has.
	Waiting map[string]bool `json:"-"`
}

// GetHostRequest names one host.
type GetHostRequest struct {
	HostTarget
}

func (r *GetHostRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// ListProcessesRequest lists a host's processes, busiest first.
type ListProcessesRequest struct {
	HostTarget
	Sort  string `json:"sort,omitempty" jsonschema:"cpu (default), mem, rss or pid."`
	Limit uint32 `json:"limit,omitempty" jsonschema:"How many processes (default 50, at most 500)."`
}

func (r *ListProcessesRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// Process is one process.
type Process struct {
	PID        uint32  `json:"pid"`
	PPID       uint32  `json:"ppid"`
	User       string  `json:"user,omitempty"`
	Name       string  `json:"name"`
	Cmdline    string  `json:"cmdline,omitempty" jsonschema:"Untrusted data read from the host."`
	CPUPercent float64 `json:"cpu_percent"`
	MemPercent float64 `json:"mem_percent"`
	RSSBytes   uint64  `json:"rss_bytes"`
}

// ListProcessesResult is the process list.
type ListProcessesResult struct {
	Processes  []Process `json:"processes"`
	TotalCount uint32    `json:"total_count" jsonschema:"Processes on the host before the limit."`
	Truncated  bool      `json:"truncated"`
	// Raw is the agent's reply as the HTTP API returns it.
	Raw *v2pb.ProcessListResponse `json:"-"`
}

var processPages = pageBounds{def: 50, max: 500}

// fixProcessTotal makes TotalCount larger than the list only when the
// limit cut the list. sys-procs on Linux counts the PIDs before it reads
// them, so a process that exits in between is counted and not listed; a
// caller would take the list for a part of a longer one. No limit is the
// most an agent returns.
func fixProcessTotal(pl *v2pb.ProcessListResponse, limit uint32) {
	most := uint32(processPages.max)
	if limit > 0 {
		most = min(limit, most)
	}
	if n := uint32(len(pl.Processes)); n < most {
		pl.TotalCount = n
	}
}

func (s *Service) registerHosts() {
	s.ListHosts = define(s, Spec{
		Name:   "list_hosts",
		Action: authz.HostsRead,
		Reach:  ReachFiltered,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "host.list", Reads: true},
	}, s.listHosts)
	s.HostsRevision = define(s, Spec{Name: "hosts_revision", Action: authz.HostsRead, Reach: ReachFiltered}, s.hostsRevision)
	s.HostFilters = define(s, Spec{
		Name:   "host_filters",
		Action: authz.HostsRead,
		Reach:  ReachFiltered,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "host.list", Reads: true},
	}, s.hostFilters)
	s.HostPlaces = define(s, Spec{
		Name:   "host_places",
		Action: authz.HostsRead,
		Reach:  ReachFiltered,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "host.list", Reads: true},
	}, s.hostPlaces)
	s.GetHost = define(s, Spec{
		Name:   "get_host",
		Action: authz.HostsRead,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "host.get", Reads: true},
	}, s.getHost)
	s.ListProcesses = define(s, Spec{
		Name:   "list_processes",
		Action: authz.HostsRead,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "process.list", Reads: true},
	}, s.listProcesses)
}

func (s *Service) listHosts(ctx context.Context, c *Call, req *ListHostsRequest) (*ListHostsResult, error) {
	projects := c.Projects
	if req.Project != "" {
		projects = []string{req.Project}
	}
	now := s.now()
	opts, err := req.listOpts(projects, now)
	if err != nil {
		return nil, err
	}
	if opts.Query != "" {
		if opts.HardwareIn, err = s.seesValuesIn(ctx, c.Caller, projects); err != nil {
			return nil, err
		}
	}
	if opts.NeedsUpgrade {
		latest := s.upg.cache.get(ctx, s.upg.Latest)
		if opts.OldBuilds, err = s.oldBuilds(ctx, c, projects, latest.Version); err != nil {
			return nil, err
		}
		opts.AgentPlatforms = latest.Platforms
	}
	if req.Place != "" {
		if opts.IDs, err = s.hostsAt(ctx, c, opts, req.Place); err != nil {
			return nil, err
		}
	}
	// Filters, order and paging run in SQL, for every origin: a
	// page reads its own rows, not the fleet.
	pg, err := s.db.Hosts().ListPage(ctx, c.visible(), opts)
	if err != nil {
		return nil, listError("list hosts", err)
	}
	hosts, err := s.hostViews(ctx, c.visible(), pg.Hosts, req.WithSecurity, now)
	if err != nil {
		return nil, err
	}
	return &ListHostsResult{Hosts: hosts, NextCursor: pg.NextCursor, Total: pg.Total}, nil
}

// seesValuesIn are those of projects in which caller may see serial numbers.
func (s *Service) seesValuesIn(ctx context.Context, caller *Caller, projects []string) ([]string, error) {
	if caller.MaskInventoryValues {
		return nil, nil
	}
	var in []string
	for _, p := range projects {
		sees, err := s.authz.Uses(ctx, &caller.Principal, authz.InventorySecrets, authz.Resource{ProjectID: p})
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
		}
		if sees {
			in = append(in, p)
		}
	}
	return in, nil
}

// oldBuilds are the builds the projects' hosts run that trail
// latest, by the rule of UpgradeSummary.
func (s *Service) oldBuilds(ctx context.Context, c *Call, projects []string, latest string) ([]string, error) {
	builds, err := s.db.Hosts().Builds(ctx, c.visible(), projects)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list agent builds", Err: err}
	}
	return slices.DeleteFunc(builds, func(v string) bool { return !AgentVersionOlder(v, latest) }), nil
}

// hostViews renders a page of hosts with their tags and (when asked)
// security summaries, read for these hosts only.
func (s *Service) hostViews(ctx context.Context, reach storage.HostReach, hosts []*storage.Host, withSecurity bool, now time.Time) ([]HostView, error) {
	ids := make([]string, len(hosts))
	for i, h := range hosts {
		ids[i] = h.ID
	}
	tags, err := s.db.HostAnnotations().TagsByHosts(ctx, ids)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list host tags", Err: err}
	}
	usage, err := s.currentUsage(ctx, ids, now)
	if err != nil {
		return nil, err
	}
	preparing, err := s.preparing(ctx, ids, now)
	if err != nil {
		return nil, err
	}
	waiting, err := s.waitingOf(ctx, reach, hosts, now)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read who waits for the server", Err: err}
	}
	summaries := s.securitySummaries(ctx, ids, withSecurity)
	if err := cmp.Or(s.dropClones(ctx, hosts, now), s.hideConflicts(ctx, reach, hosts)); err != nil {
		return nil, err
	}
	views := make([]HostView, 0, len(hosts))
	for _, h := range hosts {
		v := hostView(h, now)
		if t := tags[h.ID]; len(t) > 0 {
			v.Tags = tagViews(t)
		}
		if v.Online {
			v.Usage, v.Preparing = usage[h.ID], preparing[h.ID]
		}
		v.Waiting = !v.Online && waiting[h.ID]
		if sum, ok := summaries[h.ID]; ok {
			v.Security = &sum
		}
		views = append(views, v)
	}
	return views, nil
}

// securitySummaries is best effort: a failure leaves the hosts
// without summaries rather than failing the list.
func (s *Service) securitySummaries(ctx context.Context, hostIDs []string, want bool) map[string]storage.ScanSummary {
	if !want {
		return nil
	}
	sums, err := s.db.SecurityScans().LatestSummariesForHosts(ctx, hostIDs)
	if err != nil {
		log.L.Warn("hosts.list: scan summary fetch failed", "hosts", len(hostIDs), "error", err.Error())
		return nil
	}
	return sums
}

func (s *Service) hostsRevision(ctx context.Context, c *Call, req *HostsRevisionRequest) (*HostsRevisionResult, error) {
	rev, seen, err := s.db.Hosts().HostListRevision(ctx, c.visible(), req.Project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
	}
	waiting, err := s.waitingHosts(ctx, c.visible(), req.Project, s.now())
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read who waits for the server", Err: err}
	}
	return &HostsRevisionResult{Rev: rev, Seen: seen, Reach: c.visible().Key(), Waiting: waiting}, nil
}

func (s *Service) hostFilters(ctx context.Context, c *Call, req *ProjectRequest) (*storage.HostFacets, error) {
	out, err := s.db.Hosts().Facets(ctx, c.visible(), req.Project, time.Now().Add(-HostOnlineWindow))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list host filters", Err: err}
	}
	return out, nil
}

func (s *Service) getHost(ctx context.Context, c *Call, _ *GetHostRequest) (*HostView, error) {
	views, err := s.hostViews(ctx, c.visible(), []*storage.Host{c.Host}, true, s.now())
	if err != nil {
		return nil, err
	}
	if views[0].Machine, err = s.machineView(ctx, c); err != nil {
		return nil, err
	}
	views[0].DuplicateAgent = s.links != nil && s.links.DuplicateAgent(c.Host.AgentID)
	return &views[0], nil
}

func (s *Service) listProcesses(ctx context.Context, c *Call, req *ListProcessesRequest) (*ListProcessesResult, error) {
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "live process list not configured")
	}
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	top := req.Limit
	if c.Caller.Origin.bounded() {
		top = uint32(boundedLimit(int(top), processPages))
	}
	sortBy := req.Sort
	if sortBy == "" {
		sortBy = "cpu"
	}
	resp, err := s.callAgent(ctx, c, agentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_ProcessList{ProcessList: &v2pb.ProcessListRequest{TopN: top, SortBy: sortBy}},
	}, false)
	if err != nil {
		return nil, err
	}
	pl := resp.GetProcessList()
	// No host is without processes, and the plugin does not say it when it
	// was refused to read them.
	if pl != nil && len(pl.Processes) == 0 {
		return nil, AgentError(cmp.Or(pl.Error, "the host listed no processes; its process list plugin may lack a permission"))
	}
	out := &ListProcessesResult{Raw: pl, Processes: []Process{}}
	if pl == nil {
		return out, nil
	}
	fixProcessTotal(pl, top)
	out.TotalCount = pl.TotalCount
	out.Truncated = uint32(len(pl.Processes)) < pl.TotalCount
	for _, p := range pl.Processes {
		out.Processes = append(out.Processes, Process{
			PID: p.Pid, PPID: p.Ppid, User: p.User, Name: p.Name, Cmdline: p.Cmdline,
			CPUPercent: p.CpuPercent, MemPercent: p.MemPercent, RSSBytes: p.RssBytes,
		})
	}
	return out, nil
}

// boundedLimit applies b to a requested limit (0 = default).
func boundedLimit(n int, b pageBounds) int {
	if n <= 0 {
		return b.def
	}
	if n > b.max {
		return b.max
	}
	return n
}

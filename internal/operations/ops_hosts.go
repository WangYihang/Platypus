package operations

import (
	"context"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// HostOnlineWindow is how recently a host must have been seen to
// count as online.
const HostOnlineWindow = 60 * time.Second

// HostOnline reports whether a host last seen at lastSeen is online
// at now.
func HostOnline(lastSeen, now time.Time) bool {
	return now.Sub(lastSeen) < HostOnlineWindow
}

// HostView is a host as operations return it.
type HostView struct {
	ID              string    `json:"id"`
	ProjectID       string    `json:"project_id"`
	Hostname        string    `json:"hostname,omitempty"`
	Alias           string    `json:"alias,omitempty"`
	OS              string    `json:"os,omitempty"`
	Platform        string    `json:"platform,omitempty"`
	PlatformVersion string    `json:"platform_version,omitempty"`
	Arch            string    `json:"arch,omitempty"`
	KernelVersion   string    `json:"kernel_version,omitempty"`
	PrimaryIP       string    `json:"primary_ip,omitempty"`
	AgentID         string    `json:"agent_id,omitempty"`
	AgentVersion    string    `json:"agent_version,omitempty"`
	ApprovalStatus  string    `json:"approval_status,omitempty"`
	Online          bool      `json:"online"`
	LastSeenAt      time.Time `json:"last_seen_at"`
	FirstSeenAt     time.Time `json:"first_seen_at"`
	// Tags are the host's tags, ordered by key (list_hosts only).
	Tags []HostTagView `json:"tags,omitempty" jsonschema:"Operator-set labels (key or key=value), ordered by key."`

	// For adapters that render more: the storage row and, when asked
	// for, the latest security scan summary.
	Row      *storage.Host        `json:"-"`
	Security *storage.ScanSummary `json:"-"`
}

func hostView(h *storage.Host, now time.Time) HostView {
	return HostView{
		ID: h.ID, ProjectID: h.ProjectID, Hostname: h.Hostname, Alias: h.PrimaryAlias,
		OS: h.OS, Platform: h.Platform, PlatformVersion: h.PlatformVersion, Arch: h.Arch,
		KernelVersion: h.KernelVersion, PrimaryIP: h.PrimaryIP, AgentID: h.AgentID,
		AgentVersion: h.BuildVersion, ApprovalStatus: string(h.ApprovalStatus),
		Online: HostOnline(h.LastSeenAt, now), LastSeenAt: h.LastSeenAt, FirstSeenAt: h.FirstSeenAt,
		Row: h,
	}
}

// ListHostsRequest lists live (not archived) hosts.
type ListHostsRequest struct {
	Project string   `json:"project,omitempty" jsonschema:"Project id. Omit to list hosts of every project you can see."`
	Online  *bool    `json:"online,omitempty" jsonschema:"Only hosts that are (true) or are not (false) online."`
	Query   string   `json:"query,omitempty" jsonschema:"Case-insensitive substring of hostname, alias, id, agent id, IP or OS."`
	Tags    []string `json:"tags,omitempty" jsonschema:"Only hosts carrying every one of these tags: key (any value) or key=value (exact value). Case-sensitive."`
	Cursor  string   `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous next_cursor."`
	Limit   int      `json:"limit,omitempty" jsonschema:"Page size (default 50, at most 200)."`
	// WithSecurity attaches each host's latest scan summary (HTTP).
	WithSecurity bool `json:"-"`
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

var (
	hostPages    = pageBounds{def: 50, max: 200}
	processPages = pageBounds{def: 50, max: 500}
)

func (s *Service) registerHosts() {
	s.ListHosts = define(s, Spec{
		Name:   "list_hosts",
		Action: authz.HostsRead,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "host.list", Reads: true},
	}, s.listHosts)
	s.HostsRevision = define(s, Spec{Name: "hosts_revision", Action: authz.HostsRead}, s.hostsRevision)
	s.GetHost = define(s, Spec{
		Name:   "get_host",
		Action: authz.HostsRead,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "host.get", Reads: true},
	}, s.getHost)
	s.ListProcesses = define(s, Spec{
		Name:   "list_processes",
		Action: authz.HostsRead,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "process.list", Reads: true},
	}, s.listProcesses)
}

func (s *Service) listHosts(ctx context.Context, c *Call, req *ListHostsRequest) (*ListHostsResult, error) {
	projects := c.Projects
	if req.Project != "" {
		projects = []string{req.Project}
	}
	tagFilters, err := ParseTagFilters(req.Tags)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var all []HostView
	for _, pid := range projects {
		views, err := s.projectHostViews(ctx, pid, tagFilters, req, now)
		if err != nil {
			return nil, err
		}
		all = append(all, views...)
	}
	if all == nil {
		all = []HostView{}
	}
	hosts, next, err := page(all, req.Cursor, req.Limit, hostPages, c.Caller.Origin.bounded())
	if err != nil {
		return nil, err
	}
	return &ListHostsResult{Hosts: hosts, NextCursor: next, Total: len(all)}, nil
}

// projectHostViews lists one project's hosts matching the request,
// with their tags and (when asked) security summaries attached.
func (s *Service) projectHostViews(ctx context.Context, pid string, tagFilters []storage.TagFilter, req *ListHostsRequest, now time.Time) ([]HostView, error) {
	// The tag filter runs in SQL, before the page is cut, so the
	// total and the cursors count only matching hosts.
	hosts, err := s.db.Hosts().ListByProjectTagged(ctx, pid, tagFilters)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list hosts", Err: err}
	}
	tags, err := s.db.HostAnnotations().TagsByProject(ctx, pid)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list host tags", Err: err}
	}
	summaries := s.securitySummaries(ctx, pid, req.WithSecurity)
	var views []HostView
	for _, h := range hosts {
		v := hostView(h, now)
		if !hostMatches(v, req) {
			continue
		}
		if t := tags[h.ID]; len(t) > 0 {
			v.Tags = tagViews(t)
		}
		if sum, ok := summaries[h.ID]; ok {
			v.Security = &sum
		}
		views = append(views, v)
	}
	return views, nil
}

// securitySummaries is best effort: a failure leaves the hosts
// without summaries rather than failing the list.
func (s *Service) securitySummaries(ctx context.Context, pid string, want bool) map[string]storage.ScanSummary {
	if !want {
		return nil
	}
	sums, err := s.db.SecurityScans().LatestSummariesForProject(ctx, pid)
	if err != nil {
		log.L.Warn("hosts.list: scan summary fetch failed", "project_id", pid, "error", err.Error())
		return nil
	}
	return sums
}

func hostMatches(v HostView, req *ListHostsRequest) bool {
	if req.Online != nil && v.Online != *req.Online {
		return false
	}
	q := strings.ToLower(req.Query)
	if q == "" {
		return true
	}
	for _, f := range []string{v.Hostname, v.Alias, v.ID, v.AgentID, v.PrimaryIP, v.OS, v.Platform} {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

func (s *Service) hostsRevision(ctx context.Context, _ *Call, req *HostsRevisionRequest) (*HostsRevisionResult, error) {
	rev, seen, err := s.db.Hosts().HostListRevision(ctx, req.Project)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list hosts", Err: err}
	}
	return &HostsRevisionResult{Rev: rev, Seen: seen}, nil
}

func (s *Service) getHost(_ context.Context, c *Call, _ *GetHostRequest) (*HostView, error) {
	v := hostView(c.Host, time.Now())
	return &v, nil
}

func (s *Service) listProcesses(ctx context.Context, c *Call, req *ListProcessesRequest) (*ListProcessesResult, error) {
	if s.links == nil {
		return nil, Errorf(KindUnsupported, "live process list not configured")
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
	resp, err := s.callAgent(ctx, agentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_ProcessList{ProcessList: &v2pb.ProcessListRequest{TopN: top, SortBy: sortBy}},
	}, false)
	if err != nil {
		return nil, err
	}
	pl := resp.GetProcessList()
	out := &ListProcessesResult{Raw: pl, Processes: []Process{}}
	if pl == nil {
		return out, nil
	}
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

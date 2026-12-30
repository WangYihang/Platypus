package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	_ "github.com/WangYihang/Platypus/pkg/proto/v2" // v2pb, in the annotations
)

// HostsHandler serves the per-project host routes. Its routes are thin
// adapters over the host operations (internal/operations); the
// inventory routes (host_inventory.go) still read the database
// themselves.
type HostsHandler struct {
	db       *storage.DB
	svc      *core.AgentLinkService
	hostJobs HostJobs
	settings *settings.Registry
	dist     *core.Distributor
	tasks    *operations.BulkTasks
	// rbac is that of the routes, set when they are registered.
	rbac *RBAC
	// ops serves the routes migrated to the operation layer.
	ops *operations.Service
}

// HostJobs starts the resumable jobs of scans and cancels those of an archived
// host (*resumable.Runner).
type HostJobs interface {
	operations.HostJobCanceller
	operations.ResumableRunner
}

func NewHostsHandler(db *storage.DB) *HostsHandler {
	h := &HostsHandler{db: db}
	h.buildOps()
	return h
}

// buildOps rebuilds the operation layer after a dependency changes.
func (h *HostsHandler) buildOps() {
	deps := operations.Deps{DB: h.db, Links: h.svc}
	if h.rbac != nil {
		deps = h.rbac.deps(h.svc)
	}
	deps.HostJobs, deps.Resumable, deps.Settings, deps.Distributor = h.hostJobs, h.hostJobs, h.settings, h.dist
	if h.tasks != nil {
		deps.BulkTasks = h.tasks
	}
	h.ops = operations.New(deps)
}

// WithAgentLinks attaches the live-link registry so GetSysInfo can
// reach the agent behind a host_id. Optional; routes that don't need
// live lookup keep working without it.
func (h *HostsHandler) WithAgentLinks(svc *core.AgentLinkService) *HostsHandler {
	h.svc = svc
	h.buildOps()
	return h
}

// WithSettings attaches the settings registry, which says how long
// reports and usage are kept. Optional.
func (h *HostsHandler) WithSettings(reg *settings.Registry) *HostsHandler {
	h.settings = reg
	h.buildOps()
	return h
}

// WithDistributor attaches what knows the current agent build, by which
// the list finds outdated hosts. Optional.
func (h *HostsHandler) WithDistributor(dist *core.Distributor) *HostsHandler {
	h.dist = dist
	h.buildOps()
	return h
}

// WithBulkTasks makes reports on tasks, the server's shared runner.
func (h *HostsHandler) WithBulkTasks(tasks *operations.BulkTasks) *HostsHandler {
	h.tasks = tasks
	h.buildOps()
	return h
}

// WithHostJobs attaches what runs the resumable jobs of the hosts. Optional.
func (h *HostsHandler) WithHostJobs(c HostJobs) *HostsHandler {
	h.hostJobs = c
	h.buildOps()
	return h
}

// hostResponse is a Host in the API, without the fields that are only for the
// server. System and hardware are from the last SysInfo of the agent.
type hostResponse struct {
	ID                  string `json:"id"`
	ProjectID           string `json:"project_id"`
	MachineID           string `json:"machine_id,omitempty"`
	Fingerprint         string `json:"fingerprint"`
	FingerprintFallback bool   `json:"fingerprint_fallback"`
	// MachineIDHolder is the host that has the machine id which the agent of
	// this one reported. Then machine_id is absent here.
	MachineIDHolder string `json:"machine_id_holder,omitempty"`
	// Machine is what tells the machine that the host runs on. Single host
	// only, not in the list.
	Machine      *operations.HostMachineView `json:"machine,omitempty"`
	Hostname     string                      `json:"hostname,omitempty"`
	PrimaryAlias string                      `json:"primary_alias,omitempty"`
	OS           string                      `json:"os,omitempty"`
	FirstSeenAt  time.Time                   `json:"first_seen_at"`
	LastSeenAt   time.Time                   `json:"last_seen_at"`
	// Online: approved, seen within hostOnlineWindow and with a link of
	// its agent open (operations.HostOnline), when the
	// response was made.
	// Clients use it rather than recomputing from LastSeenAt, which a
	// 304 from the list endpoint can leave stale while the host stays
	// online.
	Online bool `json:"online"`
	// Waiting: it has not connected again since the server stopped, and still
	// may. A minute after the first host is back it is offline.
	Waiting bool `json:"waiting,omitempty"`
	// LatencyMS is the round trip between the server and the agent, in
	// milliseconds, measured on the link with every heartbeat. Absent
	// while the host is offline or not measured yet. In the list it is at
	// most about two minutes old.
	LatencyMS *int64 `json:"latency_ms,omitempty"`
	// Usage is what the host used in the last minute recorded (#553), as
	// old as LatencyMS in the list. Absent while the host is offline or
	// its usage is not recorded.
	Usage *operations.HostUsageNow `json:"usage,omitempty"`
	// Preparing is there while the host gets its plugins, or lacks some that
	// could not be installed. Absent while the host is offline.
	Preparing *operations.HostPreparing `json:"preparing,omitempty"`
	// DuplicateAgent: two running agents share this host's identity (started
	// twice, or a copied data directory) and have kept cutting each other's
	// link in the last minutes. Single host only, not in the list.
	DuplicateAgent bool `json:"duplicate_agent,omitempty"`
	// ForwardsPorts: the agent is new enough for port forwarding and was
	// not started with --no-forwarding.
	ForwardsPorts bool `json:"forwards_ports"`
	// ServesSSH: the agent is new enough for ssh, scp and the like. Its
	// terminals plugin has to be there too.
	ServesSSH bool `json:"serves_ssh"`
	// TakesFiles: a file can be sent to it with others (files_send): it runs
	// Linux, and the agent is new enough.
	TakesFiles bool `json:"takes_files"`
	// LookOnly: the agent advertised that the host is set to look only
	// (docs/design/look-only.md), so it answers what looks and refuses all
	// that runs, writes, connects or installs. The web UI shows this and
	// leaves the host out of what it would refuse; the agent refuses
	// regardless of what the server knows.
	LookOnly bool `json:"look_only"`

	// A new host is pending unless its enrollment token approves by itself.
	ApprovalStatus    string     `json:"approval_status" enums:"pending,approved,rejected"`
	ApprovalDecidedAt *time.Time `json:"approval_decided_at,omitempty"`
	ApprovalDecidedBy string     `json:"approval_decided_by,omitempty"`

	// Archive metadata. Only ever set on rows from the archived
	// listing — the fleet list filters archived hosts out — so the
	// UI can treat a present archived_at as "this is an archived
	// row" without a second flag.
	ArchivedAt     *time.Time `json:"archived_at,omitempty"`
	ArchivedBy     string     `json:"archived_by,omitempty"`
	ArchivedReason string     `json:"archived_reason,omitempty"`
	ApprovalReason string     `json:"approval_reason,omitempty"`
	// Identity conflict: set on a host whose agent reported the machine
	// id, fingerprint, hardware ID or serial number (conflict_field) of
	// another host (conflict_host_id) bound to a different agent. Approve makes it a
	// new host; POST .../replace lets it take that host over. A host
	// that is approved already has it only while the other is offline.
	ConflictHostID string `json:"conflict_host_id,omitempty"`
	ConflictField  string `json:"conflict_field,omitempty" enums:"machine_id,fingerprint,hardware_id,serial_number"`

	AgentID         string       `json:"agent_id,omitempty"`
	Arch            string       `json:"arch,omitempty"`
	Platform        string       `json:"platform,omitempty"`
	PlatformFamily  string       `json:"platform_family,omitempty"`
	PlatformVersion string       `json:"platform_version,omitempty"`
	KernelVersion   string       `json:"kernel_version,omitempty"`
	CPUModel        string       `json:"cpu_model,omitempty"`
	NumCPU          int          `json:"num_cpu,omitempty"`
	MemTotalBytes   int64        `json:"mem_total_bytes,omitempty"`
	CurrentUser     string       `json:"current_user,omitempty"`
	Timezone        string       `json:"timezone,omitempty"`
	PrimaryIP       string       `json:"primary_ip,omitempty"`
	PrimaryIPInfo   *ipinfo.Info `json:"primary_ip_info,omitempty"`
	PrimaryMAC      string       `json:"primary_mac,omitempty"`
	BootTimeUnix    int64        `json:"boot_time_unix,omitempty"`

	// The address that the link of the agent comes from, which can be that of
	// another host or a proxy. public_ipv4 and public_ipv6 are the host's own.
	EgressIP       string       `json:"egress_ip,omitempty"`
	EgressIPInfo   *ipinfo.Info `json:"egress_ip_info,omitempty"`
	PublicIP       string       `json:"public_ip,omitempty"` // legacy single-family field
	PublicIPInfo   *ipinfo.Info `json:"public_ip_info,omitempty"`
	PublicIPv4     string       `json:"public_ipv4,omitempty"`
	PublicIPv4Info *ipinfo.Info `json:"public_ipv4_info,omitempty"`
	PublicIPv6     string       `json:"public_ipv6,omitempty"`
	PublicIPv6Info *ipinfo.Info `json:"public_ipv6_info,omitempty"`
	// All public addresses with how they were found; the first of a family is
	// the one above. Absent for agents from before v2.8.
	PublicAddresses []hostPublicAddress `json:"public_addresses,omitempty"`

	BuildVersion    string `json:"build_version,omitempty"`
	BuildCommit     string `json:"build_commit,omitempty"`
	BuildDate       string `json:"build_date,omitempty"`
	ProtocolVersion uint32 `json:"protocol_version,omitempty"`

	MachineType   string `json:"machine_type,omitempty"`
	ChassisType   string `json:"chassis_type,omitempty"`
	ProductVendor string `json:"product_vendor,omitempty"`
	ProductName   string `json:"product_name,omitempty"`
	BIOSVendor    string `json:"bios_vendor,omitempty"`
	BIOSVersion   string `json:"bios_version,omitempty"`
	GPUSummary    string `json:"gpu_summary,omitempty"`

	// Security scan summary, populated only on the List endpoint
	// (single batched query) so HostCard renders the indicator
	// without an N+1 fan-out. Absent (nil pointer) = host has never
	// been scanned; UI distinguishes that from "scanned, all clean"
	// (counts present, all zero).
	SecuritySeverityCounts *storage.SeverityCounts `json:"security_severity_counts,omitempty"`
	SecurityScannedAtUnix  int64                   `json:"security_scanned_at_unix,omitempty"`
	// Tags are the host's tags, ordered by key (list only).
	Tags []operations.HostTagView `json:"tags,omitempty"`
}

type hostPublicAddress struct {
	IP string `json:"ip"`
	// The server saw it, a STUN server or a website said it.
	Source string `json:"source" enums:"link,stun,website"`
	// The STUN server or website; absent for the Platypus server.
	By   string      `json:"by,omitempty"`
	Info ipinfo.Info `json:"info"`
}

func publicAddresses(h *storage.Host) []hostPublicAddress {
	out := make([]hostPublicAddress, 0, len(h.PublicAddresses))
	for _, a := range h.PublicAddresses {
		out = append(out, hostPublicAddress{IP: a.IP, Source: a.Source, By: a.By, Info: ipinfo.Lookup(a.IP)})
	}
	return out
}

func toHostResponse(h *storage.Host) hostResponse {
	var primaryInfo *ipinfo.Info
	if h.PrimaryIP != "" {
		info := ipinfo.Lookup(h.PrimaryIP)
		primaryInfo = &info
	}
	var egressInfo *ipinfo.Info
	if h.EgressIP != "" {
		info := ipinfo.Lookup(h.EgressIP)
		egressInfo = &info
	}
	var publicInfo *ipinfo.Info
	if h.PublicIP != "" {
		info := ipinfo.Lookup(h.PublicIP)
		publicInfo = &info
	}
	var publicV4Info *ipinfo.Info
	if h.PublicIPv4 != "" {
		info := ipinfo.Lookup(h.PublicIPv4)
		publicV4Info = &info
	}
	var publicV6Info *ipinfo.Info
	if h.PublicIPv6 != "" {
		info := ipinfo.Lookup(h.PublicIPv6)
		publicV6Info = &info
	}
	return hostResponse{
		ForwardsPorts:       plugincompat.Resolve(h.AgentSupport).HasFeature(plugincompat.FeatureTCPConnect),
		ServesSSH:           plugincompat.Resolve(h.AgentSupport).HasFeature(plugincompat.FeatureSSH),
		TakesFiles:          operations.TakesFiles(h),
		LookOnly:            plugincompat.Resolve(h.AgentSupport).HasFeature(plugincompat.FeatureLookOnly),
		ID:                  h.ID,
		ProjectID:           h.ProjectID,
		MachineID:           h.MachineID,
		Fingerprint:         h.Fingerprint,
		FingerprintFallback: h.FingerprintFallback,
		MachineIDHolder:     h.MachineIDHolder(),
		Hostname:            h.Hostname,
		PrimaryAlias:        h.PrimaryAlias,
		OS:                  h.OS,
		FirstSeenAt:         h.FirstSeenAt,
		LastSeenAt:          h.LastSeenAt,
		Online:              operations.HostOnline(h, time.Now()),
		AgentID:             h.AgentID,
		Arch:                h.Arch,
		Platform:            h.Platform,
		PlatformFamily:      h.PlatformFamily,
		PlatformVersion:     h.PlatformVersion,
		KernelVersion:       h.KernelVersion,
		CPUModel:            h.CPUModel,
		NumCPU:              h.NumCPU,
		MemTotalBytes:       h.MemTotalBytes,
		CurrentUser:         h.CurrentUser,
		Timezone:            h.Timezone,
		PrimaryIP:           h.PrimaryIP,
		PrimaryIPInfo:       primaryInfo,
		PrimaryMAC:          h.PrimaryMAC,
		BootTimeUnix:        h.BootTimeUnix,
		EgressIP:            h.EgressIP,
		EgressIPInfo:        egressInfo,
		PublicIP:            h.PublicIP,
		PublicIPInfo:        publicInfo,
		PublicIPv4:          h.PublicIPv4,
		PublicIPv4Info:      publicV4Info,
		PublicIPv6:          h.PublicIPv6,
		PublicIPv6Info:      publicV6Info,
		PublicAddresses:     publicAddresses(h),
		BuildVersion:        h.BuildVersion,
		BuildCommit:         h.BuildCommit,
		BuildDate:           h.BuildDate,
		ProtocolVersion:     h.ProtocolVersion,
		MachineType:         h.MachineType,
		ChassisType:         h.ChassisType,
		ProductVendor:       h.ProductVendor,
		ProductName:         h.ProductName,
		BIOSVendor:          h.BIOSVendor,
		BIOSVersion:         h.BIOSVersion,
		GPUSummary:          h.GPUSummary,
		ApprovalStatus:      string(h.ApprovalStatus),
		ApprovalDecidedAt:   h.ApprovalDecidedAt,
		ApprovalDecidedBy:   h.ApprovalDecidedBy,
		ArchivedAt:          h.ArchivedAt,
		ArchivedBy:          h.ArchivedBy,
		ArchivedReason:      h.ArchivedReason,
		ConflictHostID:      h.ConflictHostID,
		ConflictField:       h.ConflictField,
		ApprovalReason:      h.ApprovalReason,
	}
}

// List handles GET /projects/:pid/hosts. The list_hosts operation
// refuses non-members (403) before anything is read.
//
// The list is filtered, ordered and paged in SQL, so a page
// costs the same however large the fleet is; one extra query merges the
// page's security-scan summaries. Hosts without a scan keep nil counts,
// so the UI stays honest about "never scanned" vs "scanned and clean".
//
// A request whose If-None-Match names the current ETag gets 304 with no
// body, after two small queries and without loading the hosts (see
// hostListUnchanged). The ETag is computed before the rows are read, so a
// change racing the request can only make the next poll refetch, never
// hide a change behind a 304.
//
// @Summary     List a project's hosts
// @Description One page of the project's live (unarchived) hosts, with their tags
// @Description and latest security-scan summary, in hostname order unless sort says
// @Description otherwise; ties are in hostname order. A page
// @Description holds limit hosts (default 50, at most 200); pass next_cursor
// @Description back as cursor for the next page (absent on the last page), with the
// @Description same filters and order.
// @Description total counts the matching hosts over all pages.
// @Description Repeat tag to filter: tag=key keeps hosts
// @Description with that tag (any value), tag=key=value those with exactly that
// @Description value; several tags mean all of them. Keys and values match as
// @Description stored (case-sensitive). The other filters may be repeated too and
// @Description keep the hosts with any of the values; hosts/filters lists the values.
// @Description Sorting by last_seen puts all online hosts together, as they were
// @Description when the first page was read. Answers 304 when If-None-Match names the
// @Description current ETag. Needs hosts:read.
// @ID          list_hosts
// @Tags        hosts
// @Produce     json
// @Param       pid           path  string   true  "Project ID"
// @Param       tag           query []string false "Tag filter, key or key=value (repeatable; all must match)" collectionFormat(multi)
// @Param       q             query string   false "Case-insensitive substring of hostname, alias, id, agent id, primary IP, OS or platform; with inventory:secrets also of the hardware ID and serial number"
// @Param       status        query []string false "online, offline, pending or rejected (repeatable)" collectionFormat(multi)
// @Param       os            query []string false "Platform, or the OS of a host without one, such as ubuntu (repeatable)" collectionFormat(multi)
// @Param       machine_type  query []string false "Machine type, such as vm (repeatable)" collectionFormat(multi)
// @Param       agent         query string   false "outdated keeps the hosts agent_upgrades/summary lists; such a page has no ETag" Enums(outdated)
// @Param       machine       query string   false "shared keeps the hosts whose machine has several hosts, at most one of them online" Enums(shared)
// @Param       place         query string   false "Keep the hosts at this place: an id of hosts/places, or no_address or unknown"
// @Param       sort          query string   false "Order by this column (default hostname)" Enums(hostname, os, first_seen, last_seen, cpu, memory)
// @Param       desc          query bool     false "Reverse the order"
// @Param       limit         query int      false "Page size (default 50, max 200)"
// @Param       cursor        query string   false "next_cursor of the previous page"
// @Success     200 {object} hostListResponse
// @Success     304 "unchanged since the ETag in If-None-Match"
// @Failure     400 {object} errorJSON "invalid filter, sort, limit or cursor"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts [get]
func (h *HostsHandler) List(c *gin.Context) {
	page := listPage(c)
	limit, err := page.Size()
	if err != nil {
		writeError(c, err)
		return
	}
	pid := c.Param("pid")
	// Which agents are outdated changes with a release, which the ETag
	// does not cover.
	if c.Query("agent") == "" && h.hostListUnchanged(c, pid) {
		return
	}
	res, err := h.ops.ListHosts.Do(c.Request.Context(), restCaller(c), &operations.ListHostsRequest{
		Project: pid, Tags: c.QueryArray("tag"), Query: c.Query("q"),
		States: c.QueryArray("status"), Platforms: c.QueryArray("os"),
		MachineTypes: c.QueryArray("machine_type"), Agent: c.Query("agent"), SharedMachine: c.Query("machine") != "", Place: c.Query("place"),
		Sort: c.Query("sort"), Desc: queryBool(c, "desc"),
		WithSecurity: true, Limit: limit, Cursor: page.Cursor,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]hostResponse, 0, len(res.Hosts))
	for _, v := range res.Hosts {
		out = append(out, hostViewResponse(v))
	}
	c.JSON(http.StatusOK, hostListResponse{Hosts: out, NextCursor: res.NextCursor, Total: res.Total})
}

// hostViewResponse is a host with its tags and its latest scan summary.
func hostViewResponse(v operations.HostView) hostResponse {
	row := toHostResponse(v.Row)
	row.Online, row.Waiting, row.LatencyMS, row.Usage = v.Online, v.Waiting, v.LatencyMS, v.Usage
	row.Preparing = v.Preparing
	row.Tags = v.Tags
	row.DuplicateAgent, row.Machine = v.DuplicateAgent, v.Machine
	if v.Security != nil {
		counts := v.Security.Counts
		row.SecuritySeverityCounts = &counts
		row.SecurityScannedAtUnix = v.Security.StartedAtUnix
	}
	return row
}

// hostListResponse is the GET /projects/:pid/hosts body: one page.
type hostListResponse struct {
	Hosts []hostResponse `json:"hosts"`
	// NextCursor is the cursor of the next page; absent on the last.
	NextCursor string `json:"next_cursor,omitempty"`
	// Total counts the matching hosts over all pages.
	Total int `json:"total"`
}

// Filters handles GET /projects/:pid/hosts/filters. It revalidates like
// List.
//
// @Summary     List what a project's hosts can be filtered by
// @Description The values of the status, os, machine_type and tag filters of the host
// @Description list, with the number of hosts that have each. Hosts waiting for
// @Description approval count in status only. At most the 200 most common values per
// @Description filter, the most common first. Answers 304 when If-None-Match names the
// @Description current ETag. Needs hosts:read.
// @ID          host_filters
// @x-web-ui    true
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} storage.HostFacets
// @Success     304 "unchanged since the ETag in If-None-Match"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/filters [get]
func (h *HostsHandler) Filters(c *gin.Context) {
	pid := c.Param("pid")
	if h.hostListUnchanged(c, pid) {
		return
	}
	res, err := h.ops.HostFilters.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: pid})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// Places handles GET /projects/:pid/hosts/places. Its ETag is of the answer
// itself: alerts, and what the caller may see of them, change it without the
// revision of the host list.
//
// @Summary     List where a project's hosts are
// @Description The places of the project's hosts by their public address, those with
// @Description the most hosts first, for a map. Hosts waiting for approval are left
// @Description out. A place comes from the ip2region database and is approximate:
// @Description precision says whether its city, province or only country is known, and
// @Description a host behind a proxy or VPN is at its exit. The hosts of a place are
// @Description listed by hosts?place=<id>. alerts counts the open alerts of the hosts of a
// @Description place, of the kinds that the caller may read, and worst_alert is their highest
// @Description severity; a muted alert is open, an acknowledged one is not. through_others counts
// @Description the hosts that are connected through another one. no_address counts the hosts without a
// @Description public address, unknown those with one the database does not place;
// @Description database is false when the server has no location database. Answers
// @Description 304 when If-None-Match names the current ETag. Needs hosts:read.
// @ID          host_places
// @x-web-ui    true
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.HostPlacesResult
// @Success     304 "unchanged since the ETag in If-None-Match"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/places [get]
func (h *HostsHandler) Places(c *gin.Context) {
	res, err := h.ops.HostPlaces.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	body, err := json.Marshal(res)
	if err != nil {
		writeError(c, err)
		return
	}
	sum := sha256.Sum256(body)
	if notModified(c, `"hp-`+hex.EncodeToString(sum[:12])+`"`) {
		return
	}
	c.Data(http.StatusOK, gin.MIMEJSON+"; charset=utf-8", body)
}

// Get handles GET /projects/:pid/hosts/:hid. A host in project A must not
// be reachable via project B's URL — the get_host operation looks the
// host up within :pid and answers 404 otherwise.
//
// @Summary     Get a host
// @Description What the server knows of the host; it need not be connected. Needs
// @Description hosts:read.
// @ID          get_host
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} hostResponse
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid} [get]
func (h *HostsHandler) Get(c *gin.Context) {
	v, err := h.ops.GetHost.Do(c.Request.Context(), restCaller(c), &operations.GetHostRequest{
		HostTarget: restHostTarget(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, hostViewResponse(*v))
}

// GetSysInfo handles GET /projects/:pid/hosts/:hid/sysinfo and
// proxies a live SysInfo RPC through to the agent currently holding
// this host's agent_id. Responses are the raw v2pb.SysInfoResponse
// JSON so the Web UI gets exactly the shape the agent produced —
// no server-side flattening. When the agent is offline the caller
// gets 404 with "agent not connected" so the UI can fall back to
// the cached hostResponse fields. Viewer role is sufficient: this
// is read-only instrumentation, same tier as the host row itself.
//
// @Summary     Read system information of a host
// @Description What the agent reports now: hardware, system, load and addresses. For a
// @Description host that is offline, get the host: it has the last known values. Needs
// @Description hosts:read.
// @ID          host_sysinfo
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} v2pb.SysInfoResponse
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such host in the project, or its agent is offline"
// @Failure     502 {object} errorJSON "the agent failed or lacks the plugin"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/sysinfo [get]
func (h *HostsHandler) GetSysInfo(c *gin.Context) {
	start := time.Now()
	log.L.Info("http_sysinfo_enter",
		"project_id", c.Param("pid"),
		"host_id", c.Param("hid"),
	)
	defer func() {
		log.L.Info("http_sysinfo_exit",
			"project_id", c.Param("pid"),
			"host_id", c.Param("hid"),
			"status", c.Writer.Status(),
			"elapsed_ms", time.Since(start).Milliseconds(),
		)
	}()
	res, err := h.ops.HostSysInfo.Do(c.Request.Context(), restCaller(c), &operations.SysInfoRequest{
		HostTarget: restHostTarget(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res.Raw)
}

// GetProcesses handles GET /projects/:pid/hosts/:hid/processes and
// proxies a live ProcessList RPC through to the connected agent. The
// response body is the raw v2pb.ProcessListResponse so the Web UI
// sees exactly the shape the agent produced — see GetSysInfo for the
// same design rationale. Query parameters:
//
//	top   — 0 or absent = as many as the 500-row cap allows
//	sort  — "cpu" (default) | "mem" | "rss" | "pid"
//
// Viewer role is sufficient: process enumeration is read-only and
// already lets operators see what's running via the Terminal tab.
//
// @Summary     List the processes of a host
// @Description What the agent reports now, at most 500 processes. Needs hosts:read.
// @ID          list_processes
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       top query int false "Only this many (default and most 500)"
// @Param       sort query string false "Order (default cpu)" Enums(cpu, mem, rss, pid)
// @Success     200 {object} v2pb.ProcessListResponse
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such host in the project, or its agent is offline"
// @Failure     502 {object} errorJSON "the agent failed or lacks the plugin"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/processes [get]
func (h *HostsHandler) GetProcesses(c *gin.Context) {
	start := time.Now()
	var topN uint32
	if s := c.Query("top"); s != "" {
		if n, err := strconv.ParseUint(s, 10, 32); err == nil {
			topN = uint32(n)
		}
	}
	sortBy := c.DefaultQuery("sort", "cpu")
	log.L.Info("http_processes_enter",
		"project_id", c.Param("pid"),
		"host_id", c.Param("hid"),
		"top", topN,
		"sort", sortBy,
	)
	var returned int
	var totalCount uint32
	defer func() {
		log.L.Info("http_processes_exit",
			"project_id", c.Param("pid"),
			"host_id", c.Param("hid"),
			"status", c.Writer.Status(),
			"returned", returned,
			"total_count", totalCount,
			"elapsed_ms", time.Since(start).Milliseconds(),
		)
	}()

	res, err := h.ops.ListProcesses.Do(c.Request.Context(), restCaller(c), &operations.ListProcessesRequest{
		HostTarget: restHostTarget(c),
		Sort:       sortBy,
		Limit:      topN,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	pl := res.Raw
	if pl != nil {
		returned = len(pl.Processes)
		totalCount = pl.TotalCount
	}
	c.JSON(http.StatusOK, pl)
}

// approvalDecisionRequest is the JSON body for Approve / Reject. The
// reason field is free-form and lands in the activity meta + the
// hosts.approval_reason column for audit. Empty is fine.
type approvalDecisionRequest struct {
	Reason string `json:"reason,omitempty"`
}

// restHostTarget names the host of a /projects/:pid/hosts/:hid route.
func restHostTarget(c *gin.Context) operations.HostTarget {
	return operations.HostTarget{Project: c.Param("pid"), HostID: c.Param("hid")}
}

// hostRows writes a list of host rows as {"hosts": [...]}.
func hostRows(c *gin.Context, res *operations.HostRows, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]hostResponse, 0, len(res.Hosts))
	for _, host := range res.Hosts {
		out = append(out, toHostResponse(host))
	}
	c.JSON(http.StatusOK, paged(gin.H{"hosts": out}, res.NextCursor))
}

// ListPendingApprovals handles GET /projects/:pid/hosts/pending. Returns
// hosts in the project still awaiting admin approval, oldest first so
// the operator works through the queue in arrival order. Surfaces
// fingerprint + reported OS / IP so an admin can sanity-check "is
// this expected?" before clicking Approve.
//
// @Summary     List hosts that wait for approval
// @Description Needs hosts:read.
// @ID          list_pending_hosts
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} object{hosts=[]hostResponse,next_cursor=string}
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/pending [get]
func (h *HostsHandler) ListPendingApprovals(c *gin.Context) {
	res, err := h.ops.ListPendingHosts.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	hostRows(c, res, err)
}

// PendingApprovalCount handles GET /projects/:pid/hosts/pending/count.
// Cheap COUNT(*) for the top-bar badge — separate endpoint so the
// frontend doesn't pay the full row scan + JSON marshal cost on every
// poll.
//
// @Summary     Count hosts that wait for approval
// @Description Needs hosts:read.
// @ID          count_pending_hosts
// @x-web-ui    true
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} object{pending=int}
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/pending/count [get]
func (h *HostsHandler) PendingApprovalCount(c *gin.Context) {
	res, err := h.ops.CountPendingHosts.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"pending": res.N})
}

// Summary handles GET /projects/:pid/hosts/summary: the hosts counted
// by presence, with the names of a few that need attention. Backs the
// dashboard.
//
// @Summary     Count a project's hosts by presence
// @Description The project's live (unarchived) hosts: how many are approved,
// @Description online, offline and waiting for approval. recently_offline counts
// @Description the offline hosts seen in the last recently_offline_days days. Up to
// @Description three of those, the longest away first, and up to three pending
// @Description hosts, oldest first, are named. Needs hosts:read.
// @ID          host_summary
// @x-web-ui    true
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.HostSummary
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/summary [get]
func (h *HostsHandler) Summary(c *gin.Context) {
	res, err := h.ops.HostSummary.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// ListArchived handles GET /projects/:pid/hosts/archived — the view an
// operator opens to find something to restore. Paged: ?limit=
// (default 50, at most 200) hosts, most recently archived first, and
// next_cursor, passed back as ?cursor=, for the next page.
//
// @Summary     List archived hosts
// @Description Needs hosts:read.
// @ID          list_archived_hosts
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} object{hosts=[]hostResponse,next_cursor=string}
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/archived [get]
func (h *HostsHandler) ListArchived(c *gin.Context) {
	res, err := h.ops.ListArchivedHosts.Do(c.Request.Context(), restCaller(c), &operations.ListArchivedHostsRequest{
		Project: c.Param("pid"), ListPage: listPage(c),
	})
	hostRows(c, res, err)
}

// hostDecision adapts a host lifecycle route to op. The body is
// optional: a button click sends none. status is the reply on success.
func hostDecision(c *gin.Context, op *operations.Op[operations.HostDecisionRequest, operations.Done], status string) {
	if _, ok := decideHost(c, op); ok {
		c.JSON(http.StatusOK, gin.H{"status": status})
	}
}

// decideHost runs op on the host of the route, and answers if it fails.
func decideHost[T any](c *gin.Context, op *operations.Op[operations.HostDecisionRequest, T]) (*T, bool) {
	var body approvalDecisionRequest
	_ = c.ShouldBindJSON(&body)
	res, err := op.Do(c.Request.Context(), restCaller(c), &operations.HostDecisionRequest{
		HostTarget: restHostTarget(c),
		Reason:     body.Reason,
	})
	if err != nil {
		writeError(c, err)
	}
	return res, err == nil
}

// Approve handles POST /projects/:pid/hosts/:hid/approve. Flips the
// host from `pending` (or `rejected` — admins can change their mind)
// to `approved` and stamps the decision metadata. The next agent link
// attempt will succeed.
//
// @Summary     Approve a host
// @Description Its agent may connect from now on. A rejected host can be approved too.
// @Description Needs hosts:manage.
// @ID          approve_host
// @Tags        hosts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       body body approvalDecisionRequest false "A reason for the activity log"
// @Success     200 {object} object{status=string}
// @Failure     403 {object} deniedJSON "missing hosts:manage"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/approve [post]
func (h *HostsHandler) Approve(c *gin.Context) {
	hostDecision(c, h.ops.ApproveHost, "approved")
}

// replaceHostRequest is the JSON body of Replace: the host the pending
// host conflicts with, named again so a stale page cannot replace a
// host the admin did not see, and an optional reason.
type replaceHostRequest struct {
	ReplaceHostID string `json:"replace_host_id" example:"b7e2d940-1c5f-4a38-8d06-95f3a2c7e61b"`
	Reason        string `json:"reason,omitempty"`
}

// Replace handles POST /projects/:pid/hosts/:hid/replace. :hid is a
// host marked as conflicting with replace_host_id; its agent takes that
// host's row over (id, name, tags and history stay), its own row is
// removed, and the old agent's certificates are revoked and its link
// closed. The alternative decision is Approve, which keeps
// both hosts.
//
// @Summary     Let a new host take over an old one
// @Description For a host that is marked as conflicting with replace_host_id: its agent
// @Description takes over the id, name, tags and history of that host, the certificates
// @Description of the old agent are revoked, and the entry of the new host goes away.
// @Description If the new host works already, its sessions, recordings, transfers and jobs
// @Description move along, and the rest of its data is deleted; its connection closes
// @Description once. To keep both, approve the host. Needs hosts:manage.
// @ID          replace_host
// @Tags        hosts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       body body replaceHostRequest true "The host to take over"
// @Success     200 {object} object{status=string,host=hostResponse,removed_host_id=string}
// @Failure     400 {object} errorJSON "invalid body or no replace_host_id"
// @Failure     403 {object} deniedJSON "missing hosts:manage"
// @Failure     404 {object} errorJSON "no such project or host"
// @Failure     409 {object} errorJSON "the hosts are not marked as conflicting, the host to take over is online, or a task is not finished"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/replace [post]
func (h *HostsHandler) Replace(c *gin.Context) {
	var body replaceHostRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	res, err := h.ops.ReplaceHost.Do(c.Request.Context(), restCaller(c), &operations.ReplaceHostRequest{
		HostTarget: restHostTarget(c), ReplaceHostID: body.ReplaceHostID, Reason: body.Reason,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "replaced", "host": toHostResponse(res.Host), "removed_host_id": res.RemovedHostID})
}

// Reject handles POST /projects/:pid/hosts/:hid/reject. Flips the host
// to `rejected`. The agent's open WS link (if any) stays up — operators
// who want a hard kick should also revoke the cert via the existing
// /pat-tokens admin surface; the link gate will refuse the next
// reconnect.
//
// @Summary     Reject a host
// @Description Its agent may not connect again. A connection that is open stays open;
// @Description revoke the certificate to end it. Needs hosts:manage.
// @ID          reject_host
// @Tags        hosts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       body body approvalDecisionRequest false "A reason for the activity log"
// @Success     200 {object} object{status=string}
// @Failure     403 {object} deniedJSON "missing hosts:manage"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/reject [post]
func (h *HostsHandler) Reject(c *gin.Context) {
	hostDecision(c, h.ops.RejectHost, "rejected")
}

// Archive handles DELETE /projects/:pid/hosts/:hid. Soft delete: the
// host drops out of the fleet list and the approval queue, and
// everything that references it — recordings, security scans, config
// audits, transfers — is untouched. Archiving an archived host is a
// no-op, so a double click gets 200 rather than a puzzle.
//
// It is deliberately not a cascade. Those references are the record
// that a machine was reachable, was scanned, and was non-compliant on
// a given date; an operator clearing a stale row off a list is not
// making a retention decision, and should not be able to destroy that
// by accident. Reversible via Restore.
//
// @Summary     Archive a host
// @Description Takes the host out of the lists. Its recordings, scans and transfers stay,
// @Description and it can be restored. Archiving it again changes nothing. Needs
// @Description hosts:manage.
// @ID          archive_host
// @Tags        hosts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       body body approvalDecisionRequest false "A reason for the activity log"
// @Success     200 {object} object{status=string}
// @Failure     403 {object} deniedJSON "missing hosts:manage"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid} [delete]
func (h *HostsHandler) Archive(c *gin.Context) {
	hostDecision(c, h.ops.ArchiveHost, "archived")
}

// Restore handles POST /projects/:pid/hosts/:hid/restore, undoing an
// Archive. Note that a re-enrolling agent un-archives its own host, so
// this is for rows whose machine is gone or offline.
//
// @Summary     Restore an archived host
// @Description Needs hosts:manage.
// @ID          restore_host
// @Tags        hosts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       body body approvalDecisionRequest false "A reason for the activity log"
// @Success     200 {object} object{status=string}
// @Failure     403 {object} deniedJSON "missing hosts:manage"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/restore [post]
func (h *HostsHandler) Restore(c *gin.Context) {
	hostDecision(c, h.ops.RestoreHost, "restored")
}

// Stop handles POST /projects/:pid/hosts/:hid/stop.
//
// @Summary     Stop the agent of a host
// @Description The agent ends and does not start by itself again, also after a reboot.
// @Description Its files stay. The answer has the command that starts it, to be run
// @Description on the host. An agent that something else on the host would start again,
// @Description such as a container, is not stopped (409, with supervisor). Needs hosts:manage.
// @ID          stop_agent
// @Tags        hosts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       body body approvalDecisionRequest false "A reason for the activity log"
// @Success     200 {object} operations.StoppedAgent
// @Failure     403 {object} deniedJSON "missing hosts:manage"
// @Failure     404 {object} errorJSON "no such project or host, or the host is offline"
// @Failure     409 {object} supervisedJSON "it would be started again, is too old, or is being upgraded"
// @Failure     502 {object} errorJSON "the agent failed"
// @Failure     504 {object} errorJSON "the agent did not answer; it may have ended"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/stop [post]
func (h *HostsHandler) Stop(c *gin.Context) {
	if res, ok := decideHost(c, h.ops.StopAgent); ok {
		c.JSON(http.StatusOK, res)
	}
}

// Remove handles POST /projects/:pid/hosts/:hid/remove.
//
// @Summary     Remove a host and its agent
// @Description The agent deletes what it made on the host and ends. Its certificates are
// @Description revoked and the host is archived, also when the agent is offline or too old
// @Description to clean up: agent says so. left names what is still on the host. The host's
// @Description history stays. Needs hosts:manage.
// @ID          remove_host
// @Tags        hosts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       body body approvalDecisionRequest false "A reason for the activity log"
// @Success     200 {object} operations.RemovedHost
// @Failure     403 {object} deniedJSON "missing hosts:manage"
// @Failure     404 {object} errorJSON "no such project or host"
// @Failure     409 {object} errorJSON "the agent is being upgraded; nothing was changed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/remove [post]
func (h *HostsHandler) Remove(c *gin.Context) {
	if res, ok := decideHost(c, h.ops.RemoveHost); ok {
		c.JSON(http.StatusOK, res)
	}
}

// RegisterV1HostsRoutes mounts the hosts of a project. The routes only
// authenticate, their operations decide.
func RegisterV1HostsRoutes(engine *gin.Engine, h *HostsHandler, rbac *RBAC) {
	h.rbac = rbac
	h.buildOps()
	hosts := engine.Group("/api/v1/projects/:pid/hosts")
	hosts.Use(rbac.RequireAuth())
	{
		hosts.GET("", h.List)
		hosts.GET("/summary", h.Summary)
		hosts.GET("/filters", h.Filters)
		hosts.GET("/places", h.Places)
		hosts.GET("/pending", h.ListPendingApprovals)
		hosts.GET("/pending/count", h.PendingApprovalCount)
		// Literal segment before /:hid so gin matches it as a listing
		// rather than a host called "archived".
		hosts.GET("/archived", h.ListArchived)
		hosts.GET("/:hid", h.Get)
		hosts.GET("/:hid/sysinfo", h.GetSysInfo)
		hosts.GET("/:hid/processes", h.GetProcesses)
		hosts.GET("/:hid/control-proof", h.GetHostControlProof)
		hosts.POST("/:hid/control-proof/rotate", h.RotateHostControlProof)
		hosts.POST("/:hid/approve", h.Approve)
		hosts.POST("/:hid/reject", h.Reject)
		hosts.POST("/:hid/replace", h.Replace)
		hosts.DELETE("/:hid", h.Archive)
		hosts.POST("/:hid/restore", h.Restore)
		hosts.POST("/:hid/stop", h.Stop)
		hosts.POST("/:hid/remove", h.Remove)
	}

	registerHostSecurityScanRoutes(engine, h, rbac)
	registerInventoryRoutes(engine, h, rbac)
	registerHostAnnotationRoutes(engine, h, rbac)
}

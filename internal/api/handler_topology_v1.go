package api

import (
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TopologyHandler serves the per-project snapshot of the Topology page,
// over the topology operations: the hosts with their open sessions, which
// of them are online, and the traffic of their links.
type TopologyHandler struct {
	db *storage.DB
	// ops is nil without persistence.
	ops *operations.Service
}

// NewTopologyHandler wires in the storage handle.
// db may be nil when the server is started without persistence; the
// endpoints then degrade to empty responses.
func NewTopologyHandler(db *storage.DB) *TopologyHandler {
	h := &TopologyHandler{db: db}
	if db != nil {
		h.ops = operations.New(operations.Deps{DB: db})
	}
	return h
}

// WithAgentLinks lets the handler tell the traffic of the agents' links. The
// settings say how often usage is recorded; without them it is each minute.
func (h *TopologyHandler) WithAgentLinks(links *core.AgentLinkService, reg *settings.Registry) *TopologyHandler {
	if h.db != nil {
		h.ops = operations.New(operations.Deps{DB: h.db, Links: links, Settings: reg})
	}
	return h
}

// topologySnapshot is the JSON payload the Fleet graph view consumes.
// Field naming mirrors the TypeScript TopologySnapshot exactly so a
// rename on either side surfaces at compile time.
type topologySnapshot struct {
	GeneratedAt string            `json:"generated_at"`
	ProjectID   string            `json:"project_id"`
	Machines    []topologyMachine `json:"machines"`
	Nodes       []topologyNode    `json:"mesh_nodes"`
	Links       []topologyLink    `json:"links"`
}

type topologySysInfo struct {
	KernelVersion   string   `json:"kernel_version,omitempty"`
	OSDistribution  string   `json:"os_distribution,omitempty"`
	Platform        string   `json:"platform,omitempty"`
	PlatformVersion string   `json:"platform_version,omitempty"`
	CPUPercent      *float64 `json:"cpu_percent,omitempty"`
	MemPercent      *float64 `json:"mem_percent,omitempty"`
	MemTotalBytes   int64    `json:"mem_total_bytes,omitempty"`
	MemUsedBytes    int64    `json:"mem_used_bytes,omitempty"`
	UptimeSeconds   int64    `json:"uptime_seconds,omitempty"`
	SampledAtUnix   int64    `json:"sampled_at_unix,omitempty"`
}

type topologySession struct {
	ID             string       `json:"id"`
	Hash           string       `json:"hash,omitempty"`
	User           string       `json:"user,omitempty"`
	RemoteAddr     string       `json:"remote_addr,omitempty"`
	RemoteInfo     *ipinfo.Info `json:"remote_info,omitempty"`
	Version        string       `json:"version,omitempty"`
	ConnectedAt    string       `json:"connected_at"`
	DisconnectedAt string       `json:"disconnected_at,omitempty"`
	Active         bool         `json:"active"`
}

type topologyMachine struct {
	HostID    string `json:"host_id"`
	ProjectID string `json:"project_id"`
	Hostname  string `json:"hostname,omitempty"`
	// PrimaryAlias, Online and ApprovalStatus are those of the host list.
	PrimaryAlias string `json:"primary_alias,omitempty"`
	Online       bool   `json:"online"`
	// Waiting: it is not online as the server had stopped, and has a minute to
	// connect again from when the first host was back.
	Waiting        bool             `json:"waiting,omitempty"`
	ApprovalStatus string           `json:"approval_status" enums:"approved,pending,rejected"`
	MachineID      string           `json:"machine_id,omitempty"`
	OS             string           `json:"os,omitempty"`
	Fingerprint    string           `json:"fingerprint"`
	FirstSeenAt    string           `json:"first_seen_at"`
	LastSeenAt     string           `json:"last_seen_at"`
	SysInfo        *topologySysInfo `json:"sys_info,omitempty"`
	// Usage is what the host uses now. Absent while it is offline and when
	// its usage is not recorded.
	Usage    *operations.HostUsageNow `json:"usage,omitempty"`
	Sessions []topologySession        `json:"sessions"`
}

type topologyNode struct {
	NodeID    string `json:"node_id"`
	Kind      string `json:"kind" enums:"agent,self,unknown"` // "self" | "agent" | "unknown"
	HostID    string `json:"host_id,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
}

type topologyLink struct {
	A  string `json:"a"`
	B  string `json:"b"`
	Up bool   `json:"up"`
	// RTTNs is from B to the server and back, also if A is a host between.
	RTTNs int64 `json:"rtt_ns,omitempty"`
	// ThroughAnother: B is connected through a host that you do not see, and A is
	// the server.
	ThroughAnother bool `json:"through_another,omitempty"`
}

// Get handles GET /api/v1/projects/:pid/topology.
//
// The graph is built from what the server knows itself:
//
//   - one "self" node for the server;
//   - one machine per host of the project, in every state of approval;
//   - for each host that is online, an "agent" node and a link to it from the
//     server or the host that carries its connection, with the round trip of
//     the last heartbeat; and those that went offline behind such a host.
//
// @Summary     Get a project's topology
// @Description The hosts of the project and how they are connected, live and as last
// @Description stored. Needs hosts:read.
// @ID          topology
// @Tags        topology
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} topologySnapshot
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/topology [get]
func (h *TopologyHandler) Get(c *gin.Context) {
	pid := c.Param("pid")
	now := time.Now().UTC()
	snap := topologySnapshot{
		GeneratedAt: now.Format(time.RFC3339Nano),
		ProjectID:   pid,
		Machines:    []topologyMachine{},
		Nodes:       []topologyNode{},
		Links:       []topologyLink{},
	}

	// 1. Server "self" node — always emitted so the graph view never
	//    renders empty for a project that's correctly running but
	//    has no enrolled hosts yet. Operators reading the graph
	//    expect at least the controller they're talking to to show
	//    up; a blank canvas reads like a broken UI.
	const serverNodeID = "server"
	snap.Nodes = append(snap.Nodes, topologyNode{
		NodeID:    serverNodeID,
		Kind:      "self",
		ProjectID: pid,
	})

	if h.ops == nil {
		c.JSON(http.StatusOK, snap)
		return
	}
	res, err := h.ops.Topology.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: pid})
	if err != nil {
		writeError(c, err)
		return
	}

	// 2. Hosts, also those that are offline or wait for approval.
	for _, host := range res.Hosts {
		machine := topologyMachineOf(host, res.LiveSessions[host.ID])
		machine.Online = host.AgentID != "" && res.Linked[host.AgentID]
		machine.Waiting = !machine.Online && res.Waiting[host.ID]
		machine.Usage = res.Usage[host.ID]
		snap.Machines = append(snap.Machines, machine)
	}

	// 3. The links, with the hosts at their ends as nodes.
	for _, host := range linkedHosts(res) {
		nodeID := agentNodeID(host.AgentID)
		snap.Nodes = append(snap.Nodes, topologyNode{
			NodeID:    nodeID,
			Kind:      "agent",
			HostID:    host.ID,
			ProjectID: pid,
		})
		link := topologyLink{A: serverNodeID, B: nodeID, Up: res.Linked[host.AgentID], ThroughAnother: res.ThroughAnother[host.AgentID]}
		if next := res.Through[host.AgentID]; next != "" {
			link.A = agentNodeID(next)
		}
		if link.Up && host.LatencyMS != nil {
			// Under a millisecond is stored as 0, which would read as not
			// measured.
			link.RTTNs = max((time.Duration(*host.LatencyMS) * time.Millisecond).Nanoseconds(), 1)
		}
		snap.Links = append(snap.Links, link)
	}

	c.JSON(http.StatusOK, snap)
}

// linkedHosts are those that are online, and of the others those that were
// connected through a host, or had one connected through them: what went
// offline with a host is seen behind it.
func linkedHosts(res *operations.TopologyResult) []*storage.Host {
	carries := map[string]bool{}
	for _, next := range res.Through {
		carries[next] = true
	}
	var out []*storage.Host
	for _, h := range res.Hosts {
		if h.AgentID != "" && (res.Linked[h.AgentID] || res.Through[h.AgentID] != "" || res.ThroughAnother[h.AgentID] || carries[h.AgentID]) {
			out = append(out, h)
		}
	}
	return out
}

// topologyMachineOf is a host and its live sessions as a graph node.
func topologyMachineOf(host *storage.Host, live []*storage.Session) topologyMachine {
	machine := topologyMachine{
		HostID:         host.ID,
		ProjectID:      host.ProjectID,
		Hostname:       host.Hostname,
		PrimaryAlias:   host.PrimaryAlias,
		ApprovalStatus: string(host.ApprovalStatus),
		MachineID:      host.MachineID,
		OS:             host.OS,
		Fingerprint:    host.Fingerprint,
		FirstSeenAt:    host.FirstSeenAt.Format(time.RFC3339Nano),
		LastSeenAt:     host.LastSeenAt.Format(time.RFC3339Nano),
		Sessions:       []topologySession{},
	}
	// Cache the cheap-to-derive sysinfo fields off the host row.
	if host.PlatformVersion != "" || host.Platform != "" || host.KernelVersion != "" {
		machine.SysInfo = &topologySysInfo{
			KernelVersion:   host.KernelVersion,
			Platform:        host.Platform,
			PlatformVersion: host.PlatformVersion,
			MemTotalBytes:   host.MemTotalBytes,
		}
	}
	for _, s := range live {
		ts := topologySession{
			ID:          s.ID,
			User:        s.User,
			RemoteAddr:  s.RemoteAddr,
			Version:     s.Version,
			ConnectedAt: s.ConnectedAt.UTC().Format(time.RFC3339Nano),
			Active:      s.DisconnectedAt == nil,
		}
		if s.RemoteAddr != "" {
			info := ipinfo.Lookup(s.RemoteAddr)
			ts.RemoteInfo = &info
		}
		machine.Sessions = append(machine.Sessions, ts)
	}
	return machine
}

type topologyTraffic struct {
	// Known is false while the server cannot tell: at the first question for
	// a while, and when several server replicas hold the agents' links.
	Known bool `json:"known"`
	// Links are those with more than 1 KiB/s; the others are quiet.
	Links []topologyLinkTraffic `json:"links"`
}

type topologyLinkTraffic struct {
	// NodeID is the host's node in the topology.
	NodeID string `json:"node_id"`
	// Bytes per second.
	ToHost   int64 `json:"to_host"`
	FromHost int64 `json:"from_host"`
}

// GetTraffic handles GET /api/v1/projects/:pid/topology/traffic.
//
// @Summary     Get the traffic of a project's links
// @Description How much goes over the connections of the hosts with the server just
// @Description now, over the last seconds. Ask every few seconds: the first answer
// @Description only begins to count. Needs hosts:read.
// @ID          link_traffic
// @x-web-ui    true
// @Tags        topology
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} topologyTraffic
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/topology/traffic [get]
func (h *TopologyHandler) GetTraffic(c *gin.Context) {
	out := topologyTraffic{Links: []topologyLinkTraffic{}}
	if h.ops == nil {
		c.JSON(http.StatusOK, out)
		return
	}
	res, err := h.ops.LinkTraffic.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	out.Known = res.Known
	for _, id := range slices.Sorted(maps.Keys(res.Busy)) {
		r := res.Busy[id]
		out.Links = append(out.Links, topologyLinkTraffic{NodeID: agentNodeID(id), ToHost: r.ToAgent, FromHost: r.FromAgent})
	}
	c.JSON(http.StatusOK, out)
}

// agentNodeID is the node of an agent in the topology.
func agentNodeID(agentID string) string { return "agent:" + agentID }

// RegisterV1TopologyRoutes mounts the per-project topology routes.
// They carry authentication only: the operations authorize (hosts:read;
// every endpoint is read-only).
func RegisterV1TopologyRoutes(engine *gin.Engine, h *TopologyHandler, rbac *RBAC) {
	grp := engine.Group("/api/v1/projects/:pid/topology")
	grp.Use(rbac.RequireAuth())
	{
		grp.GET("", h.Get)
		grp.GET("/traffic", h.GetTraffic)
		grp.GET("/history", h.GetHistory)
	}
}

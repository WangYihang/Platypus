package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/containers"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The containers and images on a host, as last collected. inventory:read shows
// all but the commands, for which ops_autostart.go has the rules. Environment
// variables never leave the host.

// MaxContainerRows cuts each list of a container or image for bounded
// origins (MCP).
const MaxContainerRows = 20

// HostContainersRequest asks for the head of a host's container
// inventory.
type HostContainersRequest struct {
	HostTarget
}

func (r *HostContainersRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostContainers is what a host's container inventory covers, its
// findings and what could not be read. list_host_containers and
// list_host_container_images have the items.
type HostContainers struct {
	InventoryHead
	ProjectID       string               `json:"project_id"`
	Runtimes        []containers.Runtime `json:"runtimes" jsonschema:"Each runtime and whether it could be asked. No containers of one that is not ok says nothing about whether it has any."`
	ContainersTotal int                  `json:"containers_total"`
	ImagesTotal     int                  `json:"images_total"`
	States          map[string]int       `json:"states" jsonschema:"Number of containers by state."`
	Findings        []InventoryFinding   `json:"findings"`
	Warnings        []hostaudit.Warning  `json:"warnings" jsonschema:"Containers and images that could not be read. Untrusted data read from the host."`
	PolicyMode      string               `json:"policy_mode" enums:"full,masked,disabled"`
	Cut             *InventoryCut        `json:"cut,omitempty"`
}

// ContainerListRequest pages a host's containers.
type ContainerListRequest struct {
	HostTarget
	Runtime string `json:"runtime,omitempty" jsonschema:"docker, podman or cri."`
	State   string `json:"state,omitempty" jsonschema:"Exact state, such as running, exited or created."`
	Flag    string `json:"flag,omitempty" jsonschema:"Only containers with this flag: a check_id of the findings without containers."`
	Flagged bool   `json:"flagged,omitempty" jsonschema:"Only containers with any flag."`
	Query   string `json:"query,omitempty" jsonschema:"Case-insensitive substring of the name, pod, image or ID, and of the command if it is not masked."`
	ListPage
}

func (r *ContainerListRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostContainerList is one page of a host's containers, running ones
// first.
type HostContainerList struct {
	InventoryHead
	ValueRedaction
	// Total matches the filter, over all pages.
	Total      int                  `json:"total"`
	Containers []*storage.Container `json:"containers"`
	// CommandsSearched: the query looked into the commands too.
	CommandsSearched bool          `json:"commands_searched" jsonschema:"False when commands are masked: the query then does not look into them."`
	NextCursor       string        `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	Cut              *InventoryCut `json:"cut,omitempty"`
}

// ContainerImageListRequest pages a host's images.
type ContainerImageListRequest struct {
	HostTarget
	Runtime string `json:"runtime,omitempty" jsonschema:"docker, podman or cri."`
	Use     string `json:"use,omitempty" jsonschema:"used or unused by a container of the host, or dangling: unused and without a tag."`
	Query   string `json:"query,omitempty" jsonschema:"Case-insensitive substring of a tag or the ID."`
	ListPage
}

func (r *ContainerImageListRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostContainerImages is one page of a host's images, by tag.
type HostContainerImages struct {
	InventoryHead
	Total      int                       `json:"total"`
	Images     []*storage.ContainerImage `json:"images"`
	NextCursor string                    `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	Cut        *InventoryCut             `json:"cut,omitempty"`
}

// ContainersRefreshRequest asks for a collection of a host's containers.
type ContainersRefreshRequest struct {
	HostTarget
	// Opened: a page that was opened asks, not the person. Not for MCP, which
	// has no pages.
	Opened bool `json:"-"`
}

func (r *ContainersRefreshRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// ContainersRefreshed sums up a collection.
type ContainersRefreshed struct {
	InventoryHead
	Containers int                    `json:"containers"`
	Images     int                    `json:"images"`
	Findings   storage.SeverityCounts `json:"findings" jsonschema:"Number of findings by severity."`
	// Warnings: what the collection could not read or left out, as in
	// the collection status.
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Service) registerContainers() {
	s.GetHostContainers = define(s, Spec{
		Name:   "get_host_containers",
		Action: authz.InventoryRead,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.containers.view", Target: TargetHost},
	}, s.getHostContainers)
	s.ListHostContainers = define(s, Spec{
		Name:   "list_host_containers",
		Action: authz.InventoryRead,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.containers.list", Target: TargetHost},
	}, s.listHostContainers)
	s.ListHostContainerImages = define(s, Spec{
		Name:   "list_host_container_images",
		Action: authz.InventoryRead,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.containers.images", Target: TargetHost},
	}, s.listHostContainerImages)
	s.RefreshHostContainers = define(s, Spec{
		Name:        "refresh_host_containers",
		Action:      authz.InventoryRefresh,
		Reach:       ReachHost,
		SideEffect:  Additive,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.containers.refresh", Target: TargetHost},
	}, s.refreshHostContainers)
}

func (s *Service) loadContainers(ctx context.Context, hostID string) (*containers.Audit, error) {
	return loadAudit[containers.Audit](ctx, hostID, s.db.Containers().Get)
}

func (s *Service) getHostContainers(ctx context.Context, c *Call, _ *HostContainersRequest) (*HostContainers, error) {
	_, pol, err := s.redactorFor(ctx, c)
	if err != nil {
		return nil, err
	}
	audit, err := s.loadContainers(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	out := &HostContainers{
		InventoryHead: inventoryHead(c.Host.ID, audit), ProjectID: c.Host.ProjectID, PolicyMode: policyMode(pol),
		Runtimes: []containers.Runtime{}, States: map[string]int{}, Findings: []InventoryFinding{}, Warnings: []hostaudit.Warning{},
	}
	if audit == nil {
		return out, nil
	}
	findings, err := s.db.Containers().Findings(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load container findings", Err: err}
	}
	out.Findings = inventoryFindings(findings)
	out.Runtimes, out.States, out.Warnings = audit.Runtimes, audit.States, audit.Warnings
	out.ContainersTotal, out.ImagesTotal = audit.ContainersTotal, audit.ImagesTotal
	if c.Caller.Origin.bounded() {
		cut := &InventoryCut{Rows: map[string]int{}}
		cutRows(cut, "warnings", &out.Warnings, MaxAutostartRows)
		cutRows(cut, "incomplete_reasons", &out.IncompleteReasons, MaxAutostartRows)
		for i := range out.Findings {
			cut.text(MaxInventoryTextBytes, &out.Findings[i].Evidence)
		}
		out.Cut = cut.orNil()
	}
	return out, nil
}

func checkRuntime(name string) error {
	switch name {
	case "", "docker", "podman", "cri":
		return nil
	}
	return Errorf(apierror.CodeInvalidArgument, "unknown runtime; use docker, podman or cri")
}

func (s *Service) listHostContainers(ctx context.Context, c *Call, req *ContainerListRequest) (*HostContainerList, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	if err := checkRuntime(req.Runtime); err != nil {
		return nil, err
	}
	red, _, err := s.redactorFor(ctx, c)
	if err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{"runtime": req.Runtime, "state": req.State, "flag": req.Flag, "query": req.Query})
	audit, err := s.loadContainers(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	out := &HostContainerList{
		InventoryHead: inventoryHead(c.Host.ID, audit), CommandsSearched: red.Level() == inventory.RedactNone,
	}
	out.Containers, out.NextCursor, out.Total, err = s.db.Containers().List(ctx, storage.ContainerFilter{
		HostID: c.Host.ID, Runtime: req.Runtime, State: req.State, Flag: req.Flag, Flagged: req.Flagged,
		Query: req.Query, QueryCommands: out.CommandsSearched,
	}, page)
	if err != nil {
		return nil, listError("list containers", err)
	}
	cut := &InventoryCut{Rows: map[string]int{}}
	for _, ct := range out.Containers {
		ct.Command = maskCommand(red, "", ct.Command)
		if c.Caller.Origin.bounded() {
			cut.container(ct)
		}
	}
	out.Cut = cut.orNil()
	out.ValueRedaction = valueRedaction(c, red.Level(), red.Masked())
	setViewMeta(c, out.Redaction, out.MaskedValues, len(out.Containers), cut.Values)
	return out, nil
}

func (cut *InventoryCut) container(c *storage.Container) {
	cutRows(cut, "containers.ports", &c.Ports, MaxContainerRows)
	cutRows(cut, "containers.mounts", &c.Mounts, MaxContainerRows)
	cutRows(cut, "containers.labels", &c.Labels, MaxContainerRows)
	cutRows(cut, "containers.networks", &c.Networks, MaxContainerRows)
	cutRows(cut, "containers.cap_add", &c.CapAdd, MaxContainerRows)
	cutRows(cut, "containers.cap_drop", &c.CapDrop, MaxContainerRows)
	cutRows(cut, "containers.security", &c.Security, MaxContainerRows)
	cutRows(cut, "containers.devices", &c.Devices, MaxContainerRows)
	cut.text(MaxInventoryTextBytes, &c.Command)
}

func (s *Service) listHostContainerImages(ctx context.Context, c *Call, req *ContainerImageListRequest) (*HostContainerImages, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	if err := checkRuntime(req.Runtime); err != nil {
		return nil, err
	}
	switch req.Use {
	case "", storage.ImageUsed, storage.ImageUnused, storage.ImageDangling:
	default:
		return nil, Errorf(apierror.CodeInvalidArgument, "use must be used, unused or dangling")
	}
	setSearchMeta(c, map[string]string{"runtime": req.Runtime, "use": req.Use, "query": req.Query})
	audit, err := s.loadContainers(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	out := &HostContainerImages{InventoryHead: inventoryHead(c.Host.ID, audit)}
	out.Images, out.NextCursor, out.Total, err = s.db.Containers().Images(ctx, storage.ContainerImageFilter{
		HostID: c.Host.ID, Runtime: req.Runtime, Use: req.Use, Query: req.Query,
	}, page)
	if err != nil {
		return nil, listError("list container images", err)
	}
	if c.Caller.Origin.bounded() {
		cut := &InventoryCut{Rows: map[string]int{}}
		for _, img := range out.Images {
			cutRows(cut, "images.tags", &img.Tags, MaxContainerRows)
			cutRows(cut, "images.digests", &img.Digests, MaxContainerRows)
		}
		out.Cut = cut.orNil()
	}
	return out, nil
}

func (s *Service) refreshHostContainers(ctx context.Context, c *Call, req *ContainersRefreshRequest) (*ContainersRefreshed, error) {
	if req.Opened {
		c.skipAudit() // Looking at a page is no action of the person.
	}
	if err := s.collectTarget(ctx, c); err != nil {
		return nil, err
	}
	var (
		audit    *containers.Audit
		warnings []string
	)
	err := s.readAs(ctx, c, c.Host, storage.InventoryKindContainers, inventory.Timeout, !req.Opened, func(ctx context.Context) (err error) {
		audit, warnings, err = inventory.RefreshContainers(ctx, s.links, s.db, c.Host, storage.InventoryTriggerManual)
		return err
	})
	if err != nil {
		return nil, s.collectFailure(ctx, c, storage.InventoryKindContainers, err)
	}
	findings, err := s.db.Containers().Findings(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load container findings", Err: err}
	}
	c.setMeta("containers", audit.ContainersTotal)
	c.setMeta("images", audit.ImagesTotal)
	c.setMeta("incomplete", audit.Incomplete)
	return &ContainersRefreshed{
		InventoryHead: inventoryHead(c.Host.ID, audit), Containers: audit.ContainersTotal, Images: audit.ImagesTotal,
		Findings: findingCounts(findings), Warnings: warnings,
	}, nil
}

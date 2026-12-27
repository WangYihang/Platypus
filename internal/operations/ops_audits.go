package operations

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/credentialfiles"
	"github.com/WangYihang/Platypus/internal/hostfacts/devtools"
	"github.com/WangYihang/Platypus/internal/hostfacts/gitrepos"
	"github.com/WangYihang/Platypus/internal/hostfacts/hardware"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostservices"
	"github.com/WangYihang/Platypus/internal/hostfacts/neighbours"
	"github.com/WangYihang/Platypus/internal/hostfacts/networksecurity"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Operations of the kinds that have their items in host_audit_items:
// credential files, network security, the package audit
// and hardware. inventory:read shows all of an item but its
// hostaudit.Private values, which are masked as environment variables are.

// MaxAuditRows cuts each list of a head for bounded origins (MCP).
const MaxAuditRows = 100

// HostAuditRequest asks for the head of a host's audit.
type HostAuditRequest struct {
	HostTarget
}

func (r *HostAuditRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostAudit is what a host's audit of a kind covers, its findings and what
// could not be read. The list operation of the kind has the items.
type HostAudit struct {
	InventoryHead
	ProjectID  string             `json:"project_id"`
	ItemsTotal int                `json:"items_total"`
	Types      map[string]int     `json:"types" jsonschema:"Number of items by type."`
	Users      []string           `json:"users" jsonschema:"Users the items belong to."`
	Findings   []InventoryFinding `json:"findings"`
	// Counts is what was left out on purpose: for credential files,
	// empty_files; for network security, trusted_authorities and
	// binary_certificates.
	Counts   map[string]int64    `json:"counts" jsonschema:"What was left out on purpose, such as empty_files or trusted_authorities."`
	Warnings []hostaudit.Warning `json:"warnings" jsonschema:"What could not be read or understood. Untrusted data read from the host."`
	// OwnersMissing: the agent is too old to report who owns a file.
	OwnersMissing bool          `json:"owners_missing,omitempty"`
	PolicyMode    string        `json:"policy_mode" enums:"full,masked,disabled"`
	Cut           *InventoryCut `json:"cut,omitempty"`
}

// AuditItemsRequest pages the items of a host's audit.
type AuditItemsRequest struct {
	HostTarget
	Types   []string `json:"types,omitempty" jsonschema:"Only these types; omit for all."`
	User    string   `json:"user,omitempty" jsonschema:"Exact name of the user it belongs to."`
	Flag    string   `json:"flag,omitempty" jsonschema:"Only items with this flag: a check_id of the findings without what is before the dot."`
	Flagged bool     `json:"flagged,omitempty" jsonschema:"Only items with any flag."`
	Query   string   `json:"query,omitempty" jsonschema:"Case-insensitive substring of the name or path, or of the user."`
	ListPage
}

func (r *AuditItemsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// AuditItems is one page of a host's items, as collected.
type AuditItems[T any] struct {
	InventoryHead
	// As in ValueRedaction, for a kind whose items have private values. An
	// embedded one would be required in the schema of the MCP tools.
	Redaction         inventory.Redaction `json:"redaction,omitempty"`
	MaskedValues      int                 `json:"masked_values,omitempty"`
	ValuesHiddenByMCP bool                `json:"values_hidden_by_mcp,omitempty"`
	// Total matches the filter, over all pages.
	Total      int           `json:"total"`
	Items      []*T          `json:"items"`
	NextCursor string        `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	Cut        *InventoryCut `json:"cut,omitempty"`
}

// HostCredentialFiles is one page of a host's credential files.
type HostCredentialFiles = AuditItems[credentialfiles.File]

// HostNetworkSecurity is one page of what makes up a host's network security.
type HostNetworkSecurity = AuditItems[networksecurity.Item]

// HostPackageAudit is one page of a host's updates, repositories and keys.
type HostPackageAudit = AuditItems[packageaudit.Item]

// Those of ops_hardware.go, ops_services.go, ops_devtools_git.go and ops_network_machines.go. They are here because swag
// resolves T by the imports of this file.
type (
	HostHardwareItems   = AuditItems[hardware.Part]
	HostDeveloperTools  = AuditItems[devtools.Tool]
	HostGitRepositories = AuditItems[gitrepos.Repository]
	HostNeighbours      = AuditItems[neighbours.Neighbour]
	HostServices        = AuditItems[hostservices.Service]
)

// AuditRefreshed sums up a collection.
type AuditRefreshed struct {
	InventoryHead
	Items    int                    `json:"items"`
	Findings storage.SeverityCounts `json:"findings" jsonschema:"Number of findings by severity."`
	// Warnings: what the collection could not read or left out, as in
	// the collection status.
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Service) registerCredentialFiles() {
	kind := storage.InventoryKindCredentialFiles
	s.GetHostCredentialFiles = define(s, auditSpec(kind, "get", "view"), s.getHostAudit(kind))
	s.ListHostCredentialFiles = define(s, auditSpec(kind, "list", "list"),
		listAuditItems(s, kind, credentialfiles.Kinds, func(f *credentialfiles.File) []*string { return []*string{&f.Path, &f.ClosedBy} }))
	s.RefreshHostCredentialFiles = define(s, auditRefreshSpec(kind), s.refreshHostAudit(kind))
}

func (s *Service) registerNetworkSecurity() {
	kind := storage.InventoryKindNetworkSecurity
	s.GetHostNetworkSecurity = define(s, auditSpec(kind, "get", "view"), s.getHostAudit(kind))
	s.ListHostNetworkSecurity = define(s, auditSpec(kind, "list", "list"),
		listAuditItems(s, kind, networksecurity.Types, (*networksecurity.Item).Texts))
	s.RefreshHostNetworkSecurity = define(s, auditRefreshSpec(kind), s.refreshHostAudit(kind))
}

func (s *Service) registerPackageAudit() {
	kind := storage.InventoryKindPackageAudit
	s.GetHostPackageAudit = define(s, auditSpec(kind, "get", "view"), s.getHostAudit(kind))
	s.ListHostPackageAudit = define(s, auditSpec(kind, "list", "list"),
		listAuditItems(s, kind, packageaudit.Types, (*packageaudit.Item).Texts))
	s.RefreshHostPackageAudit = define(s, auditRefreshSpec(kind), s.refreshHostAudit(kind))
	check := auditRefreshSpec(kind)
	check.Name, check.Audit.Action = "check_host_package_files", "inventory.package_audit.check_files"
	s.CheckHostPackageFiles = define(s, check, s.checkHostPackageFiles)
}

func auditSpec(kind, verb, action string) Spec {
	return Spec{
		Name:   verb + "_host_" + kind,
		Action: authz.InventoryRead,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory." + kind + "." + action, Target: TargetHost},
	}
}

func auditRefreshSpec(kind string) Spec {
	spec := auditSpec(kind, "refresh", "refresh")
	spec.Action, spec.SideEffect, spec.RateLimited = authz.InventoryRefresh, Additive, true
	return spec
}

func (s *Service) loadHostAudit(ctx context.Context, hostID, kind string) (*hostaudit.Audit, error) {
	return loadAudit[hostaudit.Audit](ctx, hostID, s.db.HostAudits(kind).Get)
}

func (s *Service) getHostAudit(kind string) func(context.Context, *Call, *HostAuditRequest) (*HostAudit, error) {
	return func(ctx context.Context, c *Call, _ *HostAuditRequest) (*HostAudit, error) {
		_, pol, err := s.redactorFor(ctx, c)
		if err != nil {
			return nil, err
		}
		audit, err := s.loadHostAudit(ctx, c.Host.ID, kind)
		if err != nil {
			return nil, err
		}
		out := &HostAudit{
			InventoryHead: inventoryHead(c.Host.ID, audit), ProjectID: c.Host.ProjectID, PolicyMode: policyMode(pol), Types: map[string]int{}, Users: []string{},
			Findings: []InventoryFinding{}, Counts: map[string]int64{}, Warnings: []hostaudit.Warning{},
		}
		if audit == nil {
			return out, nil
		}
		findings, err := s.db.HostAudits(kind).Findings(ctx, c.Host.ID)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the findings", Err: err}
		}
		out.Findings = inventoryFindings(findings)
		out.ItemsTotal, out.Types, out.Users = audit.ItemsTotal, audit.Types, audit.Users
		out.Counts, out.Warnings, out.OwnersMissing = audit.Counts, audit.Warnings, audit.OwnersMissing
		if c.Caller.Origin.bounded() {
			cut := &InventoryCut{Rows: map[string]int{}}
			cutRows(cut, "warnings", &out.Warnings, MaxAuditRows)
			cutRows(cut, "users", &out.Users, MaxAuditRows)
			cutRows(cut, "incomplete_reasons", &out.IncompleteReasons, MaxAuditRows)
			for i := range out.Findings {
				cut.text(MaxInventoryTextBytes, &out.Findings[i].Evidence)
			}
			out.Cut = cut.orNil()
		}
		return out, nil
	}
}

// listAuditItems lists the items of kind, which have one of types. texts are
// those of an item that are cut for bounded origins.
func listAuditItems[T any](
	s *Service, kind string, types []string, texts func(*T) []*string,
) func(context.Context, *Call, *AuditItemsRequest) (*AuditItems[T], error) {
	return func(ctx context.Context, c *Call, req *AuditItemsRequest) (*AuditItems[T], error) {
		page, err := req.page()
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(req.Types, func(t string) bool { return !slices.Contains(types, t) }) {
			return nil, Errorf(apierror.CodeInvalidArgument, "unknown type; use %s", strings.Join(types, ", "))
		}
		setSearchMeta(c, map[string]string{
			"types": strings.Join(req.Types, ","), "user": req.User, "flag": req.Flag, "query": req.Query,
		})
		audit, err := s.loadHostAudit(ctx, c.Host.ID, kind)
		if err != nil {
			return nil, err
		}
		out := &AuditItems[T]{InventoryHead: inventoryHead(c.Host.ID, audit)}
		var items []*storage.AuditItem
		items, out.NextCursor, out.Total, err = s.db.HostAudits(kind).List(ctx, storage.AuditItemFilter{
			HostID: c.Host.ID, Types: req.Types, User: req.User, Flag: req.Flag, Flagged: req.Flagged, Query: req.Query,
		}, page)
		if err != nil {
			return nil, listError("list items", err)
		}
		if out.Items, err = decodeItems[T](items); err != nil {
			return nil, err
		}
		if err := maskPrivate(ctx, s, c, out); err != nil {
			return nil, err
		}
		out.Cut = cutItems(c, out.Items, texts)
		c.setMeta("returned", len(out.Items))
		return out, nil
	}
}

// cutItems cuts the texts of items for bounded origins.
func cutItems[T any](c *Call, items []*T, texts func(*T) []*string) *InventoryCut {
	if !c.Caller.Origin.bounded() {
		return nil
	}
	cut := &InventoryCut{Rows: map[string]int{}}
	for _, it := range items {
		cut.text(MaxInventoryTextBytes, texts(it)...)
	}
	return cut.orNil()
}

// decodeItems reads stored items.
func decodeItems[T any](stored []*storage.AuditItem) ([]*T, error) {
	items := make([]*T, len(stored))
	for i, it := range stored {
		items[i] = new(T)
		if err := json.Unmarshal(it.Item.(json.RawMessage), items[i]); err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "read an item", Err: err}
		}
	}
	return items, nil
}

// maskPrivate masks the private values of a page for the caller and says
// how, if the type of its items has any.
func maskPrivate[T any](ctx context.Context, s *Service, c *Call, page *AuditItems[T]) error {
	if _, ok := any(new(T)).(hostaudit.Private); !ok {
		return nil
	}
	red, _, err := s.redactorFor(ctx, c)
	if err != nil {
		return err
	}
	for _, it := range page.Items {
		red.Private(any(it).(hostaudit.Private))
	}
	c.setMeta("masked_values", red.Masked())
	page.Redaction, page.MaskedValues, page.ValuesHiddenByMCP = red.Level(), red.Masked(), c.Caller.MaskInventoryValues
	return nil
}

func (s *Service) refreshHostAudit(kind string) func(context.Context, *Call, *RefreshRequest) (*AuditRefreshed, error) {
	return func(ctx context.Context, c *Call, _ *RefreshRequest) (*AuditRefreshed, error) {
		if err := s.collectTarget(ctx, c, kind); err != nil {
			return nil, err
		}
		var (
			audit    *hostaudit.Audit
			warnings []string
		)
		err := s.collect(ctx, c, kind, func(ctx context.Context) (err error) {
			audit, warnings, err = inventory.RefreshAudit(ctx, s.links, s.db, c.Host, kind, storage.InventoryTriggerManual)
			return err
		})
		if err != nil {
			return nil, s.collectFailure(ctx, c, kind, err)
		}
		findings, err := s.db.HostAudits(kind).Findings(ctx, c.Host.ID)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the findings", Err: err}
		}
		c.setMeta("items", audit.ItemsTotal)
		c.setMeta("incomplete", audit.Incomplete)
		return &AuditRefreshed{
			InventoryHead: inventoryHead(c.Host.ID, audit), Items: audit.ItemsTotal,
			Findings: findingCounts(findings), Warnings: warnings,
		}, nil
	}
}

package operations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Host inventory: the environment, the command history, and the policy
// for what is collected and shown.
//
// inventory:read shows a snapshot with masked values, inventory:secrets the
// values, inventory:history the command history; inventory:refresh collects
// and inventory:policy changes the policy. The policy "masked" masks what
// looks like a secret for everyone, "disabled" stops collecting.

// HostEnvironmentRequest names the host whose environment to read.
type HostEnvironmentRequest struct {
	HostTarget
}

func (r *HostEnvironmentRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostEnvironmentResult is a host's stored environment snapshot,
// redacted for the caller.
type HostEnvironmentResult struct {
	HostID          string          `json:"host_id"`
	ProjectID       string          `json:"project_id"`
	CollectedAtUnix int64           `json:"collected_at_unix,omitempty"`
	UpdatedAtUnix   int64           `json:"updated_at_unix,omitempty"`
	Snapshot        json.RawMessage `json:"snapshot" swaggertype:"object" extensions:"x-nullable"`
	// Redaction is "none", "policy" (the host's policy masks secrets)
	// or "all" (the caller may not see values).
	Redaction    inventory.Redaction `json:"redaction"`
	MaskedValues int                 `json:"masked_values,omitempty"`
	PolicyMode   string              `json:"policy_mode" enums:"full,masked,disabled"`
	// ValuesHiddenByMCP: the server hides inventory values from MCP
	// callers (no --mcp-allow-secret-values), so Redaction is "all"
	// whatever the caller's permissions.
	ValuesHiddenByMCP bool `json:"values_hidden_by_mcp,omitempty"`
}

// CommandHistoryRequest filters a host's recorded command history.
type CommandHistoryRequest struct {
	HostTarget
	User  string `json:"user,omitempty" jsonschema:"Only this user's history."`
	Shell string `json:"shell,omitempty" jsonschema:"Only this shell (bash, zsh, fish, ...)."`
	Query string `json:"query,omitempty" jsonschema:"Case-insensitive substring of the command."`
	// Offset is the first row (HTTP); MCP pages with Cursor.
	Offset int    `json:"-"`
	Cursor string `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous next_cursor."`
	Limit  int    `json:"limit,omitempty" jsonschema:"Page size (default 50, at most 200)."`
}

func (r *CommandHistoryRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HistoryEntry is one recorded command as a caller sees it.
type HistoryEntry struct {
	storage.CommandHistoryEntry
	// Truncated: the command was cut for a bounded (MCP) caller.
	Truncated bool `json:"truncated,omitempty"`
}

// CommandHistoryResult is one page of history, newest first, commands
// redacted under the host's policy.
type CommandHistoryResult struct {
	Entries    []HistoryEntry `json:"entries"`
	Total      int            `json:"total"`
	Limit      int            `json:"limit"`
	Offset     int            `json:"offset"`
	NextCursor string         `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	// Redaction is "policy" when the host's policy masks secrets in
	// commands, else "none".
	Redaction    inventory.Redaction `json:"redaction"`
	MaskedValues int                 `json:"masked_values,omitempty"`
}

// RefreshRequest names the host to collect from.
type RefreshRequest struct {
	HostTarget
}

func (r *RefreshRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// RefreshHistoryResult counts the history entries a collection wrote.
type RefreshHistoryResult struct {
	Recorded int `json:"recorded"`
	// Warnings: what the collection could not read, e.g. a home it was
	// denied (#512). Also in the status's warnings.
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Service) registerInventory() {
	s.GetHostEnvironment = define(s, Spec{
		Name:   "get_host_environment",
		Action: authz.InventoryRead,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.env.view"},
	}, s.getHostEnvironment)
	s.RefreshHostEnvironment = define(s, Spec{
		Name:        "refresh_host_environment",
		Action:      authz.InventoryRefresh,
		Reach:       ReachHost,
		SideEffect:  Additive,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.env.refresh"},
	}, s.refreshHostEnvironment)
	s.ListCommandHistory = define(s, Spec{
		Name:   "list_command_history",
		Action: authz.InventoryHistory,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.history.view"},
	}, s.listCommandHistory)
	s.GetHostEnvironmentSummary = define(s, Spec{
		Name:   "get_host_environment_summary",
		Action: authz.InventoryRead,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.env.summary", Target: TargetHost},
	}, s.getHostEnvironmentSummary)
	s.ListHostEnvVariables = define(s, Spec{
		Name:   "list_host_env_variables",
		Action: authz.InventoryRead,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.env.variables", Target: TargetHost},
	}, s.listHostEnvVariables)
	s.RefreshCommandHistory = define(s, Spec{
		Name:        "refresh_command_history",
		Action:      authz.InventoryRefresh,
		Reach:       ReachHost,
		SideEffect:  Additive,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.history.refresh"},
	}, s.refreshCommandHistory)
	s.registerInventoryPolicy()
	s.registerInventoryStatus()
	s.registerInventorySearch()
	s.registerSSHAudit()
	s.registerAuthEvents()
	s.registerAutostart()
	s.registerContainers()
	s.registerContainerActions()
	s.registerCredentialFiles()
	s.registerNetworkSecurity()
	s.registerPackageAudit()
	s.registerHardware()
	s.registerServices()
	s.registerBackups()
	s.registerDeveloperTools()
	s.registerInventoryChanges()
	s.registerGitRepositories()
	s.registerFileIntegrity()
	s.registerStoppedInventory()
	s.registerNeighbours()
	s.registerProblems()
	s.registerVulnerabilities()
	s.registerInventoryCompare()
	s.registerHostReport()
	s.registerTimeline()
}

// canSeeValues reports whether the caller may see inventory values on
// the call's resource: it holds inventory:secrets and its transport
// does not hide them (Caller.MaskInventoryValues). MCP calls record in
// the activity row whether the server hid them.
func (s *Service) canSeeValues(ctx context.Context, c *Call) (bool, error) {
	if c.Caller.Origin == OriginMCP {
		c.setMeta("values_hidden_by_mcp", c.Caller.MaskInventoryValues)
	}
	if c.Caller.MaskInventoryValues {
		return false, nil
	}
	canSee, err := s.authz.Uses(ctx, &c.Caller.Principal, authz.InventorySecrets, c.Resource)
	if err != nil {
		return false, &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	return canSee, nil
}

// redactionPolicy is the policy that says how values of host are masked in
// this call.
func (s *Service) redactionPolicy(ctx context.Context, c *Call, host *storage.Host) (*storage.InventoryPolicy, error) {
	pol, err := s.db.InventoryPolicies().Effective(ctx, host.ProjectID, host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory policy", Err: err}
	}
	return c.masking(pol), nil
}

// masking is the policy to mask with, where pol is that of the host.
func (c *Call) masking(pol *storage.InventoryPolicy) *storage.InventoryPolicy {
	if c.strictMasking {
		return inventory.StrictPolicy(pol)
	}
	return pol
}

// redactorFor builds the caller's redactor for the call's host: the
// host's effective policy, and whether the caller may see values.
func (s *Service) redactorFor(ctx context.Context, c *Call) (*inventory.Redactor, *storage.InventoryPolicy, error) {
	pol, err := s.redactionPolicy(ctx, c, c.Host)
	if err != nil {
		return nil, nil, err
	}
	canSee, err := s.canSeeValues(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	r := inventory.NewRedactor(pol, canSee)
	c.setMeta("redaction", string(r.Level()))
	return r, pol, nil
}

func policyMode(p *storage.InventoryPolicy) string {
	if p == nil {
		return storage.InventoryModeFull
	}
	return p.Mode
}

func (s *Service) getHostEnvironment(ctx context.Context, c *Call, _ *HostEnvironmentRequest) (*HostEnvironmentResult, error) {
	return s.environmentResult(ctx, c)
}

func (s *Service) environmentResult(ctx context.Context, c *Call) (*HostEnvironmentResult, error) {
	red, pol, err := s.redactorFor(ctx, c)
	if err != nil {
		return nil, err
	}
	out := &HostEnvironmentResult{
		HostID: c.Host.ID, ProjectID: c.Host.ProjectID,
		Redaction: red.Level(), PolicyMode: policyMode(pol), ValuesHiddenByMCP: c.Caller.MaskInventoryValues,
	}
	snap, err := s.db.EnvSnapshots().Get(ctx, c.Host.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load environment snapshot", Err: err}
	}
	out.CollectedAtUnix, out.UpdatedAtUnix = snap.CollectedAtUnix, snap.UpdatedAtUnix
	out.Snapshot = redactPayload(red, inventory.PayloadAt(snap.Payload, snap.CollectedAtUnix))
	out.MaskedValues = red.Masked()
	c.setMeta("masked_values", out.MaskedValues)
	return out, nil
}

// redactPayload returns the stored payload as the caller may see it:
// verbatim when nothing is redacted, else decoded, masked and
// re-encoded. A payload that is not JSON reads as null.
func redactPayload(red *inventory.Redactor, payload []byte) json.RawMessage {
	if !json.Valid(payload) {
		return json.RawMessage("null")
	}
	if red.Level() == inventory.RedactNone {
		return payload
	}
	var snap inventory.Snapshot
	if err := json.Unmarshal(payload, &snap); err != nil {
		return json.RawMessage("null")
	}
	data, err := json.Marshal(red.Snapshot(&snap))
	if err != nil {
		return json.RawMessage("null")
	}
	return data
}

// errSwitchedOff refuses a collection by hand of a kind of storage.OptIn.
var errSwitchedOff = Errorf(apierror.CodeConflict, "this is collected only where the inventory policy switches it on")

var errCollectionDisabled = Errorf(apierror.CodeConflict, "inventory collection is disabled by policy")

// collectTarget checks that the call's host can be collected from now:
// agent links wired, an agent registered, collection not disabled.
// kind, if given, is what will be collected.
func (s *Service) collectTarget(ctx context.Context, c *Call, kind ...string) error {
	if s.links == nil {
		return Errorf(apierror.CodeNotConfigured, "live agent links not configured")
	}
	if _, err := needAgent(c); err != nil {
		return err
	}
	pol, err := s.db.InventoryPolicies().Effective(ctx, c.Host.ProjectID, c.Host.ID)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "load inventory policy", Err: err}
	}
	if policyMode(pol) == storage.InventoryModeDisabled {
		return errCollectionDisabled
	}
	if slices.ContainsFunc(kind, func(k string) bool { return storage.OptIn(k) && !pol.On(k) }) {
		return errSwitchedOff
	}
	return nil
}

// collectErr classifies a collector failure: offline agent, missing or
// disabled plugin (conflict), anything else upstream.
func collectErr(err error) error {
	var (
		nc  *core.ErrAgentNotConnected
		own *Error
		on  *StillReading
	)
	switch {
	case errors.As(err, &on):
		return on
	case errors.As(err, &own):
		return err
	case errors.As(err, &nc):
		return &Error{Kind: apierror.CodeOffline, Msg: "agent not connected", Err: err}
	case errors.Is(err, inventory.ErrLinuxOnly), errors.Is(err, inventory.ErrNotOnWindows):
		return &Error{Kind: apierror.CodeUnsupported, Msg: err.Error(), Err: err}
	case errors.Is(err, inventory.ErrNeedsAgentUpgrade):
		return &Error{Kind: apierror.CodeNeedsAgentUpgrade, Msg: err.Error(), Err: err}
	case errors.Is(err, inventory.ErrNoAgent):
		return &Error{Kind: apierror.CodeNotFound, Msg: err.Error(), Err: err}
	case inventory.PluginUnavailable(err):
		return &Error{Kind: apierror.CodeConflict, Msg: err.Error(), Err: err}
	}
	return &Error{Kind: apierror.CodeUpstream, Msg: err.Error(), Err: err}
}

// collectFailure is collectErr, except that a missing collector the
// server holds back from an old agent says so and what to do.
func (s *Service) collectFailure(ctx context.Context, c *Call, kind string, err error) error {
	if !inventory.PluginUnavailable(err) {
		return collectErr(err)
	}
	held, herr := inventory.HeldBack(ctx, s.db, c.Host.AgentID)
	if b := held[inventory.PluginFor(kind, c.Host.OS)]; herr == nil && b != nil {
		return &Error{Kind: apierror.CodeNeedsAgentUpgrade, Msg: inventory.HeldBackError(b).Error(), Err: err}
	}
	return collectErr(err)
}

func (s *Service) refreshHostEnvironment(ctx context.Context, c *Call, _ *RefreshRequest) (*HostEnvironmentResult, error) {
	if err := s.collectTarget(ctx, c); err != nil {
		return nil, err
	}
	var snap *inventory.Snapshot
	err := s.collect(ctx, c, storage.InventoryKindEnv, func(ctx context.Context) (err error) {
		snap, err = inventory.RefreshEnvironment(ctx, s.links, s.db, c.Host, storage.InventoryTriggerManual)
		return err
	})
	if err != nil {
		return nil, s.collectFailure(ctx, c, storage.InventoryKindEnv, err)
	}
	c.setMeta("processes", snap.ProcessCount)
	c.setMeta("files", snap.FileCount)
	return s.environmentResult(ctx, c)
}

func (s *Service) listCommandHistory(ctx context.Context, c *Call, req *CommandHistoryRequest) (*CommandHistoryResult, error) {
	pol, err := s.redactionPolicy(ctx, c, c.Host)
	if err != nil {
		return nil, err
	}
	red := historyRedactor(pol)
	setSearchMeta(c, map[string]string{"user": req.User, "shell": req.Shell, "query": req.Query})
	start, err := cursorOffset(req.Cursor, req.Offset)
	if err != nil {
		return nil, err
	}
	bounded := c.Caller.Origin.bounded()
	limit := req.Limit
	if bounded {
		limit = boundedLimit(limit, historyPages)
	}
	page, err := s.db.CommandHistory().List(ctx, c.Host.ID, storage.CommandHistoryFilter{
		User: req.User, Shell: req.Shell, Query: req.Query, Offset: start, Limit: limit,
		Visible: visibleMatches(req.Query, pol, true),
	})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list command history", Err: err}
	}
	out := &CommandHistoryResult{
		Entries: make([]HistoryEntry, len(page.Entries)), Total: page.Total, Limit: page.Limit, Offset: page.Offset,
	}
	cut := 0
	for i, e := range page.Entries {
		out.Entries[i] = historyEntryFor(c, red, e)
		cut += boolInt(out.Entries[i].Truncated)
	}
	if bounded {
		out.NextCursor = nextCursor(start, len(page.Entries), page.Total)
	}
	out.Redaction, out.MaskedValues = historyRedaction(red), red.Masked()
	setViewMeta(c, out.Redaction, out.MaskedValues, len(out.Entries), cut)
	return out, nil
}

// historyEntryFor is e as the call may see it, masked by red.
func historyEntryFor(c *Call, red *inventory.Redactor, e storage.CommandHistoryEntry) HistoryEntry {
	v := HistoryEntry{CommandHistoryEntry: e}
	v.Command = red.Command(e.Command)
	if c.Caller.Origin.bounded() {
		v.Command, v.Truncated = clipText(v.Command, MaxHistoryCommandBytes)
	}
	return v
}

// historyRedactor masks commands under the host's policy alone: a
// caller allowed to read the history sees the commands whether or not
// it may see environment values, but a masked policy applies to every
// caller.
func historyRedactor(pol *storage.InventoryPolicy) *inventory.Redactor {
	return inventory.NewRedactor(pol, true)
}

// visibleMatches says which commands a search for query may answer with: not
// one that has the text only where pol masks it, as that would tell what is
// behind the mask. With names a match in the name of the user or of the
// history file counts too. It is nil if every match may be shown.
func visibleMatches(query string, pol *storage.InventoryPolicy, names bool) func(*storage.CommandHistoryEntry) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	red := historyRedactor(pol)
	if query == "" || historyRedaction(red) == inventory.RedactNone {
		return nil
	}
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), query) }
	return func(e *storage.CommandHistoryEntry) bool {
		return names && (has(e.Username) || has(e.SourcePath)) || has(red.Command(e.Command))
	}
}

// historyRedaction is what a history page reports: "policy" or "none".
func historyRedaction(r *inventory.Redactor) inventory.Redaction {
	if r.Level() == inventory.RedactPolicy {
		return inventory.RedactPolicy
	}
	return inventory.RedactNone
}

func (s *Service) refreshCommandHistory(ctx context.Context, c *Call, _ *RefreshRequest) (*RefreshHistoryResult, error) {
	if err := s.collectTarget(ctx, c); err != nil {
		return nil, err
	}
	var res inventory.HistoryCollection
	err := s.collect(ctx, c, storage.InventoryKindHistory, func(ctx context.Context) (err error) {
		res, err = inventory.RefreshCommandHistory(ctx, s.links, s.db, c.Host, storage.InventoryTriggerManual)
		return err
	})
	if err != nil {
		return nil, s.collectFailure(ctx, c, storage.InventoryKindHistory, err)
	}
	c.setMeta("recorded", res.Recorded)
	if len(res.Warnings) > 0 {
		c.setMeta("warnings", len(res.Warnings))
	}
	return &RefreshHistoryResult{Recorded: res.Recorded, Warnings: res.Warnings}, nil
}

// --- policy ---

// InventoryPolicyRequest names a project's policy, or one host's when
// the target names a host.
type InventoryPolicyRequest struct {
	Project string `json:"project" swaggerignore:"true"`
	// HostID selects a host's own policy (HTTP routes carry it).
	HostID string `json:"-"`
}

func (r *InventoryPolicyRequest) scope() Scope {
	if r.HostID != "" {
		return Scope{Host: &HostTarget{Project: r.Project, HostID: r.HostID}}
	}
	return Scope{Project: r.Project}
}

// SetInventoryPolicyRequest replaces a project's or host's policy.
type SetInventoryPolicyRequest struct {
	InventoryPolicyRequest
	Mode           string   `json:"mode,omitempty" enums:"full,masked,disabled" example:"masked"`
	RedactPatterns []string `json:"redact_patterns,omitempty"`
	// Inherit removes the row: a host falls back to its project's
	// policy, a project to the default.
	Inherit bool `json:"inherit,omitempty"`
	// Collect switches automatic (connect-time and scheduled)
	// collection per inventory kind ("environment", "command_history",
	// "ssh_audit", "auth_events", "autostart", "containers",
	// "credential_files", "network_security", "package_audit", "hardware", "developer_tools",
	// "git_repositories", "neighbours", "services", "backups", "vulnerabilities") and of resource usage
	// ("metrics", #553). An omitted kind is on for the first two (#461)
	// and left as it is for the others, which older
	// clients do not know.
	Collect map[string]bool `json:"collect,omitempty"`
	// CollectEnv / CollectHistory are the older spelling of
	// Collect["environment"] / Collect["command_history"], used when
	// Collect omits that kind.
	CollectEnv     *bool `json:"collect_env,omitempty"`
	CollectHistory *bool `json:"collect_history,omitempty"`
}

// skipKinds is the policy's set of kinds not collected automatically,
// or an error naming an unknown kind. current is the policy in effect
// before the change, nil for the default.
func (r *SetInventoryPolicyRequest) skipKinds(current *storage.InventoryPolicy) (map[string]bool, error) {
	legacy := map[string]*bool{storage.InventoryKindEnv: r.CollectEnv, storage.InventoryKindHistory: r.CollectHistory}
	kinds := storage.InventoryPolicyKinds()
	for kind := range r.Collect {
		if !slices.Contains(kinds, kind) {
			return nil, Errorf(apierror.CodeInvalidArgument, "collect: unknown inventory kind %q", kind)
		}
	}
	skip := map[string]bool{}
	for _, kind := range kinds {
		on, ok := r.Collect[kind]
		if !ok {
			set, known := legacy[kind]
			on = boolOr(set, known || current.On(kind))
		}
		if !on {
			skip[kind] = true
		}
	}
	return skip, nil
}

// InventoryPolicyView is a policy as the API shows it.
type InventoryPolicyView struct {
	ProjectID string `json:"project_id"`
	HostID    string `json:"host_id,omitempty"`
	// Mode and RedactPatterns are the policy in effect at this level:
	// the row's own, or (Inherited) the project's or the default.
	Mode           string   `json:"mode" enums:"full,masked,disabled"`
	RedactPatterns []string `json:"redact_patterns"`
	// No policy of its own at this level: the project's or the default
	// applies.
	Inherited             bool     `json:"inherited"`
	UpdatedAtUnix         int64    `json:"updated_at_unix,omitempty"`
	UpdatedBy             string   `json:"updated_by,omitempty"`
	DefaultRedactPatterns []string `json:"default_redact_patterns"`
	// Collect: whether each inventory kind is collected automatically
	// (#461), keyed by kind.
	Collect map[string]bool `json:"collect"`
	// CollectEnv / CollectHistory repeat Collect["environment"] /
	// Collect["command_history"] for older clients.
	CollectEnv     bool `json:"collect_env"`
	CollectHistory bool `json:"collect_history"`
}

func (s *Service) registerInventoryPolicy() {
	s.GetInventoryPolicy = define(s, Spec{
		Name:   "get_inventory_policy",
		Action: authz.InventoryRead,
		Reach:  ReachHost,
	}, s.getInventoryPolicy)
	s.SetInventoryPolicy = define(s, Spec{
		Name:       "set_inventory_policy",
		Action:     authz.InventoryPolicy,
		Reach:      ReachRefused,
		SideEffect: Destructive,
		Audit:      &AuditSpec{Category: storage.CategoryProject, Action: "inventory.policy.update"},
	}, s.setInventoryPolicy)
}

func policyTarget(c *Call, req *InventoryPolicyRequest) (projectID, hostID string) {
	if c.Host != nil {
		return c.Host.ProjectID, c.Host.ID
	}
	return req.Project, ""
}

func (s *Service) policyView(ctx context.Context, projectID, hostID string) (*InventoryPolicyView, error) {
	v := &InventoryPolicyView{
		ProjectID: projectID, HostID: hostID, Mode: storage.InventoryModeFull,
		RedactPatterns: []string{}, DefaultRedactPatterns: inventory.DefaultRedactPatterns,
	}
	own, err := s.db.InventoryPolicies().Get(ctx, projectID, hostID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory policy", Err: err}
	}
	p := own
	if own == nil {
		v.Inherited = true
		if hostID != "" {
			if p, err = s.db.InventoryPolicies().Effective(ctx, projectID, ""); err != nil {
				return nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory policy", Err: err}
			}
		}
	}
	if p != nil {
		v.Mode, v.UpdatedAtUnix, v.UpdatedBy = p.Mode, p.UpdatedAtUnix, p.UpdatedBy
		if p.RedactPatterns != nil {
			v.RedactPatterns = p.RedactPatterns
		}
	}
	v.Collect = map[string]bool{}
	for _, kind := range storage.InventoryPolicyKinds() {
		v.Collect[kind] = p.On(kind)
	}
	v.CollectEnv, v.CollectHistory = v.Collect[storage.InventoryKindEnv], v.Collect[storage.InventoryKindHistory]
	return v, nil
}

func (s *Service) getInventoryPolicy(ctx context.Context, c *Call, req *InventoryPolicyRequest) (*InventoryPolicyView, error) {
	pid, hid := policyTarget(c, req)
	return s.policyView(ctx, pid, hid)
}

func (s *Service) setInventoryPolicy(ctx context.Context, c *Call, req *SetInventoryPolicyRequest) (*InventoryPolicyView, error) {
	pid, hid := policyTarget(c, &req.InventoryPolicyRequest)
	if hid != "" {
		c.setMeta("host_id", hid)
	}
	if req.Inherit {
		c.setMeta("inherit", true)
		if err := s.db.InventoryPolicies().Delete(ctx, pid, hid); err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "save inventory policy", Err: err}
		}
		return s.policyView(ctx, pid, hid)
	}
	if !storage.ValidInventoryMode(req.Mode) {
		return nil, Errorf(apierror.CodeInvalidArgument, "mode must be full, masked or disabled")
	}
	if err := inventory.ValidatePatterns(req.RedactPatterns); err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	current, err := s.db.InventoryPolicies().Effective(ctx, pid, hid)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory policy", Err: err}
	}
	skip, err := req.skipKinds(current)
	if err != nil {
		return nil, err
	}
	c.setMeta("mode", req.Mode)
	c.setMeta("redact_patterns", len(req.RedactPatterns))
	err = s.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{
		ProjectID: pid, HostID: hid, Mode: req.Mode, RedactPatterns: req.RedactPatterns,
		UpdatedAtUnix: time.Now().UTC().Unix(), UpdatedBy: c.Caller.Username, Skip: skip,
	})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "save inventory policy", Err: err}
	}
	return s.policyView(ctx, pid, hid)
}

func boolOr(b *bool, fallback bool) bool {
	if b == nil {
		return fallback
	}
	return *b
}

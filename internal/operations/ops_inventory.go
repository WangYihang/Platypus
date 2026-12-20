package operations

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Host inventory operations (#460): the environment snapshot and the
// command history a host's collector plugins recorded, refreshing
// them, and the policy that decides what is collected and shown.
//
// Permissions (authz): inventory:read to see a snapshot at all (values
// masked), inventory:secrets to see values, inventory:history for the
// command history, inventory:refresh to collect, inventory:policy to
// change the policy. A policy in mode "masked" masks secret-looking
// values for every caller; mode "disabled" stops collection.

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
	Snapshot        json.RawMessage `json:"snapshot"`
	// Redaction is "none", "policy" (the host's policy masks secrets)
	// or "all" (the caller may not see values).
	Redaction    inventory.Redaction `json:"redaction"`
	MaskedValues int                 `json:"masked_values,omitempty"`
	PolicyMode   string              `json:"policy_mode"`
}

// CommandHistoryRequest filters a host's recorded command history.
type CommandHistoryRequest struct {
	HostTarget
	User   string `json:"user,omitempty"`
	Shell  string `json:"shell,omitempty"`
	Query  string `json:"query,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

func (r *CommandHistoryRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// CommandHistoryResult is one page of history, commands redacted under
// the host's policy.
type CommandHistoryResult struct {
	storage.CommandHistoryPage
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
}

func (s *Service) registerInventory() {
	s.GetHostEnvironment = define(s, Spec{
		Name:   "get_host_environment",
		Action: authz.InventoryRead,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.env.view"},
	}, s.getHostEnvironment)
	s.RefreshHostEnvironment = define(s, Spec{
		Name:        "refresh_host_environment",
		Action:      authz.InventoryRefresh,
		SideEffect:  Additive,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.env.refresh"},
	}, s.refreshHostEnvironment)
	s.ListCommandHistory = define(s, Spec{
		Name:   "list_command_history",
		Action: authz.InventoryHistory,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.history.view"},
	}, s.listCommandHistory)
	s.RefreshCommandHistory = define(s, Spec{
		Name:        "refresh_command_history",
		Action:      authz.InventoryRefresh,
		SideEffect:  Additive,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.history.refresh"},
	}, s.refreshCommandHistory)
	s.registerInventoryPolicy()
	s.registerInventoryStatus()
	s.registerInventorySearch()
}

// redactorFor builds the caller's redactor for the call's host: the
// host's effective policy, and whether authz lets the caller see
// values.
func (s *Service) redactorFor(ctx context.Context, c *Call) (*inventory.Redactor, *storage.InventoryPolicy, error) {
	pol, err := s.db.InventoryPolicies().Effective(ctx, c.Host.ProjectID, c.Host.ID)
	if err != nil {
		return nil, nil, &Error{Kind: KindInternal, Msg: "load inventory policy", Err: err}
	}
	canSee, err := s.authz.Can(ctx, &c.Caller.Principal, authz.InventorySecrets, c.Resource)
	if err != nil {
		return nil, nil, &Error{Kind: KindInternal, Msg: "authorization lookup", Err: err}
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
		Redaction: red.Level(), PolicyMode: policyMode(pol),
	}
	snap, err := s.db.EnvSnapshots().Get(ctx, c.Host.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "load environment snapshot", Err: err}
	}
	out.CollectedAtUnix, out.UpdatedAtUnix = snap.CollectedAtUnix, snap.UpdatedAtUnix
	out.Snapshot = redactPayload(red, inventory.PayloadAt(snap.Payload, snap.CollectedAtUnix))
	out.MaskedValues = red.Masked()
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

// collectTarget checks that the call's host can be collected from now:
// agent links wired, an agent registered, collection not disabled.
func (s *Service) collectTarget(ctx context.Context, c *Call) error {
	if s.links == nil {
		return Errorf(KindUnsupported, "live agent links not configured")
	}
	if _, err := needAgent(c); err != nil {
		return err
	}
	pol, err := s.db.InventoryPolicies().Effective(ctx, c.Host.ProjectID, c.Host.ID)
	if err != nil {
		return &Error{Kind: KindInternal, Msg: "load inventory policy", Err: err}
	}
	if pol != nil && pol.Mode == storage.InventoryModeDisabled {
		return Errorf(KindConflict, "inventory collection is disabled by policy")
	}
	return nil
}

// collectErr classifies a collector failure: offline agent, missing or
// disabled plugin (conflict), anything else upstream.
func collectErr(err error) error {
	var nc *core.ErrAgentNotConnected
	switch {
	case errors.As(err, &nc):
		return &Error{Kind: KindOffline, Msg: "agent not connected", Err: err}
	case errors.Is(err, inventory.ErrNoAgent):
		return &Error{Kind: KindNotFound, Msg: err.Error(), Err: err}
	case inventory.PluginUnavailable(err):
		return &Error{Kind: KindConflict, Msg: err.Error(), Err: err}
	}
	return &Error{Kind: KindUpstream, Msg: err.Error(), Err: err}
}

// collectFailure is collectErr, except that a missing collector the
// server holds back from an old agent says so and what to do (#463).
func (s *Service) collectFailure(ctx context.Context, c *Call, kind string, err error) error {
	if !inventory.PluginUnavailable(err) {
		return collectErr(err)
	}
	held, herr := inventory.HeldBack(ctx, s.db, c.Host.AgentID)
	if b := held[inventory.PluginFor(kind, c.Host.OS)]; herr == nil && b != nil {
		return &Error{Kind: KindConflict, Msg: inventory.HeldBackError(b).Error(), Err: err}
	}
	return collectErr(err)
}

func (s *Service) refreshHostEnvironment(ctx context.Context, c *Call, _ *RefreshRequest) (*HostEnvironmentResult, error) {
	if err := s.collectTarget(ctx, c); err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, inventory.Timeout)
	defer cancel()
	snap, err := inventory.RefreshEnvironment(cctx, s.links, s.db, c.Host, storage.InventoryTriggerManual)
	if err != nil {
		return nil, s.collectFailure(ctx, c, storage.InventoryKindEnv, err)
	}
	c.setMeta("processes", snap.ProcessCount)
	c.setMeta("files", snap.FileCount)
	return s.environmentResult(ctx, c)
}

func (s *Service) listCommandHistory(ctx context.Context, c *Call, req *CommandHistoryRequest) (*CommandHistoryResult, error) {
	pol, err := s.db.InventoryPolicies().Effective(ctx, c.Host.ProjectID, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "load inventory policy", Err: err}
	}
	red := historyRedactor(pol)
	for k, v := range map[string]string{"user": req.User, "shell": req.Shell, "query": req.Query} {
		if v != "" {
			c.setMeta(k, v)
		}
	}
	page, err := s.db.CommandHistory().List(ctx, c.Host.ID, storage.CommandHistoryFilter{
		User: req.User, Shell: req.Shell, Query: req.Query, Offset: req.Offset, Limit: req.Limit,
	})
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list command history", Err: err}
	}
	for i := range page.Entries {
		page.Entries[i].Command = red.Command(page.Entries[i].Command)
	}
	return &CommandHistoryResult{CommandHistoryPage: *page, Redaction: historyRedaction(red), MaskedValues: red.Masked()}, nil
}

// historyRedactor masks commands under the host's policy alone: a
// caller allowed to read the history sees the commands whether or not
// it may see environment values, but a masked policy applies to every
// caller.
func historyRedactor(pol *storage.InventoryPolicy) *inventory.Redactor {
	return inventory.NewRedactor(pol, true)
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
	cctx, cancel := context.WithTimeout(ctx, inventory.Timeout)
	defer cancel()
	n, err := inventory.RefreshCommandHistory(cctx, s.links, s.db, c.Host, storage.InventoryTriggerManual)
	if err != nil {
		return nil, s.collectFailure(ctx, c, storage.InventoryKindHistory, err)
	}
	c.setMeta("recorded", n)
	return &RefreshHistoryResult{Recorded: n}, nil
}

// --- policy ---

// InventoryPolicyRequest names a project's policy, or one host's when
// the target names a host.
type InventoryPolicyRequest struct {
	Project string `json:"project"`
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
	Mode           string   `json:"mode"`
	RedactPatterns []string `json:"redact_patterns"`
	// Inherit removes the row: a host falls back to its project's
	// policy, a project to the default.
	Inherit bool `json:"inherit,omitempty"`
	// CollectEnv / CollectHistory switch automatic (connect-time and
	// scheduled) collection of each kind; omitted means on (#461).
	CollectEnv     *bool `json:"collect_env,omitempty"`
	CollectHistory *bool `json:"collect_history,omitempty"`
}

// InventoryPolicyView is a policy as the API shows it.
type InventoryPolicyView struct {
	ProjectID string `json:"project_id"`
	HostID    string `json:"host_id,omitempty"`
	// Mode and RedactPatterns are the policy in effect at this level:
	// the row's own, or (Inherited) the project's or the default.
	Mode                  string   `json:"mode"`
	RedactPatterns        []string `json:"redact_patterns"`
	Inherited             bool     `json:"inherited"`
	UpdatedAtUnix         int64    `json:"updated_at_unix,omitempty"`
	UpdatedBy             string   `json:"updated_by,omitempty"`
	DefaultRedactPatterns []string `json:"default_redact_patterns"`
	// CollectEnv / CollectHistory: whether the environment / command
	// history is collected automatically (#461).
	CollectEnv     bool `json:"collect_env"`
	CollectHistory bool `json:"collect_history"`
}

func (s *Service) registerInventoryPolicy() {
	s.GetInventoryPolicy = define(s, Spec{
		Name:   "get_inventory_policy",
		Action: authz.InventoryRead,
	}, s.getInventoryPolicy)
	s.SetInventoryPolicy = define(s, Spec{
		Name:       "set_inventory_policy",
		Action:     authz.InventoryPolicy,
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
		CollectEnv: true, CollectHistory: true,
	}
	own, err := s.db.InventoryPolicies().Get(ctx, projectID, hostID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, &Error{Kind: KindInternal, Msg: "load inventory policy", Err: err}
	}
	p := own
	if own == nil {
		v.Inherited = true
		if hostID != "" {
			if p, err = s.db.InventoryPolicies().Effective(ctx, projectID, ""); err != nil {
				return nil, &Error{Kind: KindInternal, Msg: "load inventory policy", Err: err}
			}
		}
	}
	if p != nil {
		v.Mode, v.UpdatedAtUnix, v.UpdatedBy = p.Mode, p.UpdatedAtUnix, p.UpdatedBy
		v.CollectEnv, v.CollectHistory = !p.SkipEnv, !p.SkipHistory
		if p.RedactPatterns != nil {
			v.RedactPatterns = p.RedactPatterns
		}
	}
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
			return nil, &Error{Kind: KindInternal, Msg: "save inventory policy", Err: err}
		}
		return s.policyView(ctx, pid, hid)
	}
	if !storage.ValidInventoryMode(req.Mode) {
		return nil, Errorf(KindInvalidArgument, "mode must be full, masked or disabled")
	}
	if err := inventory.ValidatePatterns(req.RedactPatterns); err != nil {
		return nil, Errorf(KindInvalidArgument, "%s", err.Error())
	}
	c.setMeta("mode", req.Mode)
	c.setMeta("redact_patterns", len(req.RedactPatterns))
	err := s.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{
		ProjectID: pid, HostID: hid, Mode: req.Mode, RedactPatterns: req.RedactPatterns,
		UpdatedAtUnix: time.Now().UTC().Unix(), UpdatedBy: c.Caller.Username,
		SkipEnv: !boolOr(req.CollectEnv, true), SkipHistory: !boolOr(req.CollectHistory, true),
	})
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "save inventory policy", Err: err}
	}
	return s.policyView(ctx, pid, hid)
}

func boolOr(b *bool, fallback bool) bool {
	if b == nil {
		return fallback
	}
	return *b
}

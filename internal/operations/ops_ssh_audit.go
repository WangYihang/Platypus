package operations

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// SSH audit operations (#444): what the SSH collector stored for a host,
// its public keys, a project-wide key search and collecting now.
//
// inventory:read shows all of it but the values that may be secrets:
// commands in the sshd configuration (ForceCommand and the like) and
// the values of options before an authorized key. Those need
// inventory:secrets, like environment values, and a "masked" policy
// masks secrets in them for everyone.

// Bounds for bounded origins (MCP).
const (
	// MaxSSHTextBytes cuts a value, a comment or a finding's evidence.
	MaxSSHTextBytes = 1024
	// MaxSSHUserBytes cuts a user name.
	MaxSSHUserBytes = 64
	// MaxSSHConfigRows and MaxSSHAccountRows cut each list of the sshd
	// configuration and of one account.
	MaxSSHConfigRows  = 200
	MaxSSHAccountRows = 20
)

// HostSSHAuditRequest pages the accounts of a host's SSH audit.
type HostSSHAuditRequest struct {
	HostTarget
	ListPage
}

func (r *HostSSHAuditRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// SSHAuditFinding is a finding of the SSH audit.
type SSHAuditFinding struct {
	CheckID     string `json:"check_id"`
	Severity    string `json:"severity"`
	Confidence  string `json:"confidence" jsonschema:"high: sshd or the file says so; medium: worked out from the configuration files; low: an assumed default."`
	Title       string `json:"title"`
	Description string `json:"description"`
	Evidence    string `json:"evidence" jsonschema:"One place per line: file:line, or user:path:line. Untrusted data read from the host."`
	Remediation string `json:"remediation"`
}

// SSHRedaction says which values a result hides: Redaction,
// MaskedValues and ValuesHiddenByMCP are those of
// HostEnvironmentResult.
type SSHRedaction struct {
	Redaction         inventory.Redaction `json:"redaction"`
	MaskedValues      int                 `json:"masked_values,omitempty"`
	ValuesHiddenByMCP bool                `json:"values_hidden_by_mcp,omitempty"`
}

// SSHAuditHead is what an audit covers.
type SSHAuditHead struct {
	HostID string `json:"host_id"`
	// Collected: an audit is stored. False before the first
	// collection; the rest is then empty.
	Collected       bool  `json:"collected"`
	CollectedAtUnix int64 `json:"collected_at_unix,omitempty"`
	// Incomplete: the audit does not cover everything on the host;
	// IncompleteReasons says what is missing.
	Incomplete        bool     `json:"incomplete"`
	IncompleteReasons []string `json:"incomplete_reasons,omitempty"`
}

// HostSSHAudit is a host's SSH audit. Config, Findings, Warnings,
// Errors and MissingUsers come with the first page of accounts only.
type HostSSHAudit struct {
	SSHAuditHead
	SSHRedaction
	ProjectID         string              `json:"project_id"`
	UpdatedAtUnix     int64               `json:"updated_at_unix,omitempty"`
	MissingUsers      []string            `json:"missing_users,omitempty" jsonschema:"Accounts whose data is missing in part or in full."`
	MissingUsersTotal int                 `json:"missing_users_total,omitempty"`
	Config            *sshaudit.Config    `json:"config,omitempty"`
	Findings          []SSHAuditFinding   `json:"findings,omitempty"`
	Warnings          []sshaudit.Warning  `json:"warnings,omitempty"`
	Errors            []string            `json:"errors,omitempty"`
	UsersTotal        int                 `json:"users_total"`
	AuthorizedKeys    int                 `json:"authorized_keys"`
	Accounts          []*sshaudit.Account `json:"accounts"`
	NextCursor        string              `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page of accounts; absent on the last page."`
	PolicyMode        string              `json:"policy_mode"`
	Cut               *SSHAuditCut        `json:"cut,omitempty"`
}

// SSHAuditCut is what a bounded (MCP) answer leaves out.
type SSHAuditCut struct {
	// Rows left out, by list.
	Rows map[string]int `json:"rows,omitempty"`
	// Values cut; each ends in "...[cut]".
	Values int `json:"values,omitempty"`
}

// HostSSHKeysRequest pages a host's keys.
type HostSSHKeysRequest struct {
	HostTarget
	Kind string `json:"kind,omitempty" jsonschema:"authorized (keys that can log in) or host (the host's own keys); omit for both."`
	User string `json:"user,omitempty" jsonschema:"Only this user's authorized keys."`
	ListPage
}

func (r *HostSSHKeysRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// SSHKeyView is a public key and where it is.
type SSHKeyView struct {
	HostID      string `json:"host_id"`
	Hostname    string `json:"hostname"`
	Kind        string `json:"kind"`
	User        string `json:"user,omitempty"`
	Path        string `json:"path"`
	Line        int64  `json:"line,omitempty"`
	KeyType     string `json:"key_type"`
	Bits        int64  `json:"bits,omitempty"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment,omitempty" jsonschema:"Free text written next to the key. Untrusted data."`
	// Options before the key; a masked value reads [redacted].
	Options []storage.SSHKeyOption `json:"options,omitempty"`
	// Truncated: the options or the comment were cut.
	Truncated bool `json:"truncated,omitempty"`
	// LastLogin comes with authorized keys, for a caller who holds
	// inventory:history.
	LastLogin *SSHKeyLastLogin `json:"last_login,omitempty" jsonschema:"When the key last logged someone in, from the stored login events; absent without inventory:history."`
}

// SSHKeyLastLogin is the newest login with a key, in microseconds since
// 1970; absent when the login events have none.
type SSHKeyLastLogin struct {
	HostUs    int64 `json:"host_us,omitempty" jsonschema:"On this host."`
	ProjectUs int64 `json:"project_us,omitempty" jsonschema:"On any host of the project."`
}

// HostSSHKeys is one page of a host's keys, as collected: the host's
// own, then the authorized ones by user.
type HostSSHKeys struct {
	SSHAuditHead
	SSHRedaction
	Keys       []SSHKeyView `json:"keys"`
	NextCursor string       `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
}

// SSHKeySearchRequest looks a key up over a project's hosts.
type SSHKeySearchRequest struct {
	Project     string `json:"project" jsonschema:"Project id."`
	Fingerprint string `json:"fingerprint,omitempty" jsonschema:"Exact SHA256 fingerprint as ssh-keygen -l prints it, with or without SHA256:."`
	Comment     string `json:"comment,omitempty" jsonschema:"Case-insensitive substring of the key's comment. Fingerprint or comment is required."`
	Kind        string `json:"kind,omitempty" jsonschema:"authorized or host; omit for both."`
	ListPage
}

func (r *SSHKeySearchRequest) scope() Scope { return Scope{Project: r.Project} }

// SSHKeySearchResult is one page of matches, by fingerprint, then host.
type SSHKeySearchResult struct {
	SSHRedaction
	Keys       []SSHKeyView `json:"keys"`
	NextCursor string       `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
}

// SSHAuditRefreshed sums up a collection.
type SSHAuditRefreshed struct {
	SSHAuditHead
	Accounts       int                    `json:"accounts"`
	AuthorizedKeys int                    `json:"authorized_keys"`
	HostKeys       int                    `json:"host_keys"`
	Findings       storage.SeverityCounts `json:"findings" jsonschema:"Number of findings by severity."`
	// Warnings: what the collection could not read or left out, as in
	// the collection status.
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Service) registerSSHAudit() {
	s.GetHostSSHAudit = define(s, Spec{
		Name:   "get_host_ssh_audit",
		Action: authz.InventoryRead,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.ssh.view", Target: TargetHost},
	}, s.getHostSSHAudit)
	s.ListHostSSHKeys = define(s, Spec{
		Name:   "list_host_ssh_keys",
		Action: authz.InventoryRead,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.ssh.keys", Target: TargetHost},
	}, s.listHostSSHKeys)
	s.SearchSSHKeys = define(s, Spec{
		Name:   "search_ssh_keys",
		Action: authz.InventoryRead,
		Audit:  &AuditSpec{Category: storage.CategoryProject, Action: "inventory.ssh.search"},
	}, s.searchSSHKeys)
	s.RefreshHostSSHAudit = define(s, Spec{
		Name:        "refresh_host_ssh_audit",
		Action:      authz.InventoryRefresh,
		SideEffect:  Additive,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.ssh.refresh", Target: TargetHost},
	}, s.refreshHostSSHAudit)
}

// loadSSHAudit returns the host's stored audit, nil before the first
// collection.
func (s *Service) loadSSHAudit(ctx context.Context, hostID string) (*sshaudit.Audit, *storage.HostSnapshot, error) {
	snap, err := s.db.SSHAudits().Get(ctx, hostID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil, nil
	}
	audit := &sshaudit.Audit{}
	if err == nil {
		err = json.Unmarshal(snap.Payload, audit)
	}
	if err != nil {
		return nil, nil, &Error{Kind: KindInternal, Msg: "load SSH audit", Err: err}
	}
	// A payload kept because nothing changed has its first time.
	audit.CollectedAtUnix = snap.CollectedAtUnix
	return audit, snap, nil
}

func sshAuditHead(hostID string, a *sshaudit.Audit) SSHAuditHead {
	if a == nil {
		return SSHAuditHead{HostID: hostID}
	}
	return SSHAuditHead{
		HostID: hostID, Collected: true, CollectedAtUnix: a.CollectedAtUnix,
		Incomplete: a.Incomplete, IncompleteReasons: a.IncompleteReasons,
	}
}

func (s *Service) getHostSSHAudit(ctx context.Context, c *Call, req *HostSSHAuditRequest) (*HostSSHAudit, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	after, err := decodeAccountCursor(req.Cursor)
	if err != nil {
		return nil, err
	}
	red, pol, err := s.redactorFor(ctx, c)
	if err != nil {
		return nil, err
	}
	audit, snap, err := s.loadSSHAudit(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	out := &HostSSHAudit{
		SSHAuditHead: sshAuditHead(c.Host.ID, audit), ProjectID: c.Host.ProjectID,
		Accounts: []*sshaudit.Account{}, PolicyMode: policyMode(pol),
	}
	if audit != nil {
		out.UpdatedAtUnix, out.UsersTotal, out.AuthorizedKeys = snap.UpdatedAtUnix, audit.UsersTotal, audit.AuthorizedKeys
		out.Accounts, out.NextCursor = accountPage(audit.Accounts, after, page.Size())
		if req.Cursor == "" {
			if err := s.sshAuditFirstPage(ctx, out, audit); err != nil {
				return nil, err
			}
			maskSSHConfig(red, out.Config)
		}
	}
	if c.Caller.Origin.bounded() {
		out.bound()
	}
	out.SSHRedaction = sshRedaction(c, red.Level(), red.Masked())
	setViewMeta(c, out.Redaction, out.MaskedValues, len(out.Accounts), 0)
	return out, nil
}

func (s *Service) sshAuditFirstPage(ctx context.Context, out *HostSSHAudit, audit *sshaudit.Audit) error {
	findings, _, err := s.db.SSHAudits().Findings(ctx, out.HostID)
	if err != nil {
		return &Error{Kind: KindInternal, Msg: "load SSH findings", Err: err}
	}
	for _, f := range findings {
		out.Findings = append(out.Findings, SSHAuditFinding{
			CheckID: f.CheckID, Severity: f.Severity, Confidence: f.Confidence, Title: f.Title,
			Description: f.Description, Evidence: f.Evidence, Remediation: f.Remediation,
		})
	}
	out.Config, out.Warnings, out.Errors = &audit.Config, audit.Warnings, audit.Errors
	out.MissingUsers, out.MissingUsersTotal = audit.MissingUsers, audit.MissingUsersTotal
	return nil
}

// The cursor of an account page is the last account's name, so accounts
// added or removed by a collection between two pages shift nothing.
func decodeAccountCursor(cursor string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	name, ok := strings.CutPrefix(string(raw), "account:")
	if err != nil || !ok || name == "" {
		return "", Errorf(KindInvalidArgument, "invalid cursor")
	}
	return name, nil
}

func accountPage(all []*sshaudit.Account, after string, size int) ([]*sshaudit.Account, string) {
	start, _ := slices.BinarySearchFunc(all, after, func(a *sshaudit.Account, name string) int {
		if a.User <= name {
			return -1
		}
		return 1
	})
	page := all[start:min(start+size, len(all))]
	if start+size >= len(all) {
		return page, ""
	}
	return page, base64.RawURLEncoding.EncodeToString([]byte("account:" + page[len(page)-1].User))
}

func sshRedaction(c *Call, level inventory.Redaction, masked int) SSHRedaction {
	return SSHRedaction{Redaction: level, MaskedValues: masked, ValuesHiddenByMCP: c.Caller.MaskInventoryValues}
}

// sshCommandKeywords are the sshd settings whose value is a command, or
// sets variables: a secret may be in it.
var sshCommandKeywords = []string{"forcecommand", "authorizedkeyscommand", "authorizedprincipalscommand", "subsystem", "setenv"}

// maskSSHValue masks a value that may hold a secret: in full for a
// caller who may not see values, else the secrets a masked policy finds
// in it.
func maskSSHValue(red *inventory.Redactor, name, value string) string {
	if red.Level() == inventory.RedactAll {
		return red.Value(name, value)
	}
	return red.Command(value)
}

func maskSSHSetting(red *inventory.Redactor, keyword string, value *string) {
	if slices.Contains(sshCommandKeywords, keyword) && *value != "none" {
		*value = maskSSHValue(red, keyword, *value)
	}
}

func maskSSHConfig(red *inventory.Redactor, c *sshaudit.Config) {
	for i := range c.Settings {
		maskSSHSetting(red, c.Settings[i].Keyword, &c.Settings[i].Value)
	}
	for _, e := range []*sshaudit.Effective{&c.Effective, &c.EffectiveRoot} {
		for i := range e.Settings {
			maskSSHSetting(red, e.Settings[i].Keyword, &e.Settings[i].Value)
		}
	}
	for i := range c.ExternalKeySources {
		maskSSHSetting(red, c.ExternalKeySources[i].Keyword, &c.ExternalKeySources[i].Value)
	}
}

// --- bounds ---

func (cut *SSHAuditCut) text(limit int, values ...*string) {
	for _, v := range values {
		if v == nil {
			continue
		}
		if short, did := clipText(*v, limit); did {
			*v = short + "...[cut]"
			cut.Values++
		}
	}
}

func cutRows[T any](cut *SSHAuditCut, name string, rows *[]T, limit int) {
	if n := len(*rows) - limit; n > 0 {
		*rows = (*rows)[:limit]
		cut.Rows[name] += n
	}
}

// bound cuts what a model's context cannot take, and says so in Cut.
func (r *HostSSHAudit) bound() {
	cut := &SSHAuditCut{Rows: map[string]int{}}
	if r.Config != nil {
		cut.config(r.Config)
	}
	cutRows(cut, "warnings", &r.Warnings, MaxSSHConfigRows)
	cutRows(cut, "missing_users", &r.MissingUsers, MaxSSHConfigRows)
	for i := range r.Findings {
		cut.text(MaxSSHTextBytes, &r.Findings[i].Evidence)
	}
	for _, a := range r.Accounts {
		cut.account(a)
	}
	if len(cut.Rows) > 0 || cut.Values > 0 {
		r.Cut = cut
	}
}

func (cut *SSHAuditCut) config(c *sshaudit.Config) {
	cutRows(cut, "config.files", &c.Files, MaxSSHConfigRows)
	cutRows(cut, "config.match_blocks", &c.MatchBlocks, MaxSSHConfigRows)
	cutRows(cut, "config.settings", &c.Settings, MaxSSHConfigRows)
	cutRows(cut, "config.effective", &c.Effective.Settings, MaxSSHConfigRows)
	cutRows(cut, "config.effective_root", &c.EffectiveRoot.Settings, MaxSSHConfigRows)
	cutRows(cut, "config.external_key_sources", &c.ExternalKeySources, MaxSSHConfigRows)
	cutRows(cut, "config.host_keys", &c.HostKeys, MaxSSHConfigRows)
	cutRows(cut, "config.private_host_keys", &c.PrivateHostKeys, MaxSSHConfigRows)
	cutRows(cut, "config.warnings", &c.Warnings, MaxSSHConfigRows)
	for i := range c.Settings {
		cut.text(MaxSSHTextBytes, &c.Settings[i].Value)
	}
	for _, e := range []*sshaudit.Effective{&c.Effective, &c.EffectiveRoot} {
		for i := range e.Settings {
			cut.text(MaxSSHTextBytes, &e.Settings[i].Value)
		}
	}
	for i := range c.ExternalKeySources {
		cut.text(MaxSSHTextBytes, &c.ExternalKeySources[i].Value)
	}
}

func (cut *SSHAuditCut) account(a *sshaudit.Account) {
	cut.text(MaxSSHUserBytes, &a.User)
	cut.text(MaxSSHTextBytes, &a.Home, &a.Shell)
	cutRows(cut, "accounts.authorized_keys_files", &a.AuthorizedKeysFiles, MaxSSHAccountRows)
	cutRows(cut, "accounts.invalid_key_lines", &a.InvalidKeyLines, MaxSSHAccountRows)
	cutRows(cut, "accounts.private_keys", &a.PrivateKeys, MaxSSHAccountRows)
	cutRows(cut, "accounts.known_hosts", &a.KnownHosts, MaxSSHAccountRows)
	cutRows(cut, "accounts.client_configs", &a.ClientConfigs, MaxSSHAccountRows)
	cutRows(cut, "accounts.client_hosts", &a.ClientHosts, MaxSSHAccountRows)
	cutRows(cut, "accounts.warnings", &a.Warnings, MaxSSHAccountRows)
	for i := range a.ClientHosts {
		h := &a.ClientHosts[i]
		cutRows(cut, "accounts.client_hosts.patterns", &h.Patterns, MaxSSHAccountRows)
		cutRows(cut, "accounts.client_hosts.identity_files", &h.IdentityFiles, MaxSSHAccountRows)
		cut.text(MaxSSHTextBytes, h.Hostname, h.RemoteUser, h.Port, h.ProxyJump)
		for _, list := range [][]string{h.Patterns, h.IdentityFiles} {
			for j := range list {
				cut.text(MaxSSHTextBytes, &list[j])
			}
		}
	}
}

// --- keys ---

func validKeyKind(kind string) error {
	switch kind {
	case "", storage.SSHKeyAuthorized, storage.SSHKeyHost:
		return nil
	}
	return Errorf(KindInvalidArgument, "kind must be %s or %s", storage.SSHKeyAuthorized, storage.SSHKeyHost)
}

// sshKeyPage reads one page of keys as the caller may see them, each
// under its host's policy.
func (s *Service) sshKeyPage(ctx context.Context, c *Call, f storage.SSHKeyFilter, p ListPage) ([]SSHKeyView, string, SSHRedaction, error) {
	none := SSHRedaction{}
	page, err := p.page()
	if err != nil {
		return nil, "", none, err
	}
	keys, next, err := s.db.SSHAudits().Keys(ctx, f, page)
	if err != nil {
		return nil, "", none, listError("list SSH keys", err)
	}
	reds, err := s.valueRedactors(ctx, c)
	if err != nil {
		return nil, "", none, err
	}
	bounded, cut := c.Caller.Origin.bounded(), 0
	out := make([]SSHKeyView, len(keys))
	for i, k := range keys {
		red, err := reds.get(ctx, &storage.Host{ID: k.HostID, ProjectID: k.ProjectID})
		if err != nil {
			return nil, "", none, err
		}
		out[i] = sshKeyView(red, k)
		if bounded {
			cut += boolInt(out[i].bound())
		}
	}
	if err := s.addKeyUse(ctx, c, out); err != nil {
		return nil, "", none, err
	}
	setViewMeta(c, reds.level, reds.masked(), len(out), cut)
	return out, next, sshRedaction(c, reds.level, reds.masked()), nil
}

func sshKeyView(red *inventory.Redactor, k *storage.SSHKey) SSHKeyView {
	for i, o := range k.Options {
		if o.Value != nil {
			masked := maskSSHValue(red, o.Name, *o.Value)
			k.Options[i].Value = &masked
		}
	}
	return SSHKeyView{
		HostID: k.HostID, Hostname: k.Hostname, Kind: k.Kind, User: k.User, Path: k.Path, Line: k.Line, KeyType: k.KeyType,
		Bits: k.Bits, Fingerprint: k.Fingerprint, Comment: k.Comment, Options: k.Options, Truncated: k.Truncated,
	}
}

// bound cuts the key's texts and says whether it did.
func (k *SSHKeyView) bound() bool {
	cut := &SSHAuditCut{Rows: map[string]int{}}
	cut.text(MaxSSHUserBytes, &k.User)
	cut.text(MaxSSHTextBytes, &k.Path, &k.Comment)
	cutRows(cut, "options", &k.Options, MaxSSHAccountRows)
	for i := range k.Options {
		cut.text(MaxSSHTextBytes, k.Options[i].Value)
	}
	did := cut.Values > 0 || len(cut.Rows) > 0
	k.Truncated = k.Truncated || did
	return did
}

func (s *Service) listHostSSHKeys(ctx context.Context, c *Call, req *HostSSHKeysRequest) (*HostSSHKeys, error) {
	if err := validKeyKind(req.Kind); err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{"kind": req.Kind, "user": req.User})
	audit, _, err := s.loadSSHAudit(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	out := &HostSSHKeys{SSHAuditHead: sshAuditHead(c.Host.ID, audit)}
	out.Keys, out.NextCursor, out.SSHRedaction, err = s.sshKeyPage(ctx, c, storage.SSHKeyFilter{
		ProjectID: c.Host.ProjectID, HostID: c.Host.ID, Kind: req.Kind, User: req.User,
	}, req.ListPage)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// sshFingerprint is a fingerprint a caller gave, as it is stored.
func sshFingerprint(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "SHA256:") {
		return s
	}
	return "SHA256:" + s
}

func (s *Service) searchSSHKeys(ctx context.Context, c *Call, req *SSHKeySearchRequest) (*SSHKeySearchResult, error) {
	if err := validKeyKind(req.Kind); err != nil {
		return nil, err
	}
	fingerprint, comment := sshFingerprint(req.Fingerprint), strings.TrimSpace(req.Comment)
	if fingerprint == "" && comment == "" {
		return nil, Errorf(KindInvalidArgument, "fingerprint or comment is required")
	}
	setSearchMeta(c, map[string]string{"kind": req.Kind, "fingerprint": fingerprint, "comment": comment})
	out := &SSHKeySearchResult{}
	var err error
	out.Keys, out.NextCursor, out.SSHRedaction, err = s.sshKeyPage(ctx, c, storage.SSHKeyFilter{
		ProjectID: req.Project, Fingerprint: fingerprint, Comment: comment, Kind: req.Kind,
	}, req.ListPage)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) refreshHostSSHAudit(ctx context.Context, c *Call, _ *RefreshRequest) (*SSHAuditRefreshed, error) {
	if err := s.collectTarget(ctx, c); err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, inventory.Timeout)
	defer cancel()
	audit, warnings, err := inventory.RefreshSSHAudit(cctx, s.links, s.db, c.Host, storage.InventoryTriggerManual)
	if err != nil {
		return nil, s.collectFailure(ctx, c, storage.InventoryKindSSHAudit, err)
	}
	findings, _, err := s.db.SSHAudits().Findings(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "load SSH findings", Err: err}
	}
	_, counts := (&storage.SSHSecurity{Findings: findings}).Apply(nil)
	c.setMeta("accounts", len(audit.Accounts))
	c.setMeta("authorized_keys", audit.AuthorizedKeys)
	c.setMeta("incomplete", audit.Incomplete)
	return &SSHAuditRefreshed{
		SSHAuditHead: sshAuditHead(c.Host.ID, audit), Accounts: len(audit.Accounts), AuthorizedKeys: audit.AuthorizedKeys,
		HostKeys: len(audit.Config.HostKeys), Findings: counts, Warnings: warnings,
	}, nil
}

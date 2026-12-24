package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The SSH audit collector. There is one for Linux; on any other
// OS it is not installed and the status says so.
const (
	SSHAuditPluginID = "com.platypus.sys-ssh-audit-linux"
	sshConfigMethod  = "collect_ssh_config"
	sshKeysMethod    = "collect_ssh_keys"
)

var sshAuditPlugins = map[string]string{"": SSHAuditPluginID}

// sshAuditLimits bound one collection. Whatever they leave out is
// named in the snapshot (Audit.Incomplete).
type sshAuditLimits struct {
	// keysPerUser is reached by one account with a very long
	// authorized_keys: the collector then moves on to the next account.
	keysPerUser int
	keys        int
	// accountBytes and totalBytes bound everything but the keys.
	accountBytes int
	totalBytes   int
	pages        int
	// budget is when no further page is asked for, which leaves the last
	// one its time under Timeout.
	budget time.Duration
}

var defaultSSHAuditLimits = sshAuditLimits{
	keysPerUser: 2000, keys: 20_000,
	accountBytes: 512 << 10, totalBytes: 16 << 20,
	pages: 400, budget: 75 * time.Second,
}

const (
	sshPageMaxItems = 1000
	// sshMaxMissingUsers names are kept; the rest is counted.
	sshMaxMissingUsers = 1000
	sshMaxAccounts     = 50_000
)

type sshKeysPage struct {
	Items      []json.RawMessage `json:"items"`
	NextCursor string            `json:"next_cursor"`
	Done       bool              `json:"done"`
	Truncated  bool              `json:"truncated"`
	UsersTotal int               `json:"users_total"`
	Errors     []string          `json:"errors"`
}

// sshKeyItem is an authorized_key item.
type sshKeyItem struct {
	File        string                 `json:"file"`
	Line        int64                  `json:"line"`
	KeyType     string                 `json:"key_type"`
	Bits        *int64                 `json:"bits"`
	Fingerprint string                 `json:"fingerprint"`
	Comment     string                 `json:"comment"`
	Options     []storage.SSHKeyOption `json:"options"`
	Truncated   bool                   `json:"truncated"`
}

type sshCollectState struct {
	audit  *sshaudit.Audit
	keys   []*storage.SSHKey
	limits sshAuditLimits
	// account is the one the last item was about, bytes its size so far.
	account *sshaudit.Account
	bytes   int
	total   int
	// skip is the account whose further items are not wanted.
	skip    string
	missing map[string]bool
}

// missingUser records that some of user's data was left out.
func (s *sshCollectState) missingUser(user, reason string) {
	s.incomplete(reason)
	if s.missing[user] {
		return
	}
	s.missing[user] = true
	s.audit.MissingUsersTotal++
	if len(s.audit.MissingUsers) < sshMaxMissingUsers {
		s.audit.MissingUsers = append(s.audit.MissingUsers, user)
	}
	if s.account != nil && s.account.User == user {
		s.account.Incomplete = true
	}
}

func (s *sshCollectState) incomplete(reason string) {
	s.audit.Incomplete = true
	s.audit.IncompleteReasons = appendNotes(s.audit.IncompleteReasons, []string{hostaudit.OneLine(reason)}, 1000)
}

// addItem adds one item of a page. A kind this server does not know,
// from a newer collector, is reported.
func (s *sshCollectState) addItem(raw json.RawMessage) error {
	var head struct {
		Kind string `json:"kind"`
		User string `json:"user"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return err
	}
	if head.User == "" {
		if head.Kind != "warning" {
			s.incomplete("the collector returned a " + head.Kind + " item about no account")
			return nil
		}
		if s.total += len(raw); s.total > s.limits.totalBytes {
			s.incomplete("the audit is over its size limit: warnings left out")
			return nil
		}
		return appendItem(raw, &s.audit.Warnings)
	}
	if s.account == nil || s.account.User != head.User {
		if len(s.audit.Accounts) >= sshMaxAccounts {
			s.incomplete(fmt.Sprintf("more than %d accounts: the rest left out", sshMaxAccounts))
			return nil
		}
		s.account = &sshaudit.Account{User: head.User}
		s.bytes = 0
		s.audit.Accounts = append(s.audit.Accounts, s.account)
	}
	if head.Kind == "authorized_key" {
		return s.addKey(head.User, raw)
	}
	if head.Kind != "user" {
		s.bytes += len(raw)
		s.total += len(raw)
		switch {
		case s.bytes > s.limits.accountBytes:
			s.missingUser(head.User, fmt.Sprintf("more than %d KiB about one account: the rest of it left out", s.limits.accountBytes>>10))
			return nil
		case s.total > s.limits.totalBytes:
			s.missingUser(head.User, fmt.Sprintf("the audit is over %d MiB: only the accounts and their keys are listed from there on", s.limits.totalBytes>>20))
			return nil
		}
	}
	return s.addToAccount(head.Kind, raw)
}

func appendItem[T any](raw json.RawMessage, to *[]T) error {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	*to = append(*to, v)
	return nil
}

func (s *sshCollectState) addToAccount(kind string, raw json.RawMessage) error {
	a := s.account
	switch kind {
	case "user":
		return json.Unmarshal(raw, a)
	case "authorized_keys_file":
		return appendItem(raw, &a.AuthorizedKeysFiles)
	case "invalid_key_lines":
		return appendItem(raw, &a.InvalidKeyLines)
	case "private_key":
		return appendItem(raw, &a.PrivateKeys)
	case "known_hosts":
		return appendItem(raw, &a.KnownHosts)
	case "client_config":
		return appendItem(raw, &a.ClientConfigs)
	case "client_host":
		return appendItem(raw, &a.ClientHosts)
	case "warning":
		return appendItem(raw, &a.Warnings)
	}
	s.missingUser(a.User, "the collector returned "+kind+" items, which this server does not know")
	return nil
}

func (s *sshCollectState) addKey(user string, raw json.RawMessage) error {
	reason := ""
	switch {
	case s.account.AuthorizedKeys >= s.limits.keysPerUser:
		reason = fmt.Sprintf("more than %d authorized keys for one account: the rest left out", s.limits.keysPerUser)
	case s.audit.AuthorizedKeys >= s.limits.keys:
		reason = fmt.Sprintf("more than %d authorized keys on the host: the rest left out", s.limits.keys)
	}
	if reason != "" {
		s.missingUser(user, reason)
		s.skip = user
		return nil
	}
	var k sshKeyItem
	if err := json.Unmarshal(raw, &k); err != nil {
		return err
	}
	key := &storage.SSHKey{
		Kind: storage.SSHKeyAuthorized, User: user, Path: k.File, Line: k.Line, KeyType: k.KeyType,
		Fingerprint: k.Fingerprint, Comment: k.Comment, Options: k.Options, Truncated: k.Truncated,
	}
	if k.Bits != nil {
		key.Bits = *k.Bits
	}
	s.keys = append(s.keys, key)
	s.account.AuthorizedKeys++
	s.audit.AuthorizedKeys++
	return nil
}

// unreached says which accounts the collection did not get to.
func (s *sshCollectState) unreached(why string) {
	reached := len(s.audit.Accounts)
	from := "none was reached"
	if s.account != nil {
		s.missingUser(s.account.User, why)
		from = fmt.Sprintf("those after %q in name order are missing", s.account.User)
	}
	s.incomplete(fmt.Sprintf("%s: %d of %d accounts collected, %s", why, reached, s.audit.UsersTotal, from))
}

func (s *sshCollectState) addPage(pg *sshKeysPage) error {
	s.audit.UsersTotal = pg.UsersTotal
	// The same ones come with every page.
	s.audit.Errors = appendNotes(s.audit.Errors, pg.Errors, 1000)
	if pg.Truncated {
		s.incomplete("the collector left out items that do not fit a page")
	}
	for _, raw := range pg.Items {
		if err := s.addItem(raw); err != nil {
			return fmt.Errorf("decode %s item: %w", sshKeysMethod, err)
		}
	}
	return nil
}

// collectSSHKeys pages the accounts and their keys.
func collectSSHKeys(ctx context.Context, svc *core.AgentLinkService, agentID, pluginID string, s *sshCollectState) error {
	stopped, err := walkPages("", s.limits.pages, s.limits.budget, func(cursor string) (string, bool, error) {
		var pg sshKeysPage
		req := map[string]any{"cursor": cursor, "max_items": sshPageMaxItems, "max_bytes": pageMaxBytes}
		if s.skip != "" {
			req["skip_user"] = s.skip
		}
		if err := CallPluginJSON(ctx, svc, agentID, pluginID, sshKeysMethod, req, &pg); err != nil {
			return "", false, err
		}
		// A page may hold no items and not be the last.
		return pg.NextCursor, pg.Done, s.addPage(&pg)
	})
	if stopped != "" {
		s.unreached(stopped)
	}
	return err
}

// CollectSSHAudit collects the host's SSH audit through the
// sys-ssh-audit plugin and stores it with its findings. Command values
// are stored as they are: what a caller sees is decided on reading. A
// call that fails leaves the previous audit in place; a limit that is
// reached saves the audit marked incomplete.
func CollectSSHAudit(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (*sshaudit.Audit, error) {
	return collectSSHAudit(ctx, svc, db, host, defaultSSHAuditLimits)
}

func collectSSHAudit(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, limits sshAuditLimits,
) (*sshaudit.Audit, error) {
	if host == nil || host.AgentID == "" {
		return nil, ErrNoAgent
	}
	audit := &sshaudit.Audit{
		CollectedAtUnix: time.Now().UTC().Unix(), RulesVersion: sshaudit.RulesVersion, Accounts: []*sshaudit.Account{},
	}
	s := &sshCollectState{audit: audit, limits: limits, missing: map[string]bool{}}
	pluginID := pluginForOS(sshAuditPlugins, host.OS)
	if err := CallPluginJSON(ctx, svc, host.AgentID, pluginID, sshConfigMethod, map[string]any{}, &audit.Config); err != nil {
		return nil, err
	}
	if audit.Config.Truncated {
		s.incomplete("the sshd configuration was not collected in full, see its warnings")
	}
	s.keys = hostKeyRows(audit.Config.HostKeys)
	if err := collectSSHKeys(ctx, svc, host.AgentID, pluginID, s); err != nil {
		return nil, err
	}
	audit.KeysDigest = contentHash(s.keys)
	return audit, saveSSHAudit(ctx, db, host, audit, s.keys)
}

func hostKeyRows(keys []sshaudit.HostKey) []*storage.SSHKey {
	out := make([]*storage.SSHKey, len(keys))
	for i, k := range keys {
		out[i] = &storage.SSHKey{Kind: storage.SSHKeyHost, Path: k.Path, KeyType: k.Type, Fingerprint: k.Fingerprint}
		if k.Bits != nil {
			out[i].Bits = *k.Bits
		}
	}
	return out
}

func saveSSHAudit(ctx context.Context, db *storage.DB, host *storage.Host, audit *sshaudit.Audit, keys []*storage.SSHKey) error {
	payload, err := json.Marshal(audit)
	if err != nil {
		return fmt.Errorf("marshal ssh audit: %w", err)
	}
	undated := *audit
	undated.CollectedAtUnix = 0
	return db.SSHAudits().Save(ctx, &storage.HostSnapshot{
		HostID: host.ID, ProjectID: host.ProjectID, CollectedAtUnix: audit.CollectedAtUnix, UpdatedAtUnix: time.Now().UTC().Unix(),
		Payload: payload, ContentHash: contentHash(&undated),
	}, keys, func(shared storage.SharedKeys) []*storage.AuditFinding {
		return sshaudit.Evaluate(audit, keys, shared)
	})
}

// sshStatusWarnings are the audit's notes for the collection status,
// what is missing first.
func sshStatusWarnings(a *sshaudit.Audit) []string {
	if a == nil {
		return nil
	}
	out := append([]string{}, a.IncompleteReasons...)
	if len(a.MissingUsers) > 0 {
		names := a.MissingUsers[:min(len(a.MissingUsers), 10)]
		more := ""
		if n := a.MissingUsersTotal - len(names); n > 0 {
			more = fmt.Sprintf(" and %d more", n)
		}
		out = append(out, "not collected in full: "+strings.Join(names, ", ")+more)
	}
	out = append(out, a.Errors...)
	add := func(user string, warnings []sshaudit.Warning) {
		for _, w := range warnings {
			at := user + w.Path
			if w.Line > 0 {
				at += fmt.Sprintf(":%d", w.Line)
			}
			if at != "" {
				at += ": "
			}
			out = append(out, at+w.Message)
		}
	}
	add("", a.Config.Warnings)
	add("", a.Warnings)
	for _, acc := range a.Accounts {
		add(acc.User+":", acc.Warnings)
	}
	return statusWarnings(out, "see the SSH audit")
}

// statusWarnings cuts notes to what the collection status keeps; the last
// one then says how many more there are, and where.
func statusWarnings(notes []string, where string) []string {
	if n := len(notes); n > storage.InventoryWarningsMax {
		notes = append(notes[:storage.InventoryWarningsMax-1], fmt.Sprintf("... and %d more, %s", n-storage.InventoryWarningsMax+1, where))
	}
	return notes
}

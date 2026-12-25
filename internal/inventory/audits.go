package inventory

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/credentialfiles"
	"github.com/WangYihang/Platypus/internal/storage"
)

// CredentialFilesPluginID collects credential files, for Linux only.
const CredentialFilesPluginID = "com.platypus.sys-credential-files-linux" //nolint:gosec // G101: a plugin ID

// auditKind is an inventory kind whose items are in host_audit_items.
type auditKind struct {
	kind    string
	plugins map[string]string
	method  string
	// what the items are called, and where to see them.
	what, view   string
	limits       auditLimits
	rulesVersion int
	access       bool // KindSpec.Access
	frequent     bool // KindSpec.Frequent
	// items reads an item by its "item", for each that the kind has.
	items    map[string]func(json.RawMessage) (*storage.AuditItem, error)
	evaluate func([]*storage.AuditItem) []*storage.AuditFinding
	// problems, if not nil, says what is broken, for a kind about health.
	// digest hides a value that tells two things apart, such as a serial number.
	problems func(items []*storage.AuditItem, digest func(string) string) []*storage.Problem
	// complete, if not nil, turns what was collected into what is stored.
	complete func(ctx context.Context, ask askHost, audit *hostaudit.Audit, items []*storage.AuditItem) []*storage.AuditItem
	// carried are the types of what is stored that merge makes the new items
	// with, such as those that a collection does not collect.
	carried []string
	merge   func(old *storage.HostSnapshot, stored, items []*storage.AuditItem) ([]*storage.AuditItem, error)
	// page, if not nil, looks at each answer of the collector. An error ends the
	// collection.
	page func(json.RawMessage) error
	// fetch, if not nil, collects in its own way, such as by asking the agent itself.
	fetch func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, s *auditState) error
	// also, if not nil, stores what else is made of what was collected.
	also func(ctx context.Context, db *storage.DB, host *storage.Host, s *auditState) error
}

// askHost calls a method of another plugin on the host.
type askHost func(ctx context.Context, plugin, method string, out any) error

// auditLimits bound one collection.
type auditLimits struct {
	gatherLimits
	items int
	// perUser is for what is in a user's home, so one user cannot use up
	// items.
	perUser int
}

// auditMaxUsers names are kept for the filter.
const auditMaxUsers = 1000

var credentialFiles = &auditKind{
	kind: storage.InventoryKindCredentialFiles, plugins: map[string]string{"": CredentialFilesPluginID}, method: "collect_credential_files",
	what: "files", view: "Credential files",
	limits:       auditLimits{gatherLimits: defaultGatherLimits, items: 20_000, perUser: 500},
	rulesVersion: credentialfiles.RulesVersion,
	items:        map[string]func(json.RawMessage) (*storage.AuditItem, error){"file": credentialfiles.Item},
	evaluate:     credentialfiles.Evaluate,
}

// auditKinds has each such kind.
var auditKinds = map[string]*auditKind{credentialFiles.kind: credentialFiles, networkSecurity.kind: networkSecurity, packageAudit.kind: packageAudit, hardwareAudit.kind: hardwareAudit, developerTools.kind: developerTools, gitRepositories.kind: gitRepositories, hostNeighbours.kind: hostNeighbours, hostServices.kind: hostServices, hostBackups.kind: hostBackups}

// spec is the kind's entry in the registry.
func (k *auditKind) spec() KindSpec {
	return KindSpec{
		Kind:    k.kind,
		Plugins: k.plugins,
		Access:  k.access, Frequent: k.frequent,
		Collect: func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) ([]string, error) {
			audit, err := k.collect(ctx, svc, db, host, k.limits)
			return k.statusWarnings(audit), err
		},
	}
}

func (k *auditKind) statusWarnings(a *hostaudit.Audit) []string {
	if a == nil {
		return nil
	}
	return statusWarnings(a.Notes(), "see "+k.view)
}

// RefreshAudit collects a kind that has its items in host_audit_items and
// records the attempt, with the notes it also returns.
func RefreshAudit(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, kind, trigger string,
) (*hostaudit.Audit, []string, error) {
	k := auditKinds[kind]
	if k == nil {
		return nil, nil, fmt.Errorf("unknown audit kind %q", kind)
	}
	audit, err := k.collect(ctx, svc, db, host, k.limits)
	warnings := k.statusWarnings(audit)
	recordAttempt(db, host, kind, trigger, err, warnings)
	return audit, warnings, err
}

type auditState struct {
	gathered
	of      *auditKind
	audit   *hostaudit.Audit
	list    []*storage.AuditItem
	limits  auditLimits
	perUser map[string]int
}

func (s *auditState) fetch(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) error {
	if s.of.fetch != nil {
		return s.of.fetch(ctx, svc, db, host, s)
	}
	s.gathered = gathered{cover: &s.audit.Coverage, limits: s.limits.gatherLimits, what: s.of.what, add: s.addItem}
	return s.gather(ctx, svc, host.AgentID, pluginForOS(s.of.plugins, host.OS), s.of.method, func(page json.RawMessage) error {
		if s.of.page != nil {
			if err := s.of.page(page); err != nil {
				return err
			}
		}
		return ownerMissing(page, &s.audit.OwnersMissing)
	})
}

func (s *auditState) addItem(item string, raw json.RawMessage) error {
	if item == "count" {
		return addCount(raw, s.audit.Counts)
	}
	read := s.of.items[item]
	if read == nil {
		s.unknown(item)
		return nil
	}
	it, err := read(raw)
	if err != nil {
		return err
	}
	switch {
	case it.User != "" && s.perUser[it.User] >= s.limits.perUser:
		s.drop(fmt.Sprintf("%s of %q left out, over %d for one user", s.of.what, it.User, s.limits.perUser))
		return nil
	case len(s.list) >= s.limits.items:
		s.drop(fmt.Sprintf("%s left out, over %d on the host", s.of.what, s.limits.items))
		return nil
	case !s.fits(raw):
		return nil
	}
	s.perUser[it.User]++
	s.list = append(s.list, it)
	s.last = it.Name
	return nil
}

// addCount adds what a collector left out on purpose to counts.
func addCount(raw json.RawMessage, counts map[string]int64) error {
	var count struct {
		Name  string `json:"name"`
		Value int64  `json:"value"`
	}
	err := json.Unmarshal(raw, &count)
	counts[count.Name] += count.Value
	return err
}

// ownerMissing notes that the agent does not report owners.
func ownerMissing(page json.RawMessage, missing *bool) error {
	var extra struct {
		OwnerMissing bool `json:"owner_missing"`
	}
	err := json.Unmarshal(page, &extra)
	*missing = *missing || extra.OwnerMissing
	return err
}

// firstNames are the names that are not empty, in order and at most limit.
func firstNames[V any](names map[string]V, limit int) []string {
	out := slices.DeleteFunc(slices.Sorted(maps.Keys(names)), func(s string) bool { return s == "" })
	return append([]string{}, out[:min(len(out), limit)]...)
}

// completeLimit is for a call of complete: a package manager may think for long.
const completeLimit = 90 * time.Second

// callTimeout is limit, or less if ctx ends sooner: what was collected must
// still be stored after the call.
func callTimeout(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc, uint32) {
	timeout := limit
	if end, ok := ctx.Deadline(); ok {
		timeout = max(time.Second, min(timeout, time.Until(end)-10*time.Second))
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	return ctx, cancel, uint32(timeout.Milliseconds())
}

// collect runs one collection and stores it with its findings, under the
// rules of CollectAutostart.
func (k *auditKind) collect(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, limits auditLimits,
) (*hostaudit.Audit, error) {
	if host == nil || host.AgentID == "" {
		return nil, ErrNoAgent
	}
	s := &auditState{
		of: k, limits: limits, perUser: map[string]int{},
		audit: &hostaudit.Audit{
			CollectedAtUnix: time.Now().UTC().Unix(), Warnings: []hostaudit.Warning{},
			RulesVersion: k.rulesVersion, Types: map[string]int{}, Counts: map[string]int64{},
		},
	}
	if err := s.fetch(ctx, svc, db, host); err != nil {
		return nil, err
	}
	if k.complete != nil {
		s.list = k.complete(ctx, func(ctx context.Context, plugin, method string, out any) error {
			ctx, cancel, timeout := callTimeout(ctx, completeLimit)
			defer cancel()
			return callPluginJSON(ctx, svc, host.AgentID, plugin, method, timeout, struct{}{}, out)
		}, s.audit, s.list)
	}
	if k.also != nil {
		if err := k.also(ctx, db, host, s); err != nil {
			return nil, err
		}
	}
	s.audit.Users = firstNames(s.perUser, auditMaxUsers)
	return s.audit, db.HostAudits(k.kind).Rebuild(ctx, host.ID, k.carried,
		func(old *storage.HostSnapshot, carried []*storage.AuditItem) (*storage.AuditSave, error) {
			list := s.list
			if len(carried) > 0 {
				var err error
				if list, err = k.merge(old, carried, list); err != nil {
					return nil, err
				}
			}
			return k.head(host, s.audit, list)
		})
}

// head makes audit that of list.
func (k *auditKind) head(host *storage.Host, audit *hostaudit.Audit, list []*storage.AuditItem) (*storage.AuditSave, error) {
	audit.Types = map[string]int{}
	for _, it := range list {
		audit.Types[it.Type]++
	}
	audit.ItemsTotal = len(list)
	audit.ItemsDigest = contentHash(list)
	undated := *audit
	undated.CollectedAtUnix = 0
	snap, err := auditSnapshot(host, audit.CollectedAtUnix, audit, &undated)
	if err != nil {
		return nil, err
	}
	save := &storage.AuditSave{Snapshot: snap, Items: list, Findings: k.evaluate(list)}
	if k.problems != nil {
		key, err := cryptobox.Derive("platypus-problems/v1")
		if err != nil {
			return nil, err
		}
		save.Problems = k.problems(list, func(text string) string {
			mac := hmac.New(sha256.New, key)
			mac.Write([]byte(text))
			return hex.EncodeToString(mac.Sum(nil)[:16])
		})
	}
	return save, nil
}

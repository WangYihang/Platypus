package operations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Bulk plugin installs and upgrades as stored bulk tasks. The
// build is kept in the object store under the hash of its content, so
// that another replica or the next process can go on with the task and a
// retry sends the same bytes; SweepBuilds removes the builds no task
// refers to.

// Kinds of the plugin tasks. Their stored request is a pluginTask, a
// host's result a BulkInstallReply, whose status is the host's code where
// the state does not say enough (up_to_date, needs_approval,
// incompatible).
const (
	bulkKindPluginInstall = "plugin_install"
	bulkKindPluginUpgrade = "plugin_upgrade"
)

const (
	// BuildsPrefix is where the builds of tasks are in the object store.
	BuildsPrefix = "bulk-builds/"
	// maxBuildBytes bounds a stored build read back: the largest build
	// CheckBuildSize lets through, in base64.
	maxBuildBytes = 2 * pluginbundle.MaxWasmBytes
	// buildSweepEvery is how often builds without a task are removed.
	buildSweepEvery = time.Hour
	// buildMinAge spares a build stored a moment ago, whose task may not
	// be stored yet.
	buildMinAge = time.Hour
	// maxStoredProgress is how many of an install's last progress frames
	// are stored, maxStoredText how much of a text the agent sent.
	maxStoredProgress = 64
	maxStoredText     = 4 << 10
)

// errBuildGone: the build of a task is not in the object store.
var errBuildGone = errors.New("the stored plugin build is gone")

// pluginTask is the stored request of a plugin task.
type pluginTask struct {
	PluginID       string `json:"plugin_id"`
	Version        string `json:"version"`
	Source         string `json:"source,omitempty"`
	PublisherKeyID string `json:"publisher_key_id"`
	WasmSHA256     string `json:"wasm_sha256"`
	// GrantedCapabilities is the grant of an install; for an upgrade,
	// what it grants beyond each host's own grant.
	GrantedCapabilities []string `json:"granted_capabilities,omitempty"`
	ScopeApproval
}

// storedBuild is a PluginBuild as the object store keeps it: without the
// grant, which is the request's.
type storedBuild struct {
	PluginID        string                    `json:"plugin_id"`
	Version         string                    `json:"version"`
	PublisherPubkey []byte                    `json:"publisher_pubkey"`
	Manifest        []byte                    `json:"manifest"`
	Wasm            []byte                    `json:"wasm"`
	Signature       []byte                    `json:"signature"`
	ListedPubkey    []byte                    `json:"listed_pubkey,omitempty"`
	Requirements    plugincompat.Requirements `json:"requirements"`
	RequirementsErr string                    `json:"requirements_error,omitempty"`
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// createPluginTask stores p's build and the task that pushes it to hosts.
func (s *Service) createPluginTask(ctx context.Context, c *Call, req *bulkPush, p *pushPlan, hosts []*storage.BulkTaskHost) (*storage.BulkTask, error) {
	r := pluginTask{
		PluginID: p.build.PluginID, Version: p.build.Version, Source: req.source, PublisherKeyID: p.pub.KeyID,
		WasmSHA256: sha256Hex(p.build.Wasm), GrantedCapabilities: p.build.GrantedCapabilities, ScopeApproval: p.approval,
	}
	if p.upgrade {
		r.GrantedCapabilities = p.requested
	}
	request, err := json.Marshal(r)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store task", Err: err}
	}
	key, err := s.bulk.saveBuild(ctx, p.build)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store plugin build", Err: err}
	}
	if c.Host != nil && key != "" {
		same, err := s.samePluginTask(ctx, req.kind, key, string(request), c.Host.ID)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "look for the same task", Err: err}
		}
		if same != nil {
			c.setMeta("task_id", same.ID)
			return same, nil
		}
	}
	at := BulkRequest{Selector: req.Selector, MaxConcurrency: s.bulk.installs}
	id := uuid.NewString()
	s.bulk.accepted.Store(id, p.build)
	t, err := s.createBulkTask(ctx, c, &at, &storage.BulkTask{
		ID: id, Kind: req.kind, Title: TruncateForAudit(r.PluginID+"@"+r.Version, 256), Request: string(request), BuildKey: key, RetryOf: req.RetryOf,
	}, "", hosts)
	if err != nil {
		s.bulk.accepted.Delete(id)
	}
	return t, err
}

// pushAsTask makes a bulk task of the call's host of what plan allowed there.
// The same one that still runs there is the answer to who asks again.
func (s *Service) pushAsTask(ctx context.Context, c *Call, p *pushPlan, plan *hostPlan, source string) (*PluginInstallOutcome, error) {
	kind := bulkKindPluginInstall
	switch {
	case p.upgrade && plan.was.GetVersion() == p.build.Version:
		// An upgrade leaves a host alone that has the version already.
		p.upgrade, p.build = false, plan.build
	case p.upgrade:
		kind = bulkKindPluginUpgrade
	}
	if p.approval.Confirm && plan.change != nil {
		p.approval.Digest = plan.change.Digest
	}
	t, err := s.createPluginTask(ctx, c, &bulkPush{kind: kind, source: source}, p, taskHosts([]*storage.Host{c.Host}))
	if err != nil {
		return nil, err
	}
	s.bulk.start(ctx, t.ID, nil)
	v := s.bulkTaskView(ctx, t, map[string]string{})
	return &PluginInstallOutcome{PluginID: p.build.PluginID, Version: p.build.Version, Task: &v}, nil
}

// samePluginTask is the unfinished task on the host that does what request
// says with the build of key, or nil.
func (s *Service) samePluginTask(ctx context.Context, kind, key, request, hostID string) (*storage.BulkTask, error) {
	ids, err := s.db.BulkTasks().Pushing(ctx, kind, key, hostID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if t, err := s.db.BulkTasks().Get(ctx, storage.AllHosts(), id); err != nil || t.Request == request {
			return t, err
		}
	}
	return nil, nil
}

// saveBuild stores p in the object store and returns its key. Storing a
// build again keeps one copy, and keeps the sweep away from it for
// buildMinAge.
func (b *BulkTasks) saveBuild(ctx context.Context, p *PluginBuild) (string, error) {
	if b.Builds == nil {
		return "", nil
	}
	sb := storedBuild{
		PluginID: p.PluginID, Version: p.Version, PublisherPubkey: p.PublisherPubkey, Manifest: p.Manifest,
		Wasm: p.Wasm, Signature: p.Signature, ListedPubkey: p.ListedPubkey, Requirements: p.Requirements,
	}
	if p.RequirementsErr != nil {
		sb.RequirementsErr = p.RequirementsErr.Error()
	}
	raw, err := json.Marshal(sb)
	if err != nil {
		return "", err
	}
	sum := sha256Hex(raw)
	return BuildsPrefix + sum, objstore.PutBytes(ctx, b.Builds, BuildsPrefix+sum, raw, objstore.PutOptions{SHA256: sum, ContentType: "application/json"})
}

// loadBuild reads the build of t, without a grant. errBuildGone says it
// never will.
func (b *BulkTasks) loadBuild(ctx context.Context, t *storage.BulkTask) (*PluginBuild, error) {
	if b.Builds == nil || t.BuildKey == "" {
		return nil, errBuildGone
	}
	raw, err := objstore.ReadAll(ctx, b.Builds, t.BuildKey, maxBuildBytes)
	switch {
	case errors.Is(err, objstore.ErrNotExist):
		return nil, errBuildGone
	case err != nil:
		return nil, fmt.Errorf("read plugin build: %w", err)
	}
	var sb storedBuild
	if BuildsPrefix+sha256Hex(raw) != t.BuildKey || json.Unmarshal(raw, &sb) != nil {
		return nil, fmt.Errorf("%w: its content changed", errBuildGone)
	}
	p := &PluginBuild{
		PluginID: sb.PluginID, Version: sb.Version, PublisherPubkey: sb.PublisherPubkey, Manifest: sb.Manifest,
		Wasm: sb.Wasm, Signature: sb.Signature, ListedPubkey: sb.ListedPubkey, Requirements: sb.Requirements,
	}
	if sb.RequirementsErr != "" {
		p.RequirementsErr = errors.New(sb.RequirementsErr)
	}
	return p, nil
}

// SweepBuilds removes the plugin builds no task refers to, until ctx
// ends: those of deleted tasks, and those stored by a server that stopped
// before it stored the task. The files kept to send go when their time is
// over. One replica runs it, at once when it starts.
func (b *BulkTasks) SweepBuilds(ctx context.Context) {
	if b.Builds == nil {
		return
	}
	tick := time.NewTicker(buildSweepEvery)
	defer tick.Stop()
	for {
		n, err := b.sweepBuilds(ctx, time.Now().Add(-buildMinAge))
		logSweep(ctx, "plugin builds", n, err)
		n, err = b.sweepHeld(ctx, time.Now())
		logSweep(ctx, "files", n, err)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// sweepBuilds removes the unused builds stored before old.
func (b *BulkTasks) sweepBuilds(ctx context.Context, old time.Time) (int, error) {
	var keys []string
	if err := b.Builds.List(ctx, BuildsPrefix, func(o objstore.Info) error {
		if o.ModTime.Before(old) {
			keys = append(keys, o.Key)
		}
		return nil
	}); err != nil {
		return 0, err
	}
	n := 0
	for _, key := range keys {
		used, err := b.db.BulkTasks().UsesBuild(ctx, key)
		if err != nil {
			return n, err
		}
		if used {
			continue
		}
		// A task accepted since the listing stored it anew.
		if o, err := b.Builds.Stat(ctx, key); err != nil || !o.ModTime.Before(old) {
			continue
		}
		if err := b.Builds.Delete(ctx, key); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// pluginKind is plugin installs, or upgrades, as bulk tasks.
func (b *BulkTasks) pluginKind(upgrade bool) bulkKind {
	return bulkKind{
		action: authz.PluginsManage, category: storage.CategoryAgent, lookOnly: true,
		prepare: func(ctx context.Context, t *storage.BulkTask, _ string) (*bulkWork, error) {
			var req pluginTask
			if err := json.Unmarshal([]byte(t.Request), &req); err != nil {
				return nil, errors.New("bad plugin request")
			}
			build, err := b.taskBuild(ctx, t)
			if err != nil {
				return nil, err
			}
			plan := pushPlan{build: build, upgrade: upgrade, approval: req.ScopeApproval}
			if upgrade {
				plan.requested = req.GrantedCapabilities
			} else {
				build.GrantedCapabilities = req.GrantedCapabilities
			}
			return &bulkWork{
				timeout: PluginMgmtTimeout + PluginInstallTimeout,
				run: func(ctx context.Context, h *storage.Host, _ authz.HostUser, _ func(string)) bulkOutcome {
					return pluginOutcome(b.pushToHost(ctx, t, h, plan, req.Source))
				},
			}, nil
		},
	}
}

// taskBuild is the build of t: as accepted here, or as stored.
func (b *BulkTasks) taskBuild(ctx context.Context, t *storage.BulkTask) (*PluginBuild, error) {
	if v, ok := b.accepted.LoadAndDelete(t.ID); ok {
		return v.(*PluginBuild), nil
	}
	build, err := b.loadBuild(ctx, t)
	if err != nil {
		if !errors.Is(err, errBuildGone) {
			err = fmt.Errorf("%w: %w", errNotNow, err)
		}
		return nil, err
	}
	// Once here for all hosts; a build that fails is refused at each, with
	// the reason.
	if pk, _, err := parsePublisherKey(build.PublisherPubkey); err == nil {
		_ = verifyBuild(build, pk)
	}
	return build, nil
}

// pushToHost vets plan's publisher again, now that it is h's turn, and
// pushes the build to h.
func (b *BulkTasks) pushToHost(ctx context.Context, t *storage.BulkTask, h *storage.Host, plan pushPlan, source string) BulkInstallReply {
	build := *plan.build
	plan.build = &build
	if b.ListedKey != nil {
		build.ListedPubkey = b.ListedKey(ctx, build.PluginID, build.Version)
	}
	c := &Call{Caller: taskCreator(t)}
	var err error
	if plan.pub, err = b.hosts.checkPublisher(ctx, c, &build); err != nil {
		r := BulkInstallReply{AgentID: h.AgentID, Status: BulkInstallFailed, Error: err.Error()}
		if refused, ok := errors.AsType[*PluginPublisherRefused](err); ok {
			r.Code = refused.Code
		}
		return r
	}
	return b.hosts.installOnHost(ctx, h, pluginActor(c), &plan, source)
}

// pluginOutcome is an install's outcome in a bulk task.
func pluginOutcome(r BulkInstallReply) bulkOutcome {
	if n := len(r.Progress) - maxStoredProgress; n > 0 {
		r.Progress = r.Progress[n:]
	}
	r.Error = string(clipUTF8([]byte(r.Error), maxStoredText))
	if refusedAsLookOnly(r.Code + ": " + r.Error) {
		r.Code = bulkCodeLookOnly
	}
	for i := range r.Progress {
		p := &r.Progress[i]
		p.ErrorMessage = string(clipUTF8([]byte(p.ErrorMessage), maxStoredText))
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return bulkOutcome{state: storage.BulkUnknown, code: bulkCodeNoReply, err: "the answer could not be stored"}
	}
	out := bulkOutcome{state: storage.BulkFailed, err: r.Error, result: string(raw)}
	switch {
	case r.Status == BulkInstallInstalled:
		out.state = storage.BulkSucceeded
	case r.Status == BulkInstallUpToDate:
		out.state, out.code = storage.BulkSucceeded, BulkInstallUpToDate
	case r.Status == BulkInstallOffline:
		out.state = storage.BulkOffline
	case r.Status == BulkInstallUnknown:
		out.state, out.code = storage.BulkUnknown, bulkCodeNoReply
		out.err = "the agent did not say how the install ended"
	case r.Status == BulkInstallNeedsApproval:
		out.code = BulkInstallNeedsApproval
	case r.Status == BulkInstallIncompatible:
		out.code = BulkInstallIncompatible
	case r.Code == bulkCodeLookOnly:
		out.code = bulkCodeLookOnly
	case len(r.Progress) > 0: // the agent answered: r.Code is its own
		out.code = bulkCodeAgentError
	case r.Code != "":
		out.code = r.Code
	default:
		out.code = bulkCodeNotSent
	}
	return out
}

// bulkInstallReply is the reply a stored host row stands for. A host the
// task gave up on without an answer reads as the bulk routes have always
// answered: offline when it had no link, being archived or rejected, and
// in_progress when the outcome is unknown.
func bulkInstallReply(h *storage.BulkTaskHost) BulkInstallReply {
	if r := pluginResultOf(h); r != nil {
		return *r
	}
	r := BulkInstallReply{AgentID: h.AgentID, Status: BulkInstallFailed, Code: h.Code, Error: h.Error}
	switch {
	case h.Code == bulkCodeHostArchived || h.Code == bulkCodeHostRejected:
		r.Status, r.Code, r.Error = BulkInstallOffline, "", "agent not connected"
	case h.State == storage.BulkUnknown:
		r.Status, r.Code = BulkInstallUnknown, ""
	}
	return r
}

// pluginResultOf is what the install on h came to, nil when the task did
// not get that far.
func pluginResultOf(h *storage.BulkTaskHost) *BulkInstallReply {
	var r BulkInstallReply
	if h.Result == "" || json.Unmarshal([]byte(h.Result), &r) != nil {
		return nil
	}
	return &r
}

// retryPluginTask pushes t's build to agents again. approval, when it
// confirms a scope change, takes the place of t's own.
func (s *Service) retryPluginTask(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string, approval ScopeApproval) (*BulkTaskView, error) {
	var req pluginTask
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &req) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read; send it again")
	}
	if !approval.Confirm {
		approval = req.ScopeApproval
	}
	resolve := func(ctx context.Context) (*PluginBuild, error) {
		b, err := s.bulk.loadBuild(ctx, t)
		switch {
		case errors.Is(err, errBuildGone):
			return nil, Errorf(apierror.CodeConflict, "%s; send it again", err)
		case err != nil:
			return nil, &Error{Kind: apierror.CodeUnavailable, Msg: "the stored plugin build cannot be read now", Err: err}
		}
		if s.bulk.ListedKey != nil {
			b.ListedPubkey = s.bulk.ListedKey(ctx, b.PluginID, b.Version)
		}
		b.GrantedCapabilities = req.GrantedCapabilities
		return b, nil
	}
	var (
		target = BulkRequest{Project: t.ProjectID, Agents: agents, Selector: t.Selector}
		opts   = BulkTaskOptions{Async: true, RetryOf: t.ID}
		res    *BulkInstallResult
		err    error
	)
	if t.Kind == bulkKindPluginUpgrade {
		res, err = s.BulkUpgradePlugin.Do(ctx, caller, &BulkUpgradePluginRequest{
			BulkRequest: target, PluginID: req.PluginID, Version: req.Version, GrantedCapabilities: req.GrantedCapabilities,
			ScopeApproval: approval, BulkTaskOptions: opts, Resolve: resolve,
		})
	} else {
		res, err = s.BulkInstallPlugin.Do(ctx, caller, &BulkInstallPluginRequest{
			BulkRequest: target, Source: req.Source, Resolve: resolve, ScopeApproval: approval, BulkTaskOptions: opts,
		})
	}
	if err != nil {
		return nil, err
	}
	return res.Task, nil
}

// waitsForApproval reports whether h was not touched because the scope
// change named by digest was not approved.
func waitsForApproval(h *storage.BulkTaskHost, digest string) bool {
	r := pluginResultOf(h)
	return h.Code == BulkInstallNeedsApproval && r != nil && r.ScopeChange != nil && strings.EqualFold(r.ScopeChange.Digest, digest)
}

package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// chooseCaps returns the operator's grants if there are any, else all that the
// manifest declares: the signature of the system publisher vouches for those.
func chooseCaps(specGrants []pluginbundle.CapabilityID, manifestDeclared []pluginbundle.CapabilityID) []string {
	chosen := specGrants
	if len(chosen) == 0 {
		chosen = manifestDeclared
	}
	return pluginbundle.CapabilityIDsToStrings(chosen)
}

// mandatorySystemPlugins is what every host gets. Only tests change it.
var mandatorySystemPlugins = operations.MandatorySystemPlugins

// notOnWindows are plugins that say in their manifest that they run
// everywhere, but look at Linux paths only: on Windows they would report
// that all is well without having looked at anything.
var notOnWindows = []string{"com.platypus.sys-security", "com.platypus.sys-config-audit"}

// systemPluginCatalog has the latest version of each system plugin and the
// publisher's key. The bundle is fixed at the start, so it is read once and
// not at every connect.
type systemPluginCatalog struct {
	latestByID map[string]systemPluginInfo
	pubkey     []byte
}

// loadSystemPluginCatalog walks the bundle once, reading the publisher
// key and the latest version of each plugin.
func loadSystemPluginCatalog(systemBundle fs.FS) (*systemPluginCatalog, error) {
	pubkeyBytes, err := fs.ReadFile(systemBundle, "publisher.pub")
	if err != nil {
		return nil, fmt.Errorf("read publisher.pub: %w", err)
	}
	catalog, err := enumerateSystemPlugins(systemBundle)
	if err != nil {
		return nil, fmt.Errorf("enumerate system plugins: %w", err)
	}
	// enumerateSystemPlugins sorts by (id asc, version asc); the last
	// row for any id is the highest staged version.
	latestByID := make(map[string]systemPluginInfo, len(catalog))
	oldWay := 0
	for _, p := range catalog {
		err := verifySystemPlugin(systemBundle, pubkeyBytes, p)
		if errors.Is(err, pluginbundle.ErrManifestNotSigned) {
			oldWay++
			continue
		}
		if err != nil {
			log.Error("system plugins: %s@%s is left out: %v", p.ID, p.Version, err)
			continue
		}
		// All hosts get the same. Some 16 MB in memory are less than what
		// reading them anew for each of thousands of hosts leaves behind.
		if manifest, wasm, sig, err := readSystemBundle(systemBundle, p.ID, p.Version); err == nil {
			p.build, p.bytes = newSystemBuild(manifest, wasm, sig), int64(len(manifest)+len(wasm)+len(sig))
		}
		latestByID[p.ID] = p
	}
	if oldWay > 0 {
		log.Error("system plugins: %d of %d are left out, because their signatures do not cover plugin.yaml: no host gets them. Sign them again with `platypus-cli plugin sign`, or in the source with `task plugins:stage`", oldWay, len(catalog))
	}
	return &systemPluginCatalog{latestByID: latestByID, pubkey: pubkeyBytes}, nil
}

// verifySystemPlugin checks p's files in the bundle with its key.
func verifySystemPlugin(bundle fs.FS, pubkey []byte, p systemPluginInfo) error {
	pk, _, err := pluginbundle.LoadPublicKeyFromBytes(pubkey)
	if err != nil {
		return err
	}
	manifest, wasm, sig, err := readSystemBundle(bundle, p.ID, p.Version)
	if err != nil {
		return err
	}
	_, err = pluginbundle.VerifyPackage(pk, manifest, wasm, sig)
	return err
}

// notBundled remembers the plugins already logged as missing from the
// system bundle.
var notBundled sync.Map

// warnNotBundled logs once per plugin: every connect of every agent
// comes by.
func warnNotBundled(id string) {
	if _, told := notBundled.LoadOrStore(id, true); !told {
		log.Warn("plugin sync: %s not in system bundle; agents will return plugin_not_installed", id)
	}
}

// reconcileSystemPlugins installs what the agent lacks of
// mandatorySystemPlugins and hostSpecs, with the configuration and
// capabilities of the spec, and updates the others that the agent has. It asks
// for the list first, so it may run again at any time.
//
// systemBundle is the tree of internal/server/sysplugins; nil turns this off,
// and a plugin missing from it is logged and skipped. A plugin whose
// os_targets or arch_targets exclude the agent's is skipped too; an empty
// agentOS or agentArch excludes nothing.
//
// gate has what the agent can run. A version that needs more is not
// sent: the agent keeps the one it has, and the refusal is recorded for the
// web UI until a later agent can take it. A nil gate is an agent that does not
// say; refusals are only logged.
func reconcileSystemPlugins(
	ctx context.Context,
	sess pluginSyncSession,
	agentID string,
	hostSpecs []storage.PluginSpec,
	agentOS, agentArch string,
	systemBundle fs.FS,
	gate *pluginGate,
) error {
	if systemBundle == nil {
		return nil
	}
	if gate == nil {
		gate = &pluginGate{support: plugincompat.Resolve(nil), now: time.Now, warnf: log.Warn, reqs: pluginRequirements}
	}
	// Batched block deletions: clear() queues, flush() issues
	// one DELETE at the end.
	defer gate.flush(ctx, agentID)

	// Index the host's rich specs by plugin_id so the install loop
	// can look up per-plugin overrides (config_json, granted caps,
	// schema_version) without doing a linear scan per id.
	specByID := make(map[string]storage.PluginSpec, len(hostSpecs))
	hostBaseline := make([]string, 0, len(hostSpecs))
	for _, s := range hostSpecs {
		if s.PluginID == "" {
			continue
		}
		specByID[s.PluginID] = s
		hostBaseline = append(hostBaseline, s.PluginID)
	}
	desired := dedupeAppend(nil, mandatorySystemPlugins)
	desired = dedupeAppend(desired, hostBaseline)
	if len(desired) == 0 {
		return nil
	}

	list, err := listInstalledViaMgmt(ctx, sess, agentID)
	if err != nil {
		return fmt.Errorf("list installed: %w", err)
	}
	installed := list.GetPlugins()
	// What is installed, by plugin id, to see what is missing or in another
	// version.
	haveInfo := make(map[string]*v2pb.PluginInfo, len(installed))
	keyIDs := make([]string, 0, len(installed))
	for _, p := range installed {
		haveInfo[p.GetId()] = p
		keyIDs = append(keyIDs, p.GetPublisherKeyId())
		desired = dedupeAppend(desired, []string{p.GetId()})
	}
	// Keys of plugins installed before the server kept a trust list
	// show up there, untrusted, for an admin to decide on.
	gate.blocks.RecordSeenPublishers(ctx, agentID, keyIDs)
	// The installed-plugin snapshot, refreshed again below
	// when the reconcile changed anything.
	gate.blocks.SnapshotInstalled(ctx, agentID, installed)

	// Enumerate-once: the agent link primes gate.catalog with
	// the boot-time snapshot; a nil catalog (tests / legacy) enumerates
	// the bundle lazily here.
	cat := gate.catalog
	if cat == nil {
		loaded, err := loadSystemPluginCatalog(systemBundle)
		if err != nil {
			return err
		}
		cat = loaded
	}
	r := &systemReconcile{
		sess: sess, agentID: agentID, agentOS: agentOS, agentArch: agentArch,
		bundle: systemBundle, gate: gate, specByID: specByID, haveInfo: haveInfo, pubkey: cat.pubkey,
		takesGzip: list.GetTakesGzip(),
	}
	if r.install(ctx, r.plan(ctx, desired, cat)) && gate.blocks != nil {
		if after, err := listInstalledViaMgmt(ctx, sess, agentID); err == nil {
			gate.blocks.SnapshotInstalled(ctx, agentID, after.GetPlugins())
		}
	}
	return nil
}

// systemReconcile is one reconcile's view of an agent: what it runs,
// the host's specs and the system bundle.
type systemReconcile struct {
	sess               pluginSyncSession
	agentID            string
	agentOS, agentArch string
	bundle             fs.FS
	gate               *pluginGate
	specByID           map[string]storage.PluginSpec
	haveInfo           map[string]*v2pb.PluginInfo
	pubkey             []byte
	// takesGzip: the agent can unpack a build.
	takesGzip bool
}

// plannedInstall is a build that is going to be installed.
type plannedInstall struct {
	info systemPluginInfo
	// action is for the log.
	action string
	spec   storage.PluginSpec
	grants []string
	// widened: system plugins need no approval, but it is recorded.
	widened *operations.ScopeChange
}

// plan is what the agent lacks of the builds in cat, one group after another.
// One of somebody else on the host is not missing there.
func (r *systemReconcile) plan(ctx context.Context, ids []string, cat *systemPluginCatalog) []plannedInstall {
	var out []plannedInstall
	for _, id := range ids {
		if r.over(ctx) {
			return nil
		}
		if info, ok := cat.latestByID[id]; !ok {
			if r.haveInfo[id] == nil || !operations.ChosenPlugin(id) {
				warnNotBundled(id)
			}
		} else if p := r.one(ctx, id, info); p != nil {
			out = append(out, *p)
		}
	}
	slices.SortStableFunc(out, func(a, b plannedInstall) int {
		_, x := operations.PluginGroupOf(a.info.ID)
		_, y := operations.PluginGroupOf(b.info.ID)
		return cmp.Compare(x, y)
	})
	return out
}

// install installs plan, and once more what failed. It reports whether it
// installed anything. When the link ends or the server stops, the next link goes
// on.
func (r *systemReconcile) install(ctx context.Context, plan []plannedInstall) (changed bool) {
	if r.over(ctx) {
		return false // plan may lack something
	}
	round := r.gate.begin(plan, r.haveInfo)
	var failed []plannedInstall
	more := false
	for _, p := range plan { // in the order of the groups
		if more = operations.ForLater(ctx, p.info.ID); more || r.over(ctx) {
			break
		}
		if r.push(ctx, p, round) {
			changed = true
		} else {
			failed = append(failed, p)
		}
	}
	for _, p := range failed {
		if r.over(ctx) {
			break
		}
		round.Again(p.asPlanned())
		changed = r.push(ctx, p, round) || changed
	}
	if more || r.cutOff(ctx) {
		round.Suspend()
	} else {
		round.End(context.WithoutCancel(ctx), operations.PrepareTimeout)
	}
	return changed
}

func (p *plannedInstall) asPlanned() operations.PlannedPlugin {
	return operations.PlannedPlugin{ID: p.info.ID, Version: p.info.Version, Bytes: p.info.bytes}
}

func (r *systemReconcile) over(ctx context.Context) bool { return ctx.Err() != nil || r.closed() }

// cutOff: the link ended or the server stops, which is no failure of the host;
// a deadline is.
func (r *systemReconcile) cutOff(ctx context.Context) bool {
	return errors.Is(ctx.Err(), context.Canceled) || r.closed()
}

func (r *systemReconcile) closed() bool {
	s, ok := r.sess.(interface{ Closed() bool })
	return ok && s.Closed()
}

// push installs p.
func (r *systemReconcile) push(ctx context.Context, p plannedInstall, round *operations.Preparation) bool {
	id := p.info.ID
	round.Start(id)
	last, err := installOneViaMgmt(ctx, r.sess, r.agentID, p.info, p.spec, p.grants, r.pubkey, r.bundle, r.takesGzip,
		func(f *v2pb.PluginInstallProgress) { round.Progress(id, f) })
	if err != nil {
		log.Warn("plugin sync: install %s@%s on %s: %v", id, p.info.Version, r.agentID, err)
		if !r.cutOff(ctx) {
			round.Finish(id, prepareCode(ctx, last, err), cmp.Or(last.GetErrorMessage(), err.Error()))
		}
		return false
	}
	round.Finish(id, "", "")
	if p.widened != nil {
		r.gate.blocks.RecordSystemScopeWidened(ctx, r.agentID, p.widened)
	}
	r.gate.clear(ctx, r.agentID, id)
	log.Info("plugin sync: %s %s@%s on %s", p.action, id, p.info.Version, r.agentID)
	return true
}

// prepareCode says why an install failed: last is what the agent said last.
func prepareCode(ctx context.Context, last *v2pb.PluginInstallProgress, err error) string {
	switch {
	case last.GetPhase() == v2pb.PluginInstallProgress_PHASE_FAILED:
		return cmp.Or(last.GetErrorCode(), operations.PrepareOther)
	case ctx.Err() != nil:
		return operations.PrepareTimeout
	case errors.Is(err, operations.ErrBuildCutShort):
		return operations.PrepareNotSent
	}
	return operations.PrepareOther
}

// fits reports whether the build is for the agent: its system, and a look-only host takes only some.
func (r *systemReconcile) fits(id string, info systemPluginInfo) bool {
	if r.agentOS == "windows" && slices.Contains(notOnWindows, id) {
		return false
	}
	if r.gate.support.HasFeature(plugincompat.FeatureLookOnly) && !lookonly.PluginAllowed(id) {
		return false
	}
	if !platformMatches(info.OSTargets, r.agentOS) {
		log.Info("plugin sync: skip %s for %s — os_targets=%v doesn't include %q",
			id, r.agentID, info.OSTargets, r.agentOS)
		return false
	}
	if !platformMatches(info.ArchTargets, r.agentArch) {
		log.Info("plugin sync: skip %s for %s — arch_targets=%v doesn't include %q",
			id, r.agentID, info.ArchTargets, r.agentArch)
		return false
	}
	return true
}

// one is how to bring plugin id to the staged system build info, or nil when
// there is nothing to do.
func (r *systemReconcile) one(ctx context.Context, id string, info systemPluginInfo) *plannedInstall {
	agentID, gate := r.agentID, r.gate
	if !r.fits(id, info) {
		return nil
	}
	have := r.haveInfo[id]
	if have != nil && have.GetVersion() == info.Version && r.builtIn(have) {
		// Already there: whatever was refused before is moot.
		gate.clear(ctx, agentID, id)
		return nil
	}
	req, reqErr := gate.reqs.ForVersion(requirementsSourceSystem, info.ID, info.Version, func() ([]byte, []byte, error) {
		manifest, wasm, _, err := info.files(r.bundle)
		return wasm, manifest, err
	})
	if reqErr != nil {
		// The agent verifies and loads the build itself and
		// reports a broken one better than we can; don't block.
		log.Warn("plugin sync: cannot read imports of %s@%s: %v; leaving the check to the agent", id, info.Version, reqErr)
	} else if v := plugincompat.Check(req, gate.support); !v.OK() {
		gate.refuse(ctx, agentID, id, info.Version, have.GetVersion(), storage.BlockSourceReconcile, v)
		return nil
	}
	action := "installed"
	switch {
	case have == nil:
	case have.GetVersion() == info.Version:
		action = "installed, over a build signed with key " + have.GetPublisherKeyId() + ","
	default:
		action = "upgraded from " + have.GetVersion() + " to"
	}
	spec := r.specByID[id]
	grants, free := r.grants(have, info, spec)
	if !free {
		gate.clear(ctx, agentID, id)
		return nil
	}
	return &plannedInstall{
		info: info, action: action, spec: spec, grants: grants,
		widened: systemScopeWidening(have, info, grants, r.bundle),
	}
}

// grants is what the build is installed with, and whether it is installed
// without asking. Plugins that every host gets may have no spec: then with all
// that the manifest declares.
func (r *systemReconcile) grants(have *v2pb.PluginInfo, info systemPluginInfo, spec storage.PluginSpec) ([]string, bool) {
	if have != nil && operations.ChosenPlugin(info.ID) {
		return r.updateOfChosen(have, info)
	}
	return chooseCaps(spec.GrantedCapabilities, info.Capabilities), true
}

// updateOfChosen is the grant to update a plugin with that somebody chose for
// the host, and whether it happens by itself. A build that asks for more waits
// for an administrator (Update on the plugin's row). One that was switched off
// stays as it is, as an install would switch it on.
func (r *systemReconcile) updateOfChosen(have *v2pb.PluginInfo, info systemPluginInfo) ([]string, bool) {
	if !have.GetEnabled() {
		return nil, false
	}
	_, keyID, err := pluginbundle.LoadPublicKeyFromBytes(r.pubkey)
	if err != nil {
		return nil, false
	}
	manifest, _, _, err := info.files(r.bundle)
	if err != nil {
		return nil, false
	}
	granted, free, err := operations.UpdateOfChosen(have, manifest, keyID)
	if err == nil && !free {
		log.Info("plugin sync: %s@%s on %s asks for more than %s: waiting for an approval", info.ID, info.Version, r.agentID, have.GetVersion())
	}
	return granted, err == nil && free
}

// builtIn reports whether the installed plugin p, under a built-in id, is
// signed by the system key or the key of the bundle. An agent that names
// no key is believed.
func (r *systemReconcile) builtIn(p *v2pb.PluginInfo) bool {
	keyID := p.GetPublisherKeyId()
	if keyID == "" || keyID == pluginbundle.SystemPublisherKeyID() {
		return true
	}
	_, own, err := pluginbundle.LoadPublicKeyFromBytes(r.pubkey)
	return err == nil && keyID == own
}

// systemScopeWidening is the scope change of upgrading installed to
// the staged system build info, when it widens what the plugin may do;
// nil for a fresh install, a change that does not widen, a build whose
// manifest cannot be read, or an agent that did not tell what the installed
// plugin may do, when nothing that changed can be named.
func systemScopeWidening(installed *v2pb.PluginInfo, info systemPluginInfo, grants []string, systemBundle fs.FS) *operations.ScopeChange {
	if installed == nil {
		return nil
	}
	manifest, _, _, err := info.files(systemBundle)
	if err != nil {
		return nil
	}
	ch, err := operations.SystemScopeChange(installed, manifest, grants)
	if err != nil || !ch.PublisherChanged && len(ch.AddedFamilies) == 0 && len(ch.Widened) == 0 {
		return nil
	}
	return ch
}

// platformMatches reports whether `value` is allowed by `targets`.
// Empty `targets` means "no restriction" → always true. Empty
// `value` (agent didn't report os/arch yet — fresh enrol race)
// also returns true: better to push and let the wasm fail gracefully
// than to silently skip every plugin.
func platformMatches(targets []string, value string) bool {
	if len(targets) == 0 || value == "" {
		return true
	}
	return slices.Contains(targets, value)
}

// pluginSyncSession is the minimal contract the reconciler needs from
// a link session. Defined as an interface so tests can substitute a
// fake without standing up yamux.
type pluginSyncSession interface {
	OpenContext(ctx context.Context, streamType v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error)
}

func listInstalledViaMgmt(ctx context.Context, sess pluginSyncSession, agentID string) (*v2pb.PluginListResponse, error) {
	req := &v2pb.PluginMgmtRequest{Op: &v2pb.PluginMgmtRequest_List{List: &v2pb.PluginListRequest{}}}
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal list: %w", err)
	}
	stream, err := sess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, meta, "plugin-sync-list-"+agentID)
	if err != nil {
		return nil, fmt.Errorf("open list stream: %w", err)
	}
	defer func() { _ = stream.Close() }()
	resp, err := operations.ReadPluginMgmt(ctx, stream)
	if err != nil {
		return nil, fmt.Errorf("read list: %w", err)
	}
	if errMsg := resp.GetError(); errMsg != "" {
		return nil, errors.New(errMsg)
	}
	return resp.GetList(), nil
}

func installOneViaMgmt(
	ctx context.Context,
	sess pluginSyncSession,
	agentID string,
	info systemPluginInfo,
	spec storage.PluginSpec,
	grants []string,
	pubkeyBytes []byte,
	systemBundle fs.FS,
	takesGzip bool,
	seen func(*v2pb.PluginInstallProgress),
) (last *v2pb.PluginInstallProgress, err error) {
	manifestBytes, wasmBytes, sigBytes, err := info.files(systemBundle)
	if err != nil {
		return nil, fmt.Errorf("read bundle: %w", err)
	}
	if err := operations.CheckBuildSize(manifestBytes, wasmBytes, sigBytes); err != nil {
		return nil, err
	}
	var packed []byte
	if takesGzip && info.build != nil {
		packed = info.build.packed()
	}
	req := &v2pb.PluginMgmtRequest{
		Op: &v2pb.PluginMgmtRequest_Install{Install: &v2pb.PluginInstallRequest{
			PluginId:        info.ID,
			Version:         info.Version,
			PublisherPubkey: pubkeyBytes,
			Source: &v2pb.PluginInstallRequest_Inline{Inline: &v2pb.PluginInlineSource{
				WasmSizeBytes: uint64(len(wasmBytes)),
				Gzip:          packed != nil,
			}},
			GrantedCapabilities: grants,
			Actor:               "system:reconcile",
			ConfigJson:          spec.ConfigOverrides,
			ConfigSchemaVersion: int32(spec.SchemaVersion),
		}},
	}
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal install: %w", err)
	}
	stream, err := sess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, meta,
		"plugin-sync-install-"+agentID+"-"+info.ID)
	if err != nil {
		return nil, fmt.Errorf("open install stream: %w", err)
	}
	if packed != nil {
		wasmBytes = packed
	}
	progress, err := operations.InstallOverStream(ctx, stream, manifestBytes, wasmBytes, sigBytes, seen)
	if err != nil {
		return nil, err
	}
	last = progress[len(progress)-1]
	if last.GetPhase() != v2pb.PluginInstallProgress_PHASE_INSTALLED {
		return last, fmt.Errorf("ended in phase %s: %s", last.GetPhase(), last.GetErrorMessage())
	}
	return last, nil
}

// dedupeAppend appends ids onto out, skipping empty strings + ids
// already present. Order-preserving so logs read like the input.
func dedupeAppend(out []string, ids []string) []string {
	seen := make(map[string]bool, len(out))
	for _, id := range out {
		seen[id] = true
	}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// The interface only exists to make the reconciler testable; the
// production caller passes these.
var _ pluginSyncSession = (*core.AgentStreams)(nil)

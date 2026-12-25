package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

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
		latestByID[p.ID] = p
	}
	if oldWay > 0 {
		log.Error("system plugins: %d of %d are left out, because their signatures do not cover plugin.yaml: hosts keep those they have, new hosts do not get them. Sign them again with `platypus-cli plugin sign`, or in the source with `task plugins:stage`", oldWay, len(catalog))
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

	installed, err := listInstalledViaMgmt(ctx, sess, agentID)
	if err != nil {
		return fmt.Errorf("list installed: %w", err)
	}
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
	}
	if r.all(ctx, desired, cat) && gate.blocks != nil {
		if after, err := listInstalledViaMgmt(ctx, sess, agentID); err == nil {
			gate.blocks.SnapshotInstalled(ctx, agentID, after)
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
}

// all brings each plugin to the build in cat, and reports whether it installed
// anything. One of somebody else on the host is not missing there.
func (r *systemReconcile) all(ctx context.Context, ids []string, cat *systemPluginCatalog) (changed bool) {
	for _, id := range ids {
		if ctx.Err() != nil {
			return false // the link ended, or the server stops
		}
		if info, ok := cat.latestByID[id]; ok {
			changed = r.one(ctx, id, info) || changed
		} else if r.haveInfo[id] == nil || !operations.ChosenPlugin(id) {
			warnNotBundled(id)
		}
	}
	return changed
}

// fits reports whether the build is for the system of the agent.
func (r *systemReconcile) fits(id string, info systemPluginInfo) bool {
	if r.agentOS == "windows" && slices.Contains(notOnWindows, id) {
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

// one brings plugin id to the staged system build info, reporting
// whether it installed anything.
func (r *systemReconcile) one(ctx context.Context, id string, info systemPluginInfo) bool {
	agentID, gate := r.agentID, r.gate
	if !r.fits(id, info) {
		return false
	}
	have := r.haveInfo[id]
	if have != nil && have.GetVersion() == info.Version && r.builtIn(have) {
		// Already there: whatever was refused before is moot.
		gate.clear(ctx, agentID, id)
		return false
	}
	req, reqErr := gate.reqs.ForVersion(requirementsSourceSystem, info.ID, info.Version, func() ([]byte, []byte, error) {
		manifest, wasm, _, err := readSystemBundle(r.bundle, info.ID, info.Version)
		return wasm, manifest, err
	})
	if reqErr != nil {
		// The agent verifies and loads the build itself and
		// reports a broken one better than we can; don't block.
		log.Warn("plugin sync: cannot read imports of %s@%s: %v; leaving the check to the agent", id, info.Version, reqErr)
	} else if v := plugincompat.Check(req, gate.support); !v.OK() {
		gate.refuse(ctx, agentID, id, info.Version, have.GetVersion(), storage.BlockSourceReconcile, v)
		return false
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
		return false
	}
	widened := systemScopeWidening(have, info, grants, r.bundle)
	if err := installOneViaMgmt(ctx, r.sess, agentID, info, spec, grants, r.pubkey, r.bundle); err != nil {
		log.Warn("plugin sync: install %s@%s on %s: %v", id, info.Version, agentID, err)
		return false
	}
	if widened != nil {
		// System plugins need no approval; the widening
		// is logged and recorded for operators to see.
		gate.blocks.RecordSystemScopeWidened(ctx, agentID, widened)
	}
	gate.clear(ctx, agentID, id)
	log.Info("plugin sync: %s %s@%s on %s", action, id, info.Version, agentID)
	return true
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
	manifest, _, _, err := readSystemBundle(r.bundle, info.ID, info.Version)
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
	manifest, _, _, err := readSystemBundle(systemBundle, info.ID, info.Version)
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

func listInstalledViaMgmt(ctx context.Context, sess pluginSyncSession, agentID string) ([]*v2pb.PluginInfo, error) {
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
	return resp.GetList().GetPlugins(), nil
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
) error {
	manifestBytes, wasmBytes, sigBytes, err := readSystemBundle(systemBundle, info.ID, info.Version)
	if err != nil {
		return fmt.Errorf("read bundle: %w", err)
	}
	if err := operations.CheckBuildSize(manifestBytes, wasmBytes, sigBytes); err != nil {
		return err
	}
	req := &v2pb.PluginMgmtRequest{
		Op: &v2pb.PluginMgmtRequest_Install{Install: &v2pb.PluginInstallRequest{
			PluginId:        info.ID,
			Version:         info.Version,
			PublisherPubkey: pubkeyBytes,
			Source: &v2pb.PluginInstallRequest_Inline{Inline: &v2pb.PluginInlineSource{
				WasmSizeBytes: uint64(len(wasmBytes)),
			}},
			GrantedCapabilities: grants,
			Actor:               "system:reconcile",
			ConfigJson:          spec.ConfigOverrides,
			ConfigSchemaVersion: int32(spec.SchemaVersion),
		}},
	}
	meta, err := proto.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal install: %w", err)
	}
	stream, err := sess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, meta,
		"plugin-sync-install-"+agentID+"-"+info.ID)
	if err != nil {
		return fmt.Errorf("open install stream: %w", err)
	}
	progress, err := operations.InstallOverStream(ctx, stream, manifestBytes, wasmBytes, sigBytes)
	if err != nil {
		return err
	}
	last := progress[len(progress)-1]
	if last.GetPhase() != v2pb.PluginInstallProgress_PHASE_INSTALLED {
		return fmt.Errorf("ended in phase %s: %s", last.GetPhase(), last.GetErrorMessage())
	}
	return nil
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

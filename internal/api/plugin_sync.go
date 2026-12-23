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

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// chooseCaps prefers the operator-authored grant set on a PluginSpec
// over the manifest's full declared set, then projects to the
// `[]string` shape protobuf's PluginInstallRequest expects. Sharing
// one helper keeps the "operator authority wins" rule in one place
// — and easy to audit if it ever needs to flip. The proto wire is
// the only `[]string` consumer of capability lists; everywhere
// else uses the typed CapabilityID.
func chooseCaps(specGrants []agentplugin.CapabilityID, manifestDeclared []agentplugin.CapabilityID) []string {
	chosen := specGrants
	if len(chosen) == 0 {
		chosen = manifestDeclared
	}
	return agentplugin.CapabilityIDsToStrings(chosen)
}

// mandatorySystemPlugins is the set every host gets regardless of the
// operator's baseline pick. It covers the bundled system plugins that
// power the host UI out of the box: file browsing/management, shell
// and process list, host inspection tabs, inventory collectors, and
// security/config audit. OS-specific entries are filtered by the
// reconciler using each manifest's os_targets, so Linux, macOS and
// Windows agents only receive the matching variants (and their shared
// universal plugins).
//
// An entry missing from the bundle is skipped: the hosts get the rest,
// and the collection status says the collector is not installed.
//
// Mutable from tests via TestMain only — production callers should
// treat this as a const.
var mandatorySystemPlugins = []string{
	// Core host info, inventory and bootstrap persistence.
	"com.platypus.sys-info",
	SysEnvPluginID,
	SysCommandHistoryPluginID,
	SysSSHAuditPluginID,
	SysAutostartPluginID,
	SysContainersPluginID,
	SysCredentialFilesPluginID,
	SysNetSecurityPluginID,
	SysPkgAuditPluginID,
	SysPkgAuditWindowsPluginID,
	SysHardwarePluginID,
	SysDevtoolsPluginID,
	SysGitReposPluginID,
	SysLoginsPluginID,
	SysHomeProofPluginID,
	SysCronRebootPluginID,

	// File browsing/management, shell sessions, and process list.
	"com.platypus.sys-files-read",
	"com.platypus.sys-files-write",
	"com.platypus.sys-process",
	"com.platypus.sys-procs-linux",
	"com.platypus.sys-procs-darwin",
	"com.platypus.sys-procs-windows",

	// Host inspection: disks, network, mounts, users, services, cron,
	// logs, packages, firewall and file capabilities.
	"com.platypus.sys-disk-linux",
	"com.platypus.sys-disk-darwin",
	"com.platypus.sys-disk-windows",
	"com.platypus.sys-net-linux",
	"com.platypus.sys-net-darwin",
	"com.platypus.sys-net-windows",
	"com.platypus.sys-mounts-linux",
	"com.platypus.sys-mounts-darwin",
	"com.platypus.sys-mounts-windows",
	"com.platypus.sys-users-linux",
	"com.platypus.sys-users-darwin",
	"com.platypus.sys-users-windows",
	"com.platypus.sys-systemd-linux",
	"com.platypus.sys-services-darwin",
	"com.platypus.sys-services-windows",
	"com.platypus.sys-cron-linux",
	"com.platypus.sys-tasks-windows",
	"com.platypus.sys-journald-linux",
	"com.platypus.sys-log-darwin",
	"com.platypus.sys-log-windows",
	"com.platypus.sys-pkg-linux",
	"com.platypus.sys-pkg-darwin",
	"com.platypus.sys-pkg-windows",
	"com.platypus.sys-firewall-linux",
	"com.platypus.sys-firewall-darwin",
	"com.platypus.sys-firewall-windows",
	"com.platypus.sys-file-caps-linux",

	// Security scan and configuration audit.
	"com.platypus.sys-security",
	"com.platypus.sys-security-windows",
	"com.platypus.sys-config-audit",
}

// notOnWindows are plugins that say in their manifest that they run
// everywhere, but look at Linux paths only: on Windows they would report
// that all is well without having looked at anything.
var notOnWindows = []string{"com.platypus.sys-security", "com.platypus.sys-config-audit"}

// systemPluginCatalog is the enumerate-once snapshot of a system
// bundle: the latest staged version of each plugin, and the publisher
// public key. It depends only on the bundle, which is fixed at boot,
// so the agent link enumerates it once (via the gate) and reuses it on
// every connect instead of walking + parsing every manifest per
// connect (#436).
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
		if errors.Is(err, agentplugin.ErrManifestNotSigned) {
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
	pk, _, err := agentplugin.LoadPublicKeyFromBytes(pubkey)
	if err != nil {
		return err
	}
	manifest, wasm, sig, err := readSystemBundle(bundle, p.ID, p.Version)
	if err != nil {
		return err
	}
	_, err = agentplugin.VerifyPackage(pk, manifest, wasm, sig)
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

// reconcileSystemPlugins brings the agent's installed plugin catalog
// in line with hostBaseline ∪ mandatorySystemPlugins. Idempotent: a
// re-run when every plugin is already installed is a single
// PluginMgmt:list and zero installs.
//
// systemBundle is rooted such that "publisher.pub" + each
// "<plugin_id>/<version>/{plugin.yaml,*.wasm,*.minisig}" path
// resolves with fs.ReadFile. The internal/server/sysplugins
// resolver picks between an operator's <data-dir>/system-plugins/
// override and the server binary's prebuilt embed.FS; this function
// can't tell which.
//
// agentOS / agentArch are the agent's reported runtime.GOOS /
// runtime.GOARCH (e.g. "linux"/"amd64"). The reconciler skips any
// plugin whose manifest declares non-empty os_targets/arch_targets
// that don't include the agent's pair. Empty / "" input is treated
// as "no filter" — preserves backward compat for fixtures that
// don't populate the host record yet.
//
// nil bundle → returns nil (reconciliation disabled). Missing
// entries in the bundle are logged and skipped; the agent surfaces
// plugin_not_installed when an RPC actually tries to use them.
// reconcileSystemPlugins is the agent-link reconciler. Takes the
// host's PluginSpec rows and pushes whatever's missing relative to
// the agent's reported catalog, threading per-spec
// config_overrides + granted_capabilities + schema_version onto
// each wire request so the agent's plugin runtime can hand them to
// OnInstall hooks. Empty / nil specs → only the mandatory core
// plugins get installed.
//
// gate (#406) holds what the agent advertised it can run. A staged
// version whose wasm imports something the agent lacks is not pushed:
// the agent keeps the version it has, and the refusal is recorded on
// the gate (shown in the plugin UI, logged once per agent / plugin /
// version). Once the agent re-advertises with the missing pieces, the
// next reconcile installs the version and clears the record. nil gate
// = legacy agent, refusals logged only.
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
	// Batched block deletions (#436): clear() queues, flush() issues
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
	desired := dedupeAppend(nil, hostBaseline)
	desired = dedupeAppend(desired, mandatorySystemPlugins)
	if len(desired) == 0 {
		return nil
	}

	installed, err := listInstalledViaMgmt(ctx, sess, agentID)
	if err != nil {
		return fmt.Errorf("list installed: %w", err)
	}
	// Track installed version per id so the reconciler upgrades in
	// place when the staged version is newer than what the agent
	// has. Same id, different version → re-run install: the agent's
	// catalog hot-swap handles the in-place replace (see
	// edge_cases_test.go: UpgradePathReplacesEarlierVersion).
	haveInfo := make(map[string]*v2pb.PluginInfo, len(installed))
	keyIDs := make([]string, 0, len(installed))
	for _, p := range installed {
		haveInfo[p.GetId()] = p
		keyIDs = append(keyIDs, p.GetPublisherKeyId())
	}
	// Keys of plugins installed before the server kept a trust list
	// (#475) show up there, untrusted, for an admin to decide on.
	gate.blocks.RecordSeenPublishers(ctx, agentID, keyIDs)
	// The installed-plugin snapshot (#475), refreshed again below
	// when the reconcile changed anything.
	gate.blocks.SnapshotInstalled(ctx, agentID, installed)

	// Enumerate-once (#436): the agent link primes gate.catalog with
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
	changed := false
	for _, id := range desired {
		info, ok := cat.latestByID[id]
		if !ok {
			warnNotBundled(id)
			continue
		}
		if r.one(ctx, id, info) {
			changed = true
		}
	}
	if changed && gate.blocks != nil {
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

// one brings plugin id to the staged system build info, reporting
// whether it installed anything.
func (r *systemReconcile) one(ctx context.Context, id string, info systemPluginInfo) bool {
	agentID, gate := r.agentID, r.gate
	if r.agentOS == "windows" && slices.Contains(notOnWindows, id) {
		return false
	}
	if !platformMatches(info.OSTargets, r.agentOS) {
		log.Info("plugin sync: skip %s for %s — os_targets=%v doesn't include %q",
			id, agentID, info.OSTargets, r.agentOS)
		return false
	}
	if !platformMatches(info.ArchTargets, r.agentArch) {
		log.Info("plugin sync: skip %s for %s — arch_targets=%v doesn't include %q",
			id, agentID, info.ArchTargets, r.agentArch)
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
	// specByID may not have an entry for mandatory-core plugins
	// the operator didn't list explicitly. The zero PluginSpec
	// (empty config, empty caps) is the right default for them
	// — installOneViaMgmt falls back to manifest-declared caps.
	spec := r.specByID[id]
	widened := systemScopeWidening(have, info, spec, r.bundle)
	if err := installOneViaMgmt(ctx, r.sess, agentID, info, spec, r.pubkey, r.bundle); err != nil {
		log.Warn("plugin sync: install %s@%s on %s: %v", id, info.Version, agentID, err)
		return false
	}
	if widened != nil {
		// System plugins need no approval (#475); the widening
		// is logged and recorded for operators to see.
		gate.blocks.RecordSystemScopeWidened(ctx, agentID, widened)
	}
	gate.clear(ctx, agentID, id)
	log.Info("plugin sync: %s %s@%s on %s", action, id, info.Version, agentID)
	return true
}

// builtIn reports whether the installed plugin p, under a built-in id, is
// signed by the system key or the key of the bundle. An agent that names
// no key is believed.
func (r *systemReconcile) builtIn(p *v2pb.PluginInfo) bool {
	keyID := p.GetPublisherKeyId()
	if keyID == "" || keyID == agentplugin.SystemPublisherKeyID() {
		return true
	}
	_, own, err := agentplugin.LoadPublicKeyFromBytes(r.pubkey)
	return err == nil && keyID == own
}

// systemScopeWidening is the scope change of upgrading installed to
// the staged system build info, when it widens what the plugin may do;
// nil for a fresh install, a change that does not widen, a build whose
// manifest cannot be read, or an agent that did not tell what the installed
// plugin may do, when nothing that changed can be named.
func systemScopeWidening(installed *v2pb.PluginInfo, info systemPluginInfo, spec storage.PluginSpec, systemBundle fs.FS) *operations.ScopeChange {
	if installed == nil {
		return nil
	}
	manifest, _, _, err := readSystemBundle(systemBundle, info.ID, info.Version)
	if err != nil {
		return nil
	}
	ch, err := operations.SystemScopeChange(installed, manifest, chooseCaps(spec.GrantedCapabilities, info.Capabilities))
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
	for _, t := range targets {
		if t == value {
			return true
		}
	}
	return false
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
			// Capability source-of-truth: when the host's PluginSpec
			// carries an explicit grant set (the operator authored it
			// via the wizard / preset), trust that. Falls back to the
			// manifest's declared full set when the spec is empty —
			// the legacy "system-plugin trust boundary is publisher
			// signing key" posture, preserved for un-migrated specs.
			GrantedCapabilities: chooseCaps(spec.GrantedCapabilities, info.Capabilities),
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

// Compile-time assertion: *link.Session satisfies pluginSyncSession.
// The interface only exists to make the reconciler testable; the
// production caller passes the real session.
var _ pluginSyncSession = (*link.Session)(nil)

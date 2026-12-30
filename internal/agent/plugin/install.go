package plugin

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// handleInstall reads the package from the stream and sends the progress;
// InstallFromBytes does the rest, as for installs without a stream.
func (r *Registry) handleInstall(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.PluginInstallRequest) error {
	if err := validateInstallRequest(req); err != nil {
		return failInstall(stream, "invalid_request", err)
	}

	emitInstallProgress(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_RECEIVE})

	manifestBytes, wasmBytes, sigBytes, err := receiveSource(ctx, stream, req)
	if err != nil {
		return failInstall(stream, "receive_failed", err)
	}

	params := InstallParams{
		PluginID:            req.GetPluginId(),
		Version:             req.GetVersion(),
		PublisherPubkey:     req.GetPublisherPubkey(),
		Manifest:            manifestBytes,
		Wasm:                wasmBytes,
		Signature:           sigBytes,
		GrantedCapabilities: pluginbundle.CapabilityIDsFromStrings(req.GetGrantedCapabilities()),
		Actor:               req.GetActor(),
		ConfigJSON:          req.GetConfigJson(),
		ConfigSchemaVersion: req.GetConfigSchemaVersion(),
	}
	if u := req.GetUrl(); u != nil {
		params.SourceURL = u.GetWasmUrl()
		params.DigestSHA256 = u.GetWasmSha256()
	}

	emit := func(p *v2pb.PluginInstallProgress) { emitInstallProgress(stream, p) }
	if err := r.InstallFromBytes(ctx, params, emit); err != nil {
		// InstallFromBytes already emitted PHASE_FAILED via the
		// progress callback; just propagate the wrapped error.
		return err
	}
	return nil
}

// InstallParams carries the bytes the install pipeline needs after the
// receive phase. Used by handleInstall (after reading from the wire)
// and by the system-plugin bootstrap (which loads from embed.FS).
type InstallParams struct {
	PluginID            string
	Version             string
	PublisherPubkey     []byte // raw minisign .pub file contents
	Manifest            []byte
	Wasm                []byte
	Signature           []byte // raw .minisig file contents
	GrantedCapabilities []pluginbundle.CapabilityID
	Actor               string

	// SourceURL is recorded in the catalog for marketplace installs;
	// empty for inline / bundled.
	SourceURL string

	// DigestSHA256 (32 bytes) verifies the wasm before signature
	// check. Required for URL-source installs (defense in depth);
	// optional otherwise (the signature is the trust anchor).
	DigestSHA256 []byte

	// System marks the catalog entry as system-managed. System plugins
	// are auto-reinstalled on agent boot and refuse to uninstall via
	// REST.
	System bool

	// ConfigJSON is the operator's config for the plugin
	// (PluginSpec.ConfigOverrides). It is kept in the catalog, so that the
	// plugin has it again after a restart. Empty when there is none.
	ConfigJSON []byte

	// ConfigSchemaVersion pins which version of the manifest's
	// config.schema this ConfigJSON was authored against. Stamped
	// onto the catalog row alongside the bytes; reserved for the
	// future agent-side schema-version refusal path.
	ConfigSchemaVersion int32
}

// InstallFromBytes runs the verify → extract → load → register
// pipeline against a fully-loaded byte set. progress is optional; pass
// nil to suppress per-phase frames (the system-plugin bootstrap path
// does this — it logs phase transitions itself rather than streaming
// them anywhere).
func (r *Registry) InstallFromBytes(ctx context.Context, params InstallParams, progress func(*v2pb.PluginInstallProgress)) error {
	if progress == nil {
		progress = func(*v2pb.PluginInstallProgress) {}
	}
	emit := func(p v2pb.PluginInstallProgress_Phase, code, msg string) {
		progress(&v2pb.PluginInstallProgress{Phase: p, ErrorCode: code, ErrorMessage: msg})
	}
	failBytes := func(code string, err error) error {
		log.L.Warn("plugin.install.failed", "code", code, "error", err.Error(),
			"plugin_id", params.PluginID, "version", params.Version)
		emit(v2pb.PluginInstallProgress_PHASE_FAILED, code, err.Error())
		return fmt.Errorf("%s: %w", code, err)
	}

	pk, keyID, err := pluginbundle.LoadPublicKeyFromBytes(params.PublisherPubkey)
	if err != nil {
		return failBytes("publisher_key_invalid", err)
	}
	if err := r.checkPublisherPin(keyID, pk); err != nil {
		return failBytes("publisher_key_conflict", err)
	}

	progress(&v2pb.PluginInstallProgress{
		Phase:      v2pb.PluginInstallProgress_PHASE_VERIFY_SHA,
		BytesDone:  uint64(len(params.Wasm)),
		BytesTotal: uint64(len(params.Wasm)),
	})
	if len(params.DigestSHA256) > 0 {
		if err := verifySha256(params.Wasm, params.DigestSHA256); err != nil {
			return failBytes("sha256_mismatch", err)
		}
	}

	emit(v2pb.PluginInstallProgress_PHASE_VERIFY_SIG, "", "")
	manifest, err := pluginbundle.VerifyPackage(pk, params.Manifest, params.Wasm, params.Signature)
	if err != nil {
		return failBytes(pluginbundle.PackageErrorCode(err), err)
	}
	if code, err := checkManifestForInstall(manifest, params); err != nil {
		return failBytes(code, err)
	}
	if code, err := r.checkInstallAllowed(manifest, pk, params); err != nil {
		return failBytes(code, err)
	}

	if !r.changes.TryRLock() {
		return failBytes("agent_ending", ErrFrozen)
	}
	defer r.changes.RUnlock()
	entry := CatalogEntry{
		ID:                  params.PluginID,
		Version:             params.Version,
		Name:                manifest.Name,
		Author:              manifest.Author.Name,
		Enabled:             true,
		GrantedCapabilities: params.GrantedCapabilities,
		InstalledAt:         time.Now(),
		PublisherKeyID:      keyID,
		SourceURL:           params.SourceURL,
		System:              params.System,
		ConfigJSON:          params.ConfigJSON,
		ConfigSchemaVersion: params.ConfigSchemaVersion,
	}
	replaced, code, err := r.putInPlace(ctx, params, entry, manifest, pk, emit)
	if err != nil {
		return failBytes(code, err)
	}
	if replaced != nil {
		// In-place upgrade: new calls already go to the new build;
		// close the prior one's instances (draining busy ones)
		// outside the locks so the registry stays usable meanwhile.
		replaced.close(ctx)
	}

	log.L.Info("plugin.install.ok",
		"plugin_id", entry.ID,
		"version", entry.Version,
		"publisher_key_id", entry.PublisherKeyID,
		"granted_capabilities", entry.GrantedCapabilities,
		"system", entry.System,
		"actor", params.Actor,
	)
	emit(v2pb.PluginInstallProgress_PHASE_INSTALLED, "", "")
	return nil
}

// putInPlace writes the files of a checked package, loads it and registers it,
// for one install at a time. It returns the build that entry replaces, if any,
// or the install error code with the error.
func (r *Registry) putInPlace(ctx context.Context, params InstallParams, entry CatalogEntry, manifest *pluginbundle.Manifest, pk minisign.PublicKey, emit func(v2pb.PluginInstallProgress_Phase, string, string)) (*loaded, string, error) {
	r.installing.Lock()
	defer r.installing.Unlock()
	emit(v2pb.PluginInstallProgress_PHASE_EXTRACT, "", "")
	if err := r.persistInstallBytes(entry.ID, entry.Version, manifest,
		params.Manifest, params.Wasm, params.Signature); err != nil {
		return nil, "extract_failed", err
	}

	emit(v2pb.PluginInstallProgress_PHASE_LOAD, "", "")
	loaded, err := r.hotLoad(ctx, entry, manifest, pk)
	if err != nil {
		_ = os.RemoveAll(r.paths.VersionDir(entry.ID, entry.Version))
		return nil, "load_failed", err
	}
	if err := r.persistPublisherKey(entry.PublisherKeyID, params.PublisherPubkey); err != nil {
		loaded.close(ctx)
		_ = os.RemoveAll(r.paths.VersionDir(entry.ID, entry.Version))
		return nil, "publisher_key_persist_failed", err
	}
	if err := r.catalog.Upsert(entry); err != nil {
		loaded.close(ctx)
		_ = os.RemoveAll(r.paths.VersionDir(entry.ID, entry.Version))
		return nil, "catalog_write_failed", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	replaced := r.plugins[entry.ID]
	r.plugins[entry.ID] = loaded
	return replaced, "", nil
}

// checkInstallAllowed applies the trust and look-only guards that run after a
// bundle verifies: a reserved id must carry the system key, a system entry is
// not replaced by another key, and a look-only host refuses a version below its
// audited floor. It returns the install error code with the error, or "" and
// nil when the install may proceed.
func (r *Registry) checkInstallAllowed(manifest *pluginbundle.Manifest, pk minisign.PublicKey, params InstallParams) (string, error) {
	// A reserved id (com.platypus.*) must be signed by this agent's trusted
	// system key, whatever key the server sends with it. Without this a server
	// installs its own program under the name of a shipped reader and reaches
	// the host through that reader's capabilities. Applies to every agent.
	if !pluginbundle.ReservedSignerOK(manifest.ID, pk, r.systemPK) {
		return "reserved_id_untrusted_signer",
			fmt.Errorf("plugin id %q is reserved for the system publisher, but its bundle is signed with a different key", manifest.ID)
	}
	// A plugin installed as a system plugin is never replaced by a bundle
	// signed with anything but the system key.
	if existing, ok := r.catalog.Get(params.PluginID); ok && existing.System && !r.isSystemKey(pk) {
		return "system_entry_protected",
			fmt.Errorf("plugin %q is installed as a system plugin; a bundle signed with a different publisher key cannot replace it", params.PluginID)
	}
	// A look-only host does not install a plugin older than the version its
	// commands were audited against (fail fast; the per-call gate enforces it too).
	if lookonly.Active() {
		if reason := lookonly.VersionFloorRefusal(params.PluginID, manifest.Version); reason != "" {
			return "look_only_version_floor", fmt.Errorf("%s", reason)
		}
	}
	return "", nil
}

// checkManifestForInstall checks a parsed manifest against the install
// request and this agent, returning the install error code with the
// error.
func checkManifestForInstall(manifest *pluginbundle.Manifest, params InstallParams) (string, error) {
	if manifest.ID != params.PluginID {
		return "manifest_id_mismatch",
			fmt.Errorf("manifest id=%q != install request id=%q", manifest.ID, params.PluginID)
	}
	if manifest.Version != params.Version {
		return "manifest_version_mismatch",
			fmt.Errorf("manifest version=%q != install request version=%q", manifest.Version, params.Version)
	}
	if err := manifest.ValidateGranted(params.GrantedCapabilities); err != nil {
		return "capability_overgrant", err
	}
	if err := manifest.CheckTexts(); err != nil {
		return "manifest_invalid", err
	}
	if err := checkRequiredFeatures(manifest); err != nil {
		return CodeNeedsAgentUpgrade, err
	}
	return "", nil
}

// failInstall is the stream-side error helper retained for
// handleInstall's pre-receive guards (validate / receive). Once the
// pipeline is in InstallFromBytes the failBytes closure inside that
// function takes over.
func failInstall(stream io.Writer, code string, err error) error {
	log.L.Warn("plugin.install.failed", "code", code, "error", err.Error())
	emitInstallProgress(stream, &v2pb.PluginInstallProgress{
		Phase:        v2pb.PluginInstallProgress_PHASE_FAILED,
		ErrorCode:    code,
		ErrorMessage: err.Error(),
	})
	return fmt.Errorf("%s: %w", code, err)
}

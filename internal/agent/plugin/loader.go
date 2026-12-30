package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	extism "github.com/extism/go-sdk"
	"github.com/jedisct1/go-minisign"
	"github.com/tetratelabs/wazero"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// loaded is one installed plugin: its manifest, capabilities, compiled module,
// pool of instances (pool.go) and log. The module is compiled at the first
// use, and instances are made when they are needed.
type loaded struct {
	id       string
	manifest *pluginbundle.Manifest
	entry    CatalogEntry
	pubKey   minisign.PublicKey
	stateDir string
	dir      string // where the package is, never changes
	logs     *logBuffer
	// given are the settings of PluginConfigureRequest (settings.go), nil
	// without. They stand in for entry.ConfigJSON and are never written.
	given []byte

	// pctx is the plugin-wide host context the compiled host
	// functions are bound to; each instance gets its own copy
	// (pctx.forInstance) for per-call state.
	pctx *pluginCtx
	pool *instancePool

	compileMu sync.Mutex
	compiled  *extism.CompiledPlugin
}

// initRuntime builds the plugin-wide host context and the (empty)
// instance pool. Shared by loadOne and hotLoad.
func (l *loaded) initRuntime(granted map[pluginbundle.CapabilityID]bool, opts LoadOptions) {
	l.pctx = &pluginCtx{
		id:              l.id,
		manifest:        l.manifest,
		granted:         granted,
		stateDir:        l.stateDir,
		logSink:         l.logs,
		secrets:         secretsIn(l.manifest, l.config()),
		now:             opts.Now,
		maxFileReadSize: opts.MaxFileReadBytes,
		maxKVValueSize:  opts.MaxKVValueBytes,
	}
	l.pool = newInstancePool(poolSize(l.manifest), l.newInstance, l.closeCompiled)
	if l.manifest.Resources.MaxInstances != 1 {
		l.pool.recent = opts.recent
		l.pool.unloadWhenIdle(opts.IdleUnload)
	}
}

// compilerConfig is a variable for the tests, which load the same modules
// again and again and share the machine code (main_test.go).
var compilerConfig = wazero.NewRuntimeConfig

// compiledPlugin returns the plugin's compiled module, compiling it on
// first use. A failed compile is not cached, so the next call retries.
func (l *loaded) compiledPlugin(ctx context.Context) (*extism.CompiledPlugin, error) {
	l.compileMu.Lock()
	defer l.compileMu.Unlock()
	if l.compiled != nil {
		return l.compiled, nil
	}
	compiled, err := l.compile(ctx, compilerConfig())
	if err != nil {
		return nil, err
	}
	l.compiled = compiled
	return compiled, nil
}

func (l *loaded) compile(ctx context.Context, runtime wazero.RuntimeConfig) (compiled *extism.CompiledPlugin, err error) {
	// wazero's compiler panics where it cannot go on. The interpreter that
	// checked the plugin (check) may not have had the same trouble.
	defer func() {
		if p := recover(); p != nil {
			compiled, err = nil, fmt.Errorf("plugin: compile: %v", p)
		}
	}()
	// Re-verify the package on disk. Cheap (<1ms for a typical 1MB
	// .wasm) and catches tamper-after-install: a host operator who
	// trusts the agent must also trust that nothing edited the files
	// out from under it between installs.
	_, wasm, err := verifyInstalled(l.pubKey, l.dir)
	if err != nil {
		return nil, fmt.Errorf("plugin: re-verify on load: %w", err)
	}

	// AllowedHosts and AllowedPaths stay unset: all IO goes through our host
	// functions, which check the capabilities. The memory limit is per
	// instance.
	emanifest := extism.Manifest{
		Wasm: []extism.Wasm{extism.WasmData{Data: wasm, Name: l.id}},
		Memory: &extism.ManifestMemory{
			MaxPages: maxPagesForMB(l.manifest.Resources.MaxMemoryMB),
		},
		Timeout: l.manifest.Resources.MaxInvocationMS,
	}
	// The plugin reads its config as "platypus_config" (GetConfig of the SDK),
	// which returns "" when there is none.
	if config := l.config(); len(config) > 0 {
		emanifest.Config = map[string]string{"platypus_config": string(config)}
	}

	// EnableWasi=true gives us extism's stdlib (printf via WASI is
	// useful for plugin development) but leaves filesystem / sockets
	// inaccessible because AllowedPaths/AllowedHosts are empty.
	cfg := extism.PluginConfig{
		EnableWasi:    true,
		RuntimeConfig: runtime,
	}

	compiled, err = extism.NewCompiledPlugin(ctx, emanifest, cfg, l.pctx.buildHostFunctions())
	if err != nil {
		return nil, fmt.Errorf("plugin: compile: %w", err)
	}
	return compiled, nil
}

// newInstance makes one instance for the pool from the compiled
// module, with its own host-side state.
func (l *loaded) newInstance(ctx context.Context) (*instance, error) {
	compiled, err := l.compiledPlugin(ctx)
	if err != nil {
		return nil, err
	}
	return l.instantiate(ctx, compiled)
}

func (l *loaded) maxInvocation() time.Duration {
	return time.Duration(l.manifest.Resources.MaxInvocationMS) * time.Millisecond //nolint:gosec // G115: what is too large ends at once
}

func (l *loaded) instantiate(ctx context.Context, compiled *extism.CompiledPlugin) (*instance, error) {
	// A module may run code when an instance is made. That is no call, so
	// extism sets no time for it.
	ctx, cancel := context.WithTimeout(ctx, l.maxInvocation())
	defer cancel()
	p, err := compiled.Instance(ctx, extism.PluginInstanceConfig{})
	if err != nil {
		return nil, fmt.Errorf("plugin: instantiate: %w", l.pctx.secrets.cutError(err))
	}
	p.SetLogger(func(level extism.LogLevel, msg string) {
		// Anything extism's own runtime emits (panic recovery, OOM,
		// etc.) lands in the host log under the plugin id so an
		// operator can grep for it.
		log.L.Info("plugin.runtime", "plugin_id", l.id, "level", level.String(), "msg", l.pctx.secrets.cut(msg))
	})
	return &instance{plugin: p, pctx: l.pctx.forInstance()}, nil
}

// closeCompiled frees the compiled module's runtime. Called by the
// pool once it has drained.
func (l *loaded) closeCompiled(ctx context.Context) {
	l.compileMu.Lock()
	defer l.compileMu.Unlock()
	if l.compiled != nil {
		_ = l.compiled.Close(ctx)
		l.compiled = nil
	}
}

// close unloads the plugin: closes the instance pool (draining busy
// instances, see instancePool.close) and reaps any child processes or
// connections left on the plugin-wide context. Idempotent. Callers
// must not hold Registry.mu: draining can wait for a long stream.
func (l *loaded) close(ctx context.Context) {
	if l.pool != nil {
		l.pool.close(ctx)
	}
	if l.pctx != nil {
		l.pctx.reapProcessHandles()
		l.pctx.reapNetHandles()
	}
}

// LoadAll discovers every installed plugin under paths.InstalledDir
// and returns the constructed loaded set. Errors for individual
// plugins are logged and skipped — a single broken plugin must not
// prevent the agent from booting.
func LoadAll(ctx context.Context, paths Paths, cat *Catalog, pubResolver PublisherResolver, opts LoadOptions) []*loaded {
	out := make([]*loaded, 0, 8)
	for _, e := range cat.All() {
		l, err := loadOne(ctx, paths, e, pubResolver, opts)
		if err != nil {
			log.L.Warn("plugin.load.failed", "plugin_id", e.ID, "version", e.Version, "error", err.Error())
			continue
		}
		out = append(out, l)
		log.L.Info("plugin.load.ok", "plugin_id", e.ID, "version", e.Version,
			"granted_capabilities", e.GrantedCapabilities)
	}
	return out
}

// verifyInstalled checks the package in dir and returns its manifest
// and the wasm that was checked.
func verifyInstalled(pk minisign.PublicKey, dir string) (*pluginbundle.Manifest, []byte, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err != nil {
		return nil, nil, fmt.Errorf("read manifest: %w", err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		return nil, nil, err
	}
	wasm, err := os.ReadFile(filepath.Join(dir, m.Runtime.Entry)) //nolint:gosec // G703: ParseManifest takes a plain file name only
	if err != nil {
		return nil, nil, fmt.Errorf("read wasm: %w", err)
	}
	sig, err := os.ReadFile(filepath.Join(dir, m.Runtime.Entry+".minisig")) //nolint:gosec // G703: ParseManifest takes a plain file name only
	if err != nil {
		return nil, nil, fmt.Errorf("read signature: %w", err)
	}
	m, err = pluginbundle.VerifyPackage(pk, raw, wasm, sig)
	return m, wasm, err
}

// LoadOptions tunes per-plugin runtime caps. Sensible defaults are
// applied via fillDefaults so callers can pass zero-value LoadOptions{}.
type LoadOptions struct {
	MaxFileReadBytes int64
	MaxKVValueBytes  int64
	LogBufferLines   int
	Now              func() time.Time
	// IdleUnload is how long a plugin stays loaded without a call.
	IdleUnload time.Duration
	recent     *recentPools // of the registry; nil: no limit

	// systemKey is the publisher key trusted for reserved ids, and systemKeyID
	// its id. Set by Registry.New (the build's key, or the Options override).
	// Empty falls back to the compiled-in key in fillDefaults, so a free-
	// function loadOne caller with a zero LoadOptions still gets it.
	systemKey   minisign.PublicKey
	systemKeyID string
}

func (o *LoadOptions) fillDefaults() {
	if o.MaxFileReadBytes <= 0 {
		o.MaxFileReadBytes = 4 * 1024 * 1024
	}
	if o.MaxKVValueBytes <= 0 {
		o.MaxKVValueBytes = 256 * 1024
	}
	if o.LogBufferLines <= 0 {
		o.LogBufferLines = 256
	}
	if o.IdleUnload <= 0 {
		o.IdleUnload = idleUnloadAfter
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.systemKeyID == "" {
		o.systemKey, o.systemKeyID = pluginbundle.SystemPublisher()
	}
}

// PublisherResolver returns the trusted minisign public key for the
// given key id. The agent backs this with the publishers/ directory;
// tests can inject an in-memory map.
type PublisherResolver func(keyID string) (minisign.PublicKey, error)

// FilesystemPublisherResolver loads pubkeys from <paths>/publishers/.
// Returns os.ErrNotExist when the key file is absent so callers can
// distinguish "no such trusted publisher" from "I/O failure". The
// system publisher's key id always resolves to the compiled-in key,
// whatever is on disk.
func FilesystemPublisherResolver(paths Paths) PublisherResolver {
	return func(keyID string) (minisign.PublicKey, error) {
		if sys, sysID := pluginbundle.SystemPublisher(); keyID == sysID {
			return sys, nil
		}
		pk, _, err := pluginbundle.LoadPublicKey(paths.PublisherKeyFile(keyID))
		if errors.Is(err, os.ErrNotExist) {
			return minisign.PublicKey{}, os.ErrNotExist
		}
		return pk, err
	}
}

func loadOne(ctx context.Context, paths Paths, e CatalogEntry, resolve PublisherResolver, opts LoadOptions) (*loaded, error) {
	return loadGiven(ctx, paths, e, nil, resolve, opts)
}

// loadGiven is loadOne with settings of PluginConfigureRequest.
func loadGiven(_ context.Context, paths Paths, e CatalogEntry, given []byte, resolve PublisherResolver, opts LoadOptions) (*loaded, error) {
	opts.fillDefaults()

	pk, err := resolve(e.PublisherKeyID)
	if err != nil {
		return nil, fmt.Errorf("resolve publisher %q: %w", e.PublisherKeyID, err)
	}
	// A reserved id must be signed by the system key, whatever the catalog
	// records. An entry written while a check was missing (or by an older
	// agent) that pins a reserved id to another key does not load — and the
	// files are verified against the system key below, not the stored key, so
	// a forged package signed by that other key cannot pass. This runs at every
	// load, so a restart (which is how look-only is turned on) re-checks it.
	if pluginbundle.IsReservedID(e.ID) {
		if e.PublisherKeyID != opts.systemKeyID {
			return nil, fmt.Errorf("plugin: reserved id %q is pinned to a non-system key (%q); refusing to load", e.ID, e.PublisherKeyID)
		}
		pk = opts.systemKey
	}

	dir := paths.VersionDir(e.ID, e.Version)
	m, _, err := verifyInstalled(pk, dir)
	if err != nil {
		return nil, err
	}
	if m.ID != e.ID || m.Version != e.Version {
		return nil, fmt.Errorf("plugin: %s holds %s@%s", dir, m.ID, m.Version)
	}

	stateDir := paths.StateDir(e.ID)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("mkdir state: %w", err)
	}

	granted := map[pluginbundle.CapabilityID]bool{}
	for _, g := range e.GrantedCapabilities {
		granted[g] = true
	}
	granted[pluginbundle.CapLog] = true // always

	l := &loaded{
		id:       e.ID,
		manifest: m,
		entry:    e,
		pubKey:   pk,
		stateDir: stateDir,
		dir:      dir,
		logs:     newLogBuffer(opts.LogBufferLines),
		given:    given,
	}
	l.initRuntime(granted, opts)
	return l, nil
}

// maxPagesForMB converts the manifest's max_memory_mb to wazero memory
// pages (1 page = 64 KiB). Capped at uint32 max; the manifest validator
// already rejects values above 1024 MiB so the cap is just a safety
// net.
func maxPagesForMB(mb uint32) uint32 {
	const bytesPerPage = 64 * 1024
	pages := uint64(mb) * 1024 * 1024 / bytesPerPage
	if pages > 0xFFFFFFFF {
		return 0xFFFFFFFF
	}
	return uint32(pages)
}

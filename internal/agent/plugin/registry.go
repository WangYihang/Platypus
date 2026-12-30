package plugin

import (
	"context"
	"fmt"
	"sync"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// Registry is the agent's plugin runtime, one for the process. Its lock
// protects only the map of plugins and the catalog; calls run in the pools
// (pool.go).
//
//	registry_invoke.go      Invoke
//	registry_lifecycle.go   List, Tail, SetEnabled, Remove
//	mgmt_stream.go          HandleMgmt
//	install*.go             installs
//	upload.go               file uploads in parts
type Registry struct {
	paths   Paths
	catalog *Catalog
	resolve PublisherResolver
	options LoadOptions
	auditor Auditor

	// systemPK is the one publisher key this agent trusts for reserved ids
	// (com.platypus.*): the key compiled into the build, unless Options
	// overrides it. systemID is its key id.
	systemPK minisign.PublicKey
	systemID string

	mu      sync.RWMutex
	plugins map[string]*loaded

	// changes is held for reading by what writes the files of plugins, and
	// for good by Freeze.
	changes sync.RWMutex

	// installing is held while the files of a plugin are written and it is
	// put into plugins. Two installs of the same one would delete each
	// other's files.
	installing sync.Mutex

	// writers has the streams working on file uploads (upload.go).
	writers uploadWriters
}

// Auditor is the hook for emitting per-call audit records into the
// agent's existing structured-log stream. The default
// (DefaultAuditor) goes to log.L; tests inject a fake to assert that
// fields are populated correctly.
type Auditor func(record AuditRecord)

// AuditRecord is one per-invocation row. Populated by Registry.audit
// and handed to the configured Auditor.
type AuditRecord struct {
	PluginID            string
	Method              string
	CorrelationID       string
	GrantedCapabilities []pluginbundle.CapabilityID
	ElapsedMS           int64
	Error               string
}

// DefaultAuditor emits AuditRecord as a single structured log line on
// log.L.
func DefaultAuditor(rec AuditRecord) {
	log.L.Info("plugin.invoke",
		"plugin_id", rec.PluginID,
		"method", rec.Method,
		"correlation_id", rec.CorrelationID,
		"granted_capabilities", rec.GrantedCapabilities,
		"elapsed_ms", rec.ElapsedMS,
		"error", rec.Error,
	)
}

// Options configures the Registry. Zero-value fields fall back to
// sensible defaults inside New (PublisherResolver →
// FilesystemPublisherResolver(Paths); Auditor → DefaultAuditor).
type Options struct {
	Paths    Paths
	Resolver PublisherResolver
	Load     LoadOptions
	Auditor  Auditor

	// SystemPublisherKey overrides the publisher key the agent trusts for
	// reserved ids (com.platypus.*). Empty means the key compiled into the
	// build (production always leaves it empty; a deployment with its own
	// system key builds the agent with that key). Raw minisign .pub bytes.
	// Tests use it to stand in a throwaway key for the system publisher.
	SystemPublisherKey []byte
}

// New constructs an empty Registry. Call Load(ctx) to populate it from
// disk; tests that don't need disk state can skip Load and inject
// plugins directly via the package-internal map.
func New(opts Options) (*Registry, error) {
	if opts.Resolver == nil {
		opts.Resolver = FilesystemPublisherResolver(opts.Paths)
	}
	if opts.Auditor == nil {
		opts.Auditor = DefaultAuditor
	}
	cat, err := LoadCatalog(opts.Paths.CatalogFile())
	if err != nil {
		return nil, err
	}
	systemPK, systemID := pluginbundle.SystemPublisher()
	if len(opts.SystemPublisherKey) > 0 {
		pk, id, err := pluginbundle.LoadPublicKeyFromBytes(opts.SystemPublisherKey)
		if err != nil {
			return nil, fmt.Errorf("plugin: system publisher key: %w", err)
		}
		systemPK, systemID = pk, id
	}
	opts.Load.recent = &recentPools{}
	opts.Load.systemKey, opts.Load.systemKeyID = systemPK, systemID
	return &Registry{
		paths:    opts.Paths,
		catalog:  cat,
		resolve:  opts.Resolver,
		options:  opts.Load,
		auditor:  opts.Auditor,
		systemPK: systemPK,
		systemID: systemID,
		plugins:  map[string]*loaded{},
	}, nil
}

// Load discovers and loads every plugin recorded in the catalog. Errors
// for individual plugins are logged and skipped; a single broken
// plugin must not prevent the agent from booting.
func (r *Registry) Load(ctx context.Context) {
	loaded := LoadAll(ctx, r.paths, r.catalog, r.resolve, r.options)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range loaded {
		r.plugins[l.id] = l
	}
}

// Close unloads every plugin, closing all their wasm instances (see
// instancePool.close for how busy ones drain). Plugins close in
// parallel and outside r.mu, so a draining stream holds up neither the
// others nor the registry. Used by the agent's reconnect / shutdown
// paths.
func (r *Registry) Close(ctx context.Context) {
	r.mu.Lock()
	plugins := r.plugins
	r.plugins = map[string]*loaded{}
	r.mu.Unlock()
	var wg sync.WaitGroup
	for _, l := range plugins {
		wg.Go(func() {
			l.close(ctx)
		})
	}
	wg.Wait()
}

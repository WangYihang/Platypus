package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// pluginRequirements memoises what each plugin build imports (#406).
// Process-wide: a build's imports never change, and every install path
// shares it.
var pluginRequirements = plugincompat.NewCache()

// requirementsSourceSystem namespaces system-bundle entries in
// pluginRequirements.
const requirementsSourceSystem = "system"

// advertisementFromProto converts the wire advertisement. nil (an agent
// built before #406 sends nothing) stays nil, which plugincompat treats
// as legacy.
func advertisementFromProto(p *v2pb.AgentSupport) *plugincompat.Advertisement {
	if p == nil {
		return nil
	}
	return &plugincompat.Advertisement{
		HostFunctions: append([]string{}, p.GetHostFunctions()...),
		Features:      append([]string{}, p.GetFeatures()...),
	}
}

// pluginGate is what the sync reconciler needs to decide, per plugin,
// whether the agent can run the staged build, and to remember the
// refusals it made.
type pluginGate struct {
	support plugincompat.Support
	// blocks persists refusals; nil keeps them in the log only.
	blocks *operations.PluginBlocks
	now    func() time.Time
	// warnf logs a refusal; log.Warn unless a test swaps it.
	warnf func(format string, args ...any)
	// reqs memoises plugin imports; pluginRequirements unless a test
	// swaps it.
	reqs *plugincompat.Cache

	// catalog, when set, is the enumerate-once system-plugin snapshot
	// the agent link primes so reconcile reparses no manifests per
	// connect (#436). Nil enumerates the bundle lazily.
	catalog *systemPluginCatalog

	// existing is the set of plugin ids that already have a block row
	// for this agent, loaded with ONE SELECT at construction. clear
	// consults it so a connect issues a DELETE only for blocks that
	// actually exist, instead of one speculative DELETE per installed
	// plugin (#436).
	existing map[string]bool
	// toClear accumulates plugin ids whose blocks should be dropped;
	// flush deletes them in a single statement at the end of a
	// reconcile.
	toClear []string
}

// newPluginGate builds the reconciler's gate for agentID. It loads the
// agent's existing install-block rows once so per-plugin clear() calls
// become in-memory set checks rather than per-plugin DELETEs.
func newPluginGate(ctx context.Context, db *storage.DB, agentID string) *pluginGate {
	blocks := operations.NewPluginBlocks(db)
	g := &pluginGate{support: blocks.Support(ctx, agentID), now: time.Now, warnf: log.Warn, reqs: pluginRequirements}
	if blocks == nil {
		return g
	}
	g.blocks = blocks
	if existing, err := blocks.ListByAgent(ctx, agentID); err != nil {
		log.Warn("plugin compat: load install blocks for %s: %v", agentID, err)
	} else if len(existing) > 0 {
		g.existing = make(map[string]bool, len(existing))
		for _, b := range existing {
			g.existing[b.PluginID] = true
		}
	}
	return g
}

// refuse records that version was not installed on the agent, logging
// only when the refusal is new for (agent, plugin, version) or its
// reason changed.
func (g *pluginGate) refuse(ctx context.Context, agentID, pluginID, version, installed, source string, v plugincompat.Verdict) {
	keeping := "not installed"
	if installed != "" {
		keeping = "keeping " + installed
	}
	if g.blocks == nil {
		g.warnf("plugin sync: not installing %s@%s on %s: %s (%s)", pluginID, version, agentID, v.Reason(), keeping)
		return
	}
	changed, err := g.blocks.Record(ctx, storage.PluginInstallBlock{
		AgentID: agentID, PluginID: pluginID, Version: version,
		Reason: v.Reason(), Missing: v.Missing, Source: source,
	}, g.now())
	if err != nil {
		log.Warn("plugin sync: record block %s@%s on %s: %v", pluginID, version, agentID, err)
	} else {
		// A block now exists; drop any pending clear and remember it
		// so flush doesn't try to delete it.
		if g.existing == nil {
			g.existing = map[string]bool{}
		}
		g.existing[pluginID] = true
		g.unqueueClear(pluginID)
	}
	if changed || err != nil {
		g.warnf("plugin sync: not installing %s@%s on %s: %s (%s)", pluginID, version, agentID, v.Reason(), keeping)
	}
}

// clear marks a recorded refusal for (agent, plugin) to be dropped,
// but only when such a block actually exists (per the one SELECT done
// at gate construction). The deletion itself is batched into flush, so
// a reconcile where nothing was blocked issues zero DELETEs (#436).
func (g *pluginGate) clear(ctx context.Context, agentID, pluginID string) {
	_ = ctx
	_ = agentID
	if g.blocks == nil || !g.existing[pluginID] {
		return
	}
	for _, id := range g.toClear {
		if id == pluginID {
			return
		}
	}
	g.toClear = append(g.toClear, pluginID)
}

func (g *pluginGate) unqueueClear(pluginID string) {
	for i, id := range g.toClear {
		if id == pluginID {
			g.toClear = append(g.toClear[:i], g.toClear[i+1:]...)
			return
		}
	}
}

// flush deletes every block queued by clear in a single statement.
// Called once at the end of a reconcile. No-op when nothing was
// queued.
func (g *pluginGate) flush(ctx context.Context, agentID string) {
	if g.blocks == nil || len(g.toClear) == 0 {
		return
	}
	if _, err := g.blocks.DeleteMany(ctx, agentID, g.toClear); err != nil {
		log.Warn("plugin sync: clear blocks on %s: %v", agentID, err)
	}
	g.toClear = nil
}

// incompatibleJSON is the body every operator-initiated install path
// returns (409) when the agent cannot run the plugin build.
type incompatibleJSON struct {
	Error    string   `json:"error"`
	Code     string   `json:"code"` // needs_agent_upgrade | unsupported_plugin
	PluginID string   `json:"plugin_id"`
	Version  string   `json:"version"`
	Missing  []string `json:"missing"`
}

// pluginCompatJSON is the GET .../plugin_compat body: what the agent
// advertised it can run, and the plugin versions the server is holding
// back from it.
type pluginCompatJSON struct {
	AgentSupport agentSupportJSON         `json:"agent_support"`
	Blocks       []pluginInstallBlockJSON `json:"blocks"`
}

type agentSupportJSON struct {
	// Legacy: the agent advertised nothing (built before #406); the
	// lists are the assumed legacy defaults.
	Legacy        bool     `json:"legacy"`
	HostFunctions []string `json:"host_functions"`
	Features      []string `json:"features"`
}

type pluginInstallBlockJSON struct {
	PluginID    string   `json:"plugin_id"`
	Version     string   `json:"version"`
	Reason      string   `json:"reason"`
	Missing     []string `json:"missing"`
	Source      string   `json:"source"`
	CreatedAtMs int64    `json:"created_at_ms"`
	UpdatedAtMs int64    `json:"updated_at_ms"`
}

// Compat handles GET /api/v1/projects/:pid/agents/:agent_id/plugin_compat.
// Served from the database, so it answers while the agent is offline.
//
// @Summary     Plugin compatibility of an agent
// @Description What the agent advertised it can run (host functions, feature flags) and
// @Description the plugin versions the server holds back from it, with the reason.
// @Tags        plugins
// @Produce     json
// @Param       pid      path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Success     200 {object} pluginCompatJSON
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugin_compat [get]
func (h *AgentPluginsHandler) Compat(c *gin.Context) {
	res, err := h.ops.PluginCompat.Do(c.Request.Context(), restCaller(c), &operations.PluginsRequest{
		HostTarget: restAgentTarget(c),
	})
	if err != nil {
		writePluginError(c, err)
		return
	}
	adv := res.Support
	out := pluginCompatJSON{Blocks: make([]pluginInstallBlockJSON, 0, len(res.Blocks))}
	if adv == nil {
		out.AgentSupport = agentSupportJSON{Legacy: true,
			HostFunctions: append([]string{}, plugincompat.LegacyHostFunctions...), Features: []string{}}
	} else {
		out.AgentSupport = agentSupportJSON{HostFunctions: nonNil(adv.HostFunctions), Features: nonNil(adv.Features)}
	}
	for _, b := range res.Blocks {
		out.Blocks = append(out.Blocks, pluginInstallBlockJSON{
			PluginID: b.PluginID, Version: b.Version, Reason: b.Reason, Missing: nonNil(b.Missing),
			Source: b.Source, CreatedAtMs: b.CreatedAt, UpdatedAtMs: b.UpdatedAt,
		})
	}
	c.JSON(http.StatusOK, out)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return append([]string{}, s...)
}

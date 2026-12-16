package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/log"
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

// supportForAgent resolves what the agent can run from its host row.
// No database, or no host row for the agent, means nothing is known
// about it: treat it as legacy, the conservative choice.
func supportForAgent(ctx context.Context, db *storage.DB, agentID string) plugincompat.Support {
	if db == nil {
		return plugincompat.Resolve(nil)
	}
	s, err := db.Hosts().AgentSupportByAgentID(ctx, agentID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.Warn("plugin compat: load agent support for %s: %v", agentID, err)
		}
		return plugincompat.Resolve(nil)
	}
	return s
}

// pluginGate is what the sync reconciler needs to decide, per plugin,
// whether the agent can run the staged build, and to remember the
// refusals it made.
type pluginGate struct {
	support plugincompat.Support
	// blocks persists refusals; nil keeps them in the log only.
	blocks *storage.PluginInstallBlockRepo
	now    func() time.Time
	// warnf logs a refusal; log.Warn unless a test swaps it.
	warnf func(format string, args ...any)
	// reqs memoises plugin imports; pluginRequirements unless a test
	// swaps it.
	reqs *plugincompat.Cache
}

// newPluginGate builds the reconciler's gate for agentID.
func newPluginGate(ctx context.Context, db *storage.DB, agentID string) *pluginGate {
	g := &pluginGate{support: supportForAgent(ctx, db, agentID), now: time.Now, warnf: log.Warn, reqs: pluginRequirements}
	if db != nil {
		g.blocks = db.PluginInstallBlocks()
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
	}
	if changed || err != nil {
		g.warnf("plugin sync: not installing %s@%s on %s: %s (%s)", pluginID, version, agentID, v.Reason(), keeping)
	}
}

// clear drops a recorded refusal for (agent, plugin) once it no longer
// applies.
func (g *pluginGate) clear(ctx context.Context, agentID, pluginID string) {
	if g.blocks == nil {
		return
	}
	if _, err := g.blocks.Clear(ctx, agentID, pluginID); err != nil {
		log.Warn("plugin sync: clear block %s on %s: %v", pluginID, agentID, err)
	}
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

// refuseIncompatibleInstall checks wasm against the agent's advertised
// support before an operator-initiated install (manual, marketplace,
// system). When the agent cannot run it, it writes a 409 and returns
// true; the agent keeps whatever version it has. A module whose imports
// cannot be parsed is let through: the agent's own load reports that
// failure with more detail than we can.
func refuseIncompatibleInstall(c *gin.Context, db *storage.DB, agentID, pluginID, version string, req plugincompat.Requirements, reqErr error) bool {
	if reqErr != nil {
		log.Warn("plugin install: cannot read imports of %s@%s: %v; leaving the check to the agent", pluginID, version, reqErr)
		return false
	}
	v := plugincompat.Check(req, supportForAgent(c.Request.Context(), db, agentID))
	if v.OK() {
		return false
	}
	code := "needs_agent_upgrade"
	if v.Unsupported {
		code = "unsupported_plugin"
	}
	log.Info("plugin install: refused %s@%s on %s: %s", pluginID, version, agentID, v.Reason())
	c.JSON(http.StatusConflict, incompatibleJSON{
		Error:    pluginID + "@" + version + ": " + v.Reason(),
		Code:     code,
		PluginID: pluginID,
		Version:  version,
		Missing:  v.Missing,
	})
	return true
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
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugin_compat [get]
func (h *AgentPluginsHandler) Compat(c *gin.Context) {
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database not configured"})
		return
	}
	ctx := c.Request.Context()
	agentID := c.Param("agent_id")
	host, err := h.db.Hosts().GetByAgentID(ctx, agentID)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && host.ProjectID != c.Param("pid")) {
		c.JSON(http.StatusNotFound, gin.H{"error": "agent not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "agent lookup"})
		return
	}
	blocks, err := h.db.PluginInstallBlocks().ListByAgent(ctx, agentID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list install blocks"})
		return
	}
	adv := host.AgentSupport
	out := pluginCompatJSON{Blocks: make([]pluginInstallBlockJSON, 0, len(blocks))}
	if adv == nil {
		out.AgentSupport = agentSupportJSON{Legacy: true,
			HostFunctions: append([]string{}, plugincompat.LegacyHostFunctions...), Features: []string{}}
	} else {
		out.AgentSupport = agentSupportJSON{HostFunctions: nonNil(adv.HostFunctions), Features: nonNil(adv.Features)}
	}
	for _, b := range blocks {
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

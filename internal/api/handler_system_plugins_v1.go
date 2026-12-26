package api

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"sort"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/pkg/version"
)

// SystemPluginsHandler lists the system plugins, from the operator's directory
// or from the binary (systemBundle). They are apart from the marketplace, as
// another key signs them and as they can be chosen when an agent is enrolled.
type SystemPluginsHandler struct {
	systemBundle fs.FS
}

func NewSystemPluginsHandler(bundle fs.FS) *SystemPluginsHandler {
	return &SystemPluginsHandler{systemBundle: bundle}
}

// systemPluginInfo is the wire shape — small enough to be obvious
// from the manifest at a glance, with the operator-visible fields
// the wizard / picker needs.
type systemPluginInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	License     string `json:"license,omitempty"`
	// Capabilities uses the typed CapabilityID (encodes as plain
	// strings in JSON since CapabilityID is string-derived) so
	// the reconciler — the only Go-side consumer — gets compile-
	// time safety against unknown families. The TS-side
	// SystemPlugin.capabilities continues to receive the same
	// `["fs.read", ...]` shape.
	Capabilities []pluginbundle.CapabilityID `json:"capabilities"`
	// Scopes says what each of them reaches: paths, commands, hosts.
	Scopes []pluginbundle.CapabilityScope `json:"scopes"`
	// Optional: a host has it only if somebody chose it.
	Optional bool `json:"optional"`
	// Streams reflects which v2pb.StreamType values this plugin
	// claims. Useful for the picker to surface "this plugin owns
	// file_read" without needing the wizard to know the manifest
	// shape.
	Streams []string `json:"streams,omitempty"`
	// OSTargets / ArchTargets mirror manifest.runtime.os_targets /
	// arch_targets. Empty slice = all platforms. Surfaced to the
	// wizard so the picker can grey-out plugins that don't apply
	// to the host being enrolled, and consumed by the reconciler
	// to skip incompatible plugins for an already-enrolled agent.
	OSTargets   []string `json:"os_targets,omitempty"`
	ArchTargets []string `json:"arch_targets,omitempty"`
	// bytes is what an install sends; only in the catalog.
	bytes int64
	// build are its files, only in the catalog of the agent links.
	build *systemBuild
}

type systemPluginsResponse struct {
	Plugins []systemPluginInfo `json:"plugins"`
}

// List returns the directory of system plugins discoverable on this
// server. Empty list (with HTTP 200) when the publisher hasn't
// staged anything yet — the FE renders an empty-state hint pointing
// the operator at the docker-compose dev flow / production seeding
// docs. We intentionally don't 503 on "no system plugins available"
// since the request itself is well-formed.
//
// @Summary     List the plugins that come with the server
// @ID          list_system_plugins
// @Tags        plugins
// @Produce     json
// @Success     200 {object} systemPluginsResponse
// @Security    BearerAuth
// @Router      /api/v1/system-plugins [get]
func (h *SystemPluginsHandler) List(c *gin.Context) {
	entries, err := enumerateSystemPlugins(h.systemBundle)
	if err != nil {
		writeCode(c, apierror.CodeInternal, "list system plugins: %s", err)
		return
	}
	c.JSON(http.StatusOK, systemPluginsResponse{Plugins: entries})
}

// enumerateSystemPlugins parses every <plugin_id>/<version>/plugin.yaml,
// sorted by id and version. A manifest that does not parse is left out, so
// that it does not hide the others. Without fsys the list is empty.
func enumerateSystemPlugins(fsys fs.FS) ([]systemPluginInfo, error) {
	if fsys == nil {
		return []systemPluginInfo{}, nil
	}
	pluginDirs, err := fs.ReadDir(fsys, ".")
	if err != nil {
		// A truly absent root (e.g. an os.DirFS pointed at a missing
		// path) returns fs.ErrNotExist via the Open call inside
		// ReadDir. The picker treats that the same as "no bundles".
		if errors.Is(err, fs.ErrNotExist) {
			return []systemPluginInfo{}, nil
		}
		return nil, err
	}
	out := []systemPluginInfo{}
	for _, pd := range pluginDirs {
		if !pd.IsDir() {
			continue
		}
		versions, err := fs.ReadDir(fsys, pd.Name())
		if err != nil {
			continue
		}
		for _, v := range versions {
			if !v.IsDir() {
				continue
			}
			data, err := fs.ReadFile(fsys, path.Join(pd.Name(), v.Name(), "plugin.yaml"))
			if err != nil {
				continue
			}
			m, err := pluginbundle.ParseManifest(data)
			if err != nil {
				continue
			}
			// DeclaredCapabilities is already typed; the systemPluginInfo
			// struct now consumes the typed slice directly so the
			// reconciler downstream gets compile-time safety.
			caps := m.DeclaredCapabilities()
			streams := make([]string, 0, len(m.Streams))
			for _, s := range m.Streams {
				if s.StreamType != "" {
					streams = append(streams, s.StreamType)
				}
			}
			out = append(out, systemPluginInfo{
				ID:           m.ID,
				Name:         m.Name,
				Version:      m.Version,
				Description:  m.Description,
				Author:       m.Author.Name,
				License:      m.License,
				Capabilities: caps,
				Scopes:       m.CapabilityScopes(),
				Optional:     operations.ChosenPlugin(m.ID),
				Streams:      streams,
				OSTargets:    append([]string(nil), m.Runtime.OSTargets...),
				ArchTargets:  append([]string(nil), m.Runtime.ArchTargets...),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Version < out[j].Version
	})
	return out, nil
}

// includedVersion looks up the version of a plugin in the bundle
// (operations.Deps.Included).
func includedVersion(bundle fs.FS) func(string) string {
	if bundle == nil {
		return nil
	}
	return func(pluginID string) string {
		dirs, err := fs.ReadDir(bundle, pluginID)
		if err != nil {
			return "" // not one of them
		}
		newest := ""
		for _, d := range dirs {
			if newest == "" || version.Compare(d.Name(), newest) > 0 {
				newest = d.Name()
			}
		}
		return newest
	}
}

// RegisterV1SystemPluginsRoutes mounts the system-plugins surface.
// Authenticated reads only — the picker surfaces in the enroll
// wizard which already requires admin auth, but we don't restrict
// to a project role since the catalog is server-wide.
func RegisterV1SystemPluginsRoutes(engine *gin.Engine, h *SystemPluginsHandler, rbac *RBAC) {
	engine.GET("/api/v1/system-plugins",
		rbac.RequireAuth(),
		h.List,
	)
}

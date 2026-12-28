package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// installMarketplaceRequest is an install by id and version. The server
// fetches the files, so that the browser needs no CORS, checks the sha256 and
// sends them like an inline install. The agent enforces granted_capabilities.
type installMarketplaceRequest struct {
	PluginID            string                      `json:"plugin_id" binding:"required" example:"com.example.disk-monitor"`
	Version             string                      `json:"version" binding:"required" example:"1.2.0"`
	GrantedCapabilities []pluginbundle.CapabilityID `json:"granted_capabilities,omitempty"`
	scopeApprovalJSON
	reviewedBuildJSON
	// Async answers 202 with a stored bulk task instead of the outcome, once
	// the host and the approval allow it.
	Async bool `json:"async,omitempty"`
}

// reviewedBuildJSON binds a request to the files that were reviewed.
type reviewedBuildJSON struct {
	// BuildSHA256 is the build_sha256 of the version as it was shown. If the
	// marketplace now gives other files, the answer is 409 build_changed.
	BuildSHA256 string `json:"build_sha256,omitempty"`
}

// check refuses other files than the reviewed ones.
func (r reviewedBuildJSON) check(b *operations.PluginBuild) error {
	if r.BuildSHA256 == "" || r.BuildSHA256 == b.SHA256() {
		return nil
	}
	return operations.Errorf(apierror.CodeBuildChanged, "%s@%s changed since it was reviewed; review it again", b.PluginID, b.Version)
}

// InstallFromMarketplace handles
// POST /api/v1/projects/:pid/agents/:agent_id/plugins/install_marketplace.
// Path that exists alongside the inline-source POST .../plugins,
// reusing the same agent-side install stream.
//
// @Summary     Install a plugin from the marketplace catalog
// @ID          install_marketplace_plugin
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid      path string                    true "Project ID"
// @Param       agent_id path string                    true "Agent ID"
// @Param       body     body installMarketplaceRequest true "Plugin and version"
// @Success     200 {object} installResponse
// @Success     202 {object} operations.BulkTaskView "async: the stored task, or the one that does the same on the host already"
// @Failure     400 {object} errorJSON
// @Failure     404 {object} errorJSON
// @Failure     409 {object} incompatibleJSON "the agent cannot run this build (code needs_agent_upgrade or unsupported_plugin), the publisher key is refused (publisherRefusedJSON: code publisher_not_trusted or publisher_key_conflict), or the agent has the plugin and the build widens its scope (scopeChangeJSON: code scope_change_needs_approval)"
// @Failure     502 {object} errorJSON
// @Failure     503 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/install_marketplace [post]
func (h *AgentPluginsHandler) InstallFromMarketplace(c *gin.Context) {
	h.install(c, "marketplace", func(ctx context.Context) (*operations.PluginBuild, installOptions, error) {
		if h.catalog == nil || h.fetcher == nil {
			return nil, installOptions{}, operations.Errorf(apierror.CodeNotConfigured, "marketplace catalog not configured on this server")
		}
		var body installMarketplaceRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			return nil, installOptions{}, operations.Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
		}
		b, err := h.marketplaceBuildFrom(ctx, &body)
		return b, installOptions{body.approval(), body.Async}, err
	})
}

// marketplaceBuildFrom fetches and checks the build body names.
func (h *AgentPluginsHandler) marketplaceBuildFrom(ctx context.Context, body *installMarketplaceRequest) (*operations.PluginBuild, error) {
	if h.catalog == nil || h.fetcher == nil {
		return nil, operations.Errorf(apierror.CodeNotConfigured, "marketplace catalog not configured on this server")
	}
	row, err := h.catalogRow(ctx, body.PluginID, body.Version)
	if err != nil {
		return nil, err
	}
	// Fetch the three artefacts concurrently, within the install
	// budget (the agent install path caps the stream lifetime too).
	fetchCtx, fetchCancel := context.WithTimeout(ctx, operations.PluginInstallTimeout)
	defer fetchCancel()
	manifestBytes, wasmBytes, sigBytes, err := h.loadArtefacts(fetchCtx, row)
	if err != nil {
		return nil, operations.Errorf(apierror.CodeUpstream, "%s", err.Error())
	}
	if len(row.PublisherPubkey) == 0 {
		// Without a signing key the agent cannot verify the wasm and
		// would refuse the install anyway: the upstream index needs a
		// publisher_pubkey_b64 alongside this version.
		return nil, operations.Errorf(apierror.CodeUpstream,
			"catalog has no publisher key for %s@%s — re-sync against an index that publishes publisher_pubkey_b64",
			body.PluginID, body.Version)
	}
	req, reqErr := pluginRequirements.ForBytes(body.PluginID, body.Version, wasmBytes, manifestBytes)
	b := &operations.PluginBuild{
		PluginID: body.PluginID, Version: body.Version, PublisherPubkey: row.PublisherPubkey,
		Manifest: manifestBytes, Wasm: wasmBytes, Signature: sigBytes,
		GrantedCapabilities: pluginbundle.CapabilityIDsToStrings(body.GrantedCapabilities),
		ListedPubkey:        row.PublisherPubkey,
		Requirements:        req, RequirementsErr: reqErr,
	}
	if err := body.check(b); err != nil {
		return nil, err
	}
	return b, nil
}

// marketplaceBuildInfo is what a version of a plugin asks for.
type marketplaceBuildInfo struct {
	*pluginbundle.BundleInfo
	// BuildSHA256 names the files read; an install that sends it back
	// installs no others.
	BuildSHA256 string `json:"build_sha256"`
}

// InspectMarketplace handles GET /api/v1/marketplace/plugins/:id/versions/:version.
//
// @Summary     Read what a version of a plugin asks for
// @Description Fetches the version from the marketplace, or from the server for a plugin that
// @Description comes with it, checks its signature and returns its manifest: the
// @Description capabilities with every command, path and host. Send build_sha256 back with
// @Description the install, so that only the files read here are installed.
// @ID          inspect_marketplace_plugin
// @Tags        plugins
// @Produce     json
// @Param       id      path string true "Plugin ID" example(com.example.disk-monitor)
// @Param       version path string true "Version" example(1.2.0)
// @Success     200 {object} marketplaceBuildInfo
// @Failure     400 {object} errorJSON "the signature or the manifest is not valid"
// @Failure     404 {object} errorJSON "no such version"
// @Failure     502 {object} errorJSON
// @Failure     503 {object} errorJSON "no marketplace"
// @Security    BearerAuth
// @Router      /api/v1/marketplace/plugins/{id}/versions/{version} [get]
func (h *AgentPluginsHandler) InspectMarketplace(c *gin.Context) {
	b, err := h.upgradeResolver(c.Param("id"), c.Param("version"), "")(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	info, err := operations.InspectBuild(b)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, marketplaceBuildInfo{BundleInfo: info, BuildSHA256: b.SHA256()})
}

// catalogRow looks one version up in the catalog with a tight timeout:
// the read is local, anything slower than ~1s is an indexing pathology
// to surface rather than wait on.
func (h *AgentPluginsHandler) catalogRow(ctx context.Context, pluginID, version string) (MarketplaceRow, error) {
	lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	row, ok, err := h.catalog.Get(lookupCtx, pluginID, version)
	if err != nil {
		log.L.Error("plugin catalog: lookup", "plugin", pluginID, "error", err.Error())
		return row, operations.Errorf(apierror.CodeUpstream, "catalog lookup failed")
	}
	if !ok {
		return row, operations.Errorf(apierror.CodeNotFound, "no marketplace entry for %s@%s", pluginID, version)
	}
	if row.WasmURL == "" || row.SignatureURL == "" || row.ManifestURL == "" {
		return row, operations.Errorf(apierror.CodeUpstream, "catalog row for %s@%s is missing artefact URLs", pluginID, version)
	}
	return row, nil
}

// fetchArtefacts grabs the three URLs in parallel. Returns
// (manifest, wasm, sig, err) — the first error wins; the other
// goroutines are abandoned (their results discarded by the
// timeout / WaitGroup return).
func fetchArtefacts(ctx context.Context, f ArtefactFetcher, row MarketplaceRow) ([]byte, []byte, []byte, error) {
	type result struct {
		idx  int
		body []byte
		err  error
	}
	urls := [3]string{row.ManifestURL, row.WasmURL, row.SignatureURL}
	labels := [3]string{"manifest", "wasm", "signature"}
	results := make(chan result, 3)
	var wg sync.WaitGroup
	for i, url := range urls {
		wg.Add(1)
		go func(i int, url string) {
			defer wg.Done()
			b, err := f.Fetch(ctx, url)
			if err != nil {
				err = fmt.Errorf("fetch %s (%s): %w", labels[i], url, err)
			}
			results <- result{idx: i, body: b, err: err}
		}(i, url)
	}
	wg.Wait()
	close(results)

	var out [3][]byte
	for r := range results {
		if r.err != nil {
			return nil, nil, nil, r.err
		}
		out[r.idx] = r.body
	}
	return out[0], out[1], out[2], nil
}

// (Publisher key now flows from the catalog row — see the row
// lookup above which carries .PublisherPubkey populated by the
// catalog refresh from the index's publisher_pubkey_b64 field.)

// CatalogFunc adapts any catalog-shape Get function into the
// MarketplaceCatalog interface this package needs. Lets main.go
// wire `*coreplugin.Catalog.Get` without having to import
// internal/core/plugin from this file (which would force the
// dependency direction back the other way).
type CatalogFunc func(ctx context.Context, pluginID, version string) (MarketplaceRow, bool, error)

// Get implements MarketplaceCatalog.
func (f CatalogFunc) Get(ctx context.Context, pluginID, version string) (MarketplaceRow, bool, error) {
	return f(ctx, pluginID, version)
}

// httpArtefactFetcher is the production net/http-backed implementation
// of ArtefactFetcher. Bounded body read to keep an attacker-controlled
// URL from streaming gigabytes into RAM; the agent's wasm size limit
// is the actual ceiling but a server-side first-line of defence is
// cheap.
type httpArtefactFetcher struct {
	client   *http.Client
	maxBytes int64
	// dir is where file:// artefacts may be, "" for none.
	dir string
}

// NewHTTPArtefactFetcher fetches what the index at indexURL lists with
// client. file:// artefacts are read only for an index that is a file
// itself, and only from its directory. No artefact may be larger than
// the wasm an agent takes.
func NewHTTPArtefactFetcher(client *http.Client, indexURL string) ArtefactFetcher {
	f := &httpArtefactFetcher{client: client, maxBytes: pluginbundle.MaxWasmBytes}
	if path, ok := strings.CutPrefix(indexURL, "file://"); ok {
		f.dir = filepath.Dir(path)
	}
	return f
}

func (f *httpArtefactFetcher) Fetch(ctx context.Context, url string) ([]byte, error) {
	// file:// URLs come from the compose publisher container
	// (PLATYPUS_PLUGIN_INDEX=file://... bundle under <data-dir>/plugin-
	// marketplace/).
	if path, ok := strings.CutPrefix(url, "file://"); ok {
		if f.dir == "" {
			return nil, errors.New("the plugin index names a file:// URL; only an index that is a file itself may")
		}
		rel, err := filepath.Rel(f.dir, path)
		if err != nil {
			return nil, err
		}
		fh, err := os.OpenInRoot(f.dir, rel) // refuses to leave dir
		if err != nil {
			return nil, err
		}
		defer func() { _ = fh.Close() }()
		return f.read(fh)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return f.read(resp.Body)
}

// read reads an artefact of at most maxBytes.
func (f *httpArtefactFetcher) read(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, f.maxBytes+1))
	if err == nil && int64(len(b)) > f.maxBytes {
		return nil, fmt.Errorf("larger than %d bytes, the most an agent takes", f.maxBytes)
	}
	return b, err
}

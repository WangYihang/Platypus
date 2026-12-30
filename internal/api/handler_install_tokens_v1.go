package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// InstallTokensHandler creates, lists and revokes install links. A link works
// once unless max_uses says more, and each use creates a new PAT. The
// distributor serves the links (internal/core).
type InstallTokensHandler struct {
	db     *storage.DB
	enroll *enrollment.Service
	ops    *operations.Service

	ownHost func(string) bool // operations.Deps.OwnHost

	settings *settings.Registry

	// dist has the platforms that agents can be installed on, nil for none.
	dist *core.Distributor

	// cert checks the certificate at the address in the commands, nil for not.
	cert *certificateCheck
}

func NewInstallTokensHandler(db *storage.DB, enroll *enrollment.Service, dist *core.Distributor) *InstallTokensHandler {
	h := &InstallTokensHandler{
		db:     db,
		enroll: enroll,
		dist:   dist,
	}
	h.ops = h.newOps()
	return h
}

// newOps builds the operations with the handler's current settings.
func (h *InstallTokensHandler) newOps() *operations.Service {
	return operations.New(operations.Deps{DB: h.db, Enrollment: h.enroll, OwnHost: h.ownHost, Settings: h.settings})
}

// WithSettings gives install commands a way through other hosts, where the
// server has that switched on.
func (h *InstallTokensHandler) WithSettings(reg *settings.Registry) *InstallTokensHandler {
	h.settings = reg
	h.ops = h.newOps()
	return h
}

// WithCertificateCheck lets the certificate at the address in the commands
// decide whether they skip the check of it. known tells the server's own
// addresses, HOST:PORT; it connects to no other.
func (h *InstallTokensHandler) WithCertificateCheck(known func(context.Context, string) bool) *InstallTokensHandler {
	h.cert = &certificateCheck{known: known, ownCA: core.InstallTLSCA}
	return h
}

// WithOwnHosts makes Issue refuse a server_endpoint that is no address of the
// server and none of its own names, so the mistake shows up when the install
// command is made rather than on the host being installed.
func (h *InstallTokensHandler) WithOwnHosts(own func(string) bool) *InstallTokensHandler {
	h.ownHost = own
	h.ops = h.newOps()
	return h
}

// --- Request / Response shapes -------------------------------------------

type issueInstallRequest struct {
	ServerEndpoint      string `json:"server_endpoint" binding:"required" example:"platypus.example.com:443"`
	TargetOS            string `json:"target_os,omitempty" example:"linux"`
	TargetArch          string `json:"target_arch,omitempty" example:"amd64"`
	TTLSeconds          int    `json:"ttl_seconds,omitempty"`
	MaxUses             int    `json:"max_uses,omitempty"`
	PATTTLSeconds       int    `json:"pat_ttl_seconds,omitempty"`
	PATMaxUses          int    `json:"pat_max_uses,omitempty"`
	PATBindingMachineID string `json:"pat_binding_machine_id,omitempty"`
	PATDescription      string `json:"pat_description,omitempty"`
	// PluginSpecs is the operator-chosen baseline. Each entry
	// carries plugin_id + version + granted_capabilities +
	// config_overrides + schema_version; the install bundle
	// passes this through unchanged so the agent's reconciler can
	// install each plugin with the operator's full deployment
	// intent on first boot. Empty = the agent boots with the default
	// bundled system plugins (platform-filtered).
	PluginSpecs []storage.PluginSpec `json:"plugin_specs,omitempty"`
	// AutoApprove pre-authorizes the host that redeems this install
	// link — the host enrolls straight to `approved` without a
	// human-in-the-loop step. Used for automation flows. Default
	// false so the safer behaviour (admin reviews) wins by default.
	AutoApprove bool `json:"auto_approve,omitempty"`
}

// issueInstallResponse is the only place the plaintext download token
// appears in the API. The `install_command` field is a convenience:
// a ready-to-paste one-liner admins can drop into chat / terminal.
type issueInstallResponse struct {
	DownloadID     string    `json:"download_id"`
	DownloadToken  string    `json:"download_token"` // dl_<id>.<secret>
	ExpiresAt      time.Time `json:"expires_at"`
	MaxUses        int       `json:"max_uses"`
	Uses           int       `json:"uses"`
	ServerEndpoint string    `json:"server_endpoint"`
	TargetOS       string    `json:"target_os,omitempty"`
	TargetArch     string    `json:"target_arch,omitempty"`
	// Certificate is how the server saw the certificate at the address in the
	// commands. "carried_ca": it is the server's own, so the commands carry the
	// server's CA. "unknown": it does not reach that address itself, or it is
	// none of its own.
	Certificate string `json:"certificate" enums:"trusted,untrusted,wrong_name,expired,unknown,carried_ca"`
	// CarriesServerCA is whether the strict commands carry the server's own CA.
	// It is true for "carried_ca", and also for "unknown" when the server could
	// not reach the address to check but has a CA of its own: the command then
	// carries it so a new host still trusts the server, which the page says so a
	// host behind a public-certificate proxy knows the download may fail there.
	CarriesServerCA bool `json:"carries_server_ca"`
	// SkipTLSVerify is whether to use the commands that do not check the
	// certificate: only where the check would fail.
	SkipTLSVerify bool `json:"skip_tls_verify"`
	// InstallCommand is the command of the system's default downloader, with
	// or without the check as SkipTLSVerify says.
	InstallCommand string `json:"install_command"`
	// InstallCommands is keyed by downloader name (curl / wget /
	// python3 / php / ruby on unix; powershell / pwsh on windows) and
	// does not check the certificate.
	InstallCommands map[string]string `json:"install_commands"`
	// InstallCommandsStrict is the same map with the check of the
	// certificate.
	InstallCommandsStrict map[string]string `json:"install_commands_strict"`
	// BundleCommands and BundleCommandsStrict mirror install_commands
	// but emit the bundle shape: `platypus-agent "$(<fetch>)"` (unix)
	// or the PowerShell equivalent. Used when the operator picks the
	// "offline bundle" tab. Same single-use install token —
	// consuming the script form burns it just like consuming the
	// bundle form does.
	BundleCommands       map[string]string `json:"bundle_commands"`
	BundleCommandsStrict map[string]string `json:"bundle_commands_strict"`
	// BundleURL is the alternative single-string bootstrap form.
	// `curl -fsSL <bundle_url>` returns a `pinst_<base64>` token the
	// operator pastes straight into `platypus-agent`. Use when the
	// target machine can't pipe to a shell or when the operator
	// wants to inspect the bundle before running it. Same install
	// token underneath — choosing the script path or the bundle
	// path consumes it identically.
	BundleURL string `json:"bundle_url"`
	// ThroughHosts are for a host that does not reach the server itself:
	// one command for each address of a host that carries others. Empty
	// where that is off, and for Windows.
	ThroughHosts []installThroughHost `json:"through_hosts,omitempty"`
	// ThroughExpiresAt is when the link expires, an hour after it was made at
	// the latest.
	ThroughExpiresAt *time.Time `json:"through_expires_at,omitempty"`
}

// installThroughHost is an install command that goes through a managed host.
type installThroughHost struct {
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
	Address  string `json:"address"` // host:port, to be reached from the new host
	Command  string `json:"command"`
}

// installListItem is the redacted view. It covers both unused + consumed
// tokens so the admin UI can show history.
type installListItem struct {
	DownloadID          string               `json:"download_id"`
	ProjectID           string               `json:"project_id"`
	IssuedByUser        string               `json:"issued_by_user"`
	IssuedAt            time.Time            `json:"issued_at"`
	ExpiresAt           time.Time            `json:"expires_at"`
	ServerEndpoint      string               `json:"server_endpoint"`
	TargetOS            string               `json:"target_os,omitempty"`
	TargetArch          string               `json:"target_arch,omitempty"`
	MaxUses             int                  `json:"max_uses"`
	Uses                int                  `json:"uses"`
	PATTTLSeconds       int                  `json:"pat_ttl_seconds"`
	PATMaxUses          int                  `json:"pat_max_uses"`
	PATBindingMachineID string               `json:"pat_binding_machine_id,omitempty"`
	PATDescription      string               `json:"pat_description,omitempty"`
	PluginSpecs         []storage.PluginSpec `json:"plugin_specs,omitempty"`
	ConsumedAt          *time.Time           `json:"consumed_at,omitempty"`
	ConsumedIP          string               `json:"consumed_ip,omitempty"`
	ConsumedPATID       string               `json:"consumed_pat_id,omitempty"`
	AutoApprove         bool                 `json:"auto_approve"`
	Revoked             bool                 `json:"revoked"`
	RevokedAt           *time.Time           `json:"revoked_at,omitempty"`
	Status              string               `json:"status" enums:"active,pending,consumed,expired,revoked"`
}

func toInstallListItem(t *storage.InstallDownloadToken, now time.Time) installListItem {
	return installListItem{
		DownloadID:          t.DownloadID,
		ProjectID:           t.ProjectID,
		IssuedByUser:        t.IssuedByUser,
		IssuedAt:            t.IssuedAt,
		ExpiresAt:           t.ExpiresAt,
		ServerEndpoint:      t.ServerEndpoint,
		TargetOS:            t.TargetOS,
		TargetArch:          t.TargetArch,
		MaxUses:             t.MaxUses,
		Uses:                t.Uses,
		PATTTLSeconds:       t.PATTTLSeconds,
		PATMaxUses:          t.PATMaxUses,
		PATBindingMachineID: t.PATBindingMachineID,
		PATDescription:      t.PATDescription,
		PluginSpecs:         t.PluginSpecs,
		ConsumedAt:          t.ConsumedAt,
		ConsumedIP:          t.ConsumedIP,
		ConsumedPATID:       t.ConsumedPATID,
		AutoApprove:         t.AutoApprove,
		Revoked:             t.Revoked,
		RevokedAt:           t.RevokedAt,
		Status:              string(t.Status(now)),
	}
}

// --- Handlers ------------------------------------------------------------

// Issue handles POST /projects/:pid/install-artifacts. Returns the
// plaintext download token + a pasteable curl command. Both exist only
// in this response; a follow-up GET returns the redacted list item.
//
// @Summary     Create an install link
// @Description Answers commands to paste on a host: they download the agent, install it
// @Description and enroll it. The link is shown only this once. Needs hosts:enroll,
// @Description and admin:settings for a server_endpoint that is new to the server, which then remembers it.
// @ID          issue_install_artifact
// @Tags        enrollment
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       body body issueInstallRequest true "Where the agents connect, and limits"
// @Success     201 {object} issueInstallResponse
// @Failure     400 {object} errorJSON "invalid body, or a server_endpoint this server does not know"
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/install-artifacts [post]
func (h *InstallTokensHandler) Issue(c *gin.Context) {
	caller := restCaller(c)
	var req issueInstallRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		check := h.ops.IssueInstallArtifact.Check(c.Request.Context(), caller, &operations.IssueInstallArtifactRequest{Project: c.Param("pid")})
		writeUnparsed(c, check, "%s", err)
		return
	}
	res, err := h.ops.IssueInstallArtifact.Do(c.Request.Context(), caller, &operations.IssueInstallArtifactRequest{
		Project:             c.Param("pid"),
		ServerEndpoint:      req.ServerEndpoint,
		TargetOS:            req.TargetOS,
		TargetArch:          req.TargetArch,
		TTLSeconds:          req.TTLSeconds,
		MaxUses:             req.MaxUses,
		PATTTLSeconds:       req.PATTTLSeconds,
		PATMaxUses:          req.PATMaxUses,
		PATBindingMachineID: req.PATBindingMachineID,
		PATDescription:      req.PATDescription,
		PluginSpecs:         req.PluginSpecs,
		AutoApprove:         req.AutoApprove,
	})
	if err != nil {
		writeError(c, err)
		return
	}

	// The commands carry the server's own CA only when the certificate at the
	// address is the server's own; behind a public certificate, a proxy, or a
	// plaintext listener they carry nothing and lean on the system's roots.
	certificate := h.cert.of(c.Request.Context(), res.ServerEndpoint)
	caPEM := h.cert.carriedCA(c.Request.Context(), res.ServerEndpoint)
	scriptInsecure, scriptStrict, command, strictCommand := renderInstallCommands(res.ServerEndpoint, res.PlaintextDownloadToken, res.TargetOS, caPEM)
	bundleInsecure, bundleStrict, _, _ := renderBundleCommands(c.Request.Context(), res.ServerEndpoint, res.PlaintextDownloadToken, res.TargetOS, caPEM)
	// The through-command's gateway reaches the server over its own link and
	// ignores the command's address, so the certificate that arrives is the
	// server's own (behind its CA) even when the address is a public proxy.
	// Carry the server's own CA whenever there is one — the command tries it
	// first, then the system roots — whatever the address check made of the
	// direct command.
	through, throughUntil := installThrough(res, core.InstallTLSCA())
	out := issueInstallResponse{
		ThroughHosts:          through,
		ThroughExpiresAt:      throughUntil,
		DownloadID:            res.DownloadID,
		DownloadToken:         res.PlaintextDownloadToken,
		ExpiresAt:             res.ExpiresAt,
		MaxUses:               res.MaxUses,
		Uses:                  0,
		ServerEndpoint:        res.ServerEndpoint,
		TargetOS:              res.TargetOS,
		TargetArch:            res.TargetArch,
		InstallCommands:       scriptInsecure,
		InstallCommandsStrict: scriptStrict,
		BundleCommands:        bundleInsecure,
		BundleCommandsStrict:  bundleStrict,
		BundleURL:             installURL(res.ServerEndpoint, res.PlaintextDownloadToken) + "?format=bundle",
	}
	out.Certificate = certificate
	out.CarriesServerCA = caPEM != ""
	out.SkipTLSVerify = skipTLSVerify(out.Certificate)
	if out.InstallCommand = strictCommand; out.SkipTLSVerify {
		out.InstallCommand = command
	}
	c.JSON(http.StatusCreated, out)
}

// installURL is the link on the server at endpoint: the address where the agent
// will find the server is also where it is downloaded.
func installURL(endpoint, token string) string {
	return "https://" + endpoint + "/api/v1/install/" + token
}

// renderInstallCommands returns the one-liner for every downloader
// (install_downloaders.go), as a system's own curl may not get along with the
// server's certificate. One token serves all of them.
//
// The token has only base32 characters, "." and "_", so it needs no escaping in
// a URL.
func renderInstallCommands(
	endpoint, token, targetOS, caPEM string,
) (insecure, strict map[string]string, insecureDefault, strictDefault string) {
	url := installURL(endpoint, token)
	if downloaderOSFamily(targetOS) == osFamilyWindows {
		// Server-side os hint helps the distributor pick PS1 vs the
		// POSIX script when it serves the URL. Unix targets get the
		// default response, which is the auto-detecting POSIX script.
		url += "?os=windows"
	}
	insecureURL := url
	if strings.Contains(insecureURL, "?") {
		insecureURL += "&download_tls=insecure"
	} else {
		insecureURL += "?download_tls=insecure"
	}
	// The strict commands carry caPEM, the server's own CA, when the
	// certificate at the address is the server's own (the caller decides); a
	// public certificate leaves it empty and the system roots check it.
	return renderCommandsForURLs(insecureURL, url, targetOS, false, "", caPEM)
}

// renderBundleCommands is the same for bundles: `?format=bundle` returns only
// the pinst_ token, and the command gives that to platypus-agent instead of
// piping a script to a shell. A bundle is the same for every system; it carries
// the same CA as the script commands do.
func renderBundleCommands(
	ctx context.Context, endpoint, token, targetOS, caPEM string,
) (insecure, strict map[string]string, insecureDefault, strictDefault string) {
	bundleURL := installURL(endpoint, token) + "?format=bundle"
	// Best effort: without the key the bundle's own copy applies.
	serverKey, _ := core.InstallServerKey(ctx)
	return renderBundleCommandsFor(bundleURL, targetOS, serverKey, caPEM)
}

// List handles GET /projects/:pid/install-artifacts.
// ?include_inactive=true to also show revoked rows. Paged,
// newest first: ?limit= (default 50, at most 200) and ?cursor=
// (next_cursor of the previous page).
//
// @Summary     List install links
// @Description Newest first, without the links themselves. Needs hosts:enroll.
// @ID          list_install_artifacts
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       include_inactive query bool false "Also revoked ones"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} object{install_artifacts=[]installListItem,next_cursor=string}
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/install-artifacts [get]
func (h *InstallTokensHandler) List(c *gin.Context) {
	res, err := h.ops.ListInstallArtifacts.Do(c.Request.Context(), restCaller(c), &operations.ListIssuedRequest{
		Project: c.Param("pid"), IncludeInactive: c.Query("include_inactive") == "true", ListPage: listPage(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	now := time.Now().UTC()
	out := make([]installListItem, 0, len(res.Artifacts))
	for _, t := range res.Artifacts {
		out = append(out, toInstallListItem(t, now))
	}
	c.JSON(http.StatusOK, paged(gin.H{"install_artifacts": out}, res.NextCursor))
}

// Get handles GET /projects/:pid/install-artifacts/:did, with the
// link's download history. Another project's link is "not found".
//
// @Summary     Get an install link and its downloads
// @Description Needs hosts:enroll.
// @ID          get_install_artifact
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       did path string true "Download ID of the link"
// @Success     200 {object} object{install_artifact=installListItem,events=[]installDownloadEvent}
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project or link"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/install-artifacts/{did} [get]
func (h *InstallTokensHandler) Get(c *gin.Context) {
	res, err := h.ops.GetInstallArtifact.Do(c.Request.Context(), restCaller(c), &operations.InstallArtifactRequest{
		Project: c.Param("pid"), DownloadID: c.Param("did"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	events := make([]installDownloadEvent, 0, len(res.Events))
	for _, e := range res.Events {
		events = append(events, installDownloadEvent(*e))
	}
	c.JSON(http.StatusOK, gin.H{
		"install_artifact": toInstallListItem(res.Artifact, time.Now().UTC()),
		"events":           events,
	})
}

// Revoke handles DELETE /projects/:pid/install-artifacts/:did. Idempotent.
//
// @Summary     Revoke an install link
// @Description Revoking it again changes nothing. Needs hosts:enroll.
// @ID          revoke_install_artifact
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       did path string true "Download ID of the link"
// @Param       reason query string false "Why, for the activity log"
// @Success     204
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project or link"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/install-artifacts/{did} [delete]
func (h *InstallTokensHandler) Revoke(c *gin.Context) {
	_, err := h.ops.RevokeInstallArtifact.Do(c.Request.Context(), restCaller(c), &operations.InstallArtifactRequest{
		Project: c.Param("pid"), DownloadID: c.Param("did"), Reason: c.Query("reason"),
	})
	writeDone(c, err)
}

// RegisterV1InstallTokenRoutes mounts the admin surface. All routes are
// behind authentication; the operations require hosts:enroll in the
// project.
func RegisterV1InstallTokenRoutes(engine *gin.Engine, h *InstallTokensHandler, rbac *RBAC) {
	grp := engine.Group("/api/v1/projects/:pid/install-artifacts")
	grp.Use(rbac.RequireAuth())
	{
		grp.POST("", h.Issue)
		grp.GET("", h.List)
		grp.GET("/:did", h.Get)
		grp.DELETE("/:did", h.Revoke)
	}

	// /api/v1/install/platforms drives the OS/arch picker on the issue
	// dialog. It's project-agnostic — the manifest is global server
	// state — so it sits outside the /projects/:pid group and only
	// requires authentication, not project admin.
	engine.GET("/api/v1/install/platforms",
		rbac.RequireAuth(),
		h.Platforms,
	)
	// /api/v1/install/trust is what an agent installed by hand needs
	// besides an enrollment token: the server link key to pin and,
	// when the server's own TLS certificate needs one, the extra CA.
	engine.GET("/api/v1/install/trust",
		rbac.RequireAuth(),
		h.Trust,
	)
}

// installDownloadEvent is one attempt to use an install link.
type installDownloadEvent struct {
	ID          int64     `json:"id"`
	At          time.Time `json:"at"`
	DownloadID  string    `json:"download_id"`
	ClientIP    string    `json:"client_ip"`
	ClientUA    string    `json:"client_ua"`
	PATTokenID  string    `json:"pat_token_id"`
	Outcome     string    `json:"outcome"`
	ErrorDetail string    `json:"error_detail"`
}

// installTrustResponse is the agent-side trust material: pass
// server_key as --server-key and tls_ca_pem (if any) as --tls-ca-file.
type installTrustResponse struct {
	ServerKey string `json:"server_key"`
	TLSCAPEM  string `json:"tls_ca_pem,omitempty"`
}

// Trust handles GET /api/v1/install/trust.
//
// @Summary     Agent trust material for a manual install
// @Description The server link key to pin (agent --server-key) and, when the
// @Description server's TLS certificate needs one, the extra CA (--tls-ca-file).
// @ID          get_install_trust
// @Tags        install
// @Produce     json
// @Success     200 {object} installTrustResponse
// @Failure     503 {object} errorJSON "server link key unavailable"
// @Security    BearerAuth
// @Router      /api/v1/install/trust [get]
func (h *InstallTokensHandler) Trust(c *gin.Context) {
	key, err := core.InstallServerKey(c.Request.Context())
	if err != nil {
		writeCode(c, apierror.CodeNotConfigured, "server link key unavailable")
		return
	}
	c.JSON(http.StatusOK, installTrustResponse{ServerKey: key, TLSCAPEM: core.InstallTLSCA()})
}

// installPlatform is the slimmed-down (os, arch) shape the install
// dialog consumes — no SHA256, size, or storage key, since those are
// server-side concerns the UI doesn't need.
type installPlatform struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

// installPlatformsResponse mirrors the Manifest envelope but exposes
// only what the dialog needs: the active channel, the version it pins,
// and the supported (os, arch) pairs. Empty Platforms is a valid
// response shape — it means no manifest has been published yet, and
// the UI renders a "publish first" hint.
type installPlatformsResponse struct {
	Channel string `json:"channel"`
	// Empty when no release was published yet.
	Version   string            `json:"version"`
	Platforms []installPlatform `json:"platforms"`
	// Limited says why only the agents of the server's image are listed:
	// the release with the others could not be read.
	Limited string `json:"limited,omitempty"`
}

// Platforms handles GET /api/v1/install/platforms. Returns the (os, arch)
// pairs the active channel's manifest pins. When no distributor is
// configured (cfg.Distributor.Store.Endpoint blank) or no manifest has
// been published yet, returns 200 with an empty Platforms slice so the
// dialog can render a clear empty-state hint.
//
// @Summary     Agent platforms the active release channel provides
// @ID          list_install_platforms
// @Tags        install
// @Produce     json
// @Success     200 {object} installPlatformsResponse
// @Security    BearerAuth
// @Router      /api/v1/install/platforms [get]
func (h *InstallTokensHandler) Platforms(c *gin.Context) {
	resp := installPlatformsResponse{Platforms: []installPlatform{}}
	live := h.dist.LivePlatforms(c.Request.Context())
	resp.Channel, resp.Version, resp.Limited = live.Channel, live.Version, live.Limited
	for _, a := range live.Artifacts {
		resp.Platforms = append(resp.Platforms, installPlatform{OS: a.OS, Arch: a.Arch})
	}
	c.JSON(http.StatusOK, resp)
}

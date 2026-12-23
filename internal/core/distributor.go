package core

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core/artifact"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/httpgzip"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/pkg/installbundle"
)

// latestVersionSentinel lets callers request the current channel head
// without having to know its version number. Used by the bootstrap
// install script (see renderInstallScript) so admins don't have to
// pin a version when pasting the one-liner.
const latestVersionSentinel = "latest"

// Manifest is the signed document that pins which artifact the agent
// should download for its (os, arch). It lives in the object store at
// {prefix}/manifest/{channel}.json and is signed with a detached
// Ed25519 signature at {prefix}/manifest/{channel}.json.sig.
type Manifest struct {
	Version    string             `json:"version"`
	Channel    string             `json:"channel"`
	ReleasedAt time.Time          `json:"released_at"`
	Artifacts  []ManifestArtifact `json:"artifacts"`
}

// ManifestArtifact describes a single platform build.
type ManifestArtifact struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Key    string `json:"key"` // object-store key, relative to the store prefix
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"` // hex-encoded
}

// DistributorSettings is the live policy surface the distributor
// consults on every request. The production implementation is
// settings.Registry; tests pass a stub. Kept as an interface so the
// core package has no compile-time dependency on internal/settings.
type DistributorSettings interface {
	DistributorChannel() string
	DistributorPresignedTTL() time.Duration
}

// Distributor is the HTTP facade in front of the release artifact store:
// the signed manifest, its signature and the agent binaries it names.
type Distributor struct {
	Settings DistributorSettings `json:"-"`
	Store    artifact.Store      `json:"-"`
	// Fallback, if set, has the agents of the same version for the
	// platforms that Store lacks. Each keeps its own signed manifest;
	// they are never merged into one that nobody signed.
	Fallback artifact.Store `json:"-"`
}

// RegisterDistributorRoutes mounts the distributor + installer routes
// on an existing gin engine. Since PR-E the distributor no longer owns
// its own port — it shares the unified-ingress HTTP virtual listener
// with the REST API, so this is the only entry point callers need.
//
// The Distributor instance is stashed on core.Ctx.Distributor so legacy
// callers (e.g. the update sender in agent.go) can look it up without a
// param thread.
func RegisterDistributorRoutes(engine *gin.Engine, cfg DistributorArgs) *Distributor {
	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = io.Discard

	d := &Distributor{
		Settings: cfg.Settings,
		Store:    cfg.Store,
		Fallback: cfg.Fallback,
	}
	if Ctx != nil {
		Ctx.Distributor = d
	}

	engine.GET("/v1/manifest/:channel", d.handleManifest)
	engine.GET("/v1/manifest/:channel/signature", d.handleManifestSignature)
	// A catch-all, because the key of a manifest entry has slashes and
	// agents up to v2.0.0-rc.1 ask by it.
	engine.GET("/v1/artifacts/:os/:arch/*ref", d.handleArtifact)

	// GET /api/v1/install/<dl-token> returns a runnable shell script
	// with the minted PAT hard-coded into the agent command line.
	// Single-use: the install token gets marked consumed atomically on
	// first valid hit, and subsequent curls receive 404. Public (no
	// JWT) — the bootstrap script must be reachable before the agent
	// has any credential to authenticate with.
	engine.GET("/api/v1/install/:token", d.serveInstallScript)

	return d
}

// DistributorArgs bundles the inputs to RegisterDistributorRoutes so
// we can grow the surface without churning call sites.
type DistributorArgs struct {
	Settings DistributorSettings
	Store    artifact.Store
	Fallback artifact.Store
}

// currentChannel resolves the live release channel. The distributor
// consults the settings registry on every request so admin edits take
// effect immediately. When Settings is nil (e.g. unit tests without a
// registry) it falls back to the hardcoded default so tests stay
// trivial.
func (d *Distributor) currentChannel() string {
	if d.Settings != nil {
		if v := d.Settings.DistributorChannel(); v != "" {
			return v
		}
	}
	return "stable"
}

// handleManifest returns the raw manifest JSON for the requested
// channel. It's small, so we forward the bytes directly rather than
// issuing a presigned URL — the agent needs the bytes anyway to verify
// the signature. ?os= and ?arch= say which agent it is for: when only
// Fallback has that one, the manifest and the signature are Fallback's.
func (d *Distributor) handleManifest(c *gin.Context) {
	d.serveSigned(c, artifact.ManifestKeyFmt, "application/json", "manifest")
}

// handleManifestSignature returns the detached Ed25519 signature that
// authenticates the manifest bytes.
func (d *Distributor) handleManifestSignature(c *gin.Context) {
	d.serveSigned(c, artifact.ManifestSigKeyFmt, "application/octet-stream", "signature")
}

func (d *Distributor) serveSigned(c *gin.Context, keyFmt, contentType, what string) {
	channel := c.Param("channel")
	if channel == "" {
		apierror.Write(c, apierror.CodeInvalidArgument, "channel is required")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	store := d.Store
	if osName, arch := c.Query("os"), c.Query("arch"); osName != "" && arch != "" {
		// Not found, or no manifest at all: the main store's answer says so.
		if a, err := d.findAgent(ctx, channel, osName, arch); err == nil {
			store = a.store
		}
	}
	data, err := store.GetObject(ctx, fmt.Sprintf(keyFmt, channel))
	if err != nil {
		log.Error("distributor: fetch %s %s: %s", what, channel, err)
		storeError(c, err, apierror.CodeNotFound, what+" not found")
		return
	}
	c.Data(http.StatusOK, contentType, data)
}

// agentBinary is the agent for one platform, and where it comes from.
type agentBinary struct {
	store   artifact.Store
	version string
	ManifestArtifact
}

// noAgentError is findAgent's for a platform that no manifest has.
type noAgentError struct{ msg string }

func (e *noAgentError) Error() string { return e.msg }

// findAgent looks for the platform's agent in Store, then in Fallback.
func (d *Distributor) findAgent(ctx context.Context, channel, osName, arch string) (*agentBinary, error) {
	m, err := loadManifest(ctx, d.Store, channel)
	if err != nil {
		return nil, err
	}
	if a := m.findArtifact(osName, arch); a != nil {
		return &agentBinary{d.Store, m.Version, *a}, nil
	}
	msg := fmt.Sprintf("no artifact for %s/%s", osName, arch)
	more, err := d.fallbackManifest(ctx, channel, m.Version)
	if err != nil {
		return nil, &noAgentError{msg + "; " + err.Error()}
	}
	if a := more.findArtifact(osName, arch); a != nil {
		return &agentBinary{d.Fallback, m.Version, *a}, nil
	}
	return nil, &noAgentError{msg}
}

// fallbackManifest is Fallback's manifest if it is of the given version,
// one without artifacts if there is no Fallback.
func (d *Distributor) fallbackManifest(ctx context.Context, channel, version string) (*Manifest, error) {
	if d.Fallback == nil {
		return &Manifest{}, nil
	}
	m, err := loadManifest(ctx, d.Fallback, channel)
	if err != nil {
		return nil, err
	}
	if m.Version != version {
		return nil, fmt.Errorf("the release has version %s, this server offers %s", m.Version, version)
	}
	return m, nil
}

// versionNotServedJSON is the 404 for a version that is not the current one.
type versionNotServedJSON struct {
	apierror.Body
	Requested      string `json:"requested"`
	ChannelVersion string `json:"channel_version"`
	Channel        string `json:"channel"`
}

// handleArtifact serves the agent that the default channel's manifest
// names for (os, arch). ref says which one the caller expects: that
// manifest's version, "latest", or the key of its entry. It is only
// compared, never used to open anything, so no other object of the store
// can be asked for.
func (d *Distributor) handleArtifact(c *gin.Context) {
	osName, archName := c.Param("os"), c.Param("arch")
	ref := strings.TrimPrefix(c.Param("ref"), "/")

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	channel := d.currentChannel()
	art, err := d.findAgent(ctx, channel, osName, archName)
	if none := (*noAgentError)(nil); errors.As(err, &none) {
		apierror.Write(c, apierror.CodeNotFound, none.msg)
		return
	}
	if err != nil {
		log.Error("distributor: load manifest: %s", err)
		storeError(c, err, apierror.CodeInternal, "manifest unavailable")
		return
	}
	if ref != latestVersionSentinel && ref != art.version && ref != art.Key {
		apierror.WriteBody(c, versionNotServedJSON{
			Body:      apierror.New(apierror.CodeNotFound, "version not served by current channel"),
			Requested: ref, ChannelVersion: art.version, Channel: channel,
		})
		return
	}
	// Not under the timeout above: a slow host takes minutes for the
	// binary, and a store in S3 stops reading when its context ends.
	reader, size, contentType, err := art.store.GetObjectReader(c.Request.Context(), art.Key)
	if err != nil {
		log.Error("distributor: open artifact %s: %s", art.Key, err)
		storeError(c, err, apierror.CodeInternal, "artifact unavailable")
		return
	}
	defer func() { _ = reader.Close() }()
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	c.Header("Content-Type", contentType)
	c.Header("Vary", "Accept-Encoding")
	zip := httpgzip.Accepted(c.GetHeader("Accept-Encoding")) && startCompression()
	if zip {
		defer endCompression()
		c.Header("Content-Encoding", "gzip")
	} else if size >= 0 {
		c.Header("Content-Length", strconv.FormatInt(size, 10))
	}
	c.Status(http.StatusOK)
	if err := sendArtifact(c.Writer, reader, max(size, art.Size), zip, defaultDownloadPace); err != nil {
		log.Debug("distributor: artifact %s was not sent whole: %s", art.Key, err)
	}
}

// compressions has a place for each download that is compressed right now:
// as many as a bulk upgrade runs at a time. The route is public and each one
// takes CPU time, so what comes on top is sent as it is.
var compressions = make(chan struct{}, 4)

func startCompression() bool {
	select {
	case compressions <- struct{}{}:
		return true
	default:
		return false
	}
}

func endCompression() { <-compressions }

// downloadPace is how slow a download may be.
type downloadPace struct {
	// stall is the longest wait for the client to take the next piece.
	stall time.Duration
	// start and bytesPerSecond give the time for the whole of it.
	start          time.Duration
	bytesPerSecond int64
}

// The route is public, and each download keeps a connection and a reader of
// the store. An agent has some 30 MB: this gives it half an hour.
var defaultDownloadPace = downloadPace{stall: time.Minute, start: 2 * time.Minute, bytesPerSecond: 16 << 10}

// sendArtifact copies r, which has size bytes, to w, no slower than pace, and
// with zip compressed. The time is that of size bytes either way. If it fails,
// the client sees a broken connection, not an end.
func sendArtifact(w http.ResponseWriter, r io.Reader, size int64, zip bool, pace downloadPace) (err error) {
	out := &pacedWriter{w: w, rc: http.NewResponseController(w), stall: pace.stall}
	out.end = time.Now().Add(pace.start + time.Duration(size/pace.bytesPerSecond)*time.Second)
	defer func() {
		// Without a Content-Length the server would end the answer as if it
		// were whole. The connection serves more requests otherwise.
		next := time.Time{}
		if err != nil {
			next = time.Unix(1, 0)
		}
		_ = out.rc.SetWriteDeadline(next)
	}()
	r = struct{ io.Reader }{r} // in pieces, also from a reader that could write all at once
	if zip {
		pieces := bufio.NewWriterSize(out, 32<<10)
		zw, _ := gzip.NewWriterLevel(pieces, gzip.BestSpeed)
		if _, err := io.Copy(zw, r); err != nil {
			return err
		}
		if err := errors.Join(zw.Close(), pieces.Flush()); err != nil {
			return err
		}
	} else if _, err := io.Copy(out, r); err != nil {
		return err
	}
	if err := out.rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return nil
}

// pacedWriter gives the client stall for each piece, and until end for all.
// The deadline is that of the connection, or of the stream with HTTP/2.
type pacedWriter struct {
	w     io.Writer
	rc    *http.ResponseController
	stall time.Duration
	end   time.Time
}

func (p *pacedWriter) Write(b []byte) (int, error) {
	next := time.Now().Add(p.stall)
	if next.After(p.end) {
		next = p.end
	}
	// Not every ResponseWriter has deadlines (tests).
	_ = p.rc.SetWriteDeadline(next)
	return p.w.Write(b)
}

// storeError answers a failed store read. A store without any source
// of agent binaries (artifact.ErrUnavailable) gets 503 and its reason,
// so a failing install link says why; anything else gets code/msg.
func storeError(c *gin.Context, err error, code apierror.Code, msg string) {
	if errors.Is(err, artifact.ErrUnavailable) {
		apierror.Write(c, apierror.CodeNotConfigured, err.Error())
		return
	}
	apierror.Write(c, code, msg)
}

// Platforms is what the live channel offers.
type Platforms struct {
	Channel, Version string
	// Artifacts are those of Store and what Fallback has beyond them.
	Artifacts []ManifestArtifact
	// Limited says why those of Fallback are missing, "" if none are.
	Limited string
}

// LivePlatforms loads the active channel's manifest and returns the
// (os, arch) pairs it pins, alongside the channel name and version.
// A missing or unreadable manifest yields no Artifacts and
// no error so the install dialog can render an explicit "publish first"
// hint instead of failing the request — matches the rest of the
// distributor's "best-effort, never block the UI" stance. The
// underlying error is still logged for operator visibility.
func (d *Distributor) LivePlatforms(ctx context.Context) Platforms {
	p := Platforms{Channel: d.currentChannel()}
	m, err := loadManifest(ctx, d.Store, p.Channel)
	if err != nil {
		log.Warn("distributor: live platforms: %s", err)
		return p
	}
	p.Version, p.Artifacts = m.Version, m.Artifacts
	more, err := d.fallbackManifest(ctx, p.Channel, m.Version)
	if err != nil {
		p.Limited = err.Error()
		return p
	}
	for _, a := range more.Artifacts {
		if m.findArtifact(a.OS, a.Arch) == nil {
			p.Artifacts = append(p.Artifacts, a)
		}
	}
	return p
}

// loadManifest fetches the channel's manifest and parses it. The
// signature is not verified here — the agent is the party that needs
// to trust it, so it fetches and verifies the signature independently.
func loadManifest(ctx context.Context, store artifact.Store, channel string) (*Manifest, error) {
	data, err := store.GetObject(ctx, fmt.Sprintf(artifact.ManifestKeyFmt, channel))
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return &m, nil
}

func (m *Manifest) findArtifact(os, arch string) *ManifestArtifact {
	for i := range m.Artifacts {
		if m.Artifacts[i].OS == os && m.Artifacts[i].Arch == arch {
			return &m.Artifacts[i]
		}
	}
	return nil
}

// serveInstallScript handles GET /api/v1/install/<dl_id>.<secret>. It is the
// public, auth-free counterpart to POST /api/v1/projects/:pid/install-
// artifacts. The default response is a POSIX shell script the admin
// pastes into `curl ... | sh`; with ?format=bundle the response is a
// single-line `pinst_<base64>` token the user pastes straight into
// `platypus-agent` for offline / scripted bootstrap.
//
// Either format consumes the install token exactly once. Choosing
// the format at curl time means the admin doesn't have to mint two
// separate install tokens for the two flows.
func (d *Distributor) serveInstallScript(c *gin.Context) {
	serveInstallScriptWith(c, d)
}

// serveInstallScript is kept as a package-level handler for tests and
// callers that only have the route; it resolves the distributor from
// Ctx (when present) so the generated script can still be pinned to
// the live manifest.
func serveInstallScript(c *gin.Context) {
	serveInstallScriptWith(c, distributorFromContext())
}

func distributorFromContext() *Distributor {
	if Ctx == nil {
		return nil
	}
	d, _ := Ctx.Distributor.(*Distributor)
	return d
}

func serveInstallScriptWith(c *gin.Context, d *Distributor) {
	token := c.Param("token")
	if token == "" {
		c.String(http.StatusBadRequest, "missing install token")
		return
	}
	// Resolve the server key before consuming the token: a script
	// without it could not enroll, and the token would be burnt.
	pins, err := resolveInstallPins(c.Request.Context())
	if err != nil {
		log.Error("distributor: resolve server link key: %s", err)
		c.String(http.StatusServiceUnavailable, "server link key unavailable")
		return
	}

	if bootstrapRes, ok := resolveBootstrapInstall(token); ok {
		var platforms []ManifestArtifact
		if c.Query("format") != "bundle" {
			platforms = d.installPlatforms(c.Request.Context())
		}
		writeInstallResponse(c, bootstrapRes, pins, platforms)
		return
	}
	if enrollSvc == nil {
		c.String(http.StatusServiceUnavailable, "server misconfigured: enrollment not enabled")
		return
	}

	res, err := enrollSvc.ConsumeInstallDownload(c.Request.Context(), token, enrollment.ConsumeContext{
		ClientIP: c.ClientIP(),
		ClientUA: c.Request.UserAgent(),
	})
	if err != nil {
		// Malformed / internal errors. Don't leak specifics to the
		// caller; the audit row has everything operators need.
		c.String(http.StatusBadRequest, "invalid install token")
		return
	}
	if status, msg := consumeOutcomeStatus(res.Outcome); status != http.StatusOK {
		c.String(status, "%s", msg)
		return
	}
	var platforms []ManifestArtifact
	if c.Query("format") != "bundle" {
		platforms = d.installPlatforms(c.Request.Context())
	}
	writeInstallResponse(c, res, pins, platforms)
}

// installPlatforms returns the active channel manifest's artifacts for
// pinning generated bootstrap scripts. A nil distributor/store or an
// unreachable manifest yields nil, which the renderer treats as "not
// pinned" (fall back to the canonical release matrix).
func (d *Distributor) installPlatforms(ctx context.Context) []ManifestArtifact {
	if d == nil || d.Store == nil {
		return nil
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return d.LivePlatforms(timeoutCtx).Artifacts
}

// consumeOutcomeStatus maps a consume outcome to an HTTP status and
// message; 200 means success.
func consumeOutcomeStatus(outcome string) (int, string) {
	switch outcome {
	case "success":
		return http.StatusOK, ""
	case "unknown_id", "invalid_secret":
		return http.StatusNotFound, "install token not found"
	case "expired":
		return http.StatusGone, "install token expired"
	case "revoked":
		return http.StatusGone, "install token revoked"
	case "already_consumed":
		return http.StatusGone, "install token already used"
	default:
		return http.StatusInternalServerError, "install failed"
	}
}

// writeInstallResponse renders the bundle, PowerShell or POSIX form.
func writeInstallResponse(c *gin.Context, res *enrollment.ConsumeResult, pins installPins, platforms []ManifestArtifact) {
	if c.Query("format") == "bundle" {
		bundle, err := installbundle.Encode(installbundle.Bundle{
			Server:    res.ServerEndpoint,
			PAT:       res.PATPlaintext,
			ServerKey: pins.ServerKey,
			TLSCAPEM:  pins.TLSCAPEM,
			ProjectID: res.ProjectID,
		})
		if err != nil {
			log.Error("distributor: encode install bundle: %s", err)
			c.String(http.StatusInternalServerError, "encode install bundle")
			return
		}
		c.Header("Content-Type", "text/plain; charset=utf-8")
		c.String(http.StatusOK, bundle)
		return
	}

	forceInsecureDownload := strings.EqualFold(c.Query("download_tls"), "insecure")
	if c.Query("os") == "windows" {
		script := renderInstallScriptPS1ForPlatforms(res, pins, c.Request.Host, forceInsecureDownload, platforms)
		// text/plain so the response stays inside `iwr | iex` happily;
		// PowerShell doesn't need a special MIME and treats anything
		// printable as script text.
		c.Header("Content-Type", "text/plain; charset=utf-8")
		c.String(http.StatusOK, script)
		return
	}

	script := renderInstallScriptForPlatforms(res, pins, c.Request.Host, forceInsecureDownload, platforms)
	c.Header("Content-Type", "text/x-shellscript; charset=utf-8")
	c.String(http.StatusOK, script)
}

// renderInstallScriptForPlatforms builds the POSIX shell script that
// downloads the agent binary from the current channel's manifest and
// runs it with the freshly-minted PAT and the pinned server key.
//
// The script detects GOOS/GOARCH via `uname` at run time and pulls from
// /v1/artifacts/{os}/{arch}/latest — the distributor resolves "latest"
// against the current signed manifest and 302-redirects to a short-
// lived presigned URL from the object store. When platforms is
// non-empty (the live manifest was available at render time), the
// script's allowlist is intersected with it so it never tries a
// combination the channel does not publish. An empty/nil platforms
// falls back to the canonical release matrix.
//
// The detection case statements are generated from the canonical Go
// tables in install_platforms.go so the shell and Go stay in sync.
//
// The script checks the downloaded binary against the sha256 the live
// manifest lists for the platform, embedded in the script itself (so
// it reaches the host over the same channel as the script), and
// refuses to run it on a mismatch or when the server listed none.
//
// Kept deliberately tiny — admins and security reviewers should be able
// to read the whole thing in one screen and verify it doesn't do
// anything surprising.
func renderInstallScriptForPlatforms(r *enrollment.ConsumeResult, pins installPins, distributorHost string, forceInsecureDownload bool, platforms []ManifestArtifact) string {
	host, port := splitHostPort(r.ServerEndpoint)
	// The distributor base URL (scheme://host[:port]) the agent
	// binary is fetched from. Always HTTPS: either the server's own
	// listener or the TLS-terminating proxy in front of it.
	base := "https://" + shellQuoteHostInline(distributorHost)
	lines := []string{
		"#!/bin/sh",
		"# Platypus agent bootstrap — generated by the server.",
		"# This script is for one-shot enrollment; the download token is",
		"# burnt on first successful hit.",
		"set -eu",
		"umask 077",
		"AGENT_HOST=" + shellQuote(host),
		"AGENT_PORT=" + shellQuote(port),
		"AGENT_TOKEN=" + shellQuote(r.PATPlaintext),
		// The server's link key: the agent authenticates the server
		// by it end to end, whatever terminates TLS in between.
		"AGENT_SERVER_KEY=" + shellQuote(pins.ServerKey),
		// Marks a bootstrap start: the agent keeps a copy of this
		// (verified) binary and persists an @reboot command for the
		// cron-reboot plugin that runs that local copy. Nothing is
		// downloaded at boot, and no install token is needed: after
		// enrollment the persisted identity authenticates.
		"PLATYPUS_ARTIFACT_BASE=" + shellQuote("https://"+distributorHost),
		"export PLATYPUS_ARTIFACT_BASE",
	}
	if pins.TLSCAPEM != "" {
		// The CA behind the server's own TLS certificate. base64 so
		// the PEM's newlines survive the shell round trip; the agent
		// reads PLATYPUS_TLS_CA and adds it to the system roots.
		lines = append(lines,
			"PLATYPUS_TLS_CA="+shellQuote(base64.StdEncoding.EncodeToString([]byte(pins.TLSCAPEM))),
			"export PLATYPUS_TLS_CA",
		)
	}
	lines = append(lines, posixPlatformDetectionLines(resolveSupportedTargets(platforms))...)
	lines = append(lines, posixTempDirSetup...)
	lines = append(lines,
		"CA_FILE=\"\"",
		"trap 'if [ -n \"$CA_FILE\" ] && [ -f \"$CA_FILE\" ]; then rm -f \"$CA_FILE\"; fi' EXIT",
	)
	lines = append(lines, posixTLSMode(pins, forceInsecureDownload)...)
	lines = append(lines, posixDownloadFunc...)
	lines = append(lines, posixChecksumLines(platforms)...)
	url := base + "/v1/artifacts/\"$OS\"/\"$ARCH\"/latest"
	lines = append(lines,
		"BIN=$(mktemp \"$TMP_DIR/platypus-agent-XXXXXX\")",
		// TLS_MODE=ca tries the server's CA first and falls back to
		// the system roots, so the same script works whether the
		// server serves its own certificate or sits behind a proxy
		// with a public one. Both are verified connections.
		"download_with_fallback "+url+" \"$BIN\" || { [ \"$TLS_MODE\" = ca ] && echo 'platypus: retrying the download with the system trust store' >&2 && TLS_MODE=system && download_with_fallback "+url+" \"$BIN\"; }",
		"verify_agent_sha256 \"$BIN\"",
		"chmod 700 \"$BIN\"",
		// exec replaces the shell, so the EXIT trap would not run.
		"if [ -n \"$CA_FILE\" ]; then rm -f \"$CA_FILE\"; fi",
		// Pass bootstrap values through the agent's supported env vars
		// instead of positional argv. This avoids CLI arg-parsing quirks
		// on constrained shells and keeps the PAT out of `ps` output;
		// the agent clears the token env var right after parsing.
		// --detach backgrounds the agent (setsid, init adopts it) and
		// --self-delete unlinks this temporary bootstrap binary once the
		// detached child is running.
		"export PLATYPUS_SERVER=\"$AGENT_HOST:$AGENT_PORT\"",
		"export PLATYPUS_SERVER_KEY=\"$AGENT_SERVER_KEY\"",
		"export PLATYPUS_INSTALL_TOKEN=\"$AGENT_TOKEN\"",
		"exec \"$BIN\" --detach --self-delete",
	)
	return strings.Join(lines, "\n") + "\n"
}

// posixTempDirSetup picks a usable directory for the downloaded
// binary and any temporary CA bundle. Android/Termux has no usable
// /tmp: $TMPDIR (when set) is tried first, then /tmp and /var/tmp,
// then Termux's $PREFIX/tmp and finally $HOME. Never falls back to
// cwd because it may be a shared directory without sticky bit. Each
// candidate must pass a real mktemp + noexec probe: a directory can
// be writable yet still reject file creation or execution (mount
// policy, SELinux, ...).
var posixTempDirSetup = []string{
	"platypus_pick_tmp_dir() {",
	"  for _d in \"${TMPDIR:-}\" /tmp /var/tmp \"${PREFIX:+$PREFIX/tmp}\" \"${HOME:-}\"; do",
	"    [ -n \"$_d\" ] && [ -d \"$_d\" ] && [ -w \"$_d\" ] && [ -x \"$_d\" ] || continue",
	"    _probe=$(mktemp \"$_d/platypus-probe-XXXXXX\" 2>/dev/null) || continue",
	"    if printf '#!/bin/sh\\nexit 0\\n' >\"$_probe\" 2>/dev/null && chmod 700 \"$_probe\" 2>/dev/null && \"$_probe\" 2>/dev/null; then",
	"      rm -f \"$_probe\"",
	"      TMP_DIR=\"$_d\"",
	"      return 0",
	"    fi",
	"    rm -f \"$_probe\"",
	"  done",
	"  return 1",
	"}",
	"if ! platypus_pick_tmp_dir; then",
	"  echo 'platypus: no usable temporary directory; set TMPDIR' >&2",
	"  exit 1",
	"fi",
}

// posixTLSMode sets TLS_MODE for the binary download: "insecure"
// when the operator forced it, "ca" when the server serves a
// certificate from its own CA, otherwise "system" (system trust
// store, verified).
func posixTLSMode(pins installPins, forceInsecureDownload bool) []string {
	switch {
	case forceInsecureDownload:
		return []string{
			"echo 'warning: insecure download mode forced by install command selection; skipping TLS verification on agent download' >&2",
			"TLS_MODE=insecure",
		}
	case pins.TLSCAPEM != "":
		return []string{
			"CA_FILE=$(mktemp \"$TMP_DIR/platypus-ca-XXXXXX\")",
			// OpenBSD has no base64.
			"_d='base64 -d'; command -v base64 >/dev/null 2>&1 || _d='openssl base64 -d -A'",
			"printf '%s' \"$PLATYPUS_TLS_CA\" | $_d > \"$CA_FILE\"",
			"TLS_MODE=ca",
		}
	default:
		return []string{"TLS_MODE=system"}
	}
}

// posixChecksumLines sets WANT_SHA256 to the sha256 the manifest lists
// for the detected $OS/$ARCH and defines verify_agent_sha256, which
// deletes the downloaded file and exits unless its sha256 matches.
// Platforms the server listed no (valid) digest for get none, so the
// script refuses rather than run an unverified binary.
func posixChecksumLines(platforms []ManifestArtifact) []string {
	lines := []string{"WANT_SHA256=''", "case \"$OS/$ARCH\" in"}
	for _, a := range platforms {
		sum, ok := artifactSHA256(a)
		if !ok {
			continue
		}
		lines = append(lines, "  "+shellQuote(a.OS+"/"+a.Arch)+") WANT_SHA256="+shellQuote(sum)+" ;;")
	}
	lines = append(lines, "esac")
	return append(lines, posixVerifyFunc...)
}

// artifactSHA256 returns a's digest as lowercase hex when it is a
// well-formed sha256.
func artifactSHA256(a ManifestArtifact) (string, bool) {
	sum := strings.ToLower(strings.TrimSpace(a.SHA256))
	if len(sum) != 64 {
		return "", false
	}
	if _, err := hex.DecodeString(sum); err != nil {
		return "", false
	}
	return sum, true
}

// posixVerifyFunc hashes with whichever of sha256sum (GNU, busybox,
// Termux), shasum (macOS), sha256 (BSD) or openssl is present.
var posixVerifyFunc = []string{
	"platypus_sha256() {",
	"  if command -v sha256sum >/dev/null 2>&1; then _s=$(sha256sum \"$1\") || return 1",
	"  elif command -v shasum >/dev/null 2>&1; then _s=$(shasum -a 256 \"$1\") || return 1",
	"  elif command -v sha256 >/dev/null 2>&1; then _s=$(sha256 -q \"$1\") || return 1",
	"  elif command -v openssl >/dev/null 2>&1; then _s=$(openssl dgst -sha256 -r \"$1\") || return 1",
	"  else echo 'platypus: no sha256 tool found (sha256sum, shasum, sha256 or openssl)' >&2; return 1",
	"  fi",
	"  printf '%s\\n' \"${_s%% *}\" | tr 'A-F' 'a-f'",
	"}",
	"verify_agent_sha256() {",
	"  if [ -z \"$WANT_SHA256\" ]; then",
	"    echo \"platypus: the server lists no sha256 for $OS/$ARCH; refusing to run an unverified agent binary\" >&2",
	"    rm -f \"$1\"; exit 1",
	"  fi",
	"  _got=$(platypus_sha256 \"$1\" || true)",
	"  if [ \"$_got\" != \"$WANT_SHA256\" ]; then",
	"    echo \"platypus: sha256 mismatch for the downloaded agent (got ${_got:-none}, want $WANT_SHA256); not running it\" >&2",
	"    rm -f \"$1\"; exit 1",
	"  fi",
	"}",
}

// posixDownloadFunc fetches $1 → $2 by trying curl, then wget, then
// python3, then fetch (FreeBSD), then the ftp of OpenBSD and NetBSD,
// the only one those two have on a new system, in that order. Each branch honours
// $TLS_MODE. Returns 0 on first success, 1 if every tool either is
// missing or failed. Keeping the cascade inline (instead of a helper
// script) preserves the "auditable in one screen" property of the
// install payload.
//
// Why a cascade is necessary even after the outer one-liner works:
// macOS ships curl linked against an old LibreSSL that throws
// "unsupported algorithm" against some self-signed server certs. The
// outer command may have used wget/python3 to get past that, but the
// inner fetch of the agent binary hits the same broken curl unless we
// fall through.
var posixDownloadFunc = []string{
	"download_with_fallback() {",
	"  _url=$1",
	"  _out=$2",
	"  if command -v curl >/dev/null 2>&1; then",
	"    _flag=\"\"",
	"    [ \"$TLS_MODE\" = insecure ] && _flag=\"-k\"",
	"    [ \"$TLS_MODE\" = ca ] && _flag=\"--cacert $CA_FILE\"",
	// Less to download, where this curl can unpack it; the sha256 is that of
	// the unpacked file.
	"    curl -V 2>/dev/null | grep -q libz && _flag=\"$_flag --compressed\"",
	"    if curl -fsSL --tlsv1.2 $_flag \"$_url\" -o \"$_out\" 2>/dev/null; then return 0; fi",
	"    echo 'platypus: curl failed, trying wget...' >&2",
	"  fi",
	"  if command -v wget >/dev/null 2>&1; then",
	"    _flag=\"\"",
	"    [ \"$TLS_MODE\" = insecure ] && _flag=\"--no-check-certificate\"",
	"    [ \"$TLS_MODE\" = ca ] && _flag=\"--ca-certificate=$CA_FILE\"",
	"    if wget -q $_flag \"$_url\" -O \"$_out\" 2>/dev/null; then return 0; fi",
	"    echo 'platypus: wget failed, trying python3...' >&2",
	"  fi",
	"  if command -v python3 >/dev/null 2>&1; then",
	"    if PLATYPUS_URL=\"$_url\" PLATYPUS_OUT=\"$_out\" PLATYPUS_TLS=\"$TLS_MODE\" PLATYPUS_CA=\"$CA_FILE\" python3 -c '\nimport os, ssl, sys, urllib.request\nmode=os.environ.get(\"PLATYPUS_TLS\",\"\")\nif mode==\"ca\":\n    ctx=ssl.create_default_context(cafile=os.environ[\"PLATYPUS_CA\"])\nelif mode==\"insecure\":\n    ctx=ssl._create_unverified_context()\nelse:\n    ctx=ssl.create_default_context()\nwith urllib.request.urlopen(os.environ[\"PLATYPUS_URL\"], context=ctx) as r, open(os.environ[\"PLATYPUS_OUT\"],\"wb\") as f:\n    while True:\n        b=r.read(65536)\n        if not b: break\n        f.write(b)\n' 2>/dev/null; then return 0; fi",
	"    echo 'platypus: python3 failed, trying fetch...' >&2",
	"  fi",
	"  if command -v fetch >/dev/null 2>&1; then",
	"    _flag=\"\"",
	"    [ \"$TLS_MODE\" = insecure ] && _flag=\"--no-verify-peer --no-verify-hostname\"",
	"    [ \"$TLS_MODE\" = ca ] && _flag=\"--ca-cert=$CA_FILE\"",
	"    if fetch -q $_flag -o \"$_out\" \"$_url\" 2>/dev/null; then return 0; fi",
	"  fi",
	"  if [ \"$OS\" = openbsd ]; then",
	"    _flag=\"\"",
	"    [ \"$TLS_MODE\" = insecure ] && _flag=\"-S dont\"",
	"    [ \"$TLS_MODE\" = ca ] && _flag=\"-S cafile=$CA_FILE\"",
	"    if ftp -VM $_flag -o \"$_out\" \"$_url\" 2>/dev/null; then return 0; fi",
	"  elif [ \"$OS\" = netbsd ]; then",
	"    _env=\"\"",
	"    [ \"$TLS_MODE\" = insecure ] && _env=\"FTPSSLNOVERIFY=1\"",
	"    [ \"$TLS_MODE\" = ca ] && _env=\"SSL_CERT_FILE=$CA_FILE\"",
	"    if env $_env ftp -V -o \"$_out\" \"$_url\" 2>/dev/null; then return 0; fi",
	"  fi",
	"  echo 'platypus: no working downloader (curl/wget/python3/fetch/ftp all missing or failed)' >&2",
	"  return 1",
	"}",
}

// renderInstallScriptPS1ForPlatforms builds the PowerShell counterpart
// to renderInstallScript for Windows targets. Same shape as the POSIX
// script: download the agent for the detected arch from the current
// channel's manifest, then exec it with the freshly-minted PAT and
// the pinned server key. When platforms is non-empty the script's
// target allowlist is intersected with the live manifest, just like
// the POSIX script.
//
// Reachable only via `?os=windows` on the install endpoint — the
// admin-facing one-liner forces that query string when the wizard's
// OS picker is `windows`. Stock Windows ships with PowerShell but not
// curl, so the unix script wouldn't run there.
//
// Like the POSIX script, it checks the download against the sha256
// the live manifest lists, embedded in the script.
//
// Kept short for the same reason the unix script is: an operator (or
// SOC reviewer) should be able to read the whole thing in one screen
// and verify it does nothing surprising.
func renderInstallScriptPS1ForPlatforms(r *enrollment.ConsumeResult, pins installPins, distributorHost string, forceInsecureDownload bool, platforms []ManifestArtifact) string {
	host, port := splitHostPort(r.ServerEndpoint)
	base := "https://" + distributorHost
	lines := []string{
		"# Platypus agent bootstrap (Windows / PowerShell).",
		"# One-shot enrollment; the download token is burnt on first hit.",
		"$ErrorActionPreference = 'Stop'",
		// Windows PowerShell redraws its progress bar for every chunk,
		// which makes the download in a console many times slower.
		"$ProgressPreference = 'SilentlyContinue'",
		// Force TLS 1.2 on the .NET ServicePointManager — Windows
		// PowerShell 5.1 defaults to Ssl3|Tls (TLS 1.0), which the
		// ingress listener (MinVersion=TLS 1.2) rejects with the
		// misleading "Could not create SSL/TLS secure channel"
		// error. Setting this here is defensive: the outer iwr|iex
		// one-liner already forces it, but a paste of the bare
		// script body via a different harness would otherwise miss
		// the override and fail.
		"[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12",
		"$AgentHost = " + psQuote(host),
		"$AgentPort = " + psQuote(port),
		"$AgentToken = " + psQuote(r.PATPlaintext),
		"$AgentServerKey = " + psQuote(pins.ServerKey),
		"$DistBase  = " + psQuote(base),
	}
	if pins.TLSCAPEM != "" {
		lines = append(lines,
			"$env:PLATYPUS_TLS_CA = "+psQuote(base64.StdEncoding.EncodeToString([]byte(pins.TLSCAPEM))),
		)
	}
	lines = append(lines, ps1TLSValidation(pins, forceInsecureDownload)...)
	lines = append(lines, ps1PlatformDetectionLines(resolveSupportedTargets(platforms))...)
	lines = append(lines,
		"$Bin = Join-Path $env:TEMP (\"platypus-agent-\" + [Guid]::NewGuid().ToString('N') + \".exe\")",
		"$Url = \"$DistBase/v1/artifacts/windows/$Arch/latest\"",
		// Try Invoke-WebRequest first (works on every supported PS
		// version), fall through to Start-BitsTransfer (built-in
		// since Windows 7) when IWR fails — useful when corporate
		// proxies block IWR but allow BITS.
		"$DownloadOk = $false",
		"try {",
		"  Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $Bin",
		"  $DownloadOk = $true",
		"} catch {",
	)
	if forceInsecureDownload {
		// Start-BitsTransfer goes through BITS, which uses Windows'
		// system trust store and IGNORES the per-process SPM
		// callback. In force-insecure mode the operator has
		// explicitly opted out of cert verification — falling
		// through to BITS would replace one misleading error with
		// another ("certificate authority is invalid or incorrect"
		// from BITS even though IWR accepts the cert).
		// Surface the IWR failure instead.
		lines = append(lines,
			"  Write-Error \"Invoke-WebRequest failed in force-insecure mode: $($_.Exception.Message)\"; exit 1",
		)
	} else {
		// Verified mode: IWR honours the SPM callback so the only
		// reasons it fails here are network-level. BITS (system
		// trust store) is a useful escape hatch on locked-down hosts
		// that block IWR but allow background transfers.
		lines = append(lines,
			"  Write-Warning \"Invoke-WebRequest failed: $($_.Exception.Message). Trying Start-BitsTransfer...\"",
			"  try { Start-BitsTransfer -Source $Url -Destination $Bin -ErrorAction Stop; $DownloadOk = $true }",
			"  catch { Write-Error \"Start-BitsTransfer also failed: $($_.Exception.Message)\"; exit 1 }",
		)
	}
	lines = append(lines,
		"}",
		"if (-not $DownloadOk) { Write-Error 'platypus: no working downloader on this Windows host'; exit 1 }",
	)
	lines = append(lines, ps1ChecksumLines(platforms)...)
	lines = append(lines,
		// As administrator the agent becomes a service: it copies itself
		// and goes on without this console.
		"$Service = @()",
		"if (([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { $Service = '--service', 'install' }",
		"else { Write-Warning 'platypus: not started as administrator: the agent runs in this window only and will not start again after a reboot; to install it as a service, run a new install command in a PowerShell started with \"Run as administrator\"' }",
		// Single --server flag carries host:port, token stays positional.
		"& $Bin @Service --server \"${AgentHost}:${AgentPort}\" --server-key $AgentServerKey $AgentToken",
		"$Code = $LASTEXITCODE",
		"Remove-Item -Force -LiteralPath $Bin -ErrorAction SilentlyContinue",
		"if ($Code) { exit $Code }",
	)
	return strings.Join(lines, "\r\n") + "\r\n"
}

// ps1ChecksumLines checks the downloaded $Bin against the sha256 the
// manifest lists for windows/$Arch, embedded in the script, and
// deletes it and stops on a mismatch or when none is listed.
func ps1ChecksumLines(platforms []ManifestArtifact) []string {
	lines := []string{"$WantSha256 = ''"}
	for _, a := range platforms {
		sum, ok := artifactSHA256(a)
		if !ok || a.OS != "windows" {
			continue
		}
		lines = append(lines, "if ($Arch -eq "+psQuote(a.Arch)+") { $WantSha256 = "+psQuote(sum)+" }")
	}
	return append(lines,
		"if (-not $WantSha256) { Remove-Item -Force -LiteralPath $Bin; Write-Error \"platypus: the server lists no sha256 for windows/$Arch; refusing to run an unverified agent binary\"; exit 1 }",
		"$GotSha256 = (Get-FileHash -Algorithm SHA256 -LiteralPath $Bin).Hash.ToLowerInvariant()",
		"if ($GotSha256 -ne $WantSha256) { Remove-Item -Force -LiteralPath $Bin; Write-Error \"platypus: sha256 mismatch for the downloaded agent (got $GotSha256, want $WantSha256); not running it\"; exit 1 }",
	)
}

// PS1AcceptAnyCert makes Windows PowerShell 5.1 accept any TLS
// certificate. The callback is compiled: .NET calls it on a thread
// without a PowerShell runspace, where a script block ({ $true }) fails
// with "There is no Runspace available" and the request with it. It
// holds neither `$` nor `"`, so it also fits the install command, which
// is pasted in PowerShell as well as in cmd.exe.
const PS1AcceptAnyCert = "Add-Type 'public class PlatypusAnyCert{public static void On(){System.Net.ServicePointManager.ServerCertificateValidationCallback=delegate{return true;};}}';[PlatypusAnyCert]::On()"

// ps1TLSValidation installs the download's certificate check: accept
// anything when the operator forced insecure mode; with the server's
// own CA, accept a chain the system trusts or one ending at that CA,
// for the name asked for;
// otherwise leave the system trust store in charge. PowerShell 7 does
// not use ServicePointManager.
func ps1TLSValidation(pins installPins, forceInsecureDownload bool) []string {
	switch {
	case forceInsecureDownload:
		return []string{
			"Write-Warning 'insecure download mode forced by install command selection; skipping TLS verification on agent download'",
			"if ($PSVersionTable.PSVersion.Major -ge 6) { $PSDefaultParameterValues['Invoke-WebRequest:SkipCertificateCheck'] = $true } else { " + PS1AcceptAnyCert + " }",
		}
	case pins.TLSCAPEM != "":
		// Compiled for the same reason as PS1AcceptAnyCert.
		return []string{
			"if ($PSVersionTable.PSVersion.Major -lt 6) {",
			"Add-Type @'",
			"using System.Net; using System.Net.Security; using System.Security.Cryptography.X509Certificates;",
			"public class PlatypusServerCA {",
			"  public static void On(byte[] pem) {",
			"    var ca = new X509Certificate2(pem);",
			"    ServicePointManager.ServerCertificateValidationCallback = delegate(object s, X509Certificate cert, X509Chain chain, SslPolicyErrors err) {",
			"      if (err == SslPolicyErrors.None) return true;",
			"      if (cert == null || (err & SslPolicyErrors.RemoteCertificateNameMismatch) != 0) return false;",
			"      var ch = new X509Chain();",
			"      ch.ChainPolicy.ExtraStore.Add(ca);",
			"      ch.ChainPolicy.RevocationMode = X509RevocationMode.NoCheck;",
			"      ch.ChainPolicy.VerificationFlags = X509VerificationFlags.AllowUnknownCertificateAuthority;",
			"      if (!ch.Build(new X509Certificate2(cert))) return false;",
			"      foreach (var e in ch.ChainElements) if (e.Certificate.Thumbprint == ca.Thumbprint) return true;",
			"      return false;",
			"    };",
			"  }",
			"}",
			"'@",
			"[PlatypusServerCA]::On([Convert]::FromBase64String($env:PLATYPUS_TLS_CA))",
			"}",
		}
	default:
		return nil
	}
}

// psQuote wraps a string for safe interpolation inside a PowerShell
// single-quoted literal. Inside single quotes PowerShell only treats
// `'` specially (escaped by doubling), so this is sufficient for the
// values we splice (host, port, token, base URL).
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// shellQuote returns the input wrapped in single quotes, with any
// embedded single quote escaped. Robust against the (unexpected) case
// of a malformed endpoint.
func shellQuote(s string) string {
	// Replace ' with '\'' then wrap.
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shellQuoteHostInline returns a Host string safe to splice into a
// shell URL literal. If the host contains shell-special characters we
// fall back to a printf %s subshell so nothing gets interpreted.
func shellQuoteHostInline(s string) string {
	if strings.ContainsAny(s, " '\"$`\n") {
		return "$(printf %s " + shellQuote(s) + ")"
	}
	return s
}

// splitHostPort divides "host:port". Returns (s, "") if malformed.
// We avoid net.SplitHostPort because it errors on IPv6 addresses the
// distributor sometimes sees; this shell script doesn't care about v6
// edge cases for P2.
func splitHostPort(endpoint string) (string, string) {
	idx := strings.LastIndexByte(endpoint, ':')
	if idx <= 0 || idx == len(endpoint)-1 {
		return endpoint, ""
	}
	return endpoint[:idx], endpoint[idx+1:]
}

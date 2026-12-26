package core

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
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
	"github.com/WangYihang/Platypus/internal/httpgzip"
	"github.com/WangYihang/Platypus/internal/log"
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

	packed packedAgents
}

// RegisterDistributorRoutes mounts the distributor + installer routes
// on an existing gin engine. Since PR-E the distributor no longer owns
// its own port — it shares the unified-ingress HTTP virtual listener
// with the REST API, so this is the only entry point callers need.
func RegisterDistributorRoutes(engine *gin.Engine, cfg DistributorArgs) *Distributor {
	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = io.Discard

	d := &Distributor{
		Settings: cfg.Settings,
		Store:    cfg.Store,
		Fallback: cfg.Fallback,
	}

	engine.GET("/v1/manifest/:channel", d.handleManifest)
	engine.GET("/v1/manifest/:channel/signature", d.handleManifestSignature)
	// A catch-all, because the key of a manifest entry has slashes and
	// agents up to v2.0.0-rc.1 ask by it.
	engine.GET("/v1/artifacts/:os/:arch/*ref", d.handleArtifact)

	// GET /api/v1/install/<token> returns the install script with a new PAT in
	// it and uses up the token; when it has no uses left, the answer is 404.
	// It is public, as the host has no credential yet.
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
		// Anybody can ask, for a name of any length.
		log.Error("distributor: fetch %s %.200s: %.500s", what, channel, err)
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

// sendPacked answers with art as it was compressed for an earlier download, and
// returns false if it was not.
func (d *Distributor) sendPacked(ctx context.Context, c *gin.Context, art *agentBinary) bool {
	body := d.packed.get(ctx, art.SHA256, func(ctx context.Context) (io.ReadCloser, error) {
		r, _, _, err := art.store.GetObjectReader(ctx, art.Key)
		return r, err
	})
	if body == nil {
		return false
	}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Vary", "Accept-Encoding")
	c.Header("Content-Encoding", "gzip")
	c.Header("Content-Length", strconv.Itoa(len(body)))
	c.Status(http.StatusOK)
	if err := sendArtifact(c.Writer, bytes.NewReader(body), art.Size, false, defaultDownloadPace); err != nil {
		log.Debug("distributor: artifact %s was not sent whole: %s", art.Key, err)
	}
	return true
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
	accepts := httpgzip.Accepted(c.GetHeader("Accept-Encoding"))
	if accepts && d.sendPacked(ctx, c, art) {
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
	zip := accepts && startCompression()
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

// manifestTimeout is how long LivePlatforms waits for the store.
const manifestTimeout = 5 * time.Second

// LivePlatforms returns the systems in the manifest of the active channel.
// Without a readable manifest there are none and the error is only logged, so
// that the install dialog can say "publish first".
func (d *Distributor) LivePlatforms(ctx context.Context) Platforms {
	if d == nil || d.Store == nil {
		return Platforms{}
	}
	ctx, cancel := context.WithTimeout(ctx, manifestTimeout)
	defer cancel()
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

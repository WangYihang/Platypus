package agent

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// BootstrapV2Options bundles everything BootstrapV2 might need for
// either of its two paths. IdentityDir and ServerURL are always
// required; the rest are only consulted on the "fresh install"
// branch.
//
// ServerKey is the server's Noise static public key from the install
// command (--server-key / install bundle). On an install run it is
// authoritative: an identity on disk that does not pin it belongs to
// a different server, so the agent enrolls afresh. On a plain restart
// it is empty and the keys persisted with the active identity apply.
//
// TLSCAPEM is an optional extra trust anchor for the outer HTTPS hop
// (system roots are always trusted). Empty on a restart means "use
// the one persisted at install time, if any".
type BootstrapV2Options struct {
	IdentityDir string // root dir; per-CA subdir resolved internally
	ServerURL   string // wss://host:port (link endpoint path is appended)
	EnrollURL   string // https://host:port (enroll endpoint path is appended)

	ServerKey string
	TLSCAPEM  []byte

	// Reach, when set, makes the connections to the server (#595).
	Reach Reach

	// Enroll-only fields.
	PAT       string
	Hostname  string
	MachineID string

	// ReenrollExpired lets PAT enroll afresh over an identity whose
	// certificate has expired. The caller sets it only for the first
	// connect of a process (a re-run install command), not for every
	// retry with the token still in memory.
	ReenrollExpired bool
	// OnEnrolled, when set, is called once this call has written a
	// fresh enrollment to disk.
	OnEnrolled func()

	// Build identity, sourced from pkg/version. Forwarded to the
	// server so the host row records exactly which binary is on
	// the box. All three are advisory; the server never gates
	// security decisions on them.
	BuildVersion string // semver
	BuildCommit  string // short git SHA
	BuildDate    string // RFC3339

	// Wire-protocol version this binary speaks. Sourced from
	// internal/link.ProtocolVersion. The server compares against
	// its MinSupportedProtocolVersion at enroll time.
	ProtocolVersion uint32

	// AgentSupport is the plugin-runtime advertisement (#406) sent
	// with the enroll request. Set by main from
	// internal/agent/plugin.AdvertisementProto (this package cannot
	// import that one). nil sends nothing, which the server reads as
	// a legacy agent until the first SysInfo refresh.
	AgentSupport *v2pb.AgentSupport
}

// Reach is a way to connect to the server that is more than the network's.
type Reach interface {
	// Transport returns a transport with cfg for requests to the server.
	Transport(cfg *tls.Config) *http.Transport
	// LinkTransport is Transport for the link. Hello says what it did.
	LinkTransport(cfg *tls.Config) *http.Transport
	Hello() *link.HelloRelay
}

// ErrNoServerKey is returned when the agent has no pinned server key
// to authenticate the server with: a first run without --server-key,
// or an identity enrolled by an agent that predates the Noise link.
var ErrNoServerKey = errors.New("agent: no pinned server key; reinstall with a current install command (it carries --server-key)")

// BootstrapV2 returns a live link.Session, running the full agent-
// side bring-up:
//
//  1. Migrate any legacy flat-layout identity into the per-CA subdir
//     scheme.
//  2. Load the active identity. Reuse it unless the install command
//     pins a server key it doesn't know.
//  3. Otherwise enroll with the PAT over a Noise-sealed request to
//     the pinned server key, and persist the identity plus the pinned
//     key (and extra TLS CA) under the per-CA subdir of the response.
//  4. Dial ServerURL: outer TLS against system roots (+ extra CA),
//     then the Noise XK handshake against the pinned server key with
//     the agent's certificate inside.
//
// The caller owns the returned *link.Session and must Close it.
func BootstrapV2(ctx context.Context, opts BootstrapV2Options) (*link.Session, error) {
	if opts.IdentityDir == "" {
		opts.IdentityDir = ResolveIdentityDir("")
	}
	if opts.ServerURL == "" {
		return nil, errors.New("agent: BootstrapV2: ServerURL required")
	}

	root := opts.IdentityDir
	if err := MigrateLegacyIdentity(root); err != nil {
		return nil, fmt.Errorf("agent: BootstrapV2 migrate legacy identity: %w", err)
	}

	id, err := loadOrEnroll(ctx, root, opts)
	if err != nil {
		return nil, err
	}
	if len(id.ServerKeys) == 0 {
		return nil, ErrNoServerKey
	}

	// Best-effort: refresh the active pointer so a later restart
	// finds the right subdir.
	if fp, fpErr := CAFingerprint(id.CAPEM); fpErr == nil {
		_ = WriteActive(root, fp)
	}

	sess, err := dialLink(ctx, id, opts)
	if err != nil {
		return nil, fmt.Errorf("agent: BootstrapV2 dial: %w", err)
	}
	return sess, nil
}

// dialLink opens the agent link with id, trying the pinned server
// keys in order (primary first) until one is accepted. Verdicts from
// the server (pending, rejected, denied) end the loop: they come from
// an authenticated server, so another key would not change them.
func dialLink(ctx context.Context, id *Identity, opts BootstrapV2Options) (*link.Session, error) {
	base, err := linkDialOptions(id, opts)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, encoded := range id.ServerKeys {
		key, err := link.ParseServerKey(encoded)
		if err != nil {
			lastErr = err
			continue
		}
		dopts := base
		dopts.ServerKey = key
		sess, err := link.Dial(ctx, dopts)
		if err == nil || isServerVerdict(err) || ctx.Err() != nil {
			return sess, err
		}
		lastErr = err
	}
	return nil, lastErr
}

// isServerVerdict reports whether err is an authenticated refusal
// from the server rather than a transport or handshake failure.
func isServerVerdict(err error) bool {
	return errors.Is(err, link.ErrPendingApproval) ||
		errors.Is(err, link.ErrApprovalRejected) ||
		errors.Is(err, link.ErrLinkDenied)
}

// linkDialOptions builds the key-independent part of the dial
// options from the identity.
func linkDialOptions(id *Identity, opts BootstrapV2Options) (link.DialOptions, error) {
	static, err := link.StaticKeyFromEd25519(id.PrivateKey)
	if err != nil {
		return link.DialOptions{}, fmt.Errorf("agent: derive link key: %w", err)
	}
	block, _ := pem.Decode(id.CertPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return link.DialOptions{}, errors.New("agent: identity certificate is not a CERTIFICATE PEM block")
	}
	caPEM := opts.TLSCAPEM
	if len(caPEM) == 0 {
		caPEM = id.TLSCAPEM
	}
	tlsCfg, err := OuterTLSConfig(caPEM)
	if err != nil {
		return link.DialOptions{}, err
	}
	dopts := link.DialOptions{
		URL:       opts.ServerURL,
		TLSConfig: tlsCfg,
		Static:    static,
		Cert:      block.Bytes,
		OnWelcome: func(w *link.Welcome) { rememberServerKeys(id, w.ServerKeys) },
	}
	if opts.Reach != nil {
		dopts.HTTPClient = &http.Client{Transport: opts.Reach.LinkTransport(tlsCfg)}
		dopts.Relay = opts.Reach.Hello
	}
	return dopts, nil
}

// rememberServerKeys persists the server's current key set from its
// welcome when it differs from what the agent pins. This is how a
// server key rotation reaches agents: the welcome is authenticated
// by a key the agent already trusts.
func rememberServerKeys(id *Identity, announced []string) {
	keys := make([]string, 0, len(announced))
	for _, k := range announced {
		if _, err := link.ParseServerKey(k); err == nil {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 || slices.Equal(keys, id.ServerKeys) || id.Dir == "" {
		return
	}
	if err := SaveServerTrust(id.Dir, keys, nil); err != nil {
		log.L.Warn("agent: persist rotated server keys", "error", err.Error())
		return
	}
	id.ServerKeys = keys
	log.L.Info("agent: updated pinned server keys", "count", len(keys))
}

// loadOrEnroll returns the identity to dial with: the active one on
// disk when it pins opts.ServerKey (or no key was given, i.e. a plain
// restart), otherwise a fresh enrollment. An install token given over
// an identity whose certificate has expired enrolls afresh too, with
// opts.ReenrollExpired: that is how an agent offline for longer than
// its certificate's lifetime recovers (re-running the install command).
func loadOrEnroll(ctx context.Context, root string, opts BootstrapV2Options) (*Identity, error) {
	id, err := LoadActiveIdentity(root)
	if err == nil && (opts.ServerKey == "" || id.PinsServerKey(opts.ServerKey)) {
		notAfter, expired := IdentityExpired(root, time.Now())
		if !expired || opts.PAT == "" || !opts.ReenrollExpired {
			return id, nil
		}
		fresh, err := enrollAndPersist(ctx, opts)
		if err != nil {
			return nil, fmt.Errorf("%w at %s; re-enrollment with the install token failed: %w",
				ErrCertificateExpired, notAfter.UTC().Format(time.RFC3339), err)
		}
		return fresh, nil
	}
	if err != nil && !errors.Is(err, ErrIdentityNotFound) {
		return nil, fmt.Errorf("agent: BootstrapV2 load identity: %w", err)
	}
	return enrollAndPersist(ctx, opts)
}

// enrollAndPersist handles the "no usable identity on disk" branch:
// POST the PAT + CSR sealed to the pinned server key, then save the
// cert + key + CA and the server trust into the subdir keyed by the
// response's CA fingerprint.
func enrollAndPersist(ctx context.Context, opts BootstrapV2Options) (*Identity, error) {
	if opts.PAT == "" {
		return nil, errors.New("agent: BootstrapV2: no identity on disk and no PAT; cannot enroll")
	}
	if opts.ServerKey == "" {
		return nil, ErrNoServerKey
	}
	if opts.EnrollURL == "" {
		return nil, errors.New("agent: BootstrapV2: EnrollURL required when enrolling")
	}
	serverKey, err := link.ParseServerKey(opts.ServerKey)
	if err != nil {
		return nil, fmt.Errorf("agent: BootstrapV2: --server-key: %w", err)
	}
	tlsCfg, err := OuterTLSConfig(opts.TLSCAPEM)
	if err != nil {
		return nil, err
	}
	// Capture a warm system snapshot once so the enrollment record
	// carries hardware / OS / network details. The server persists
	// these into the hosts row; future on-demand refreshes go via
	// the SysInfo RPC.
	snap := CollectSysInfo(ctx)
	snap.AgentSupport = opts.AgentSupport
	var client *http.Client
	if opts.Reach != nil {
		client = &http.Client{Timeout: enrollTimeout, Transport: opts.Reach.Transport(tlsCfg)}
	}
	res, err := Enroll(ctx, EnrollOptions{
		HTTPClient:      client,
		ServerURL:       opts.EnrollURL,
		PAT:             opts.PAT,
		Hostname:        opts.Hostname,
		MachineID:       opts.MachineID,
		BuildVersion:    opts.BuildVersion,
		BuildCommit:     opts.BuildCommit,
		BuildDate:       opts.BuildDate,
		ProtocolVersion: opts.ProtocolVersion,
		ServerKey:       serverKey,
		TLSConfig:       tlsCfg,
		SysInfo:         snap,
	})
	if err != nil {
		return nil, err
	}
	id, err := persistEnrollment(opts, res)
	if err == nil && opts.OnEnrolled != nil {
		opts.OnEnrolled()
	}
	return id, err
}

// persistEnrollment writes a fresh enrollment to disk and points the
// active pointer at it.
func persistEnrollment(opts BootstrapV2Options, res *EnrollResult) (*Identity, error) {
	fp, err := CAFingerprint(res.Identity.CAPEM)
	if err != nil {
		return nil, fmt.Errorf("agent: BootstrapV2 enroll: response CA fingerprint: %w", err)
	}
	sub := IdentitySubdir(opts.IdentityDir, fp)
	if err := SaveIdentity(sub, res.PrivateKey, res.Identity.CertPEM, res.Identity.CAPEM); err != nil {
		return nil, fmt.Errorf("agent: BootstrapV2 persist identity: %w", err)
	}
	// A re-enrollment without an extra CA must not keep trusting the
	// previous install's.
	if err := os.Remove(filepath.Join(sub, tlsCAFileName)); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("agent: BootstrapV2 clear TLS CA: %w", err)
	}
	keys := []string{strings.TrimSpace(opts.ServerKey)}
	if err := SaveServerTrust(sub, keys, opts.TLSCAPEM); err != nil {
		return nil, fmt.Errorf("agent: BootstrapV2 persist server trust: %w", err)
	}
	if err := WriteActive(opts.IdentityDir, fp); err != nil {
		return nil, fmt.Errorf("agent: BootstrapV2 update active pointer: %w", err)
	}
	id := res.Identity
	id.ServerKeys = keys
	id.TLSCAPEM = opts.TLSCAPEM
	id.Dir = sub
	return &id, nil
}

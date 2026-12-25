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

// BootstrapV2Options is what BootstrapV2 needs. IdentityDir and ServerURL are
// required; the rest is for an install.
//
// ServerKey is the server's Noise key from the install command. An identity on
// disk that does not pin it belongs to another server, so the agent enrolls
// again. At a restart it is empty, and the stored key applies. TLSCAPEM is one
// more CA for HTTPS; empty at a restart means the stored one.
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
	// ReenrollRefused does the same for a certificate that the server refuses
	// for good. Only for the first connect of the install command: a container
	// that starts again with its token must not undo a revocation.
	ReenrollRefused bool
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

	// AgentSupport is the plugin-runtime advertisement sent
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

// BootstrapV2 connects the agent. It moves an identity of the old layout into
// the directory of its CA, and enrolls with the PAT unless there is an
// identity that pins the server's key. Then it dials ServerURL with TLS and,
// inside, the Noise XK handshake with the agent's certificate.
//
// The caller closes the session.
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
	if errors.Is(err, link.ErrLinkDenied) && opts.ReenrollRefused && opts.PAT != "" {
		log.L.Warn("agent: the server refuses the certificate that is here; enrolling anew with the install token", "error", err)
		if id, err = enrollAndPersist(ctx, opts); err != nil {
			return nil, fmt.Errorf("agent: BootstrapV2 enroll anew: %w", err)
		}
		sess, err = dialLink(ctx, id, opts)
	}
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

// loadOrEnroll returns the identity on disk when it pins opts.ServerKey, or no
// key was given (a restart), and otherwise enrolls. With opts.ReenrollExpired
// it also enrolls when the certificate has expired, which is how the install
// command recovers an agent that was offline for too long.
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
	eopts, err := EnrollOptionsOf(ctx, opts)
	if err != nil {
		return nil, err
	}
	if opts.Reach != nil {
		eopts.HTTPClient = &http.Client{Timeout: enrollTimeout, Transport: opts.Reach.Transport(eopts.TLSConfig)}
	}
	res, err := Enroll(ctx, eopts)
	if err != nil {
		return nil, err
	}
	id, err := PersistEnrollment(opts, res)
	if err == nil && opts.OnEnrolled != nil {
		opts.OnEnrolled()
	}
	return id, err
}

// EnrollOptionsOf is what opts say about enrolling, with a snapshot of this
// host that the server keeps: a refresh later is the SysInfo RPC.
func EnrollOptionsOf(ctx context.Context, opts BootstrapV2Options) (EnrollOptions, error) {
	serverKey, err := link.ParseServerKey(opts.ServerKey)
	if err != nil {
		return EnrollOptions{}, fmt.Errorf("agent: BootstrapV2: --server-key: %w", err)
	}
	tlsCfg, err := OuterTLSConfig(opts.TLSCAPEM)
	if err != nil {
		return EnrollOptions{}, err
	}
	snap := CollectSysInfo(ctx)
	snap.AgentSupport = opts.AgentSupport
	return EnrollOptions{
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
	}, nil
}

// PersistEnrollment writes a fresh enrollment to disk and points the
// active pointer at it.
func PersistEnrollment(opts BootstrapV2Options, res *EnrollResult) (*Identity, error) {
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

package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// EnrollOptions carries the inputs needed for a single POST to
// /api/v1/agents/enroll.
//
// The request travels as a Noise NK message sealed to ServerKey (the
// server static key pinned by the install command), and the response
// must authenticate under the same key. TLSConfig only governs the
// outer HTTPS hop, which may end at a TLS-terminating proxy: neither
// the PAT nor the issued certificate is readable there, and a proxy
// cannot substitute its own response.
//
// HTTPClient is an optional override so tests can inject a stub
// server's client — production callers leave it nil and get a
// freshly-built client with a 30s timeout.
type EnrollOptions struct {
	ServerURL  string
	PAT        string
	Hostname   string
	MachineID  string
	TLSConfig  *tls.Config
	HTTPClient *http.Client

	// ServerKey is the pinned server static public key (32 bytes).
	ServerKey []byte
	// ServerHost is the hostname bound into the sealed request; empty
	// means the host of ServerURL.
	ServerHost string

	// Build identity, sourced from pkg/version. All optional; the
	// server treats them as advisory display fields.
	BuildVersion string // semver
	BuildCommit  string // short git SHA
	BuildDate    string // RFC3339

	// Wire-protocol version this binary speaks. Sourced from
	// internal/link.ProtocolVersion. Zero means the agent didn't
	// advertise a version (pre-versioning binary); the server may
	// treat that as v1 for compatibility decisions.
	ProtocolVersion uint32

	// SysInfo is an optional agent-collected system snapshot the
	// server persists on the hosts row so the Web UI has something
	// to show even when the agent is offline. Nil → server stores
	// only the legacy hostname / machine_id fields.
	SysInfo *v2pb.SysInfoResponse
}

// EnrollResult is what Enroll returns on success: the freshly-
// minted identity material ready to hand to SaveIdentity, plus the
// server-reported agent/project identifiers and cert expiry.
// Distinct from the v1 in-band EnrollmentResult in enrollment.go.
type EnrollResult struct {
	Identity  Identity
	AgentID   string
	ProjectID string
	ExpiresAt time.Time
	// PrivateKey is also stored inside Identity.PrivateKey; exposed
	// here as a convenience so callers that only want the key don't
	// have to reach through the struct.
	PrivateKey ed25519.PrivateKey
}

// ErrEnrollBadResponse is returned when the server replies with an
// HTTP status that isn't a well-defined enroll outcome. Included in
// the error chain so callers can distinguish "network / server
// problem" from "PAT is invalid".
var ErrEnrollBadResponse = errors.New("agent: enroll: unexpected server response")

// Enroll performs one PAT-authenticated enrollment. It builds a
// fresh Ed25519 keypair + CSR, sends the protobuf request, parses
// the response, and returns everything SaveIdentity needs.
//
// On any non-2xx HTTP status we surface the status code and body so
// operators can see exactly what the server said (PAT rejected,
// PKI misconfigured, etc.) without having to turn on server-side
// trace logging.
func Enroll(ctx context.Context, opts EnrollOptions) (*EnrollResult, error) {
	if opts.ServerURL == "" {
		return nil, errors.New("agent: Enroll: ServerURL required")
	}
	if opts.PAT == "" {
		return nil, errors.New("agent: Enroll: PAT required")
	}
	if len(opts.ServerKey) == 0 {
		return nil, errors.New("agent: Enroll: pinned ServerKey required")
	}

	csrPEM, priv, err := GenerateCSR()
	if err != nil {
		return nil, fmt.Errorf("agent: Enroll generate CSR: %w", err)
	}

	enrollReq := &v2pb.EnrollRequest{
		Pat:             opts.PAT,
		CsrPem:          csrPEM,
		Hostname:        opts.Hostname,
		MachineId:       opts.MachineID,
		BuildVersion:    opts.BuildVersion,
		BuildCommit:     opts.BuildCommit,
		BuildDate:       opts.BuildDate,
		ProtocolVersion: opts.ProtocolVersion,
	}
	if s := opts.SysInfo; s != nil {
		// Server persists these as advisory fields on the hosts row.
		// Match only the stable subset so the server doesn't have to
		// validate dynamic metrics it won't use.
		enrollReq.Os = s.Os
		enrollReq.Arch = s.Arch
		enrollReq.Platform = s.Platform
		enrollReq.PlatformFamily = s.PlatformFamily
		enrollReq.PlatformVersion = s.PlatformVersion
		enrollReq.KernelVersion = s.KernelVersion
		enrollReq.NumCpu = s.NumCpu
		enrollReq.MemTotal = s.MemTotal
		enrollReq.CpuModel = s.CpuModel
		enrollReq.CurrentUser = s.CurrentUser
		enrollReq.Timezone = s.Timezone
		enrollReq.PrimaryIp = s.PrimaryIp
		enrollReq.PrimaryMac = s.PrimaryMac
		enrollReq.BootTimeUnix = s.BootTimeUnix
		enrollReq.MachineType = s.MachineType
		enrollReq.ChassisType = s.ChassisType
		enrollReq.ProductVendor = s.ProductVendor
		enrollReq.ProductName = s.ProductName
		enrollReq.BiosVendor = s.BiosVendor
		enrollReq.BiosVersion = s.BiosVersion
		enrollReq.AgentSupport = s.AgentSupport
	}
	reqBody, err := proto.Marshal(enrollReq)
	if err != nil {
		return nil, fmt.Errorf("agent: Enroll marshal request: %w", err)
	}
	respBody, err := postSealedEnroll(ctx, opts, reqBody)
	if err != nil {
		return nil, err
	}

	var parsed v2pb.EnrollResponse
	if err := proto.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("agent: Enroll parse response: %w", err)
	}
	if parsed.AgentId == "" || len(parsed.CertPem) == 0 || len(parsed.CaPem) == 0 {
		return nil, fmt.Errorf("%w: response missing agent_id / cert_pem / ca_pem",
			ErrEnrollBadResponse)
	}

	return &EnrollResult{
		Identity: Identity{
			PrivateKey: priv,
			CertPEM:    parsed.CertPem,
			CAPEM:      parsed.CaPem,
		},
		PrivateKey: priv,
		AgentID:    parsed.AgentId,
		ProjectID:  parsed.ProjectId,
		ExpiresAt:  time.Unix(parsed.CertExpiresUnix, 0),
	}, nil
}

// postSealedEnroll seals reqBody to the pinned server key, POSTs it,
// and returns the authenticated, decrypted response payload.
func postSealedEnroll(ctx context.Context, opts EnrollOptions, reqBody []byte) ([]byte, error) {
	endpoint := opts.ServerURL + "/api/v1/agents/enroll"
	host := opts.ServerHost
	if host == "" {
		u, err := url.Parse(opts.ServerURL)
		if err != nil {
			return nil, fmt.Errorf("agent: Enroll parse server URL: %w", err)
		}
		host = u.Hostname()
	}
	sealed, opener, err := link.SealEnrollRequest(opts.ServerKey, host, reqBody)
	if err != nil {
		return nil, fmt.Errorf("agent: Enroll seal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(sealed))
	if err != nil {
		return nil, fmt.Errorf("agent: Enroll build request: %w", err)
	}
	req.Header.Set("Content-Type", link.ContentTypeEnroll)

	resp, err := enrollHTTPClient(opts).Do(req)
	if err != nil {
		return nil, fmt.Errorf("agent: Enroll POST %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if err != nil {
		return nil, fmt.Errorf("agent: Enroll read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		// Error bodies are short plaintext messages from the server
		// (or whatever sits in front of it); they are unauthenticated
		// and only ever logged.
		return nil, fmt.Errorf("%w: status %d: %s",
			ErrEnrollBadResponse, resp.StatusCode, bytes.TrimSpace(respBody))
	}
	payload, err := opener.Open(respBody)
	if err != nil {
		return nil, fmt.Errorf("agent: Enroll: %w", err)
	}
	return payload, nil
}

const enrollTimeout = 30 * time.Second

// enrollHTTPClient returns opts.HTTPClient or a fresh client using
// opts.TLSConfig (system roots when nil).
func enrollHTTPClient(opts EnrollOptions) *http.Client {
	if opts.HTTPClient != nil {
		return opts.HTTPClient
	}
	tlsCfg := opts.TLSConfig
	if tlsCfg == nil {
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{ALPNAgent}}
	}
	return &http.Client{
		Timeout: enrollTimeout,
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: tlsCfg,
		},
	}
}

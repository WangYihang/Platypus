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

// EnrollOptions is the input of Enroll. The request is a Noise NK message
// sealed to ServerKey, and the answer must come from that key. TLSConfig is
// only for the HTTPS around it, which may end at a proxy: that reads neither
// the PAT nor the certificate and cannot answer itself.
//
// HTTPClient is for tests; nil is a client with a timeout of 30 s.
type EnrollOptions struct {
	ServerURL  string
	PAT        string
	Hostname   string
	MachineID  string
	TLSConfig  *tls.Config
	HTTPClient *http.Client
	// Send, when set, carries the sealed request in place of HTTPS (#680).
	Send func(ctx context.Context, sealed []byte) (status int, body []byte, err error)
	// CSR and PrivateKey belong together, to ask once more for the same
	// certificate. Without them there is a new key.
	CSR        []byte
	PrivateKey ed25519.PrivateKey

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

// EnrollResult is what Enroll returns: the identity for SaveIdentity, the ids
// that the server assigned, and when the certificate expires.
type EnrollResult struct {
	Identity  Identity
	AgentID   string
	ProjectID string
	ExpiresAt time.Time
	// PrivateKey is also stored inside Identity.PrivateKey; exposed
	// here as a convenience so callers that only want the key don't
	// have to reach through the struct.
	PrivateKey ed25519.PrivateKey
	// ServerEndpoint (host:port) and TLSCAPEM are said to a host with a join
	// key, which may have come through another one and know neither.
	ServerEndpoint string
	TLSCAPEM       []byte
}

// ErrEnrollBadResponse is returned when the server replies with an
// HTTP status that isn't a well-defined enroll outcome. Included in
// the error chain so callers can distinguish "network / server
// problem" from "PAT is invalid".
var ErrEnrollBadResponse = errors.New("agent: enroll: unexpected server response")

// EnrollRefused is an answer that is no success. Its text is not
// authenticated.
type EnrollRefused struct {
	Status int
	Text   string
}

func (e *EnrollRefused) Error() string {
	return fmt.Sprintf("%v: status %d: %s", ErrEnrollBadResponse, e.Status, e.Text)
}

func (e *EnrollRefused) Unwrap() error { return ErrEnrollBadResponse }

// Enroll enrolls once with a PAT, for a new key, and returns what SaveIdentity
// needs. The error for another status than 2xx has the status and the body, so
// that an operator sees what the server said.
func Enroll(ctx context.Context, opts EnrollOptions) (*EnrollResult, error) {
	if opts.ServerURL == "" && opts.Send == nil {
		return nil, errors.New("agent: Enroll: ServerURL required")
	}
	if opts.PAT == "" {
		return nil, errors.New("agent: Enroll: PAT required")
	}
	if len(opts.ServerKey) == 0 {
		return nil, errors.New("agent: Enroll: pinned ServerKey required")
	}

	csrPEM, priv := opts.CSR, opts.PrivateKey
	if len(csrPEM) == 0 {
		var err error
		if csrPEM, priv, err = GenerateCSR(); err != nil {
			return nil, fmt.Errorf("agent: Enroll generate CSR: %w", err)
		}
	}

	enrollReq := &v2pb.EnrollRequest{
		Pat:             opts.PAT,
		CsrPem:          csrPEM,
		Hostname:        opts.Hostname,
		MachineId:       opts.MachineID,
		TokenMachineId:  MachineID(),
		Hardware:        MachineHardware(ctx),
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

		ServerEndpoint: parsed.ServerEndpoint,
		TLSCAPEM:       []byte(parsed.TlsCaPem),
	}, nil
}

// postSealedEnroll seals reqBody to the pinned server key, sends it,
// and returns the authenticated, decrypted response payload.
func postSealedEnroll(ctx context.Context, opts EnrollOptions, reqBody []byte) ([]byte, error) {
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
	send := opts.Send
	if send == nil {
		client := enrollHTTPClient(opts)
		send = func(ctx context.Context, sealed []byte) (int, []byte, error) {
			return PostEnroll(ctx, client, opts.ServerURL, sealed)
		}
	}
	status, respBody, err := send(ctx, sealed)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		// Error bodies are short plaintext messages from the server
		// (or whatever sits in front of it); they are unauthenticated
		// and only ever logged.
		return nil, &EnrollRefused{Status: status, Text: string(bytes.TrimSpace(respBody))}
	}
	payload, err := opener.Open(respBody)
	if err != nil {
		return nil, fmt.Errorf("agent: Enroll: %w", err)
	}
	return payload, nil
}

// PostEnroll sends a sealed request to the server at serverURL
// (https://host:port), and returns what it answers.
func PostEnroll(ctx context.Context, client *http.Client, serverURL string, sealed []byte) (status int, body []byte, err error) {
	endpoint := serverURL + "/api/v1/agents/enroll"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(sealed))
	if err != nil {
		return 0, nil, fmt.Errorf("agent: Enroll build request: %w", err)
	}
	req.Header.Set("Content-Type", link.ContentTypeEnroll)
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("agent: Enroll POST %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if err != nil {
		return 0, nil, fmt.Errorf("agent: Enroll read response: %w", err)
	}
	return resp.StatusCode, body, nil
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

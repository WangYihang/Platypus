package core

import (
	"context"
	"crypto/subtle"
	"errors"
	"strings"

	"github.com/WangYihang/Platypus/internal/enrollment"
)

// enrollSvc is the singleton enrollment.Service used by the
// distributor's install-token → PAT hand-off. Set once by
// SetEnrollment during bootstrap.
var enrollSvc *enrollment.Service

// SetEnrollment wires the enrollment service into this package.
// Safe to call before any request hits the distributor because
// main() runs both before starting the HTTP server.
func SetEnrollment(svc *enrollment.Service) { enrollSvc = svc }

// InstallTrust is what install scripts and bundles hand the agent so
// it can find and authenticate this server.
type InstallTrust struct {
	// ServerKey returns the server's primary link key in
	// install-command form (link.EncodeServerKey). Agents pin it and
	// authenticate the server by it, end to end, whatever TLS
	// terminates in between.
	ServerKey func(ctx context.Context) (string, error)
	// TLSCAPEM is a CA that the agent trusts for HTTPS besides the system's:
	// for a server that has a certificate of the project's CA or a self-signed
	// one. Empty with a public certificate.
	TLSCAPEM string
}

var installTrust InstallTrust

// SetInstallTrust wires the install-time trust material. Called once
// by main before the HTTP server starts.
func SetInstallTrust(t InstallTrust) { installTrust = t }

// TLSCAPEM is the certificate (PEM) a client has to trust besides the
// system roots, or ""; see InstallTrust.
func TLSCAPEM() string { return installTrust.TLSCAPEM }

var (
	bootstrapInstallToken    string
	bootstrapInstallEndpoint func(context.Context) string
)

// SetBootstrapInstall configures the operator-provisioned enrollment
// token (--bootstrap-enrollment-token) as a directly usable install
// script token. The existing /api/v1/install/<token> endpoint renders
// a script for it without consuming a download token or minting a new
// PAT.
func SetBootstrapInstall(token string, serverEndpoint func(context.Context) string) {
	bootstrapInstallToken = strings.TrimSpace(token)
	bootstrapInstallEndpoint = serverEndpoint
}

func resolveBootstrapInstall(ctx context.Context, raw string) (*enrollment.ConsumeResult, bool) {
	token := strings.TrimSpace(raw)
	if bootstrapInstallToken == "" || bootstrapInstallEndpoint == nil {
		return nil, false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(bootstrapInstallToken)) != 1 {
		return nil, false
	}
	return &enrollment.ConsumeResult{
		Outcome:        "success",
		ServerEndpoint: bootstrapInstallEndpoint(ctx),
		PATPlaintext:   token,
	}, true
}

// InstallServerKey returns the primary server link key in
// install-command form, for UIs that print install commands.
func InstallServerKey(ctx context.Context) (string, error) {
	pins, err := resolveInstallPins(ctx)
	return pins.ServerKey, err
}

// InstallTLSCA returns the extra outer-TLS trust anchor install
// commands carry ("" when agents need only the system roots).
func InstallTLSCA() string { return installTrust.TLSCAPEM }

// installPins is InstallTrust resolved for one install response.
type installPins struct {
	ServerKey string
	TLSCAPEM  string
}

func resolveInstallPins(ctx context.Context) (installPins, error) {
	if installTrust.ServerKey == nil {
		return installPins{}, errors.New("server link key not configured")
	}
	key, err := installTrust.ServerKey(ctx)
	if err != nil {
		return installPins{}, err
	}
	return installPins{ServerKey: key, TLSCAPEM: installTrust.TLSCAPEM}, nil
}

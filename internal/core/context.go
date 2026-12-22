package core

import (
	"context"
	"crypto/subtle"
	"errors"
	"strings"

	"github.com/WangYihang/Platypus/internal/app"
	"github.com/WangYihang/Platypus/internal/enrollment"
)

// Ctx is the process-wide application container, set by main()
// exactly once via CreateContext(). Callers that need the
// database, session registry, or notify fan-out reach for this.
//
// The v1 agent machinery that used to hang off Ctx (AgentClient
// maps, EnvelopeQueue, etc.) is gone; Ctx survives only because
// the distributor + some REST handlers still stash cross-cutting
// state here rather than threading it through every call.
var Ctx *app.App

// CreateContext is the one-time initialiser main() calls during
// bootstrap. No-op today — App.New already returns a live object;
// this entry point stays so call sites read cleanly and because
// future wiring (lifecycle hooks, backgrounding jobs) will need a
// place to land.
func CreateContext() {}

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
	// TLSCAPEM, when set, is an extra trust anchor the agent adds to
	// the system roots for the outer HTTPS hop: set when the server
	// terminates TLS itself with a certificate the system roots don't
	// cover (the project-CA-issued default leaf, or a self-signed
	// one). Empty means the agent trusts the system roots only (a
	// public certificate on the server or on the proxy in front).
	TLSCAPEM string
}

var installTrust InstallTrust

// SetInstallTrust wires the install-time trust material. Called once
// by main before the HTTP server starts.
func SetInstallTrust(t InstallTrust) { installTrust = t }

// TLSCAPEM is the certificate (PEM) a client has to trust besides the
// system roots, or ""; see InstallTrust.
func TLSCAPEM() string { return installTrust.TLSCAPEM }

var bootstrapInstallToken, bootstrapInstallEndpoint string

// SetBootstrapInstall configures the operator-provisioned enrollment
// token (--bootstrap-enrollment-token) as a directly usable install
// script token. The existing /api/v1/install/<token> endpoint renders
// a script for it without consuming a download token or minting a new
// PAT.
func SetBootstrapInstall(token, serverEndpoint string) {
	bootstrapInstallToken = strings.TrimSpace(token)
	bootstrapInstallEndpoint = strings.TrimSpace(serverEndpoint)
}

func resolveBootstrapInstall(raw string) (*enrollment.ConsumeResult, bool) {
	token := strings.TrimSpace(raw)
	if bootstrapInstallToken == "" || bootstrapInstallEndpoint == "" {
		return nil, false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(bootstrapInstallToken)) != 1 {
		return nil, false
	}
	return &enrollment.ConsumeResult{
		Outcome:        "success",
		ServerEndpoint: bootstrapInstallEndpoint,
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

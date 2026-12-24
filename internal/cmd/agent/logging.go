package agent

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/logship"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/pkg/version"
)

// setupLogging installs the agent logger: JSON (or text, per
// --log-format) on w, with every line also offered to the log
// shipper, which forwards what the server's level asks for. It
// returns the logger and the shipper.
func setupLogging(w io.Writer, format, hostname string) (*slog.Logger, *logship.Shipper) {
	shipper := logship.New(logship.Options{})
	log.SetHandler(shipper.Handler(agentIDHandler{log.NewHandler(w, format)}))
	// log.L (used by all internal/agent library code) gets stable
	// per-process fields up-front. agentIDHandler adds agent_id once we've
	// loaded / enrolled an Identity — until then logs render without
	// it but at least carry service+hostname so cross-host log
	// aggregation can still bucket lines.
	log.SetBaseFields(
		"service", "platypus-agent",
		"hostname", hostname,
		"build_version", version.Version,
		"build_commit", version.Commit,
	)
	slog.SetDefault(log.L)
	return log.L, shipper
}

// logAgentID is the ID of the enrolled agent for the log, nil before there
// is one. A new enrollment while the agent runs changes it.
var logAgentID atomic.Pointer[string]

// agentIDHandler adds logAgentID to every line. The lines for the server go
// without it: the server knows whose they are.
type agentIDHandler struct{ slog.Handler }

func (h agentIDHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := logAgentID.Load(); id != nil {
		r = r.Clone()
		r.AddAttrs(slog.String("agent_id", *id))
	}
	return h.Handler.Handle(ctx, r)
}

func (h agentIDHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return agentIDHandler{h.Handler.WithAttrs(attrs)}
}

func (h agentIDHandler) WithGroup(name string) slog.Handler {
	return agentIDHandler{h.Handler.WithGroup(name)}
}

// startLogShipping forwards the shipper's buffer over link until the
// returned function is called (when the link ends). Lines still
// buffered then go out on the next link.
func startLogShipping(ctx context.Context, link logship.Opener, shipper *logship.Shipper) func() {
	return whileLinked(ctx, "log forwarding", func(ctx context.Context) error { return shipper.Serve(ctx, link) })
}

// enrolledCert is the certificate of the active identity under identityDir,
// nil when there is none.
func enrolledCert(identityDir string) *x509.Certificate {
	id, err := agent.LoadActiveIdentity(identityDir)
	if err != nil {
		return nil
	}
	block, _ := pem.Decode(id.CertPEM)
	if block == nil {
		return nil
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil
	}
	return cert
}

// promoteAgentID puts the ID of the enrolled agent into every log line; a
// fresh install has none until its first link.
func promoteAgentID(identityDir string) {
	if cert := enrolledCert(identityDir); cert != nil {
		if agentID := agentIDFromURIs(cert.URIs); agentID != "" {
			logAgentID.Store(&agentID)
		}
	}
}

// agentIDFromURIs extracts the agent_id encoded in the cert's
// "platypus://agent/<id>" URI SAN. Mirrors the server-side
// parseAgentSANs but trimmed to the single field the agent-side log
// base needs. Returns "" when no matching SAN is present (older
// fixtures, malformed certs).
func agentIDFromURIs(uris []*url.URL) string {
	for _, u := range uris {
		if u == nil || u.Scheme != "platypus" || u.Host != "agent" {
			continue
		}
		return strings.TrimPrefix(u.Path, "/")
	}
	return ""
}

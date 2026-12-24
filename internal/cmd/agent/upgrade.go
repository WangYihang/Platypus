package agent

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/pkg/options"
	"github.com/WangYihang/Platypus/pkg/version"
)

// upgradeHandler is the handler of runner, nil without one.
func upgradeHandler(runner *agent.UpgradeRunner) agent.UpgradeHandler {
	if runner == nil {
		return nil
	}
	return runner.Handle
}

// newUpgradeRunner returns what upgrades the agent, nil when this
// binary cannot do them safely: it has no signing key, or its own path is
// unknown. Both are logged once at the start, and the server gets
// "unsupported_type".
func newUpgradeRunner(logger *slog.Logger, opts *options.Options, distributorBaseURL string, tlsCAPEM []byte, installedBin string) *agent.UpgradeRunner {
	if agent.SigningPublicKey == "" {
		logger.Warn("self-upgrade disabled: AGENT_SIGNING_PUBKEY not baked into this build (build with -ldflags '-X github.com/WangYihang/Platypus/internal/agent.SigningPublicKey=<base64-pubkey>')")
		return nil
	}
	// A bootstrap-started agent runs from a temp file it deleted;
	// upgrades replace its installed copy, the one the reboot command
	// runs.
	binPath := installedBin
	if binPath == "" {
		var err error
		binPath, err = agent.ResolveBinaryPath()
		if err != nil || binPath == "" {
			logger.Warn("self-upgrade disabled: cannot resolve own binary path",
				slog.String("error", fmt.Sprintf("%v", err)))
			return nil
		}
	}
	return &agent.UpgradeRunner{
		DistributorBaseURL:  distributorBaseURL,
		HTTPClient:          newDistributorHTTPClient(logger, tlsCAPEM),
		SigningPublicKeyB64: agent.SigningPublicKey,
		BinaryPath:          binPath,
		Restart:             restartFn(opts, binPath),
		CurrentVersion:      version.Version,
	}
}

// newDistributorHTTPClient returns the client for downloads of an upgrade. It
// trusts the system roots and the extra CA, so that any proxy may end TLS:
// what is downloaded is authenticated by the signature of the manifest. The
// timeout is long for slow links.
func newDistributorHTTPClient(logger *slog.Logger, tlsCAPEM []byte) *http.Client {
	tlsCfg, err := agent.OuterTLSConfig(tlsCAPEM)
	if err != nil {
		logger.Warn("self-upgrade: ignoring unusable extra TLS CA; using system roots",
			slog.String("error", err.Error()))
		tlsCfg, _ = agent.OuterTLSConfig(nil)
	}
	return &http.Client{
		Timeout: 30 * time.Minute, // as long as the server gives a slow link
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: tlsCfg,
		},
	}
}

package server

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// logStartupDefaults says which values a bare `platypus-server` picked
// for itself, so the operator can pin them before going further.
func logStartupDefaults(cfg *config.Options) {
	if cfg.ExternalAddrDefaulted() {
		log.L.Warn("external_addr_defaulted",
			"external_addr", cfg.ExternalAddr,
			"hint", "agents and install links use this address; set --external-addr (PLATYPUS_EXTERNAL_ADDR) to the name or IP agents should reach",
		)
	}
	if cfg.KEKDefaulted() {
		log.L.Warn("ca_kek_in_data_dir",
			"path", cfg.CAKEKFile,
			"hint", "the CA key-encryption-key sits next to the database it protects; for production move it off the data volume and set --ca-kek-file (platypus-server install does this)",
		)
	}
}

// handleBootstrapSecret makes the one-shot first-admin secret reachable
// while no user exists, and removes it afterwards.
//
// The secret is never logged: whoever reads the server log (journald,
// docker logs, a log pipeline) could replay it. It is written to
// <data-dir>/bootstrap.secret (0600) and, when stderr is a terminal,
// printed there as a ready-to-open bootstrap URL. The URL carries the
// secret in its fragment, which browsers never send to the server.
func handleBootstrapSecret(ctx context.Context, cfg *config.Options, db *storage.DB, secret string) {
	path := bootstrapSecretPath(cfg)
	if n, _ := db.Users().Count(ctx); n > 0 {
		// Tidy up a leftover from an earlier first run.
		removeBootstrapSecret(cfg)
		return
	}
	if err := os.WriteFile(path, []byte(secret+"\n"), 0o600); err != nil {
		log.L.Warn("bootstrap_secret_write_failed",
			"path", path,
			"error", err.Error(),
			"hint", "first-run admin bootstrap will be unreachable until this is resolved",
		)
		return
	}
	log.L.Info("bootstrap_secret_written",
		"path", path,
		"bootstrap_url", BootstrapURL(cfg.ExternalAddr, ""),
		"hint", "open the URL and paste the secret from this file to create the first admin; it stops working once one exists",
	)
	if isTerminal(os.Stderr) {
		printBootstrapBanner(os.Stderr, cfg.ExternalAddr, secret, path)
	}
}

// bootstrapSecretPath is where the first-run secret is written.
func bootstrapSecretPath(cfg *config.Options) string {
	return filepath.Join(cfg.DataDir, "bootstrap.secret")
}

// removeBootstrapSecret deletes the first-run secret file: once the
// first admin exists it opens nothing, and it should not linger in
// backups. Bootstrap calls it right after it succeeds; startup calls
// it when a user already exists.
func removeBootstrapSecret(cfg *config.Options) {
	path := bootstrapSecretPath(cfg)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		log.L.Warn("bootstrap_secret_cleanup_failed", "path", path, "error", err.Error())
	}
}

// BootstrapURL is the web UI address; with a secret it pre-fills the
// first-admin form (#bootstrap=<secret>).
func BootstrapURL(externalAddr, secret string) string {
	u := url.URL{Scheme: "https", Host: externalAddr, Path: "/"}
	if secret != "" {
		u.Fragment = "bootstrap=" + secret
	}
	return u.String()
}

func printBootstrapBanner(w io.Writer, externalAddr, secret, path string) {
	_, _ = fmt.Fprintf(w, `
  Platypus is running. Create the first admin:

    %s

  (one-time link; the secret is also in %s)

`, BootstrapURL(externalAddr, secret), path)
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// linkKeyCmd is `platypus-server link-key ...`: inspect and rotate the
// server's agent-link static key. See docs/agent-link.md.
type linkKeyCmd struct {
	Show   struct{} `cmd:"" default:"1" help:"List the server link keys and their state."`
	Rotate struct{} `cmd:"" help:"Make a new primary key. The previous primary stays accepted, and connecting agents learn the new key, until 'link-key retire'."`
	Retire struct{} `cmd:"" help:"Stop accepting every non-primary key. Agents that have not connected since the rotation must be reinstalled."`
}

// setupLinkKeys makes sure the server has a primary link key (created
// on first start) and logs it. Exits the process when the key store
// is unusable: neither enrollment nor the agent link can work then.
func setupLinkKeys(ctx context.Context, db *storage.DB) *linkkey.Store {
	store := linkkey.New(db)
	key, err := store.Ensure(ctx)
	if err != nil {
		log.Error("server link key: %v", err)
		os.Exit(1)
	}
	log.L.Info("server_link_key",
		"key_id", key.ID.String(),
		"public_key", key.Encoded(),
		"hint", "agents pin this key at install; rotate with `platypus-server link-key rotate`",
	)
	return store
}

// agentHostAllowlist returns the predicate for the hostname agents
// bind into the link and enrollment handshakes: the host of
// --external-addr, the loopback names, and every --agent-hostname.
func agentHostAllowlist(cfg *config.Options) func(string) bool {
	allowed := map[string]struct{}{}
	for _, h := range append([]string{cfg.ExternalAddr, "localhost", "127.0.0.1", "::1"}, cfg.AgentHostnames...) {
		if n := link.NormalizeHost(h); n != "" {
			allowed[n] = struct{}{}
		}
	}
	return func(host string) bool {
		_, ok := allowed[link.NormalizeHost(host)]
		return ok
	}
}

// runSubcommand runs the one-shot commands. ok is false for "serve".
func runSubcommand(cli *serverCLI, command string) (code int, ok bool) {
	cfg := &cli.Options
	switch {
	case command == "install":
		return runInstall(cfg, cli.Install, os.Stdout), true
	case command == "config print":
		return runConfigPrint(cfg), true
	case command == "healthcheck":
		return runHealthcheck(cfg, cli.Health, os.Stderr), true
	case command == "pre-stop":
		return runPreStop(cli.PreStop), true
	case command == "objects migrate":
		return runObjects(cfg, cli.Objects.Migrate, os.Stdout), true
	case strings.HasPrefix(command, "link-key"):
		return runLinkKey(cfg, strings.TrimSpace(strings.TrimPrefix(command, "link-key")), os.Stdout), true
	case command == "db migrate-to-postgres":
		return runDBMigrate(cli.DB.MigrateToPostgres, os.Stdout), true
	}
	return 0, false
}

// runLinkKey implements `platypus-server link-key show|rotate|retire`
// against the configured data dir and returns the exit code.
func runLinkKey(cfg *config.Options, sub string, out io.Writer) int {
	db, err := storage.OpenURL(cfg.DatabaseDSN())
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: open database:", err)
		return 1
	}
	defer db.Close()
	if err := configureKEK(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: key-encryption-key:", err)
		return 1
	}
	if err := linkKeyAction(context.Background(), linkkey.New(db), sub, out); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server:", err)
		return 1
	}
	return 0
}

// linkKeyAction performs one link-key subcommand and prints the
// resulting key table.
func linkKeyAction(ctx context.Context, store *linkkey.Store, sub string, out io.Writer) error {
	switch sub {
	case "rotate":
		key, err := store.Rotate(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "New primary key %s. A running server uses it from the next handshake and in new install commands.\nOnce every agent has reconnected (and so learned the new key), run `platypus-server link-key retire`.\n\n", key.ID)
	case "retire":
		n, err := store.Retire(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Retired %d key(s).\n\n", n)
	default:
		if _, err := store.Ensure(ctx); err != nil {
			return err
		}
	}
	keys, err := store.List(ctx)
	if err != nil {
		return err
	}
	printLinkKeys(out, keys)
	return nil
}

func printLinkKeys(out io.Writer, keys []linkkey.Key) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "KEY ID\tSTATE\tCREATED\tPUBLIC KEY")
	for _, k := range keys {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", k.ID, k.State, k.CreatedAt.Format(time.RFC3339), k.Encoded())
	}
	_ = tw.Flush()
}

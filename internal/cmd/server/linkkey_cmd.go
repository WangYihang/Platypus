package server

import (
	"context"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
	"time"

	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/server"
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

// runLinkKey implements `platypus-server link-key show|rotate|retire`
// against the configured data dir and returns the exit code.
func runLinkKey(cfg *config.Options, sub string, out io.Writer) int {
	db, err := storage.OpenURL(cfg.DatabaseDSN())
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: open database:", err)
		return 1
	}
	defer db.Close()
	if err := server.ConfigureKEK(cfg); err != nil {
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

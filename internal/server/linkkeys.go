package server

import (
	"context"
	"os"
	"slices"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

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

// ownHostnames returns the predicate for the names that always mean this
// server, whatever its addresses: the loopback ones and every --agent-hostname.
func ownHostnames(cfg *config.Options) func(string) bool {
	own := map[string]bool{}
	for _, h := range append([]string{"localhost", "127.0.0.1", "::1"}, cfg.AgentHostnames...) {
		if n := link.NormalizeHost(h); n != "" {
			own[n] = true
		}
	}
	return func(host string) bool { return own[link.NormalizeHost(host)] }
}

// agentHostAllowlist returns the predicate for the hostname agents
// bind into the link and enrollment handshakes: the server's own names and the
// hosts of addresses, which may change.
func agentHostAllowlist(own func(string) bool, addresses func(context.Context) []string) func(string) bool {
	return func(host string) bool {
		return own(host) || slices.ContainsFunc(addresses(context.Background()), func(a string) bool { return link.NormalizeHost(a) == link.NormalizeHost(host) })
	}
}

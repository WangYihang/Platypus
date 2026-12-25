package agent

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/join"
	"github.com/WangYihang/Platypus/internal/agent/ways"
	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/pkg/options"
)

// joinKeyFile, in the identity directory, is the join key of a service that
// was installed with one. The agent deletes it when it has joined.
const joinKeyFile = "join-key"

// readJoinKey returns the join key that an install or a command left for the
// agent, else that of opts; nil if there is none.
func readJoinKey(opts *options.Options, identityDir string) (*joinkey.Key, error) {
	text, from := opts.JoinKey, ""
	path := opts.JoinKeyFile
	if left := filepath.Join(identityDir, joinKeyFile); opts.Token == "" && !byHand(opts) && fileExists(left) {
		text, path = "", left // newer than what starts the agent
	}
	if text == "" {
		if path == "" && opts.Token == "" {
			path = filepath.Join(identityDir, joinKeyFile)
		}
		if path == "" {
			return nil, nil
		}
		b, err := os.ReadFile(path) //nolint:gosec // G304: the operator's or the agent's own
		if errors.Is(err, fs.ErrNotExist) && opts.JoinKeyFile == "" {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("join key: %w", err)
		}
		text, from = string(b), " in "+path
	}
	key, err := joinkey.Parse(strings.TrimSpace(text))
	if err != nil {
		return nil, fmt.Errorf("join key%s: %w", from, err)
	}
	return key, nil
}

// byHand reports whether opts is what somebody asks for now, not an ordinary start.
func byHand(opts *options.Options) bool { return opts.Join || opts.Service == "install" }

func givesJoinKey(opts *options.Options) bool { return opts.JoinKey != "" || opts.JoinKeyFile != "" }

// useServerOf sets the server of opts to that in key, if opts names none and
// key has one. At an ordinary start a key in a file may be older than what this
// host was told since: its address is then tried after all that are known.
func useServerOf(opts *options.Options, key *joinkey.Key, identityDir string) {
	if opts.JoinKey == "" && !byHand(opts) && len(readServers(identityDir)) > 0 {
		opts.LastServer = key.Server
		return
	}
	if host, port, err := splitBundleHostPort(key.Server); serverOf(opts) == "" && err == nil {
		opts.RemoteHost, opts.RemotePort = host, port
	}
}

// joinFirst gives this host an identity with its join key, if it has one and
// no good identity. It goes on until that works or ctx ends.
func joinFirst(ctx context.Context, logger *slog.Logger, opts *options.Options, identityDir string) error {
	_, expired := agent.IdentityExpired(identityDir, time.Now())
	has := agent.HasPersistedIdentity(identityDir)
	key, err := readJoinKey(opts, identityDir)
	if key != nil {
		opts.ServerKey = "" // the identity has that of the join key
	}
	if has && !expired {
		if err == nil && key != nil { // it may be gone, or be another one by now
			joinedBefore(logger, opts, identityDir, key)
		}
		return forgetJoinKey(identityDir)
	}
	if has && errors.Is(err, fs.ErrNotExist) {
		logger.Warn("the certificate of this host has expired and its join key is gone; run platypus-agent join with a new key", slog.String("error", err.Error()))
		return nil // and stay, so that the command finds it
	}
	if err != nil || key == nil {
		return err
	}
	server := serverOf(opts)
	if expired {
		logger.Warn("the certificate of this host has expired; it joins anew with the join key")
	}
	logger.Info("this host joins with a join key", slog.Bool("server_known", server+key.Server != ""), slog.Int("host_addresses", len(key.Addrs)))
	bootstrap := bootstrapOptions(opts, identityDir)
	err = join.Run(ctx, join.Options{
		Key: key, Enroll: bootstrap, Server: server, Log: logger,
		Keep: func(server, through string) error { return keepWay(identityDir, server, through) },
	})
	if err != nil {
		return err
	}
	return forgetJoinKey(identityDir)
}

// joinedBefore takes the server's address from key, if it is of the server of
// this host.
func joinedBefore(logger *slog.Logger, opts *options.Options, identityDir string, key *joinkey.Key) {
	id, err := agent.LoadActiveIdentity(identityDir)
	if err != nil {
		return
	}
	if id.PinsServerKey(key.ServerKey) {
		useServerOf(opts, key, identityDir)
		return
	}
	logger.Warn("the join key is of another server; this host stays with the one that it joined. To move it, delete its data directory",
		slog.String("data_dir", identityDir))
}

// keepWay writes down where the server is and the host that this one came
// through, in place of all addresses known before: they may be of another server.
func keepWay(identityDir, server, through string) error {
	if err := os.MkdirAll(identityDir, 0o700); err != nil {
		return err
	}
	for _, name := range []string{serversFile, serverAddrFile} {
		if err := writeFileAtomic0600(filepath.Join(identityDir, name), []byte(server)); err != nil {
			return err
		}
	}
	return ways.Prepare(identityDir, through)
}

// leaveJoinKey leaves the join key of opts for a service with its data in
// identityDir, and tells whether the service has to join: installing must not
// fail because nobody answers just now.
func leaveJoinKey(opts *options.Options, identityDir string) (bool, error) {
	if !givesJoinKey(opts) {
		return false, nil
	}
	if _, expired := agent.IdentityExpired(identityDir, time.Now()); agent.HasPersistedIdentity(identityDir) && !expired {
		return false, nil
	}
	key, err := joinKeyWithServer(opts, identityDir)
	if err != nil {
		return false, err
	}
	return true, writeFileAtomic0600(filepath.Join(identityDir, joinKeyFile), []byte(key.Text()))
}

// joinKeyWithServer is the join key of opts with the address given beside it,
// for an agent that has no such option.
func joinKeyWithServer(opts *options.Options, identityDir string) (*joinkey.Key, error) {
	key, err := readJoinKey(opts, identityDir)
	if err == nil && serverOf(opts) != "" {
		key.Server = serverOf(opts)
	}
	return key, err
}

func forgetJoinKey(identityDir string) error {
	if err := os.Remove(filepath.Join(identityDir, joinKeyFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete the join key: %w", err)
	}
	return nil
}

// readyIdentity migrates an identity of the first versions, or joins if this
// host has a join key and no identity. It is false if the agent was stopped
// meanwhile, and does not return after another error.
func readyIdentity(ctx context.Context, logger *slog.Logger, opts *options.Options, identityDir string) bool {
	if err := agent.MigrateLegacyIdentity(identityDir); err != nil {
		logger.Warn("migrate legacy identity", slog.String("error", err.Error()))
	}
	joining, joined := context.WithCancel(ctx)
	go watchNewServer(joining, logger, opts, &serverAddrs{dir: identityDir, logger: logger, list: readServers(identityDir)},
		func() (func(), bool) { return func() {}, true }, restartSelf(opts, ""))
	err := joinFirst(ctx, logger, opts, identityDir)
	joined()
	if err != nil && ctx.Err() == nil {
		printUsage(err)
		os.Exit(1)
	}
	if err != nil {
		logger.Info("agent stopped")
	}
	return err == nil
}

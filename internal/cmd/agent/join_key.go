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

// readJoinKey returns the join key of opts, or of an install before; nil if
// there is none.
func readJoinKey(opts *options.Options, identityDir string) (*joinkey.Key, error) {
	text, from := opts.JoinKey, ""
	if text == "" {
		path := opts.JoinKeyFile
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
		// The key may be gone, or be another one by now.
		if id, loadErr := agent.LoadActiveIdentity(identityDir); err == nil && key != nil && loadErr == nil && !id.PinsServerKey(key.ServerKey) {
			logger.Warn("the join key is of another server; this host stays with the one that it joined. To move it, delete its data directory",
				slog.String("data_dir", identityDir))
		}
		return forgetJoinKey(identityDir)
	}
	if err != nil || key == nil {
		return err
	}
	server := ""
	if opts.RemoteHost != "" {
		server = fmt.Sprintf("%s:%d", opts.RemoteHost, opts.RemotePort)
	}
	if expired {
		logger.Warn("the certificate of this host has expired; it joins anew with the join key")
	}
	logger.Info("this host joins with a join key", slog.Bool("server_known", server+key.Server != ""), slog.Int("host_addresses", len(key.Addrs)))
	bootstrap := bootstrapOptions(opts, identityDir)
	err = join.Run(ctx, join.Options{
		Key: key, Enroll: bootstrap, Server: server, Log: logger,
		Keep: func(server, through string) error {
			if err := os.MkdirAll(identityDir, 0o700); err != nil {
				return err
			}
			if err := writeFileAtomic0600(filepath.Join(identityDir, serverAddrFile), []byte(server)); err != nil {
				return err
			}
			return ways.Prepare(identityDir, through)
		},
	})
	if err != nil {
		return err
	}
	return forgetJoinKey(identityDir)
}

// leaveJoinKey leaves the join key of opts for a service with its data in
// identityDir, and tells whether the service has to join: installing must not
// fail because nobody answers just now.
func leaveJoinKey(opts *options.Options, identityDir string) (bool, error) {
	if opts.JoinKey == "" && opts.JoinKeyFile == "" {
		return false, nil
	}
	if _, expired := agent.IdentityExpired(identityDir, time.Now()); agent.HasPersistedIdentity(identityDir) && !expired {
		return false, nil
	}
	key, err := readJoinKey(opts, identityDir)
	if err != nil {
		return false, err
	}
	if opts.RemoteHost != "" { // given here, and the service has no such option
		key.Server = fmt.Sprintf("%s:%d", opts.RemoteHost, opts.RemotePort)
	}
	return true, writeFileAtomic0600(filepath.Join(identityDir, joinKeyFile), []byte(key.Text()))
}

func forgetJoinKey(identityDir string) error {
	if err := os.Remove(filepath.Join(identityDir, joinKeyFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete the join key: %w", err)
	}
	return nil
}

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/pkg/options"
)

// The install command, run on a host whose agent belongs to the same server,
// gives that agent the address and ends. Whoever can write the data directory
// is the agent's user or root, and could as well replace the agent.

const (
	// newServerFile, in the identity directory, is for the running agent, which
	// deletes it when it has it.
	newServerFile = "new-server"
	handOverPoll  = 500 * time.Millisecond
	// handOverWait is how long an agent has to take it. One that does not is
	// older than this.
	handOverWait = 4 * time.Second
	// linkWait is how long the result is waited for.
	linkWait = 20 * time.Second
)

// newServer is what newServerFile has.
type newServer struct {
	Address  string `json:"address"`
	TLSCAPEM []byte `json:"tls_ca,omitempty"`
	// JoinKey is for an agent that has no good identity.
	JoinKey string `json:"join_key,omitempty"`

	newCA bool // TLSCAPEM was not known
}

// news reports whether the agent, which uses the address now, has to start again for s.
func (s newServer) news(now string) bool {
	return s.JoinKey != "" || s.Address != "" && (s.newCA || !link.SameEndpoint(s.Address, now))
}

// forSameServer returns opts with what is in its install bundle or join key, and
// whether it names the server that the agent of dir belongs to. A join key may
// have no address.
func forSameServer(opts *options.Options, dir string) (options.Options, bool) {
	o := *opts
	if givesJoinKey(&o) {
		key, err := readJoinKey(&o, dir)
		if err != nil {
			return o, false
		}
		o.ServerKey = key.ServerKey
		useServerOf(&o, key, dir)
	} else if expandInstallBundle(&o) != nil || o.ServerKey == "" || serverOf(&o) == "" {
		return o, false
	}
	return o, !enrolls(&o, dir)
}

// handKey gives the join key of opts to the agent that runs in dir and waits
// without a good identity: its certificate has expired, or it tries with a key
// that has ended. That agent stays the one that runs here. It is false if there
// is none, or if it did not take the key.
func handKey(opts *options.Options, dir string) bool {
	if !givesJoinKey(opts) || hasGoodIdentity(dir) || !runsIn(dir) {
		return false
	}
	key, err := joinKeyWithServer(opts, dir)
	if err != nil {
		return false // the start says it
	}
	taken, err := handOver(newServer{JoinKey: key.Text()}, dir)
	// An agent older than this drops the key.
	if err != nil || !taken || !fileExists(filepath.Join(dir, joinKeyFile)) && !hasGoodIdentity(dir) {
		return false
	}
	fmt.Fprintf(os.Stderr, "platypus-agent: the agent that runs with the data directory %s joins with the key now.\n", dir)
	if waitUntil(linkWait, func() bool { return hasGoodIdentity(dir) }) {
		fmt.Fprintln(os.Stderr, "platypus-agent: it has joined.")
	} else {
		fmt.Fprintf(os.Stderr, "platypus-agent: it has not joined yet and goes on trying. Its log says why: %s\n", logOf(dir))
	}
	return true
}

// handOver gives s to the running agent of dir. It is false if the agent did
// not take it.
func handOver(s newServer, dir string) (bool, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return false, err
	}
	path := filepath.Join(dir, newServerFile)
	if err := writeFileAtomic0600(path, data); err != nil {
		return false, err
	}
	if waitUntil(handOverWait, func() bool { _, err := os.Stat(path); return errors.Is(err, fs.ErrNotExist) }) {
		return true, nil
	}
	// It may have been taken just now.
	return errors.Is(os.Remove(path), fs.ErrNotExist), nil
}

// waitLinked reports whether the agent of dir linked by addr in time.
func waitLinked(dir, addr string) bool {
	return waitUntil(linkWait, func() bool {
		last, err := os.ReadFile(filepath.Join(dir, serverAddrFile)) //nolint:gosec // G304: the agent's own directory
		return err == nil && link.SameEndpoint(string(last), addr)
	})
}

func waitUntil(most time.Duration, ok func() bool) bool {
	for deadline := time.Now().Add(most); ; time.Sleep(handOverPoll) {
		if ok() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// replaceable reports whether this process may take the place of the agent pid,
// which is too old to be given an address: one that the install command or cron
// started, and that nothing else would start again.
func replaceable(pid int) bool { return pid > 1 && startedDetached(pid) }

// takeNewServer returns what was handed over in dir, nothing if keysToo is false
// and it is a key, after it stored the key, or the CA with those of the identity.
func takeNewServer(logger *slog.Logger, dir string, keysToo bool) (s newServer) {
	path := filepath.Join(dir, newServerFile)
	data, err := os.ReadFile(path) //nolint:gosec // G304: the agent's own directory
	if err != nil {
		return newServer{}
	}
	if err := json.Unmarshal(data, &s); err != nil {
		logger.Warn("the new address of the server cannot be read", slog.String("error", err.Error()))
	} else if s.JoinKey != "" && !keysToo {
		return newServer{}
	} else if s.JoinKey != "" {
		if err := writeFileAtomic0600(filepath.Join(dir, joinKeyFile), []byte(s.JoinKey)); err != nil {
			logger.Warn("the new join key is not stored", slog.String("error", err.Error()))
			return newServer{}
		}
	} else if s.newCA = newTLSCA(dir, s.TLSCAPEM); !s.newCA {
		// Nothing to store.
	} else if err := agent.AddTLSCA(dir, s.TLSCAPEM); err != nil {
		logger.Warn("the CA of the new address is not stored", slog.String("error", err.Error()))
	}
	if err := os.Remove(path); err != nil { //nolint:gosec // G703: the agent's own directory
		logger.Warn("the file with the new address is not removed", slog.String("error", err.Error()))
		return newServer{} // or it would be taken again and again
	}
	return s
}

// watchNewServer makes the agent use an address or a key that is handed over, by
// restarting it: its CA, its link and what it carries for others all depend on
// it. hold keeps upgrades away meanwhile. Without restart it does nothing. The
// command "join" takes no other key, as it would start again with its own.
func watchNewServer(ctx context.Context, logger *slog.Logger, opts *options.Options, servers *serverAddrs, hold func() (func(), bool), restart func() error) {
	if restart == nil {
		return
	}
	t := time.NewTicker(handOverPoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if _, err := os.Stat(filepath.Join(servers.dir, newServerFile)); err != nil { //nolint:gosec // G703: the agent's own directory
			continue
		}
		release, ok := hold()
		if !ok {
			continue // it restarts after the upgrade, and takes it then
		}
		if s := takeNewServer(logger, servers.dir, !opts.Join); s.news(servers.current()) {
			restartWith(logger, servers, s, restart)
		}
		release()
	}
}

// newTLSCA reports whether caPEM is none of the CAs of the identity in dir.
func newTLSCA(dir string, caPEM []byte) bool {
	id, err := agent.LoadActiveIdentity(dir)
	return len(caPEM) > 0 && (err != nil || !bytes.Contains(id.TLSCAPEM, bytes.TrimSpace(caPEM)))
}

// restartWith starts the agent again with s.
func restartWith(logger *slog.Logger, servers *serverAddrs, s newServer, restart func() error) {
	if s.Address != "" {
		servers.prefer(s.Address)
	}
	logger.Info("starting again with what a command gave", slog.String("endpoint", s.Address), slog.Bool("join_key", s.JoinKey != ""))
	if err := restart(); err != nil {
		logger.Error("not started again; it is used from the next start", slog.String("error", err.Error()))
	}
}

// sayHandedOver tells who ran the install command what became of it.
func sayHandedOver(pid int, dir, addr, given string) {
	fmt.Fprintf(os.Stderr, "platypus-agent: this host already has an agent of this server (pid %d). It keeps its record and now uses the address %s.\n", pid, addr)
	if !waitLinked(dir, addr) {
		fmt.Fprintf(os.Stderr, "platypus-agent: it has not connected by that address yet and goes on trying. Its log says why: %s\n", logOf(dir))
		return
	}
	fmt.Fprintf(os.Stderr, "platypus-agent: it is connected. The %s was not used.\n", given)
}

// logOf is the log of the agent of dir, which a service has elsewhere.
func logOf(dir string) string {
	if path := filepath.Join(dir, serviceLogDir, "agent.log"); fileExists(path) {
		return path
	}
	return filepath.Join(dir, "agent.log")
}

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }

// given is by what opts would enroll.
func given(opts *options.Options) string {
	if givesJoinKey(opts) {
		return "join key"
	}
	return "install token"
}

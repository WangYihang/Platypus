package agent

import (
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

// handOver gives the running agent of dir the address in opts. It is false if
// the agent did not take it.
func handOver(opts *options.Options, dir string) (bool, error) {
	data, err := json.Marshal(newServer{Address: serverOf(opts), TLSCAPEM: opts.TLSCAPEM})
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

// takeNewServer returns the address handed over in dir, "" if there is none,
// after it added its CA to those of the identity.
func takeNewServer(logger *slog.Logger, dir string) string {
	path := filepath.Join(dir, newServerFile)
	data, err := os.ReadFile(path) //nolint:gosec // G304: the agent's own directory
	if err != nil {
		return ""
	}
	var s newServer
	if err := json.Unmarshal(data, &s); err != nil {
		logger.Warn("the new address of the server cannot be read", slog.String("error", err.Error()))
	} else if err := agent.AddTLSCA(dir, s.TLSCAPEM); err != nil {
		logger.Warn("the CA of the new address is not stored", slog.String("error", err.Error()))
	}
	if err := os.Remove(path); err != nil { //nolint:gosec // G703: the agent's own directory
		logger.Warn("the file with the new address is not removed", slog.String("error", err.Error()))
		return "" // or it would be taken again and again
	}
	return s.Address
}

// watchNewServer makes the agent use an address that is handed over, by
// restarting it: its CA, its link and what it carries for others all depend on
// it. hold keeps upgrades away meanwhile. Without restart it does nothing.
func watchNewServer(ctx context.Context, logger *slog.Logger, servers *serverAddrs, hold func() (func(), bool), restart func() error) {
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
		if addr := takeNewServer(logger, servers.dir); addr != "" {
			servers.prefer(addr)
			logger.Info("the server has a new address; starting again", slog.String("endpoint", addr))
			if err := restart(); err != nil {
				logger.Error("not started again; the new address is used from the next start", slog.String("error", err.Error()))
			}
		}
		release()
	}
}

// sayHandedOver tells who ran the install command what became of it.
func sayHandedOver(pid int, dir, addr, given string) {
	fmt.Fprintf(os.Stderr, "platypus-agent: this host already has an agent of this server (pid %d). It keeps its record and now uses the address %s.\n", pid, addr)
	if !waitLinked(dir, addr) {
		fmt.Fprintf(os.Stderr, "platypus-agent: it has not connected by that address yet and goes on trying. Its log says why: %s\n", filepath.Join(dir, "agent.log"))
		return
	}
	fmt.Fprintf(os.Stderr, "platypus-agent: it is connected. The %s was not used.\n", given)
}

// given is by what opts would enroll.
func given(opts *options.Options) string {
	if givesJoinKey(opts) {
		return "join key"
	}
	return "install token"
}

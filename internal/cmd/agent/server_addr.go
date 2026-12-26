package agent

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/pkg/options"
)

const (
	// serverAddrFile, in the identity directory, holds the HOST:PORT of the
	// server the agent last connected to, for agents older than serversFile.
	serverAddrFile = "server"
	// serversFile has every address of the server that is known, one per line,
	// the last good one first (docs/design/server-addresses.md).
	serversFile = "servers"
	// mostServers bounds the list. A server sends 20 at most.
	mostServers = 21
)

// serverAddrs are the addresses by which the agent looks for its server. It
// tries one after the other. It is safe for concurrent use.
type serverAddrs struct {
	dir    string
	logger *slog.Logger

	mu   sync.Mutex
	list []string // as in serversFile
	// heard is what another host uses, kept only once it led to the server.
	heard string
	at    int // the one in use, in list and then heard
}

// knownServers returns the addresses that opts and dir have, and sets that of
// opts to the first. An address that opts names and dir does not is new, and so
// the first; one that is known may just be an old setting. LastServer comes last. Before an enrollment
// only the one of opts counts: the others may be of another server.
func knownServers(logger *slog.Logger, opts *options.Options, dir string) *serverAddrs {
	s := &serverAddrs{dir: dir, logger: logger}
	named := serverOf(opts)
	if named == "" || !enrolls(opts, dir) {
		s.list = readServers(dir)
	}
	if named != "" && !hasServer(s.list, named) {
		s.list = slices.Insert(s.list, 0, named)
	}
	if last := opts.LastServer; link.CheckEndpoint(last) == nil && !hasServer(s.list, last) {
		s.list = append(s.list, last)
	}
	s.use(opts)
	return s
}

// enrolls reports whether the agent of opts will ask its server for a new
// identity.
func enrolls(opts *options.Options, dir string) bool {
	id, err := agent.LoadActiveIdentity(dir)
	if err != nil {
		return true
	}
	_, expired := agent.IdentityExpired(dir, time.Now())
	return opts.ServerKey != "" && !id.PinsServerKey(opts.ServerKey) || expired && (opts.Token != "" || givesJoinKey(opts))
}

func readServers(dir string) (list []string) {
	for _, name := range []string{serversFile, serverAddrFile} {
		data, _ := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // G304: the agent's own directory
		for addr := range strings.FieldsSeq(string(data)) {
			if link.CheckEndpoint(addr) == nil && !hasServer(list, addr) {
				list = append(list, addr)
			}
		}
	}
	return list[:min(len(list), mostServers)]
}

// use sets the server of opts to the address in use, and returns it.
func (s *serverAddrs) use(opts *options.Options) string {
	addr := s.current()
	if host, port, err := splitBundleHostPort(addr); err == nil {
		opts.RemoteHost, opts.RemotePort = host, port
	}
	return addr
}

func (s *serverAddrs) current() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentLocked()
}

func (s *serverAddrs) currentLocked() string {
	if all := s.all(); len(all) > 0 {
		return all[s.at%len(all)]
	}
	return ""
}

func (s *serverAddrs) all() []string {
	if s.heard == "" {
		return s.list
	}
	return append(slices.Clone(s.list), s.heard)
}

// failed goes on to the next address, unless the server answered at this one.
func (s *serverAddrs) failed(err error) {
	if errors.Is(err, link.ErrPendingApproval) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at++; s.at >= len(s.all()) {
		s.at = 0
	}
}

// linked puts the address in use first. It reports whether another was the
// first before.
func (s *serverAddrs) linked() (changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keep(append([]string{s.currentLocked()}, s.list...))
}

// hear takes the address that another host uses, to try it too.
func (s *serverAddrs) hear(addr string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if link.CheckEndpoint(addr) != nil || strings.ContainsAny(addr, " \t\r\n") || hasServer(s.list, addr) || s.at == len(s.list) && s.heard != "" {
		return
	}
	s.heard = addr
}

// told replaces the list by what the server says on the link. The address of
// the link stays, whatever it says.
func (s *serverAddrs) told(addrs []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keep(append([]string{s.currentLocked()}, addrs...))
}

// prefer puts addr first, for the next start.
func (s *serverAddrs) prefer(addr string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keep(append([]string{addr}, s.list...))
}

// keep makes list the addresses, without what is double or none, the first of
// it in use. s.mu is held.
func (s *serverAddrs) keep(list []string) (changed bool) {
	first := ""
	if len(s.list) > 0 {
		first = s.list[0]
	}
	var kept []string
	for _, addr := range list {
		if link.CheckEndpoint(addr) == nil && !strings.ContainsAny(addr, " \t\r\n") && !hasServer(kept, addr) && len(kept) < mostServers {
			kept = append(kept, addr)
		}
	}
	if len(kept) == 0 {
		return false
	}
	s.heard, s.at = "", 0
	if !slices.Equal(kept, readServers(s.dir)) {
		if err := writeFileAtomic0600(filepath.Join(s.dir, serversFile), []byte(strings.Join(kept, "\n")+"\n")); err != nil {
			s.logger.Warn("remember the addresses of the server", slog.String("error", err.Error()))
		}
	}
	s.list = kept
	return first != kept[0]
}

// serverOf is the HOST:PORT that opts names, or "".
func serverOf(opts *options.Options) string {
	if opts.RemoteHost == "" || opts.RemotePort == 0 {
		return ""
	}
	return opts.RemoteHost + ":" + strconv.Itoa(opts.RemotePort)
}

func hasServer(list []string, addr string) bool {
	return slices.ContainsFunc(list, func(a string) bool { return link.SameEndpoint(a, addr) })
}

// rememberLinked keeps the address of the link that was just made, also for the
// next start.
func rememberLinked(logger *slog.Logger, opts *options.Options, servers *serverAddrs) {
	rememberServer(logger, opts, servers.dir)
	if servers.linked() {
		persistRebootCommand(logger, opts)
	}
}

// rememberServer keeps the server the agent is connected to.
func rememberServer(logger *slog.Logger, opts *options.Options, identityDir string) {
	path := filepath.Join(identityDir, serverAddrFile)
	addr := serverOf(opts)
	if old, err := os.ReadFile(path); err == nil && string(old) == addr { //nolint:gosec // G304: the agent's own directory
		return
	}
	if err := writeFileAtomic0600(path, []byte(addr)); err != nil {
		logger.Warn("remember the server address", slog.String("error", err.Error()))
	}
}

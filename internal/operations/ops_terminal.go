package operations

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The interactive terminal (#441 batch 6) keeps its WebSocket bridge,
// recording and drain handling in the HTTP handler: that is transport
// work. What it needs from here is the decision and the resolution:
// may this caller open a shell on this host, which host is it, is its
// agent connected (here or, with several replicas, on the replica
// holding its link, #425). open_terminal answers that and hands back
// a Terminal, which opens the agent's process stream and nothing else.

// TerminalRequest names the host a terminal opens on and, optionally,
// the shell to run. An empty Shell takes the host's per-OS default.
type TerminalRequest struct {
	HostTarget
	// Shell is the command the PTY runs. Empty means the per-OS
	// default chain (see defaultShellChain). A caller value is taken
	// verbatim, validated by validateShell; it is not resolved against
	// what the host has, so a wrong path fails the open.
	Shell string `json:"shell,omitempty"`
}

func (r *TerminalRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// Terminal is an authorized handle on one host's interactive shell.
type Terminal struct {
	// Host is the resolved host; its ProjectID is the project the
	// call was authorized on.
	Host *storage.Host
	// Shells is the ordered list of shells to try: one entry when the
	// caller named a shell, otherwise the host's per-OS fallback chain
	// (bash then sh, and so on). OpenShell tries them in order.
	Shells []string
	sess   *link.Session
	links  *core.AgentLinkService
	caller Caller
	opened time.Time
	// shell is the command that actually started, set by the handler
	// so the shell.close row records it; empty until then.
	shell string
	*hostAccess
}

// Started records the shell the agent actually started, for the
// shell.close audit row.
func (t *Terminal) Started(shell string) { t.shell = shell }

// OpenShell opens the agent's process stream (a PTY running req), which
// ends with ctx. It is the only stream a terminal opens.
func (t *Terminal) OpenShell(ctx context.Context, req *v2pb.ProcessOpenRequest) (io.ReadWriteCloser, error) {
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, err
	}
	return t.sess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, meta, "terminal-"+t.Host.AgentID)
}

// Moving reports whether the host's agent link is being handed over
// by a draining server (#438), so a terminal it cut is told the
// connection moved.
func (t *Terminal) Moving() bool { return t.links.Moving(t.Host.AgentID) }

// displacedWait is how long Displaced waits for another replica's word:
// the broken stream may arrive before it.
const displacedWait = time.Second

// Displaced reports whether the agent link this terminal ran on ended
// because the agent connected again. Call it once the stream broke.
func (t *Terminal) Displaced() bool {
	deadline := time.Now().Add(displacedWait)
	for !t.links.WasDisplaced(t.Host.AgentID, t.sess.LinkSessionID()) {
		if !t.sess.Remote() || time.Now().After(deadline) {
			return false
		}
		time.Sleep(displacedWait / 20)
	}
	return true
}

// Closed writes the terminal's "shell.close" activity row: its
// lifetime since it was opened and, when runErr is a failure (not a
// cancellation or EOF), the error. The "shell.open" row is the
// operation's own.
func (t *Terminal) Closed(runErr error) {
	dur := time.Since(t.opened).Milliseconds()
	pid := t.Host.ProjectID
	in := activity.Input{
		ProjectID:  &pid,
		Category:   storage.CategorySession,
		Action:     "shell.close",
		TargetType: "agent",
		TargetID:   t.Host.AgentID,
		Outcome:    storage.OutcomeSuccess,
		DurationMs: &dur,
		At:         time.Now().UTC(),
	}
	if t.shell != "" {
		in.Meta = map[string]string{"shell": t.shell}
	}
	setActor(&in, &t.caller)
	if runErr != nil && !errors.Is(runErr, context.Canceled) && !errors.Is(runErr, io.EOF) {
		in.Outcome = storage.OutcomeError
		in.Error = runErr.Error()
	}
	activity.Record(in)
}

func (s *Service) registerTerminal() {
	s.OpenTerminal = define(s, Spec{
		Name: "open_terminal", Action: authz.HostsExec, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "shell.open"},
	}, s.openTerminal)
}

func (s *Service) openTerminal(_ context.Context, c *Call, req *TerminalRequest) (*Terminal, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	shells, err := resolveShells(req.Shell, c.Host.OS)
	if err != nil {
		return nil, err
	}
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	sess, ok := s.links.Get(agentID)
	if !ok {
		return nil, Errorf(apierror.CodeOffline, "agent %s not connected", agentID)
	}
	// The shell.open audit row records the shell the caller asked for,
	// or the head of the per-OS default chain. The handler records the
	// shell that actually started (which may be a fallback) on close.
	c.setMeta("shell", shells[0])
	return &Terminal{Host: c.Host, Shells: shells, sess: sess, links: s.links, caller: *c.Caller, opened: time.Now(), hostAccess: s.newHostAccess(c)}, nil
}

// resolveShells turns a caller-named shell (or "") and the host's OS
// into the ordered list of shells to try. A named shell is validated
// and used alone; an empty one takes the per-OS default chain.
func resolveShells(named, os string) ([]string, error) {
	if named == "" {
		return defaultShellChain(os), nil
	}
	if err := validateShell(named); err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "shell: %v", err)
	}
	return []string{named}, nil
}

// defaultShellChain is the per-OS list of shells a terminal tries in
// order when the caller names none. A host without the first (a
// BusyBox/Alpine box has no bash, a bare Windows image no PowerShell)
// falls back to the next, so a shell still opens. The agent's process
// allowlist still gates each one.
func defaultShellChain(os string) []string {
	switch strings.ToLower(strings.TrimSpace(os)) {
	case "windows":
		return []string{"powershell.exe", "cmd.exe"}
	case "darwin":
		// macOS defaults to zsh since Catalina; bash and sh remain.
		return []string{"/bin/zsh", "/bin/bash", "/bin/sh"}
	default:
		// Linux and the BSDs: bash when present, else POSIX sh, which
		// every such host has.
		return []string{"/bin/bash", "/bin/sh"}
	}
}

// validateShell rejects a caller-named shell that is empty, too long,
// or carries a control character. The agent runs it as argv[0] (not
// through a shell), so there is no quoting to escape; this only keeps
// obvious garbage and header-splitting bytes out of the command and
// the audit log. The agent's allowlist is the authorization gate.
func validateShell(s string) error {
	if s == "" {
		return errors.New("empty")
	}
	if len(s) > 256 {
		return errors.New("too long")
	}
	if s != strings.TrimSpace(s) {
		return errors.New("has leading or trailing space")
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return errors.New("has a control character")
		}
	}
	return nil
}

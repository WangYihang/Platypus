package operations

import (
	"context"
	"errors"
	"io"
	"math"
	"strings"
	"sync/atomic"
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

// The interactive terminal. The WebSocket, the recording and the drain are in
// the HTTP handler. open_terminal decides whether the caller may open a shell
// on this host and whether its agent is connected, and returns a Terminal,
// which opens the process stream and nothing else.

// TerminalRequest names the host a terminal opens on and, optionally,
// the shell to run. An empty Shell takes the host's per-OS default.
type TerminalRequest struct {
	HostTarget
	// Shell is the command the PTY runs. Empty means the per-OS
	// default chain (see defaultShellChain). A caller value is taken
	// verbatim, validated by validateShell; it is not resolved against
	// what the host has, so a wrong path fails the open.
	Shell string `json:"shell,omitempty"`
	// Container is the ID or the name of a container of the host, in which
	// the shell then runs.
	Container string `json:"container,omitempty"`
	// Keep: the shell goes on when the connection ends (kept_terminals.go).
	Keep bool `json:"keep,omitempty"`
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
	// Container is where the shell runs; nil is the host itself.
	Container *storage.Container
	hostLink
	// seat is who has the terminal now, or had it last.
	seat atomic.Pointer[Seat]
	// away: nobody has it now.
	away atomic.Bool
	// note writes the shell, and since when nobody has it, for the lists. Nil
	// if the terminal is not kept.
	note      func(shell string, detachedAt time.Time)
	noteTitle func(title string) // as note
	// as is as whom the shell runs, for as long as the terminal is open.
	as     authz.HostUser
	opened time.Time
	// shell is the command that actually started, set by the handler
	// so the shell.close row records it; empty until then.
	shell string
	// pid is the shell's on the host, 0 in a container.
	pid int64
	// recording is its id, once it began.
	recording string
	*hostAccess
}

// HostUser is the user of the host that the shell runs as, or "" for the
// agent's own.
func (t *Terminal) HostUser() string { return t.as.Name() }

// Started records the shell the agent actually started, for the
// shell.close audit row.
func (t *Terminal) Started(shell string) {
	t.shell = shell
	if t.note != nil {
		t.note(shell, time.Time{})
	}
}

// StartedAs notes the process of the shell on the host.
func (t *Terminal) StartedAs(pid int64) { t.pid = pid }

// Drop names the terminal to the agent for files that are dropped on it, nil in
// a container.
func (t *Terminal) Drop() *v2pb.DropPlaceRequest {
	if t.pid <= 0 || t.pid > math.MaxInt32 {
		return nil
	}
	return &v2pb.DropPlaceRequest{On: &v2pb.DropPlaceRequest_TerminalPid{TerminalPid: int32(t.pid)}}
}

// Recorded notes the recording for the shell.close row: its id, or "" if
// recording is off. A recording that cannot begin does not end the terminal, so
// that has a row of its own.
func (t *Terminal) Recorded(id string, err error) {
	t.recording = id
	if err == nil {
		return
	}
	unrecorded(t.row("shell.unrecorded"))
}

// unrecorded writes the row in, that a shell goes on without its recording.
func unrecorded(in activity.Input) {
	in.Outcome, in.Error = storage.OutcomeError, "the recording cannot be written"
	activity.Record(in)
}

// row is a row of the activity log about this terminal.
func (t *Terminal) row(action string) activity.Input {
	return sessionRow(t.Host, t.caller(), action, nil)
}

func sessionRow(host *storage.Host, caller *Caller, action string, meta map[string]any) activity.Input {
	in := activity.Input{
		ProjectID:  &host.ProjectID,
		Category:   storage.CategorySession,
		Action:     action,
		TargetType: "agent",
		TargetID:   host.AgentID,
		Outcome:    storage.OutcomeSuccess,
		At:         time.Now().UTC(),
	}
	if meta != nil {
		in.Meta = meta
	}
	setActor(&in, caller)
	return in
}

// Shared writes that the owner began to share the terminal, or stopped.
func (t *Terminal) Shared(on bool) {
	action := "shell.unshare"
	if on {
		action = "shell.share"
	}
	activity.Record(sessionRow(t.Host, t.caller(), action, map[string]any{"terminal": t.WorkID}))
}

// OpenShell opens the agent's process stream (a PTY running req), which
// ends with ctx. A terminal opens no other stream.
func (t *Terminal) OpenShell(ctx context.Context, req *v2pb.ProcessOpenRequest) (io.ReadWriteCloser, error) {
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, err
	}
	return core.Streams(t.sess, t.as).OpenContext(link.EndlessStream(ctx), v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, meta, "terminal-"+t.Host.AgentID)
}

// hostLink is the link to an agent that a terminal or a desktop runs on.
type hostLink struct {
	links   *core.AgentLinkService
	sess    *link.Session
	agentID string
}

// Moving reports whether the host's agent link is being handed over
// by a draining server, so what it cut is told the connection moved.
func (l *hostLink) Moving() bool { return l.links.Moving(l.agentID) }

// displacedWait is how long Displaced waits for another replica's word:
// the broken stream may arrive before it.
const displacedWait = time.Second

// Displaced reports whether the agent link ended because the agent connected
// again. Call it once the stream broke.
func (l *hostLink) Displaced() bool {
	deadline := time.Now().Add(displacedWait)
	for !l.links.WasDisplaced(l.agentID, l.sess.LinkSessionID()) {
		if !l.sess.Remote() || time.Now().After(deadline) {
			return false
		}
		time.Sleep(displacedWait / 20)
	}
	return true
}

// Closed writes the terminal's "shell.close" activity row: its
// lifetime since it was opened, why it ended and, when runErr is a failure (not
// a cancellation or EOF), the error. The "shell.open" row is the
// operation's own.
func (t *Terminal) Closed(why string, runErr error) {
	dur := time.Since(t.opened).Milliseconds()
	in := t.row("shell.close")
	in.DurationMs = &dur
	meta := map[string]any{}
	if t.shell != "" {
		meta["shell"], meta["recorded"], meta["recording_id"] = t.shell, t.recording != "", t.recording
	}
	if ct := t.Container; ct != nil {
		meta["container"], meta["container_id"], meta["image"], meta["runtime"] = ct.Name, ct.ID, ct.Image, ct.Runtime
	}
	if name := t.HostUser(); name != "" {
		meta["host_user"] = name
	}
	if why != "" {
		meta["why"] = why
	}
	if len(meta) > 0 {
		in.Meta = meta
	}
	if runErr != nil && !errors.Is(runErr, context.Canceled) && !errors.Is(runErr, io.EOF) {
		in.Outcome = storage.OutcomeError
		in.Error = runErr.Error()
	}
	activity.Record(in)
}

func (s *Service) registerTerminal() {
	s.OpenTerminal = define(s, Spec{
		Name: "open_terminal", ForTerminals: true, Action: authz.HostsExec, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "shell.open"},
	}, s.openTerminal)
}

func (s *Service) openTerminal(ctx context.Context, c *Call, req *TerminalRequest) (*Terminal, error) {
	agentID, err := needAgent(c)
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
	shells, err := resolveShells(req.Shell, c.Host.OS)
	if err != nil {
		return nil, err
	}
	var container *storage.Container
	if req.Container != "" {
		if container, err = s.terminalContainer(ctx, c, req.Container); err != nil {
			return nil, err
		}
		if req.Shell == "" {
			shells = []string{"bash", "sh"}
		}
	}
	if err := s.mayOpen(ctx, c, req.Keep); err != nil {
		return nil, err
	}
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	// The shell.open audit row records the shell the caller asked for,
	// or the head of the per-OS default chain. The handler records the
	// shell that actually started (which may be a fallback) on close.
	c.setMeta("shell", shells[0])
	t := &Terminal{Host: c.Host, Shells: shells, Container: container, hostLink: hostLink{s.links, sess, agentID}, as: c.hostAs(), opened: time.Now()}
	t.hostAccess = t.firstSeat(s.seat(c, storage.WorkTerminal))
	if req.Keep {
		s.keep(t)
	}
	return t, nil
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

package operations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// People's own ssh (docs/design/ssh-tools.md). The agent is the SSH server. It
// tells what the person starts and waits for the answer: here that is written
// into the activity log, and terminals are recorded.

const (
	// SSHAnyUser is the user in the SSH configuration of platypus-cli. It
	// stands for the one that the role names.
	SSHAnyUser = "platypus"
	// SSHOtherUser is what platypus-cli says when the person gave ssh another
	// one: which, only the agent hears. Servers that do not know this refuse it,
	// as no user has this name.
	SSHOtherUser = "another user"
	// sshReadyWait is how long the agent may take to begin.
	sshReadyWait = time.Minute
	// maxSSHWaiting is how many starts of one connection wait for their answer
	// at once. An agent does not come near it.
	maxSSHWaiting = 512
	maxSSHData    = 32 << 10
	// sshEndWait is how long the agent has, after the client left, to end what
	// runs, and to send what is still missing in the recordings.
	sshEndWait = 10 * time.Second
	// sshLeaveWait is how long a client takes to leave after the agent ended SSH
	// for it. If it stays, the connection broke off.
	sshLeaveWait = time.Second
)

// SSH is one SSH connection to a host.
type SSH struct {
	hostLink
	*hostAccess
	Host   *storage.Host
	hosts  *SSHHosts
	caller Caller
	as     authz.HostUser
	opened time.Time
	poke   poke

	stream io.ReadWriteCloser
	// user is as whom everything runs, as the agent says.
	user string
	// askUser: the person gave ssh a user that the agent has still to name.
	askUser bool

	sendMu sync.Mutex

	mu         sync.Mutex
	waiting    int
	recordings map[uint32]*recording.Session
	over       bool
}

// connect has the agent begin. named is the user that the person gave to ssh.
func (s *SSH) connect(ctx context.Context, named string) error {
	stream, err := core.Streams(s.sess, s.as).OpenContext(link.EndlessStream(ctx), v2pb.StreamType_STREAM_TYPE_SSH, nil, "ssh-"+s.agentID)
	if err != nil {
		return streamCut(ctx, err)
	}
	late := time.AfterFunc(sshReadyWait, func() { link.EndStream(stream) })
	var first v2pb.SshFrame
	err = link.ReadFrame(stream, &first)
	if inTime := late.Stop(); !inTime {
		return Errorf(apierror.CodeTimeout, "the agent did not answer in time")
	}
	if err == nil && first.GetReady() == nil {
		err = sshRefused(&first)
	}
	if refused := refusal(err); refused != nil {
		err = refused
	} else if _, known := errors.AsType[*Error](err); err != nil && !known {
		err = streamCut(ctx, err)
	}
	if err != nil {
		link.EndStream(stream)
		return err
	}
	s.stream, s.user = stream, first.GetReady().GetUser()
	if s.askUser = named == SSHOtherUser; s.askUser {
		return nil
	}
	if named != "" && named != SSHAnyUser && named != s.user {
		link.EndStream(stream)
		return Errorf(apierror.CodeInvalidArgument, "%s", s.notUser(named))
	}
	return nil
}

func (s *SSH) notUser(named string) string {
	named = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return unicode.ReplacementChar
		}
		return r
	}, named)
	return fmt.Sprintf("on this host you are %s, as your role decides, and not %s: leave out the user", s.user, TruncateForAudit(named, 64))
}

// wrongUser is why nothing may start as the user that the person gave, or "".
func (s *SSH) wrongUser(start *v2pb.SshStart) string {
	switch named := start.GetUser(); {
	case !s.askUser || named == SSHAnyUser || named != "" && named == s.user:
		return ""
	case start.User == nil:
		return "the agent of this host is too old to check the user that you gave: leave out the user, or upgrade the agent"
	default:
		return s.notUser(named)
	}
}

// sshRefused is why the agent did not begin: its StreamReject has other fields
// than an SshFrame.
func sshRefused(frame *v2pb.SshFrame) error {
	code, message := core.Rejected(frame)
	if code == "unsupported_type" {
		return Errorf(apierror.CodeNeedsAgentUpgrade, "%s", sshTooOld)
	}
	if message == "" {
		message = "the agent gave no answer that this server knows"
	}
	return Errorf(apierror.CodeUpstream, "%s", message)
}

// Drop ends a connection that Serve does not get.
func (s *SSH) Drop() { link.EndStream(s.stream) }

// Serve carries what the SSH client and the agent say to each other until
// either ends, or ctx, which comes from WatchAccess.
func (s *SSH) Serve(ctx context.Context, client io.ReadWriter) error {
	defer s.hosts.tunnels.watch(s.poke)()
	s.poke.ask() // what changed since it was opened had nobody to tell
	defer s.endRecordings()
	defer link.EndStream(s.stream)
	defer context.AfterFunc(ctx, func() { link.EndStream(s.stream) })()
	left := make(chan struct{})
	go func() {
		defer close(left)
		s.sendFrom(client)
	}()
	for {
		var f v2pb.SshFrame
		if err := link.ReadFrame(s.stream, &f); err != nil {
			select {
			case <-left:
				return nil
			case <-ctx.Done():
			case <-time.After(sshLeaveWait):
			}
			return streamCut(ctx, err)
		}
		switch p := f.GetPayload().(type) {
		case *v2pb.SshFrame_Data:
			// If the client is gone, the reading above knows it too.
			_, _ = client.Write(p.Data)
		case *v2pb.SshFrame_Start:
			if err := s.answer(p.Start); err != nil {
				return err
			}
		case *v2pb.SshFrame_Terminal:
			s.record(p.Terminal)
		case *v2pb.SshFrame_End:
			s.endRecording(p.End.GetId())
		}
	}
}

// sendFrom sends the agent what the client says, until either ends.
func (s *SSH) sendFrom(client io.Reader) {
	buf := make([]byte, maxSSHData)
	for {
		n, err := client.Read(buf)
		if n > 0 && s.send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_Data{Data: buf[:n]}}) != nil || err != nil {
			_ = s.stream.Close()
			time.AfterFunc(sshEndWait, func() { link.EndStream(s.stream) })
			return
		}
	}
}

func (s *SSH) send(f *v2pb.SshFrame) error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	return link.WriteFrame(s.stream, f)
}

// answer decides about a start beside the connection, as the agent may be
// sending, and would then not read the answer.
func (s *SSH) answer(start *v2pb.SshStart) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting >= maxSSHWaiting {
		return Errorf(apierror.CodeUpstream, "the agent starts too much at once")
	}
	s.waiting++
	go func() {
		a := s.decide(start)
		a.Id = start.GetId()
		_ = s.send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_Answer{Answer: a}})
		s.mu.Lock()
		defer s.mu.Unlock()
		s.waiting--
	}()
	return nil
}

// errStartOver is a terminal for which there is no connection any more.
var errStartOver = errors.New("the connection has ended, or the agent names two alike")

// decide writes what is about to start into the activity log, and begins the
// recording if it is on a terminal. It also starts if that cannot begin, as a
// terminal does, and has the same row then.
func (s *SSH) decide(start *v2pb.SshStart) *v2pb.SshAnswer {
	in := sessionRow(s.Host, &s.caller, "", nil)
	in.SessionID = s.WorkID
	meta := map[string]any{"host_user": s.user}
	if start.GetTerminal() {
		meta["terminal"] = true
	}
	switch start.GetKind() {
	case v2pb.SshStart_KIND_SHELL:
		in.Action = "ssh.shell"
		meta["shell"] = TruncateForAudit(start.GetText(), shortTextBytes)
	case v2pb.SshStart_KIND_COMMAND:
		in.Action, in.Category = "ssh.command", storage.CategoryCommand
		meta["command"] = TruncateForAudit(start.GetText(), shortTextBytes)
		if meta["command"] != start.GetText() {
			in.FullCommand = completeCommand(start.GetText(), nil)
		}
	case v2pb.SshStart_KIND_SFTP:
		in.Action = "ssh.files"
	case v2pb.SshStart_KIND_CONNECT:
		in.Action = "ssh.connect"
		meta["target"] = TruncateForAudit(start.GetText(), shortTextBytes)
	default:
		return &v2pb.SshAnswer{Refused: "this server does not know what that is: upgrade the server"}
	}
	in.Meta = meta
	answer := &v2pb.SshAnswer{Refused: s.wrongUser(start)}
	if answer.Refused != "" {
		in.Outcome, in.Error = storage.OutcomeError, answer.Refused
		activity.Record(in)
		return answer
	}
	if start.GetTerminal() {
		id, err := s.beginRecording(start)
		meta["recorded"], meta["recording_id"] = id != "", id
		answer.Record = id != ""
		switch {
		case errors.Is(err, errStartOver):
			answer.Refused = err.Error()
			in.Outcome, in.Error = storage.OutcomeError, answer.Refused
		case err != nil:
			log.L.Warn("recording_begin_failed", "agent_id", s.agentID, "error", err.Error())
			answer.Notice = "this session is not recorded: the server cannot write the recording"
			row := sessionRow(s.Host, &s.caller, "shell.unrecorded", map[string]any{"host_user": s.user})
			row.SessionID = s.WorkID
			defer unrecorded(row)
		}
	}
	activity.Record(in)
	return answer
}

// beginRecording returns the id of the recording, or "" if recording is off.
func (s *SSH) beginRecording(start *v2pb.SshStart) (id string, err error) {
	if !s.hosts.records() {
		return "", nil
	}
	rec, err := s.hosts.recs.Begin(context.Background(), recording.BeginInput{
		ProjectID: s.Host.ProjectID, HostID: s.Host.ID, AgentID: s.agentID,
		UserID: s.caller.UserID, Username: s.caller.Username, HostUser: s.as.Name(),
		Shell: TruncateForAudit(start.GetText(), shortTextBytes), Title: "ssh",
		Cols: start.GetCols(), Rows: start.GetRows(), StartedAt: time.Now().UTC(),
	})
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over || s.recordings[start.GetId()] != nil {
		rec.Finish(context.Background(), "")
		return "", errStartOver
	}
	s.recordings[start.GetId()] = rec
	return rec.ID(), nil
}

func (s *SSH) record(t *v2pb.SshTerminal) {
	s.mu.Lock()
	rec := s.recordings[t.GetId()]
	s.mu.Unlock()
	switch w := t.GetWhat().(type) {
	case *v2pb.SshTerminal_Output:
		rec.WriteOutput(w.Output)
	case *v2pb.SshTerminal_Input:
		rec.WriteInput(s.caller.Username, w.Input)
	case *v2pb.SshTerminal_Resize:
		rec.WriteResize(w.Resize.GetCols(), w.Resize.GetRows())
	}
}

// endRecording ends that of one terminal, if it has any.
func (s *SSH) endRecording(id uint32) {
	s.mu.Lock()
	rec := s.recordings[id]
	delete(s.recordings, id)
	s.mu.Unlock()
	rec.Finish(context.Background(), "") // nil-safe
}

func (s *SSH) endRecordings() {
	s.mu.Lock()
	s.over = true
	left := s.recordings
	s.recordings = nil
	s.mu.Unlock()
	for _, rec := range left {
		rec.Finish(context.Background(), "")
	}
}

// Closed writes the end of the connection into the activity log: how long it
// was open, and why it ended: reason, or err. The row "ssh.open" is the operation's own.
func (s *SSH) Closed(reason string, err error) {
	dur := time.Since(s.opened).Milliseconds()
	in := sessionRow(s.Host, &s.caller, "ssh.close", map[string]any{"host_user": s.user, "reason": reason})
	in.SessionID, in.DurationMs = s.WorkID, &dur
	if err != nil && reason == "" {
		in.Outcome, in.Error = storage.OutcomeError, strings.TrimSpace(err.Error())
	}
	activity.Record(in)
}

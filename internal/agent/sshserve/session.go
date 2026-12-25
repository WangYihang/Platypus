package sshserve

import (
	"io"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/WangYihang/Platypus/internal/agent/ptyproc"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// takenEnv is what a client may set in the environment, beside LC_*.
var takenEnv = []string{"LANG", "COLORTERM", "GIT_PROTOCOL"}

// maxEnv is how many of them.
const maxEnv = 100

// session is one shell, command or SFTP.
type session struct {
	server *server
	ch     ssh.Channel
	env    []string

	// The terminal the client asked for, before something runs on it.
	terminal   bool
	term       string
	cols, rows uint32

	began bool
	envs  int // set by the client
	run   *program
}

// program is what a session runs.
type program struct {
	cmd  *exec.Cmd
	pty  ptyproc.Session // nil without a terminal
	done chan struct{}
	// tell records the terminal, or is nil.
	tell func(*v2pb.SshTerminal)
}

func (s *session) serve(reqs <-chan *ssh.Request) {
	for r := range reqs {
		ok := s.request(r)
		if r.WantReply {
			_ = r.Reply(ok, nil)
		}
	}
	// The client closed it: nobody reads what the program writes.
	s.end()
}

// request does what the client asks. What takes longer, or may fail with a
// reason, goes on after the answer.
func (s *session) request(r *ssh.Request) bool {
	switch r.Type {
	case "env":
		var e struct{ Name, Value string }
		if ssh.Unmarshal(r.Payload, &e) != nil || !slices.Contains(takenEnv, e.Name) && !strings.HasPrefix(e.Name, "LC_") || s.envs == maxEnv {
			return false
		}
		s.envs++
		s.env = append(slices.Clip(s.env), e.Name+"="+e.Value)
		return true
	case "pty-req":
		var t struct {
			Term          string
			Cols, Rows    uint32
			Width, Height uint32
			Modes         string
		}
		if ssh.Unmarshal(r.Payload, &t) != nil || s.began {
			return false
		}
		s.terminal, s.term, s.cols, s.rows = true, t.Term, t.Cols, t.Rows
		return true
	case "window-change":
		var w struct{ Cols, Rows, Width, Height uint32 }
		if ssh.Unmarshal(r.Payload, &w) != nil || s.run == nil || s.run.pty == nil {
			return false
		}
		if s.run.tell != nil {
			s.run.tell(&v2pb.SshTerminal{What: &v2pb.SshTerminal_Resize{Resize: &v2pb.WindowSize{Cols: w.Cols, Rows: w.Rows}}})
		}
		return s.run.pty.Resize(cells(w.Cols), cells(w.Rows)) == nil
	case "signal":
		var g struct{ Name string }
		return ssh.Unmarshal(r.Payload, &g) == nil && s.run != nil && sendSignal(s.run.cmd, g.Name)
	case "shell", "exec", "subsystem":
		return s.begin(r)
	}
	return false
}

// begin starts what the session is for, once.
func (s *session) begin(r *ssh.Request) bool {
	start := &v2pb.SshStart{Kind: v2pb.SshStart_KIND_SHELL, Text: shell()}
	if r.Type != "shell" {
		var c struct{ Text string }
		if ssh.Unmarshal(r.Payload, &c) != nil {
			return false
		}
		switch {
		case r.Type == "exec":
			start.Kind, start.Text = v2pb.SshStart_KIND_COMMAND, c.Text
		case c.Text == "sftp":
			start.Kind, start.Text = v2pb.SshStart_KIND_SFTP, ""
		default:
			return false
		}
	}
	if s.began {
		return false
	}
	s.began = true
	if start.Kind != v2pb.SshStart_KIND_SFTP && s.terminal {
		start.Terminal, start.Cols, start.Rows = true, s.cols, s.rows
	}
	// The client wants the answer before anything else.
	if r.WantReply {
		_ = r.Reply(true, nil)
		r.WantReply = false
	}
	answer, err := s.server.wire.ask(start)
	if err != nil {
		failed(s.ch, err)
		return true
	}
	if start.Kind == v2pb.SshStart_KIND_SFTP {
		go s.files(start.GetId())
		return true
	}
	if start.GetTerminal() && answer.GetNotice() != "" {
		_, _ = io.WriteString(s.ch.Stderr(), "Platypus: "+answer.GetNotice()+"\r\n")
	}
	if err := s.start(start, answer.GetRecord()); err != nil {
		s.server.wire.ended(start.GetId())
		failed(s.ch, err)
	}
	return true
}

// leftOpen is a channel that the SFTP server does not close, so that an exit
// code can follow: scp takes its absence for a failure.
type leftOpen struct{ io.ReadWriter }

func (leftOpen) Close() error { return nil }

func (s *session) files(id uint32) {
	defer s.server.wire.ended(id)
	// A relative path starts at the home, where this process is. Told so, the
	// SFTP server would take C:/x of Windows for a relative one.
	files, err := sftp.NewServer(leftOpen{s.ch})
	if err != nil {
		failed(s.ch, err)
		return
	}
	_ = files.Serve() // ends with the channel
	_ = files.Close()
	s.exit(0, "")
}

func (s *session) start(what *v2pb.SshStart, record bool) error {
	command := ""
	if what.GetKind() == v2pb.SshStart_KIND_COMMAND {
		command = what.GetText()
	}
	cmd, err := shellCommand(command)
	if err != nil {
		return err
	}
	cmd.Dir, cmd.Env = s.server.home, s.env
	p := &program{cmd: cmd, done: make(chan struct{})}
	if record {
		p.tell = func(t *v2pb.SshTerminal) {
			t.Id = what.GetId()
			_ = s.server.wire.send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_Terminal{Terminal: t}})
		}
	}
	wait := s.onPipes
	if what.GetTerminal() {
		wait = s.onTerminal
		if s.term != "" {
			cmd.Env = append(slices.Clip(cmd.Env), "TERM="+s.term)
		}
		if p.pty, err = ptyproc.Start(cmd, nil, cells(s.cols), cells(s.rows)); err != nil {
			return err
		}
		s.run = p
	} else {
		detach(cmd)
		in, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		cmd.Stdout, cmd.Stderr = s.ch, s.ch.Stderr()
		if err := cmd.Start(); err != nil {
			return err
		}
		s.run = p
		go func() { _, _ = io.Copy(in, s.ch); _ = in.Close() }()
	}
	known := s.server.began(s)
	go func() {
		code, signal := wait(p)
		close(p.done)
		s.server.finished(s)
		s.server.wire.ended(what.GetId())
		s.exit(code, signal)
	}()
	if !known {
		s.end() // the connection ended meanwhile
	}
	return nil
}

func (s *session) onPipes(p *program) (code int, signal string) {
	_ = p.cmd.Wait()
	return howEnded(p.cmd, p.cmd.ProcessState.ExitCode())
}

func (s *session) onTerminal(p *program) (code int, signal string) {
	copyTo := func(to io.Writer, from io.Reader, tell func([]byte)) {
		buf := make([]byte, 16<<10)
		for alive := true; ; {
			n, err := from.Read(buf)
			if n > 0 {
				if p.tell != nil {
					tell(buf[:n])
				}
				// It reads on without a reader: Windows closes a console
				// only once its output is read.
				if alive {
					_, werr := to.Write(buf[:n])
					alive = werr == nil
				}
			}
			if err != nil {
				return
			}
		}
	}
	go copyTo(p.pty, s.ch, func(b []byte) { p.tell(&v2pb.SshTerminal{What: &v2pb.SshTerminal_Input{Input: b}}) })
	read := make(chan struct{})
	go func() {
		defer close(read)
		copyTo(s.ch, p.pty, func(b []byte) { p.tell(&v2pb.SshTerminal{What: &v2pb.SshTerminal_Output{Output: b}}) })
	}()
	exit, _ := p.pty.Wait()
	_ = ptyproc.CloseAfterDrain(p.pty, read)
	<-read
	return howEnded(p.cmd, int(exit))
}

// exit tells the client how the program ended, and closes the session.
func (s *session) exit(code int, signal string) {
	if signal != "" {
		_, _ = s.ch.SendRequest("exit-signal", false, ssh.Marshal(struct {
			Name        string
			Core        bool
			Text, Langs string
		}{Name: signal}))
	} else {
		_, _ = s.ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{uint32(code)})) //nolint:gosec // G115: an exit code of Windows can be negative, and keeps its bits
	}
	_ = s.ch.Close()
}

// end hangs up on the program, as a terminal that is closed does, and kills
// what does not end by that.
func (s *session) end() {
	if s.run == nil {
		return
	}
	select {
	case <-s.run.done:
		return
	default:
	}
	hangUp(s.run)
	select {
	case <-s.run.done:
	case <-time.After(endGrace):
	}
	kill(s.run)
}

// cells is a size of a terminal, of which no side is 0 by accident.
func cells(n uint32) uint16 { return uint16(min(n, 1<<16-1)) } //nolint:gosec // G115: bounded

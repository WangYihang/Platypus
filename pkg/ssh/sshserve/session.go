package sshserve

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/WangYihang/Platypus/pkg/ssh/ptyproc"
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
	files *task
}

// task is something that was allowed and goes on.
type task struct {
	watch *watch
	done  chan struct{}
	ended End // once done
}

// over notes the end.
func (j *task) over(e End) {
	j.ended = e
	close(j.done)
	j.watch.end(e)
}

// await waits for the end for a moment, and then takes it as one. The caller
// knows of it when await returns.
func (j *task) await() {
	select {
	case <-j.done:
		j.watch.end(j.ended)
	case <-time.After(endGrace):
		j.watch.end(End{Code: -1, Err: errStays})
	}
}

// program is what a session runs.
type program struct {
	task
	cmd  *exec.Cmd
	term *ptyproc.Terminal // nil without a terminal
	// out is what is read from it without a terminal.
	out [2]*os.File
}

func (s *session) serve(reqs <-chan *ssh.Request) {
	for r := range reqs {
		ok := s.request(r)
		if r.WantReply {
			_ = r.Reply(ok, nil)
		}
	}
	// The client closed it, or the connection is over: nobody reads what the
	// program writes.
	s.end()
	if s.files != nil { // it ends with the channel, unless the system hangs
		s.files.await()
	}
}

// request does what the client asks. What takes longer, or may fail with a
// reason, goes on after the answer.
func (s *session) request(r *ssh.Request) bool {
	switch r.Type {
	case "env":
		return s.setEnv(r.Payload)
	case "pty-req":
		return s.askTerminal(r.Payload)
	case "window-change":
		return s.resize(r.Payload)
	case "signal":
		var g struct{ Name string }
		return ssh.Unmarshal(r.Payload, &g) == nil && s.run != nil && sendSignal(s.run, g.Name)
	case "shell", "exec", "subsystem":
		return s.begin(r)
	}
	return false
}

func (s *session) setEnv(payload []byte) bool {
	var e struct{ Name, Value string }
	if ssh.Unmarshal(payload, &e) != nil || !slices.Contains(takenEnv, e.Name) && !strings.HasPrefix(e.Name, "LC_") || s.envs == maxEnv {
		return false
	}
	s.envs++
	s.env = append(slices.Clip(s.env), e.Name+"="+e.Value)
	return true
}

func (s *session) askTerminal(payload []byte) bool {
	var t struct {
		Term          string
		Cols, Rows    uint32
		Width, Height uint32
		Modes         string
	}
	if ssh.Unmarshal(payload, &t) != nil || s.began {
		return false
	}
	s.terminal, s.term, s.cols, s.rows = true, t.Term, t.Cols, t.Rows
	return true
}

func (s *session) resize(payload []byte) bool {
	var w struct{ Cols, Rows, Width, Height uint32 }
	if ssh.Unmarshal(payload, &w) != nil || s.run == nil || s.run.term == nil {
		return false
	}
	cols, rows := cells(w.Cols), cells(w.Rows)
	s.run.watch.resize(cols, rows)
	return s.run.term.Resize(cols, rows) == nil
}

// begin starts what the session is for, once.
func (s *session) begin(r *ssh.Request) bool {
	what := Request{Kind: Shell, Text: s.server.shell}
	if r.Type != "shell" {
		var c struct{ Text string }
		if ssh.Unmarshal(r.Payload, &c) != nil {
			return false
		}
		switch {
		case r.Type == "exec":
			what.Kind, what.Text = Command, c.Text
		case c.Text == "sftp":
			what.Kind, what.Text = SFTP, ""
		default:
			return false
		}
	}
	if s.began {
		return false
	}
	s.began = true
	if what.Kind != SFTP && s.terminal {
		what.Terminal, what.Cols, what.Rows = true, cells(s.cols), cells(s.rows)
	}
	// The client wants the answer before anything else.
	if r.WantReply {
		_ = r.Reply(true, nil)
		r.WantReply = false
	}
	watch, err := s.server.allow(what)
	if err != nil {
		s.server.failed(s.ch, err)
		return true
	}
	if what.Kind == SFTP {
		s.files = &task{watch: watch, done: make(chan struct{})}
		go s.transfer(s.files)
		return true
	}
	if what.Terminal && watch.w.Notice != "" {
		_, _ = io.WriteString(s.ch.Stderr(), s.server.message(watch.w.Notice))
	}
	if err := s.start(what, watch); err != nil {
		watch.end(End{Code: -1, Err: err})
		s.server.failed(s.ch, err)
	}
	return true
}

// leftOpen is a channel that the SFTP server does not close, so that an exit
// code can follow: scp takes its absence for a failure.
type leftOpen struct{ io.ReadWriter }

func (leftOpen) Close() error { return nil }

func (s *session) transfer(j *task) {
	var o []sftp.ServerOption
	// A relative path starts at the home. Told so, the SFTP server would take C:/x
	// of Windows for a relative one, so it is told only what it does not do anyway.
	if !isWorkingDir(s.server.home) {
		o = append(o, sftp.WithServerWorkingDirectory(filepath.ToSlash(s.server.home)))
	}
	files, err := sftp.NewServer(leftOpen{s.ch}, o...)
	if err != nil {
		j.over(End{Code: -1, Err: err})
		s.server.failed(s.ch, err)
		return
	}
	_ = files.Serve() // ends with the channel
	_ = files.Close()
	j.over(End{})
	s.exit(0, "")
}

// isWorkingDir says whether this process is in dir.
func isWorkingDir(dir string) bool {
	here, err := os.Stat(".")
	if err != nil {
		return false
	}
	there, err := os.Stat(dir)
	return err == nil && os.SameFile(here, there)
}

func (s *session) start(what Request, watch *watch) error {
	cmd, err := shellCommand(s.server.shell, what)
	if err != nil {
		return err
	}
	cmd.Dir, cmd.Env = s.server.home, s.env
	p := &program{cmd: cmd, task: task{watch: watch, done: make(chan struct{})}}
	var wait func() End
	if what.Terminal {
		wait = func() End { return s.onTerminal(p) }
		if s.term != "" {
			cmd.Env = append(slices.Clip(cmd.Env), "TERM="+s.term)
		}
		p.term, err = ptyproc.Start(cmd, ptyproc.Options{Cols: what.Cols, Rows: what.Rows})
	} else {
		wait, err = s.startOnPipes(p)
	}
	if err != nil {
		return err
	}
	s.run = p
	testStep(programStarted)
	s.server.began(s)
	go func() {
		e := wait()
		s.server.finished(s)
		p.over(e)
		s.exit(e.Code, e.Signal)
	}()
	return nil
}

// startOnPipes starts p and begins to copy. The pipes are not those of os/exec:
// what a program left behind can hold them for ever, and then they have to
// be closed here. wait waits for the program and its output.
func (s *session) startOnPipes(p *program) (wait func() End, err error) {
	in, err := p.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	var theirs [2]*os.File
	defer func() {
		for _, f := range theirs {
			_ = f.Close()
		}
	}()
	for i := range theirs {
		if p.out[i], theirs[i], err = os.Pipe(); err != nil {
			p.closeOutput()
			_ = in.Close()
			return nil, err
		}
	}
	p.cmd.Stdout, p.cmd.Stderr = theirs[0], theirs[1]
	if err := s.server.tree.start(p.cmd); err != nil {
		p.closeOutput()
		_ = in.Close()
		return nil, err
	}
	go func() { _, _ = io.Copy(in, s.ch); _ = in.Close() }()
	var output sync.WaitGroup
	for i, to := range []io.Writer{s.ch, s.ch.Stderr()} {
		output.Go(func() {
			_, _ = io.Copy(to, p.out[i])
			_ = p.out[i].Close()
		})
	}
	return func() End {
		_ = p.cmd.Wait()
		output.Wait()
		return howEnded(p.cmd, p.cmd.ProcessState.ExitCode())
	}, nil
}

func (p *program) closeOutput() {
	for _, f := range p.out {
		_ = f.Close()
	}
}

// copyTelling copies until from ends, and tells each piece first.
func copyTelling(to io.Writer, from io.Reader, tell func([]byte)) {
	buf := make([]byte, 16<<10)
	for alive := true; ; {
		n, err := from.Read(buf)
		if n > 0 {
			tell(buf[:n])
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

func (s *session) onTerminal(p *program) End {
	go copyTelling(p.term, s.ch, p.watch.input)
	read := make(chan struct{})
	go func() {
		defer close(read)
		copyTelling(s.ch, p.term, p.watch.output)
	}()
	exit, _ := p.term.Wait()
	_ = p.term.CloseAfterDrain(read)
	<-read
	return howEnded(p.cmd, exit)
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
		s.run.await()
		return
	default:
	}
	hangUp(s.run)
	select {
	case <-s.run.done:
	case <-time.After(endGrace):
	}
	kill(s.run)
	if s.run.term == nil {
		go s.run.closeOutput() // also if something else holds it
	}
	s.run.await()
}

// cells is a size of a terminal, of which no side is 0 by accident.
func cells(n uint32) uint16 { return uint16(min(n, 1<<16-1)) } //nolint:gosec // G115: bounded

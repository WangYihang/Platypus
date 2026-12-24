// Package ending stops the agent for good, or removes it from its host, when
// the server asks for it (#608, docs/hosts.md).
//
// The request names no path. What is deleted is the list in files.go: only
// files that the agent makes, never through a link, and a folder only when it
// is empty.
package ending

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/shellquote"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	// StoppedFile, in the data directory, keeps the agent from starting. That
	// works however it is started: cron, a service, a script nobody told us of.
	StoppedFile = "stopped"
	// LockFile, in the data directory, is locked by the agent that runs.
	LockFile = "agent.lock"
	// ServiceName is the name of the agent as a service of Windows.
	ServiceName = "platypus-agent"

	// closeWait is how long the server has to revoke the certificates after
	// the answer, and exitWait how long what still runs has to end.
	closeWait = 10 * time.Second
	exitWait  = 20 * time.Second
)

// Stopped returns the file that keeps the agent of data from starting, or "".
func Stopped(data string) string {
	file := filepath.Join(data, StoppedFile)
	if _, err := os.Lstat(file); err != nil {
		return ""
	}
	return file
}

// Start lets the agent of data start again.
func Start(data string) error {
	err := os.Remove(filepath.Join(data, StoppedFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Ender answers STREAM_TYPE_AGENT_END.
type Ender struct {
	// Data is the data directory, and Program the agent's binary: the one
	// that starts after a reboot, or else the running one.
	Data, Program string
	// OwnProgram: the installer of the Windows service put Program there.
	OwnProgram bool
	// StartArgs start the agent again, with Program.
	StartArgs []string
	// Lock is the open lock file in Data. A directory without it is not the
	// agent's: somebody who may write around it put another one there.
	Lock fs.FileInfo
	// Detached: the agent put itself in the background, so nobody waits for it.
	Detached bool

	// HoldUpgrades keeps upgrades from starting; it fails while one runs.
	HoldUpgrades func() (release func(), ok bool)
	// FreezePlugins waits for a running install of a plugin and refuses more.
	FreezePlugins func()
	// DropUploads deletes the part files of unfinished uploads and returns
	// those that are still there.
	DropUploads func() []string
	// End ends the agent, which then calls Finish.
	End context.CancelFunc
	// CloseFiles closes the lock and the logs: Windows deletes no open file.
	CloseFiles func()

	host host
	// working lets one request through at a time. begun is set once there is
	// no way back.
	working, begun atomic.Bool
	remove         bool
	// reboot is the reboot command, to know the job of cron by.
	reboot string
	hostID string
	sup    supervisor
	finish sync.Once
}

// host is the part of the system outside of the data directory; tests have
// their own.
type host struct {
	home, cronDir, unitDir string
	supervisor             func(detached bool) supervisor
	systemctl              func(args ...string) (string, error)
	deleteService          func() error
	deleteAtRestart        func(program string, dirs []string) (moved string, err error)
	exit                   func(code int)
}

// OnThisHost makes e end the agent of the running system, with home the home
// directory of its user.
func (e *Ender) OnThisHost(home string) *Ender {
	e.host = host{
		home: home, cronDir: "/etc/cron.d", unitDir: "/etc/systemd/system",
		supervisor: findSupervisor, systemctl: systemctl,
		deleteService: deleteService, deleteAtRestart: deleteAtRestart, exit: os.Exit,
	}
	return e
}

// Begun reports whether the agent is ending: it must not connect again.
func (e *Ender) Begun() bool { return e.begun.Load() }

// Handle does what req asks for, answers, and ends the agent once the server
// closed the stream.
func (e *Ender) Handle(_ context.Context, stream io.ReadWriteCloser, req *v2pb.AgentEndRequest) error {
	defer func() { _ = stream.Close() }()
	reply := e.do(req)
	if reply.GetError() != "" {
		return link.WriteFrame(stream, reply)
	}
	// Also when the answer does not arrive: half of the agent may be gone.
	defer func() {
		time.AfterFunc(exitWait, func() { e.Finish(); e.host.exit(0) })
		e.End()
	}()
	if err := link.WriteFrame(stream, reply); err != nil {
		return err
	}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		_, _ = io.Copy(io.Discard, stream)
	}()
	select {
	case <-closed:
	case <-time.After(closeWait):
	}
	return nil
}

func refuse(code, message string) *v2pb.AgentEndReply {
	return &v2pb.AgentEndReply{Error: code, Message: message}
}

func (e *Ender) do(req *v2pb.AgentEndRequest) *v2pb.AgentEndReply {
	release, ok := e.HoldUpgrades()
	if !ok {
		return refuse("busy", "an upgrade of the agent is running")
	}
	if !e.working.CompareAndSwap(false, true) {
		release()
		return refuse("busy", "the agent is ending already")
	}
	e.sup, e.hostID = e.host.supervisor(e.Detached), req.GetHostId()
	var reply *v2pb.AgentEndReply
	switch req.GetAction() {
	case v2pb.AgentEndRequest_ACTION_STOP:
		reply = e.stop()
	case v2pb.AgentEndRequest_ACTION_REMOVE:
		reply = e.removeAgent()
	default:
		reply = refuse("malformed_metadata", "unknown action "+req.GetAction().String())
	}
	if reply.GetError() != "" {
		e.working.Store(false)
		release()
	}
	return reply
}

func (e *Ender) stop() *v2pb.AgentEndReply {
	if e.sup.kind != "" && !e.sup.ours {
		reply := refuse("supervised", "something else on the host would start the agent again")
		reply.Supervisor = e.sup.proto()
		return reply
	}
	// Not the file: a unit with Restart=always would start it over and over.
	var err error
	if e.sup.kind == kindSystemd {
		_, err = e.host.systemctl("disable", e.sup.name)
	} else {
		err = e.writeStopped()
	}
	if err != nil {
		return refuse("failed", err.Error())
	}
	e.begun.Store(true)
	reply := &v2pb.AgentEndReply{StartCommand: e.startCommand()}
	if u, err := user.Current(); err == nil && e.sup.kind != kindService {
		reply.RunAs = u.Username
	}
	log.L.Info("the agent was stopped from the server and stays stopped", "start_command", reply.StartCommand)
	return reply
}

// openData opens the data directory, if it is the one the agent started with.
func (e *Ender) openData() (*os.Root, error) {
	root, err := os.OpenRoot(e.Data)
	if err != nil {
		return nil, err
	}
	if fi, err := root.Lstat(LockFile); err != nil || !os.SameFile(fi, e.Lock) {
		_ = root.Close()
		return nil, errors.New("not the directory that the agent started with: " + LockFile + " is another file")
	}
	return root, nil
}

func (e *Ender) writeStopped() error {
	root, err := e.openData()
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile(StoppedFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	// Only for who finds it: it works without a text too, as on a full disk.
	_, _ = f.WriteString("Stopped from the web UI. The agent does not start while this file is here.\n")
	_ = f.Close()
	return nil
}

func (e *Ender) startCommand() string {
	file := filepath.Join(e.Data, StoppedFile)
	switch e.sup.kind {
	case kindSystemd:
		return "systemctl enable --now " + shellquote.Sh(e.sup.name)
	case kindService:
		return "Remove-Item -LiteralPath " + shellquote.PowerShell(file) + "; Start-Service " + ServiceName
	}
	quote, command := shellquote.Sh, []string{"rm -f", shellquote.Sh(file), "&&"}
	if runtime.GOOS == "windows" {
		quote, command = shellquote.PowerShell, []string{"Remove-Item -LiteralPath", shellquote.PowerShell(file) + "; &"}
	}
	command = append(command, quote(e.Program))
	for _, a := range e.StartArgs {
		if !strings.HasPrefix(a, "--") {
			a = quote(a)
		}
		command = append(command, a)
	}
	return strings.Join(command, " ")
}

// removeAgent deletes what the agent made, but for what it still uses. It
// never fails: what is still there is in the answer.
func (e *Ender) removeAgent() *v2pb.AgentEndReply {
	log.L.Info("the agent is removed from this host by the server")
	e.remove = true
	e.begun.Store(true)
	left := &leftovers{}
	// First of all it must not start again, should it die on the way.
	if err := e.writeStopped(); err != nil {
		left.failed(e.Data, err)
	}
	e.FreezePlugins()
	if e.sup.kind == kindSystemd && e.sup.ours {
		e.removeUnit(left)
	}
	if e.sup.kind == kindService {
		if err := e.host.deleteService(); err != nil {
			left.failed(ServiceName, err)
		}
	}
	e.clean(left, false)
	reply := &v2pb.AgentEndReply{Left: left.list, LeftMore: left.more}
	if !e.sup.ours {
		reply.Supervisor = e.sup.proto()
	}
	return reply
}

// Finish is the last thing the agent does: it deletes what was in use until
// now, or was written meanwhile, and lets the service manager go.
func (e *Ender) Finish() {
	e.finish.Do(func() {
		if e.remove {
			e.CloseFiles()
			e.clean(&leftovers{}, true)
		}
		if e.sup.kind == kindSystemd && e.sup.ours {
			if e.remove {
				_, _ = e.host.systemctl("daemon-reload")
			}
			// Without it Restart=always starts the unit again.
			_, _ = e.host.systemctl("stop", "--no-block", e.sup.name)
		}
	})
}

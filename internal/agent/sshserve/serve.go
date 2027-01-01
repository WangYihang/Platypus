package sshserve

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
	"github.com/WangYihang/Platypus/pkg/ssh/sshserve"
)

// maxTargets is how many ports and sockets of a connection are remembered, so
// that each is in the activity log once. The others are there each time.
const maxTargets = 256

// maxUser is how much of the name that the client gave is sent to the server.
const maxUser = 256

// asker asks the server of Platypus what may start, and tells it what happens.
type asker struct {
	wire *wire
	// portless: whoever runs the host lets nobody forward ports through it.
	portless bool

	mu      sync.Mutex
	targets map[string]bool
}

// serve speaks SSH on in and out until the client is gone or ctx ends. It returns
// once all that it started has ended.
func serve(ctx context.Context, in io.Reader, out io.Writer, home string, env []string, portless bool) error {
	a := &asker{wire: newWire(in, out), portless: portless, targets: map[string]bool{}}
	err := sshserve.Serve(ctx, a.wire, sshserve.Options{
		Allow: a.allow, Target: a.target, Env: env, Home: home, Version: "SSH-2.0-Platypus", Name: "Platypus",
	})
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// target lets ssh reach only the host itself, its sockets too: a shell there
// reaches it anyway.
func (a *asker) target(t sshserve.Target) error {
	switch {
	case t.Socket == "" && !t.Local():
		return errors.New("ssh reaches only localhost of the host. For other targets: platypus-cli forward")
	case a.portless:
		return errors.New("the agent of this host runs with --no-forwarding, so ssh reaches no ports here, and VS Code does not work")
	}
	return nil
}

func (a *asker) allow(ctx context.Context, r sshserve.Request) (sshserve.Watch, error) {
	named := strings.ToValidUTF8(r.User[:min(len(r.User), maxUser)], "\uFFFD")
	if r.Kind == sshserve.Forward {
		return sshserve.Watch{}, a.tellTarget(ctx, r.Text, named)
	}
	start := &v2pb.SshStart{User: &named, Text: r.Text, Terminal: r.Terminal, Cols: uint32(r.Cols), Rows: uint32(r.Rows)}
	switch r.Kind {
	case sshserve.Shell:
		start.Kind = v2pb.SshStart_KIND_SHELL
	case sshserve.Command:
		start.Kind = v2pb.SshStart_KIND_COMMAND
	case sshserve.SFTP:
		start.Kind = v2pb.SshStart_KIND_SFTP
	default:
		return sshserve.Watch{}, errors.New("the agent does not know " + r.Kind.String())
	}
	answer, err := a.wire.ask(ctx, start)
	if err != nil {
		return sshserve.Watch{}, err
	}
	w := sshserve.Watch{Notice: answer.GetNotice(), Ended: func(sshserve.End) { a.wire.ended(start.GetId()) }}
	if answer.GetRecord() {
		tell := func(t *v2pb.SshTerminal) {
			t.Id = start.GetId()
			_ = a.wire.send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_Terminal{Terminal: t}})
		}
		w.Input = func(b []byte) { tell(&v2pb.SshTerminal{What: &v2pb.SshTerminal_Input{Input: b}}) }
		w.Output = func(b []byte) { tell(&v2pb.SshTerminal{What: &v2pb.SshTerminal_Output{Output: b}}) }
		w.Resize = func(cols, rows uint16) {
			tell(&v2pb.SshTerminal{What: &v2pb.SshTerminal_Resize{Resize: &v2pb.WindowSize{Cols: uint32(cols), Rows: uint32(rows)}}})
		}
	}
	return w, nil
}

// tellTarget asks the server about the first connection to a target.
func (a *asker) tellTarget(ctx context.Context, target, named string) error {
	a.mu.Lock()
	known := a.targets[target]
	a.mu.Unlock()
	if known {
		return nil
	}
	if _, err := a.wire.ask(ctx, &v2pb.SshStart{Kind: v2pb.SshStart_KIND_CONNECT, Text: target, User: &named}); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.targets) < maxTargets {
		a.targets[target] = true
	}
	return nil
}

// Main is the program that Serve starts. args are what that gave it.
func Main(args []string) int {
	portless := len(args) > 0 && args[0] == noPorts
	if portless {
		args = args[1:]
	}
	if err := become(args); err != nil {
		_, _ = io.WriteString(os.Stderr, err.Error())
		return 1
	}
	// This process must live until it has ended what it started, also when the
	// agent is gone and nobody reads the output, or Ctrl+C reached both.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	name, home, env := surroundings()
	if err := os.Chdir(home); err != nil {
		home = "/"
	}
	out := os.Stdout
	os.Stdout = os.Stderr // so that nothing else gets between the frames
	hello := &wire{out: out}
	if hello.send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_Ready{Ready: &v2pb.SshReady{User: name}}}) != nil {
		return 1
	}
	if err := serve(ctx, os.Stdin, out, home, env, portless); err != nil {
		_, _ = io.WriteString(os.Stderr, err.Error())
		return 1
	}
	return 0
}

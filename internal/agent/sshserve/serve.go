package sshserve

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	dialTimeout = 10 * time.Second
	// endGrace is how long what still runs has to end by itself once the
	// connection is over.
	endGrace = 2 * time.Second
	// maxTargets is how many ports and sockets of a connection are remembered,
	// so that each is in the activity log once. The others are there each time.
	maxTargets = 256
	// maxChannels is how many shells, commands and connections one SSH
	// connection may have at once.
	maxChannels = 128
)

// testStep lets a test force an order of what goes on at the same time.
var testStep = func(string) {}

const (
	programStarted = "a program started"
	connectionOver = "the connection is over"
)

// server is one SSH connection.
type server struct {
	wire *wire
	home string
	env  []string
	// portless: whoever runs the host lets nobody forward ports through it.
	portless bool

	mu      sync.Mutex
	targets map[string]bool
	running map[*session]struct{}
}

// maxUser is how much of the name that the client gave is sent to the server.
const maxUser = 256

// serve speaks SSH on in and out until the client is gone. It returns once
// all that it started has ended or was killed: nothing goes on for nobody,
// except what a program left behind when it ended, or detached from its process
// group.
func serve(in io.Reader, out io.Writer, stop <-chan os.Signal, home string, env []string, portless bool) error {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return err
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true, ServerVersion: "SSH-2.0-Platypus"}
	cfg.AddHostKey(signer)

	s := &server{wire: newWire(in, out), home: home, env: env, portless: portless, targets: map[string]bool{}, running: map[*session]struct{}{}}
	go func() { <-stop; _ = s.wire.Close() }()
	conn, channels, requests, err := ssh.NewServerConn(s.wire, cfg)
	if err != nil {
		return err
	}
	s.wire.user = strings.ToValidUTF8(conn.User()[:min(len(conn.User()), maxUser)], "\uFFFD")
	go ssh.DiscardRequests(requests) // ssh -R among them; the answer to a keepalive is a no
	open := make(chan struct{}, maxChannels)
	var sessions sync.WaitGroup
	for ch := range channels {
		var handle func(ssh.NewChannel)
		run := func(f func()) { go f() }
		switch ch.ChannelType() {
		case "session":
			handle, run = s.session, sessions.Go
		case "direct-tcpip":
			handle = s.connectPort
		case "direct-streamlocal@openssh.com":
			handle = s.connectSocket
		default:
			_ = ch.Reject(ssh.UnknownChannelType, "not offered")
			continue
		}
		select {
		case open <- struct{}{}:
			run(func() { defer func() { <-open }(); handle(ch) })
		default:
			_ = ch.Reject(ssh.ResourceShortage, "too many at once")
		}
	}
	testStep(connectionOver)
	_ = conn.Close()
	// Each session sees that its channel is closed, and ends its program, also
	// one that it is only starting.
	sessions.Wait()
	return nil
}

func (s *server) session(ch ssh.NewChannel) {
	c, reqs, err := ch.Accept()
	if err == nil {
		(&session{server: s, ch: c, env: s.env}).serve(reqs)
	}
}

func (s *server) connectPort(ch ssh.NewChannel) {
	var to struct {
		Host     string
		Port     uint32
		From     string
		FromPort uint32
	}
	if ssh.Unmarshal(ch.ExtraData(), &to) != nil || to.Port > 65535 {
		_ = ch.Reject(ssh.ConnectionFailed, "not a target")
		return
	}
	if to.Host != "localhost" && !net.ParseIP(to.Host).IsLoopback() {
		const why = "ssh reaches only localhost of the host. For other targets: platypus-cli forward"
		_ = ch.Reject(ssh.Prohibited, why)
		s.sayInTerminals(why)
		return
	}
	s.connect(ch, "tcp", net.JoinHostPort(to.Host, strconv.FormatUint(uint64(to.Port), 10)))
}

// sayInTerminals tells the person what their ssh keeps to itself, unless it is
// asked to say more (LogLevel). Programs do not get it.
func (s *server) sayInTerminals(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for one := range s.running {
		if one.run.pty != nil {
			go func() { _, _ = io.WriteString(one.ch.Stderr(), "\r\nPlatypus: "+text+"\r\n") }()
		}
	}
}

func (s *server) connectSocket(ch ssh.NewChannel) {
	var to struct {
		Path     string
		Reserved string
		Unused   uint32
	}
	if ssh.Unmarshal(ch.ExtraData(), &to) != nil {
		_ = ch.Reject(ssh.ConnectionFailed, "not a target")
		return
	}
	s.connect(ch, "unix", to.Path)
}

func (s *server) connect(ch ssh.NewChannel, network, target string) {
	if s.portless {
		const why = "the agent of this host runs with --no-forwarding, so ssh reaches no ports here, and VS Code does not work"
		_ = ch.Reject(ssh.Prohibited, why)
		s.sayInTerminals(why)
		return
	}
	if err := s.tellTarget(target); err != nil {
		_ = ch.Reject(ssh.Prohibited, err.Error())
		return
	}
	conn, err := net.DialTimeout(network, target, dialTimeout)
	if err != nil {
		_ = ch.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	defer func() { _ = conn.Close() }()
	c, reqs, err := ch.Accept()
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	defer func() { _ = c.Close() }()
	var both sync.WaitGroup
	both.Go(func() { _, _ = io.Copy(c, conn); _ = c.CloseWrite() })
	both.Go(func() {
		_, _ = io.Copy(conn, c)
		if w, ok := conn.(interface{ CloseWrite() error }); ok {
			_ = w.CloseWrite()
		}
	})
	both.Wait()
}

// tellTarget asks the server about the first connection to a target.
func (s *server) tellTarget(target string) error {
	s.mu.Lock()
	known := s.targets[target]
	s.mu.Unlock()
	if known {
		return nil
	}
	if _, err := s.wire.ask(&v2pb.SshStart{Kind: v2pb.SshStart_KIND_CONNECT, Text: target}); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.targets) < maxTargets {
		s.targets[target] = true
	}
	return nil
}

// began notes a session with a program, for sayInTerminals.
func (s *server) began(one *session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running[one] = struct{}{}
}

func (s *server) finished(one *session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, one)
}

// failed says on the error output of the client why something did not start.
func failed(ch ssh.Channel, err error) {
	_, _ = io.WriteString(ch.Stderr(), "Platypus: "+err.Error()+"\r\n")
	_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{255}))
	_ = ch.Close()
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
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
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
	if err := serve(os.Stdin, out, stop, home, env, portless); err != nil {
		_, _ = io.WriteString(os.Stderr, err.Error())
		return 1
	}
	return 0
}

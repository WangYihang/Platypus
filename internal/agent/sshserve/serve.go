package sshserve

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"os"
	"strconv"
	"sync"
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
	over    bool
}

// serve speaks SSH on in and out until the client is gone, and then ends what
// it started.
func serve(in io.Reader, out io.Writer, home string, env []string, portless bool) error {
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
	conn, channels, requests, err := ssh.NewServerConn(s.wire, cfg)
	if err != nil {
		return err
	}
	go ssh.DiscardRequests(requests) // ssh -R among them; the answer to a keepalive is a no
	open := make(chan struct{}, maxChannels)
	for ch := range channels {
		var handle func(ssh.NewChannel)
		switch ch.ChannelType() {
		case "session":
			handle = s.session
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
			go func() { defer func() { <-open }(); handle(ch) }()
		default:
			_ = ch.Reject(ssh.ResourceShortage, "too many at once")
		}
	}
	s.endAll()
	_ = conn.Close()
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

// began notes a session with a program, unless the connection is over.
func (s *server) began(one *session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.over {
		s.running[one] = struct{}{}
	}
	return !s.over
}

func (s *server) finished(one *session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, one)
}

// endAll ends the programs that still run. Nothing goes on for nobody, except
// what a program detached from its terminal and its process group.
func (s *server) endAll() {
	s.mu.Lock()
	s.over = true
	var left []*session
	for one := range s.running {
		left = append(left, one)
	}
	s.mu.Unlock()
	var all sync.WaitGroup
	for _, one := range left {
		all.Go(one.end)
	}
	all.Wait()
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
	if err := serve(os.Stdin, out, home, env, portless); err != nil {
		_, _ = io.WriteString(os.Stderr, err.Error())
		return 1
	}
	return 0
}

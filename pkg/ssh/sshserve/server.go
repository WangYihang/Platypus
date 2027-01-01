package sshserve

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"sync"

	"golang.org/x/crypto/ssh"
)

// testStep lets a test force an order of what goes on at the same time.
var testStep = func(string) {}

const (
	programStarted = "a program started"
	connectionOver = "the connection is over"
)

// server is one SSH connection.
type server struct {
	options Options
	config  *ssh.ServerConfig
	stream  *stream
	tree    tree // of the programs

	// ctx ends with the connection.
	ctx    context.Context
	cancel context.CancelFunc

	home, shell string
	env         []string
	user        string // that the client named

	mu      sync.Mutex
	running map[*session]struct{}
	fault   error // a function of the caller panicked
}

func newServer(o Options) (*server, error) {
	if o.Allow == nil {
		return nil, errors.New("sshserve: Options.Allow is nil, so nobody said what may start; AllowAll allows everything")
	}
	o.Version = cmp.Or(o.Version, "SSH-2.0-sshserve")
	if err := checkVersion(o.Version); err != nil {
		return nil, err
	}
	key, err := hostKey()
	if err != nil {
		return nil, err
	}
	s := &server{options: o, running: map[*session]struct{}{}}
	s.config = &ssh.ServerConfig{NoClientAuth: true, ServerVersion: o.Version}
	s.config.AddHostKey(key)
	s.home, s.shell, s.env = surroundings(o)
	if s.tree, err = newTree(); err != nil {
		return nil, err
	}
	return s, nil
}

// release ends what is left of the programs on Windows.
func (s *server) release() { s.tree.close() }

// serve returns once all that it started has ended or was killed: nothing goes
// on for nobody, except what a program left behind when it ended, or
// detached from its process group.
func (s *server) serve() error {
	conn, channels, requests, err := ssh.NewServerConn(s.stream, s.config)
	if err != nil {
		return err
	}
	s.user = conn.User()
	go ssh.DiscardRequests(requests) // ssh -R among them; the answer to a keepalive is a no
	open := make(chan struct{}, maxChannels)
	var all sync.WaitGroup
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
			all.Go(func() { defer func() { <-open }(); handle(ch) })
		default:
			_ = ch.Reject(ssh.ResourceShortage, "too many at once")
		}
	}
	testStep(connectionOver)
	s.cancel()
	_ = conn.Close()
	s.tree.end()
	// Each session sees that its channel is closed, and ends its program, also
	// one that it is only starting.
	all.Wait()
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
	s.connect(ch, Target{Host: to.Host, Port: uint16(to.Port)})
}

func (s *server) connectSocket(ch ssh.NewChannel) {
	var to struct {
		Path     string
		Reserved string
		Unused   uint32
	}
	if ssh.Unmarshal(ch.ExtraData(), &to) != nil || to.Path == "" {
		_ = ch.Reject(ssh.ConnectionFailed, "not a target")
		return
	}
	s.connect(ch, Target{Socket: to.Path})
}

// mayReach asks the caller about a target, or takes only ports of this machine.
func (s *server) mayReach(t Target) (err error) {
	if s.options.Target == nil {
		if !t.Local() {
			return errors.New("ssh reaches only ports of localhost here")
		}
		return nil
	}
	if !s.call("Options.Target", func() { err = s.options.Target(t) }) {
		return errPanic
	}
	return err
}

func (s *server) connect(ch ssh.NewChannel, t Target) {
	if err := s.mayReach(t); err != nil {
		_ = ch.Reject(ssh.Prohibited, err.Error())
		s.sayInTerminals(err.Error())
		return
	}
	if t.Socket == "" && t.Host == "" { // net.Dial takes that for this machine
		_ = ch.Reject(ssh.ConnectionFailed, "not a target")
		return
	}
	watch, err := s.allow(Request{Kind: Forward, Text: t.String(), Target: t, User: s.user})
	if err != nil {
		_ = ch.Reject(ssh.Prohibited, err.Error())
		return
	}
	watch.end(s.carry(ch, t))
}

// carry connects the channel with the target until both have said all.
func (s *server) carry(ch ssh.NewChannel, t Target) End {
	network := "tcp"
	if t.Socket != "" {
		network = "unix"
	}
	conn, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(s.ctx, network, t.String())
	if err != nil {
		_ = ch.Reject(ssh.ConnectionFailed, err.Error())
		return End{Code: -1, Err: err}
	}
	defer func() { _ = conn.Close() }()
	// Nothing else wakes the Read of a target that is silent.
	defer context.AfterFunc(s.ctx, func() { _ = conn.Close() })()
	c, reqs, err := ch.Accept()
	if err != nil {
		return End{Code: -1, Err: err}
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
	return End{}
}

// message is text for the person.
func (s *server) message(text string) string {
	if s.options.Name != "" {
		text = s.options.Name + ": " + text
	}
	return text + "\r\n"
}

// sayInTerminals tells the person what their ssh keeps to itself, unless it is
// asked to say more (LogLevel). Programs do not get it.
func (s *server) sayInTerminals(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for one := range s.running {
		if one.run.term != nil {
			go func() { _, _ = io.WriteString(one.ch.Stderr(), "\r\n"+s.message(text)) }()
		}
	}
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
func (s *server) failed(ch ssh.Channel, err error) {
	_, _ = io.WriteString(ch.Stderr(), s.message(err.Error()))
	_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{255}))
	_ = ch.Close()
}

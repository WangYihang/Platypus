// Package smtptest is a mail server for tests.
package smtptest

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Server takes mails. Set the fields before Start; Mails is for after.
type Server struct {
	Address string
	// Roots has the authority of the server's certificate, which is for
	// 127.0.0.1.
	Roots *x509.CertPool
	// Implicit starts with TLS; StartTLS offers it.
	Implicit, StartTLS bool
	// Auth are the ways to sign in, "" for none, and Password what is taken.
	Auth, Password string
	// Refuse answers a command that starts with the key with the value.
	Refuse map[string]string

	l     net.Listener
	cert  tls.Certificate
	mu    sync.Mutex
	mails []Mail
}

// Mail is one mail as the server got it.
type Mail struct {
	From string
	To   []string
	Data string
	TLS  bool
	User string
}

// New returns a server that has its address and ends with the test. It
// answers from Start on.
func New(t testing.TB) *Server {
	t.Helper()
	web := httptest.NewUnstartedServer(nil)
	web.StartTLS()
	s := &Server{cert: web.TLS.Certificates[0], Roots: x509.NewCertPool(), Refuse: map[string]string{}}
	s.Roots.AddCert(web.Certificate())
	web.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	s.l, s.Address = l, l.Addr().String()
	return s
}

// Start begins to answer.
func (s *Server) Start() {
	go func() {
		for {
			conn, err := s.l.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
}

// Mails returns what arrived.
func (s *Server) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Mail(nil), s.mails...)
}

type session struct {
	*Server
	conn net.Conn
	in   *bufio.Reader
	mail Mail
	user string
	tls  bool
}

func (c *session) say(line string) { _, _ = fmt.Fprint(c.conn, line+"\r\n") }

func (c *session) line() (string, bool) {
	l, err := c.in.ReadString('\n')
	return strings.TrimRight(l, "\r\n"), err == nil
}

func (c *session) encrypt() {
	c.conn = tls.Server(c.conn, &tls.Config{Certificates: []tls.Certificate{c.cert}, MinVersion: tls.VersionTLS12})
	c.in, c.tls = bufio.NewReader(c.conn), true
}

func (s *Server) serve(conn net.Conn) {
	c := &session{Server: s, conn: conn, in: bufio.NewReader(conn)}
	defer func() { _ = c.conn.Close() }()
	if s.Implicit {
		c.encrypt()
	}
	c.say("220 test")
	for {
		l, ok := c.line()
		if !ok || !c.answer(l) {
			return
		}
	}
}

func (c *session) answer(l string) bool {
	for start, reply := range c.Refuse {
		if strings.HasPrefix(l, start) {
			c.say(reply)
			return true
		}
	}
	switch cmd := strings.ToUpper(strings.SplitN(l, " ", 2)[0]); cmd {
	case "EHLO":
		c.say("250-test")
		if c.StartTLS && !c.tls {
			c.say("250-STARTTLS")
		}
		if c.Auth != "" {
			c.say("250-AUTH " + c.Auth)
		}
		c.say("250 8BITMIME")
	case "STARTTLS":
		c.say("220 go")
		c.encrypt()
	case "AUTH":
		c.signIn(strings.Fields(l)[1:])
	case "MAIL":
		c.mail = Mail{From: l[len("MAIL FROM:"):], TLS: c.tls, User: c.user}
		c.say("250 ok")
	case "RCPT":
		c.mail.To = append(c.mail.To, strings.Trim(l[len("RCPT TO:"):], "<>"))
		c.say("250 ok")
	case "DATA":
		return c.data()
	case "QUIT":
		c.say("221 bye")
		return false
	default:
		c.say("500 what")
	}
	return true
}

func (c *session) data() bool {
	c.say("354 go")
	for {
		l, ok := c.line()
		if !ok {
			return false
		}
		if l == "." {
			break
		}
		c.mail.Data += strings.TrimPrefix(l, ".") + "\r\n"
	}
	c.mu.Lock()
	c.mails = append(c.mails, c.mail)
	c.mu.Unlock()
	c.say("250 ok")
	return true
}

func (c *session) signIn(args []string) {
	decode := func(s string) string { b, _ := base64.StdEncoding.DecodeString(s); return string(b) }
	var user, password string
	if args[0] == "PLAIN" {
		parts := strings.Split(decode(args[1])+"\x00\x00", "\x00")
		user, password = parts[1], parts[2]
	} else {
		c.say("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
		l, _ := c.line()
		user = decode(l)
		c.say("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
		l, _ = c.line()
		password = decode(l)
	}
	if password != c.Password {
		c.say("535 no: " + password)
		return
	}
	c.user = user
	c.say("235 ok")
}

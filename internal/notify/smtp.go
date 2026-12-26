package notify

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Values of SMTP.TLS.
const (
	SMTPStartTLS = "starttls"
	SMTPImplicit = "implicit"
	SMTPNoTLS    = "none"
)

const smtpTimeout = 30 * time.Second

// SMTP is the operator's mail server. It is reached directly, also at an
// internal address.
type SMTP struct {
	Address  string // host:port
	TLS      string
	Username string // "" to send without an account
	Password string
	From     string // an address, optionally with a name

	roots *x509.CertPool // nil for the system's
}

// Check says what of the settings is wrong. It does not repeat the
// password.
func (s *SMTP) Check() error {
	host, port, err := net.SplitHostPort(s.Address)
	if n, bad := strconv.Atoi(port); err != nil || host == "" || bad != nil || n < 1 || n > 65535 {
		return errors.New("--smtp-address (PLATYPUS_SMTP_ADDRESS) must be host:port, e.g. mail.example.com:587")
	}
	if _, err := mail.ParseAddress(s.From); err != nil {
		return errors.New("--smtp-from (PLATYPUS_SMTP_FROM) must be an address, e.g. Platypus <alerts@example.com>")
	}
	if (s.Username == "") != (s.Password == "") {
		return errors.New("--smtp-username and --smtp-password belong together: set both or none")
	}
	switch s.TLS {
	case SMTPStartTLS, SMTPImplicit:
	case SMTPNoTLS:
		if s.Username != "" {
			return errors.New("--smtp-tls=none would send the password of --smtp-username readable to all in between: use starttls or implicit")
		}
	default:
		return errors.New("--smtp-tls (PLATYPUS_SMTP_TLS) must be starttls, implicit or none")
	}
	return nil
}

// Domain is that of the sender.
func (s *SMTP) Domain() string {
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return "localhost"
	}
	return from.Address[strings.LastIndexByte(from.Address, '@')+1:]
}

// Send sends msg, a whole mail with its headers, to the addresses in to.
// When only some are refused, the others get it and the error names those.
// Any error is a SendError.
func (s *SMTP) Send(ctx context.Context, to []string, msg []byte) error {
	ctx, cancel := context.WithTimeout(ctx, smtpTimeout)
	defer cancel()
	c, err := s.connect(ctx)
	if err != nil {
		return smtpError(err)
	}
	defer func() { _ = c.Close() }()
	refused, err := s.deliver(c, to, msg)
	if err != nil {
		return smtpError(err)
	}
	_ = c.Quit()
	if len(refused) > 0 {
		return &SendError{Reason: "the mail server refused " + strings.Join(refused, ", ") + "; the others got the mail"}
	}
	return nil
}

// connect returns a session with TLS and the account as they are set.
func (s *SMTP) connect(ctx context.Context) (*smtp.Client, error) {
	host, _, err := net.SplitHostPort(s.Address)
	if err != nil {
		return nil, err
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.Address)
	if err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	config := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: s.roots}
	if s.TLS == SMTPImplicit {
		conn = tls.Client(conn, config)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := s.greet(c, host, config); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

func (s *SMTP) greet(c *smtp.Client, host string, config *tls.Config) error {
	if err := c.Hello(s.Domain()); err != nil {
		return err
	}
	if s.TLS == SMTPStartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return &SendError{Reason: "the mail server does not offer STARTTLS", Retry: true}
		}
		if err := c.StartTLS(config); err != nil {
			return err
		}
	}
	if s.Username == "" {
		return nil
	}
	_, offered := c.Extension("AUTH")
	ways := strings.Fields(strings.ToUpper(offered))
	var auth smtp.Auth
	switch {
	case slices.Contains(ways, "PLAIN"):
		auth = smtp.PlainAuth("", s.Username, s.Password, host)
	case slices.Contains(ways, "LOGIN"):
		auth = &loginAuth{s.Username, s.Password}
	default:
		return &SendError{Reason: "the mail server offers no way to sign in that Platypus knows (PLAIN, LOGIN)", Retry: true}
	}
	if err := c.Auth(auth); err != nil {
		if reply, ok := errors.AsType[*textproto.Error](err); ok {
			return &SendError{Reason: fmt.Sprintf("the mail server refused the account of --smtp-username with code %d", reply.Code), Status: reply.Code, Retry: true}
		}
		return err
	}
	return nil
}

// deliver returns the addresses that were refused, unless all were.
func (s *SMTP) deliver(c *smtp.Client, to []string, msg []byte) (refused []string, err error) {
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return nil, err
	}
	if err := c.Mail(from.Address); err != nil {
		return nil, err
	}
	var last error
	for _, address := range to {
		err := c.Rcpt(address)
		var reply *textproto.Error
		switch {
		case errors.As(err, &reply):
			last, refused = err, append(refused, fmt.Sprintf("%s (code %d)", address, reply.Code))
		case err != nil:
			return nil, err
		}
	}
	if len(refused) == len(to) {
		return nil, last
	}
	w, err := c.Data()
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(msg); err != nil {
		return nil, err
	}
	return refused, w.Close()
}

// smtpError has the code of the server's answer, but not its text.
func smtpError(err error) error {
	if own, ok := errors.AsType[*SendError](err); ok {
		return own
	}
	if reply, ok := errors.AsType[*textproto.Error](err); ok {
		return &SendError{Reason: fmt.Sprintf("the mail server refused the mail with code %d", reply.Code), Status: reply.Code, Retry: reply.Code < 500}
	}
	var no *SendError
	errors.As(ConnectError(err), &no)
	no.Reason = "mail server: " + no.Reason
	return no
}

// loginAuth is the LOGIN way to sign in, which some servers offer alone.
type loginAuth struct{ username, password string }

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("not without TLS")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(asked []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	if strings.HasPrefix(strings.ToLower(string(asked)), "user") {
		return []byte(a.username), nil
	}
	return []byte(a.password), nil
}

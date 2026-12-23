package notify

import (
	"net"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/notify/smtptest"
)

func mailTo(s *smtptest.Server, how string) *SMTP {
	return &SMTP{Address: s.Address, TLS: how, From: "Platypus <alerts@example.com>", roots: s.Roots}
}

func TestSMTPWays(t *testing.T) {
	for name, c := range map[string]struct {
		how, auth string
		set       func(*smtptest.Server)
	}{
		"STARTTLS":            {SMTPStartTLS, "PLAIN LOGIN", func(s *smtptest.Server) { s.StartTLS = true }},
		"implicit TLS":        {SMTPImplicit, "PLAIN", func(s *smtptest.Server) { s.Implicit = true }},
		"LOGIN alone":         {SMTPImplicit, "LOGIN", func(s *smtptest.Server) { s.Implicit = true }},
		"none and no account": {SMTPNoTLS, "", func(*smtptest.Server) {}},
	} {
		srv := smtptest.New(t)
		c.set(srv)
		srv.Auth, srv.Password = c.auth, "pass word"
		srv.Start()
		s := mailTo(srv, c.how)
		if c.auth != "" {
			s.Username, s.Password = "me", "pass word"
		}
		if err := s.Check(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := s.Send(t.Context(), []string{"a@example.com", "b@example.com"}, []byte("Subject: x\r\n\r\n.dot\r\n")); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := srv.Mails()
		if len(got) != 1 || got[0].TLS != (c.how != SMTPNoTLS) || got[0].User != s.Username || len(got[0].To) != 2 ||
			!strings.Contains(got[0].From, "<alerts@example.com>") || !strings.Contains(got[0].Data, "\r\n.dot\r\n") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestSMTPRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		set    func(*smtptest.Server, *SMTP)
		want   string
		retry  bool
		mailed int
	}{
		"no STARTTLS":           {func(s *smtptest.Server, _ *SMTP) { s.StartTLS = false }, "does not offer STARTTLS", true, 0},
		"unknown authority":     {func(_ *smtptest.Server, m *SMTP) { m.roots = nil }, "certificate is not valid", true, 0},
		"certificate of others": {func(_ *smtptest.Server, m *SMTP) { m.Address = strings.Replace(m.Address, "127.0.0.1", "localhost", 1) }, "certificate is not valid", true, 0},
		"wrong password":        {func(_ *smtptest.Server, m *SMTP) { m.Password = "secret" }, "refused the account of --smtp-username with code 535", true, 0},
		"no way to sign in":     {func(s *smtptest.Server, _ *SMTP) { s.Auth = "XOAUTH2" }, "no way to sign in", true, 0},
		"sender":                {func(s *smtptest.Server, _ *SMTP) { s.Refuse["MAIL"] = "553 secret" }, "code 553", false, 0},
		"later":                 {func(s *smtptest.Server, _ *SMTP) { s.Refuse["RCPT"] = "451 secret" }, "code 451", true, 0},
		"all recipients":        {func(s *smtptest.Server, _ *SMTP) { s.Refuse["RCPT"] = "550 secret" }, "code 550", false, 0},
		"one recipient":         {func(s *smtptest.Server, _ *SMTP) { s.Refuse["RCPT TO:<a@"] = "550 secret" }, "refused a@example.com (code 550); the others got the mail", false, 1},
		"content":               {func(s *smtptest.Server, _ *SMTP) { s.Refuse["DATA"] = "554 secret" }, "code 554", false, 0},
	} {
		srv := smtptest.New(t)
		srv.StartTLS, srv.Auth, srv.Password = true, "PLAIN", "right"
		s := mailTo(srv, SMTPStartTLS)
		s.Username, s.Password = "me", "right"
		c.set(srv, s)
		srv.Start()
		err := s.Send(t.Context(), []string{"a@example.com", "b@example.com"}, []byte("Subject: x\r\n\r\nx\r\n"))
		failed, _ := err.(*SendError)
		if failed == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "secret") || failed.Retry != c.retry || len(srv.Mails()) != c.mailed {
			t.Errorf("%s: %v and %d mails, want %q", name, err, len(srv.Mails()), c.want)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
	s := &SMTP{Address: l.Addr().String(), TLS: SMTPStartTLS, From: "a@example.com"}
	if err := s.Send(t.Context(), []string{"a@example.com"}, nil); err == nil || err.Error() != "mail server: the receiver refused the connection" {
		t.Errorf("no server: %v", err)
	}
}

func TestSMTPCheck(t *testing.T) {
	good := SMTP{Address: "mail.example.com:587", TLS: SMTPStartTLS, From: "a@example.com"}
	for name, change := range map[string]func(*SMTP){
		"no port":          func(s *SMTP) { s.Address = "mail.example.com" },
		"no host":          func(s *SMTP) { s.Address = ":25" },
		"no sender":        func(s *SMTP) { s.From = "" },
		"line break":       func(s *SMTP) { s.From = "a@example.com\r\nBcc: b@example.com" },
		"no password":      func(s *SMTP) { s.Username = "me" },
		"no account":       func(s *SMTP) { s.Password = "secret" },
		"unknown TLS":      func(s *SMTP) { s.TLS = "maybe" },
		"readable account": func(s *SMTP) { s.TLS, s.Username, s.Password = SMTPNoTLS, "me", "secret" },
	} {
		s := good
		change(&s)
		if err := s.Check(); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := good.Check(); err != nil || good.Domain() != "example.com" {
		t.Errorf("%v, %s", err, good.Domain())
	}
}

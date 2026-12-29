package alerts

import (
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/notify/smtptest"
	"github.com/WangYihang/Platypus/internal/storage"
)

type parsedMail struct {
	*mail.Message
	subject, text, html string
}

func parseMail(t *testing.T, raw string) parsedMail {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("%v in %s", err, raw)
	}
	out := parsedMail{Message: m}
	if out.subject, err = new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject")); err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	parts := multipart.NewReader(m.Body, params["boundary"])
	for _, to := range []*string{&out.text, &out.html} {
		p, err := parts.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		if kind, inner, err := mime.ParseMediaType(p.Header.Get("Content-Type")); err == nil && kind == "multipart/related" {
			if p, err = multipart.NewReader(p, inner["boundary"]).NextPart(); err != nil {
				t.Fatal(err)
			}
		}
		b, _ := io.ReadAll(p) // decodes quoted-printable
		*to = string(b)
	}
	return out
}

// email is a channel to a mail server that takes everything.
func (r *receiver) email(to string, rules ...*storage.AlertRule) (*storage.AlertChannel, *smtptest.Server) {
	r.Helper()
	srv := smtptest.New(r)
	srv.Start()
	r.sender.SMTP = &notify.SMTP{Address: srv.Address, TLS: notify.SMTPNoTLS, From: "Platypus <alerts@example.com>"}
	settings := storage.ChannelSettings{settingRecipients: to}
	target, err := r.sender.CheckNew(r.Context(), ChannelEmail, settings)
	r.must(err)
	ch := &storage.AlertChannel{ProjectID: r.host.ProjectID, Name: "On call", Kind: ChannelEmail, Target: target, Enabled: true}
	r.must(r.db.Alerts().CreateChannel(r.Context(), ch, settings, 10, "u-scale", r.now))
	for _, rule := range rules {
		r.must(r.db.Alerts().UpdateRule(r.Context(), rule, &[]string{ch.ID}, "u-scale", r.now))
	}
	return ch, srv
}

// Names of hosts, channels and projects add no header, recipient or markup.
func TestEmailHeadersAreSafe(t *testing.T) {
	const evil = "x\r\nBcc: evil@example.com\r\n\r\n<b>body</b>"
	m := message{
		delivery: "d1", project: &storage.Project{Name: evil}, channel: evil, web: "https://p.example/projects/x", now: time.Unix(1_800_000_000, 0),
		listed: []storage.NoticedAlert{{Event: storage.AlertEventOpened, Alert: &storage.Alert{Title: evil, Hostname: evil, Severity: "high"}}},
		total:  map[string]int{storage.AlertEventOpened: 1},
	}
	raw, err := m.email(&notify.SMTP{From: "Ünï <alerts@example.com>"}, []string{"a@example.com", "b@example.com"}, []string{"d0", "d00"})
	if err != nil {
		t.Fatal(err)
	}
	got := parseMail(t, string(raw))
	want := map[string]bool{"From": true, "To": true, "Subject": true, "Date": true, "Message-Id": true, "In-Reply-To": true, "References": true, "Auto-Submitted": true, "Mime-Version": true, "Content-Type": true}
	for name := range got.Header {
		if !want[name] {
			t.Errorf("header %s", name)
		}
	}
	to, err := got.Header.AddressList("To")
	if err != nil || len(to) != 2 || len(got.Header) != len(want) {
		t.Errorf("to %v (%v), headers %v", to, err, got.Header)
	}
	if got.Header.Get("Message-Id") != "<d1@example.com>" || got.Header.Get("In-Reply-To") != "<d00@example.com>" || got.Header.Get("References") != "<d0@example.com> <d00@example.com>" {
		t.Errorf("thread %v", got.Header)
	}
	if !strings.HasPrefix(got.subject, "1 new alert in x") || strings.Contains(got.html, "<b>body") || !strings.Contains(got.html, "&lt;b&gt;body") ||
		!strings.Contains(got.html, `<a href="https://p.example/projects/x/alerts/list"`) || !strings.Contains(got.text, "Open alerts: https://p.example/projects/x/alerts/list") {
		t.Errorf("subject %q\ntext %s\nhtml %s", got.subject, got.text, got.html)
	}
	for line := range strings.SplitSeq(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Errorf("a line of %d bytes", len(line))
		}
	}
}

func TestEmailIsSentAndGrouped(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	_, srv := r.email("a@example.com; b@example.com,\nA@example.com", rule)
	r.raise(rule, "one")
	r.sent(time.Minute)
	r.raise(rule, "two")
	r.raise(rule, "three")
	r.sent(4 * time.Minute)
	if n := len(srv.Mails()); n != 1 {
		t.Fatalf("%d mails before 5 minutes are over", n)
	}
	r.sent(time.Minute)
	got := srv.Mails()
	if len(got) != 2 || len(got[0].To) != 2 {
		t.Fatalf("mails %+v", got)
	}
	first, second := parseMail(t, got[0].Data), parseMail(t, got[1].Data)
	if !strings.HasPrefix(first.subject, "1 new alert") || !strings.HasPrefix(second.subject, "2 new alerts") || !strings.Contains(first.text, "in the channel On call") {
		t.Errorf("%q, %q: %s", first.subject, second.subject, first.text)
	}
	if strings.Contains(first.text+second.text, "late") {
		t.Error("said to be late")
	}
}

// What is over is told in the thread of the mail that told of the alert.
func TestEmailThread(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	_, srv := r.email("a@example.com", rule)
	r.raise(rule, "one")
	r.sent(time.Minute)
	r.resolve(rule, "one")
	r.sent(15 * time.Minute)
	got := srv.Mails()
	if len(got) != 2 {
		t.Fatalf("%d mails", len(got))
	}
	first, second := parseMail(t, got[0].Data), parseMail(t, got[1].Data)
	id := first.Header.Get("Message-Id")
	if id == "" || first.Header.Get("References") != "" || second.Header.Get("References") != id || second.Header.Get("In-Reply-To") != id || !strings.Contains(second.subject, "is over") {
		t.Fatalf("%v\n%v", first.Header, second.Header)
	}
}

func TestEmailHourlyLimit(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.now = r.now.Truncate(time.Hour).Add(time.Hour)
	rule := r.rule(storage.AlertFindingNew)
	ch, srv := r.email("a@example.com, b@example.com", rule)
	r.sender.MailsPerHour = 5
	for i := range 4 {
		r.raise(rule, fmt.Sprintf("early %d", i))
		r.sent(6 * time.Minute)
	}
	if n := len(srv.Mails()); n != 2 {
		t.Fatalf("%d mails to 2 people with a limit of 5", n)
	}
	stored, err := r.db.Alerts().Channel(t.Context(), ch.ID)
	r.must(err)
	since := stored.LastErrorAt
	if !strings.Contains(stored.LastError, "hourly limit") || since == 0 {
		t.Fatalf("the channel says %q", stored.LastError)
	}
	// Nor may a test be sent.
	if err := r.sender.Test(t.Context(), ch, Tester{}); err == nil || !strings.Contains(err.Error(), "hourly limit") {
		t.Fatalf("a test: %v", err)
	}
	r.sent(37 * time.Minute)
	got := srv.Mails()
	if len(got) != 3 {
		t.Fatalf("%d mails after the hour", len(got))
	}
	last := parseMail(t, got[2].Data)
	if !strings.HasPrefix(last.subject, "2 new alerts") || !strings.Contains(last.text, "This mail is late") || !strings.Contains(last.html, "This mail is late") {
		t.Fatalf("%s: %s", last.subject, last.text)
	}
	stored, err = r.db.Alerts().Channel(t.Context(), ch.ID)
	r.must(err)
	if stored.LastError != "" {
		t.Fatalf("still says %q", stored.LastError)
	}
	// A limit below the recipients of one mail does not stop a channel.
	r.sender.MailsPerHour = 1
	r.raise(rule, "alone")
	r.sent(time.Hour)
	if n := len(srv.Mails()); n != 4 {
		t.Fatalf("%d mails", n)
	}
}

// Only what is sent is counted: not when another server was faster, the 5
// minutes are not over, or the alerts have been deleted.
func TestEmailCountsWhatIsSent(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.now = r.now.Truncate(time.Hour).Add(time.Hour)
	rule := r.rule(storage.AlertFindingNew)
	ch, srv := r.email("a@example.com, b@example.com", rule)
	counted := func() (n int) {
		t.Helper()
		r.must(r.db.QueryRowContext(t.Context(), `SELECT COALESCE(SUM(mails), 0) FROM alert_mails`).Scan(&n))
		return n
	}
	other := r.server()
	other.SMTP = r.sender.SMTP
	r.raise(rule, "one")
	r.now = r.now.Add(time.Minute)
	// Both servers have found the channel due.
	var wg sync.WaitGroup
	for _, s := range []*Channels{r.sender, other} {
		wg.Go(func() {
			if err := s.sendNext(t.Context(), ch.ID); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(srv.Mails()) != 1 || counted() != 2 {
		t.Fatalf("two servers: %d mails, %d counted", len(srv.Mails()), counted())
	}
	r.raise(rule, "two")
	r.now = r.now.Add(time.Minute)
	r.must(r.sender.sendNext(t.Context(), ch.ID))
	if len(srv.Mails()) != 1 || counted() != 2 {
		t.Fatalf("within 5 minutes: %d mails, %d counted", len(srv.Mails()), counted())
	}
	r.exec(`DELETE FROM alerts`)
	r.now = r.now.Add(10 * time.Minute)
	r.must(r.sender.sendNext(t.Context(), ch.ID))
	if len(srv.Mails()) != 1 || counted() != 2 {
		t.Fatalf("deleted alerts: %d mails, %d counted", len(srv.Mails()), counted())
	}
}

func TestEmailTest(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	ch, srv := r.email("a@example.com")
	r.must(r.sender.Test(t.Context(), ch, Tester{}))
	if got := srv.Mails(); len(got) != 1 || !strings.HasPrefix(parseMail(t, got[0].Data).subject, "Test message: the channel “On call”") {
		t.Fatalf("%+v", got)
	}
	r.sender.SMTP = nil
	if err := r.sender.Test(t.Context(), ch, Tester{}); err == nil || err.Error() != noMailServer {
		t.Fatalf("without a mail server: %v", err)
	}
}

func TestEmailRecipients(t *testing.T) {
	w := NewChannels(nil, notify.NewWebhookClient(notify.Allowed{}), "", nil)
	if _, err := w.CheckNew(t.Context(), ChannelEmail, storage.ChannelSettings{settingRecipients: "a@example.com"}); err == nil || err.Error() != noMailServer {
		t.Fatalf("without a mail server: %v", err)
	}
	// What is there can still be changed.
	if _, err := w.CheckChange(t.Context(), ChannelEmail, nil); err != nil {
		t.Fatal(err)
	}
	w.SMTP = &notify.SMTP{}
	many := strings.Repeat("a@example.com,", 1)
	for i := range maxRecipients {
		many += fmt.Sprintf("r%d@example.com,", i)
	}
	for _, bad := range []string{"", ",", "a", "a@", "Name <a@example.com>", `"a b"@example.com`, "<a@example.com>", "a@example.com\x00", "ä@example.com", many} {
		if target, err := w.CheckNew(t.Context(), ChannelEmail, storage.ChannelSettings{settingRecipients: bad}); err == nil {
			t.Errorf("%q: taken as %q", bad, target)
		}
	}
}

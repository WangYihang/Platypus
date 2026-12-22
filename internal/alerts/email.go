package alerts

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	settingRecipients = "recipients"
	maxRecipients     = 10
	emailText         = 14_000
	// maxReferences limits the mails a mail refers to.
	maxReferences = 20
	// emailSpacing groups the alerts, and limits the mails of a channel.
	emailSpacing = 5 * time.Minute
	// emailLate is when a mail says that it is late.
	emailLate = 2 * emailSpacing
)

// DefaultMailsPerHour is the limit of a project, counted by recipient.
const DefaultMailsPerHour = 200

const noMailServer = "this server has no mail server set; its operator sets one with --smtp-address"

var errUnread = &notify.SendError{Reason: "the earlier messages could not be read", Retry: true}

// Recipients splits what is stored or entered.
func Recipients(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) })
}

func checkEmail(_ context.Context, _ *Channels, changed storage.ChannelSettings) (string, error) {
	entered := changed[settingRecipients]
	if entered == "" {
		return "", nil
	}
	var list []string
	for _, r := range Recipients(entered) {
		if a, err := mail.ParseAddress(r); err != nil || a.Address != r || len(r) > 254 || strings.ContainsFunc(r, func(c rune) bool { return c <= ' ' || c > '~' || c == '"' }) {
			return "", fmt.Errorf("recipients: %q is not an email address", r)
		}
		if !slices.ContainsFunc(list, func(have string) bool { return strings.EqualFold(have, r) }) {
			list = append(list, r)
		}
	}
	if len(list) == 0 {
		return "", errors.New("recipients is required")
	}
	if len(list) > maxRecipients {
		return "", fmt.Errorf("recipients: a channel has at most %d", maxRecipients)
	}
	changed[settingRecipients] = strings.Join(list, ", ")
	return changed[settingRecipients], nil
}

func sendEmail(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	if w.SMTP == nil {
		return &notify.SendError{Reason: noMailServer, Retry: true}
	}
	var earlier []string
	if m.delivery != "" {
		var err error
		if earlier, err = w.db.Alerts().ToldIn(ctx, m.delivery, maxReferences); err != nil {
			return errUnread
		}
		due, err := w.db.Alerts().DueSince(ctx, m.delivery)
		if err != nil {
			return errUnread
		}
		if m.now.Sub(due) > emailLate {
			m.late = "This mail is late: the first of what it tells was due at " + utc(due) + "."
		}
	}
	to := Recipients(settings[settingRecipients])
	mail, err := m.email(w.SMTP, to, earlier)
	if err != nil {
		return errUnwritten
	}
	return w.SMTP.Send(ctx, to, mail)
}

// email is m as a mail. earlier are the deliveries that told of the alerts
// that are over now, the oldest first: it refers to their mails, by which
// mail programs build a thread.
func (m message) email(server *notify.SMTP, to, earlier []string) ([]byte, error) {
	from, err := mail.ParseAddress(server.From)
	if err != nil {
		return nil, err
	}
	id := func(delivery string) string { return "<" + delivery + "@" + server.Domain() + ">" }
	own := m.delivery
	if own == "" {
		own = uuid.NewString()
	}
	var b bytes.Buffer
	parts := multipart.NewWriter(&b)
	header := func(name, value string) { fmt.Fprintf(&b, "%s: %s\r\n", name, value) }
	header("From", from.String())
	header("To", strings.Join(to, ",\r\n "))
	// It encodes line breaks, so that no name adds a header.
	header("Subject", mime.QEncoding.Encode("utf-8", m.title()))
	header("Date", m.now.UTC().Format(time.RFC1123Z))
	header("Message-ID", id(own))
	if len(earlier) > 0 {
		refs := make([]string, len(earlier))
		for i, d := range earlier {
			refs[i] = id(d)
		}
		header("In-Reply-To", refs[len(refs)-1])
		header("References", strings.Join(refs, "\r\n "))
	}
	header("Auto-Submitted", "auto-generated")
	header("MIME-Version", "1.0")
	header("Content-Type", `multipart/alternative; boundary="`+parts.Boundary()+`"`)
	b.WriteString("\r\n")
	for _, part := range [][2]string{{"text/plain", m.emailText()}, {"text/html", m.emailHTML()}} {
		w, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type": {part[0] + "; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		q := quotedprintable.NewWriter(w)
		if _, err := q.Write([]byte(part[1])); err != nil {
			return nil, err
		}
		if err := q.Close(); err != nil {
			return nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// why tells a recipient where the mail comes from.
func (m message) why() string {
	return fmt.Sprintf("You get this because an admin of the project %s on Platypus entered your address in the channel %s. They can remove it.",
		shorten(m.project.Name, 200, plain), m.channel)
}

func (m message) lateLine(end string) string {
	if m.late == "" {
		return ""
	}
	return m.late + end
}

func (m message) emailText() string {
	href, label := m.link()
	return m.title() + "\n\n" + m.lateLine("\n\n") + m.text(emailText, plain) + "\n\n" + label + ": " + href + "\n\n-- \n" + m.why() + "\n"
}

func (m message) emailHTML() string {
	href, label := m.link()
	lines := strings.Split(m.text(emailText, html.EscapeString), "\n")
	return "<!DOCTYPE html><html><body style=\"font-family:sans-serif;font-size:14px\">\n<h3>" + html.EscapeString(m.title()) +
		"</h3>\n<p>" + m.lateLine("</p>\n<p>") + strings.Join(lines, "<br>\n") + "</p>\n<p><a href=\"" + html.EscapeString(href) + "\">" + label +
		"</a></p>\n<p style=\"color:#666;font-size:12px\">" + html.EscapeString(m.why()) + "</p>\n</body></html>\n"
}

// reserveMails counts the mails of ch's next message towards what its
// project may send in an hour. until is when it may, zero for now.
func (w *Channels) reserveMails(ctx context.Context, ch *storage.AlertChannel) (until time.Time, err error) {
	if ch.Kind != ChannelEmail || w.SMTP == nil {
		return time.Time{}, nil
	}
	n := len(Recipients(ch.Target))
	return w.db.Alerts().ReserveMails(ctx, ch.ProjectID, n, w.MailsPerHour, w.now())
}

const mailLimit = "the hourly limit of mails of the project is reached"

func (w *Channels) mailLimitReached(until time.Time) string {
	return fmt.Sprintf("%s (%d, one per recipient); more are sent from %s on", mailLimit, w.MailsPerHour, utc(until))
}

// holdMails lets ch wait until its project may send mails again. Its
// alerts are collected until then.
func (w *Channels) holdMails(ctx context.Context, ch *storage.AlertChannel, until time.Time) error {
	since := w.now()
	if strings.HasPrefix(ch.LastError, mailLimit) {
		since = time.UnixMilli(ch.LastErrorAt)
	}
	return w.db.Alerts().HoldChannel(ctx, ch.ID, w.mailLimitReached(until), until, since)
}

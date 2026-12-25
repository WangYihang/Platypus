package alerts

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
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
			m.late = mailLate.In(m.language, utc(due))
		}
	}
	if m.summary != nil && settings[SettingWeeklyReport] != "" {
		w.attachReport(ctx, &m)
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
	if m.report == nil {
		header("Content-Type", `multipart/alternative; boundary="`+parts.Boundary()+`"`)
		b.WriteString("\r\n")
		if err := m.writeTexts(parts); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}
	header("Content-Type", `multipart/mixed; boundary="`+parts.Boundary()+`"`)
	b.WriteString("\r\n")
	m.brief = true
	if err := m.writeMixed(parts); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// writeTexts writes the mail twice, for programs with and without HTML.
func (m message) writeTexts(parts *multipart.Writer) error {
	for _, part := range [][2]string{{"text/plain", m.emailText()}, {"text/html", m.emailHTML()}} {
		w, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type": {part[0] + "; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return err
		}
		q := quotedprintable.NewWriter(w)
		if _, err := q.Write([]byte(part[1])); err != nil {
			return err
		}
		if err := q.Close(); err != nil {
			return err
		}
	}
	return parts.Close()
}

// writeMixed writes the texts and the report.
func (m message) writeMixed(parts *multipart.Writer) error {
	var texts bytes.Buffer
	both := multipart.NewWriter(&texts)
	if err := m.writeTexts(both); err != nil {
		return err
	}
	w, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {`multipart/alternative; boundary="` + both.Boundary() + `"`}})
	if err != nil {
		return err
	}
	if _, err := w.Write(texts.Bytes()); err != nil {
		return err
	}
	name := map[string]string{"filename": m.reportName()}
	w, err = parts.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"application/pdf"}, "Content-Transfer-Encoding": {"base64"}, "Content-Disposition": {mime.FormatMediaType("attachment", name)},
	})
	if err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString(m.report)
	for len(encoded) > 0 {
		n := min(76, len(encoded)) // the most that a line of a mail has
		if _, err := io.WriteString(w, encoded[:n]+"\r\n"); err != nil {
			return err
		}
		encoded = encoded[n:]
	}
	return parts.Close()
}

// reportName is that of the file, without characters that a system refuses.
func (m message) reportName() string {
	project := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, shorten(m.project.Name, 100, plain))
	return reportName.In(m.language, project, m.localTime(m.summary.From, time.DateOnly), m.localTime(m.summary.To, time.DateOnly))
}

// why tells a recipient where the mail comes from.
func (m message) why() string {
	return mailWhy.In(m.language, shorten(m.project.Name, 200, plain), m.channel)
}

func (m message) lateLine(end string) string {
	if m.late == "" {
		return ""
	}
	return m.late + end
}

// emailBody has only the counts when the report has the rest.
func (m message) emailBody(clean func(string) string) string {
	text := m.text(emailText, clean)
	switch {
	case m.report != nil:
		return text + "\n\n" + clean(seeAttached.In(m.language))
	case m.noReport:
		return strings.TrimRight(text, "\n") + "\n\n" + clean(notAttached.In(m.language)) + "\n"
	}
	return text
}

func (m message) emailText() string {
	href, label := m.link()
	return m.title() + "\n\n" + m.lateLine("\n\n") + m.emailBody(plain) + "\n\n" + label + colon.In(m.language) + href + "\n\n-- \n" + m.why() + "\n"
}

func (m message) emailHTML() string {
	href, label := m.link()
	lines := strings.Split(m.emailBody(html.EscapeString), "\n")
	for i, l := range lines {
		if m.summary != nil && strings.HasPrefix(l, m.web+"/") {
			lines[i] = `<a href="` + html.EscapeString(l) + `">` + html.EscapeString(l) + `</a>`
		}
	}
	return "<!DOCTYPE html><html lang=\"" + string(m.language) + "\"><body style=\"font-family:sans-serif;font-size:14px\">\n<h3>" + html.EscapeString(m.title()) +
		"</h3>\n<p>" + m.lateLine("</p>\n<p>") + strings.Join(lines, "<br>\n") + "</p>\n<p><a href=\"" + html.EscapeString(href) + "\">" + label +
		"</a></p>\n<p style=\"color:#666;font-size:12px\">" + html.EscapeString(m.why()) + "</p>\n</body></html>\n"
}

// mails are those of a message to ch, nil when it sends none.
func (w *Channels) mails(ch *storage.AlertChannel) *storage.Mails {
	if ch.Kind != ChannelEmail || w.SMTP == nil {
		return nil
	}
	return &storage.Mails{ProjectID: ch.ProjectID, N: len(Recipients(ch.Target)), Limit: w.MailsPerHour}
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

package alerts

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ownPart is a piece of what a template made.
type ownPart struct {
	Text    string
	Link    bool
	authors bool // written in the template, not a value of a host
}

var (
	webLink = regexp.MustCompile(`https?://[^\s<>"'|\\\[\]()（），。；、]+`)
	// openLink ends in a path, so a value that follows cannot choose the server.
	openLink = regexp.MustCompile(`https?://[^\s<>"'|\\\[\]()（），。；、/?#]+[/?#][^\s<>"'|\\\[\]()（），。；、]*$`)
)

// linker writes what a template made with its links.
type linker struct {
	out  []ownPart
	open bool // the last part is a link that may go on
}

// linked makes links of the addresses that the author wrote, and of href.
// Values of hosts never become one, but may be a part of the author's.
func linked(parts []ownPart, href string) []ownPart {
	var l linker
	size := 0
	for _, p := range parts {
		if size += utf8.RuneCountInString(p.Text); size > MaxTemplateText {
			l.add("…", false)
			break
		}
		switch {
		case p.authors:
			l.authors(p.Text)
		case l.open:
			l.longer(url.PathEscape(p.Text))
		default:
			l.add(p.Text, p.Text == href)
		}
	}
	return trimmed(closed(l.out))
}

func (l *linker) add(text string, link bool) {
	if text != "" {
		l.out = append(l.out, ownPart{Text: text, Link: link})
	}
}

func (l *linker) longer(text string) { l.out[len(l.out)-1].Text += text }

func (l *linker) authors(text string) {
	if l.open {
		end := strings.IndexFunc(text, endsLink)
		if end < 0 {
			l.longer(text)
			return
		}
		l.longer(text[:end])
		text = text[end:]
	}
	l.open = openLink.MatchString(text)
	at := 0
	for _, m := range webLink.FindAllStringIndex(text, -1) {
		l.add(text[at:m[0]], false)
		l.add(text[m[0]:m[1]], true)
		at = m[1]
	}
	l.add(text[at:], false)
}

// closed has the punctuation behind a link in the text again.
func closed(parts []ownPart) []ownPart {
	var out []ownPart
	for _, p := range parts {
		n := len(out)
		switch {
		case p.Link:
			address := strings.TrimRight(p.Text, ".,;:!?")
			out = append(out, ownPart{Text: address, Link: true})
			if after := p.Text[len(address):]; after != "" {
				out = append(out, ownPart{Text: after})
			}
		case n > 0 && !out[n-1].Link:
			out[n-1].Text += p.Text
		default:
			out = append(out, p)
		}
	}
	return out
}

func endsLink(r rune) bool { return strings.ContainsRune(" \t\r\n<>\"'|\\[]()（），。；、", r) }

// trimmed has no spaces and lines around the text, and no more than one empty
// line in it.
func trimmed(parts []ownPart) []ownPart {
	for i := range parts {
		if parts[i].Link {
			continue
		}
		t := manyLines.ReplaceAllString(parts[i].Text, "\n\n")
		if i == 0 {
			t = strings.TrimLeft(t, " \t\r\n")
		}
		if i == len(parts)-1 {
			t = strings.TrimRight(t, " \t\r\n")
		}
		parts[i].Text = t
	}
	return parts
}

var manyLines = regexp.MustCompile(`\n[ \t\r]*\n[ \t\r\n]*\n`)

func plainOwn(parts []ownPart) string { return writeOwn(parts, plain, plain) }

// writeOwn writes parts for a service: clean makes a text safe, link writes a
// link.
func writeOwn(parts []ownPart, clean, link func(string) string) string {
	var b strings.Builder
	for _, p := range parts {
		if p.Link {
			b.WriteString(link(p.Text))
		} else {
			b.WriteString(clean(p.Text))
		}
	}
	return b.String()
}

// shorterOwn is parts without their end.
func shorterOwn(parts []ownPart) []ownPart {
	n := len(parts) - 1
	last := parts[n]
	out := append([]ownPart(nil), parts[:n]...)
	runes := []rune(strings.TrimSuffix(last.Text, "…"))
	if last.Link || len(runes) < 20 {
		if n == 0 {
			return nil
		}
		return out
	}
	last.Text = string(runes[:len(runes)*9/10]) + "…"
	return append(out, last)
}

package alerts

import (
	_ "embed"
	"html/template"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

var (
	// mailMark is docs/brand/mark.svg, from website/scripts/brand.ts.
	//go:embed mail/mark.png
	mailMark []byte
	//go:embed mail/mail.html
	mailSource string
)

var mailTemplate = template.Must(template.New("mail").Funcs(template.FuncMap{
	// mso is for Outlook on Windows alone, which needs a table of a fixed width.
	"mso": func(s template.HTML) template.HTML { return "<!--[if mso]>" + s + "<![endif]-->" },
}).Parse(mailSource))

// tone is a severity, whose colours are those of the web UI (lib/severity.ts),
// darker ones on white.
type tone string

func (t tone) Class() string {
	switch t {
	case storage.SeverityCritical, storage.SeverityHigh:
		return "red"
	case storage.SeverityMedium:
		return "amber"
	}
	return "grey"
}

func (t tone) Colour() template.CSS {
	return map[string]template.CSS{"red": "#cb2a2f", "amber": "#a35200", "grey": "#666666"}[t.Class()]
}

func (t tone) Border() template.CSS {
	return map[string]template.CSS{"red": "#f3b8ba", "amber": "#ecc99a", "grey": "#d4d4d4"}[t.Class()]
}

// mailPage is what mail/mail.html shows.
type mailPage struct {
	Language, Subject, Heading, Project, Period, Late string
	Figures                                           []mailFigure
	RowsTitle                                         string
	Rows                                              []mailRow
	Hosts                                             []mailHost
	More                                              string
	Notes                                             []string
	File, FileNote                                    string
	Href, Button, OrOpen, Why                         string
}

type mailFigure struct {
	Value       int
	Label, Note string
	Urgent      bool
}

// mailRow is an alert, a host, an event, a task or a part of a summary.
type mailRow struct {
	Text, Tag, Host string
	Tone            tone
	Lines           []string
	Href            string
}

func (m message) emailHTML() (string, error) {
	l := m.language
	p := mailPage{Language: string(l), Subject: m.title(), Project: shorten(m.project.Name, 200, plain), Late: m.late, More: openDetails.In(l), OrOpen: orOpen.In(l), Why: m.why()}
	p.Href, p.Button = m.link()
	switch {
	case m.test != nil:
		p.Heading, p.Notes = testWord.In(l), []string{m.testText()}
	case m.summary != nil:
		m.summaryPage(&p)
	case m.hostsAbout != nil:
		m.hostsPage(&p)
	case m.account != nil:
		a := m.account
		p.Heading, p.Period, p.Notes = a.title, a.line, a.lines()[1:]
	default:
		if p.Heading = m.news(); p.Heading == "" {
			p.Heading = deletedWord.In(l)
		}
		m.newsPage(&p)
	}
	var b strings.Builder
	err := mailTemplate.Execute(&b, p)
	return b.String(), err
}

func (m message) newsPage(p *mailPage) {
	lines, rest := m.told(emailText, plain)
	for _, l := range lines {
		row := mailRow{Text: l.text}
		if tag, text, ok := strings.Cut(l.text, "] "); ok && strings.HasPrefix(tag, "[") {
			row = mailRow{Text: text, Tag: tag[1:], Tone: m.toneOf(tag[1:])}
		}
		// The host has a place of its own.
		for _, between := range []string{colon.In(m.language), comma.In(m.language)} {
			if text, ok := strings.CutPrefix(row.Text, l.host+between); ok && l.host != "" {
				row.Text, row.Host = text, l.host
				break
			}
		}
		if l.project != "" {
			row.Host = strings.TrimSuffix(l.project+dot+row.Host, dot)
		}
		p.Rows = append(p.Rows, row)
	}
	if rest != "" {
		p.Notes = []string{rest}
	}
}

// toneOf is the severity of which tag is the word, "" for another tag.
func (m message) toneOf(tag string) tone {
	i := slices.IndexFunc(Severities, func(s string) bool { return severityWord(m.language, s) == tag })
	if i < 0 {
		return ""
	}
	return tone(Severities[i])
}

func (m message) summaryPage(p *mailPage) {
	l := m.language
	day := dateFormat.In(l)
	p.Heading, p.Period = weeklyWord.In(l), periodOf.In(l, m.localTime(m.summary.From, day), m.localTime(m.summary.To, day))
	if m.report == nil {
		for _, part := range m.summaryParts() {
			row := mailRow{Text: part.head, Lines: part.lines}
			if part.path != "" {
				row.Href = m.web + part.path
			}
			p.Rows = append(p.Rows, row)
		}
		if m.noReport {
			p.Notes = []string{notAttached.In(l)}
		}
		return
	}
	for _, f := range m.digest.Figures {
		p.Figures = append(p.Figures, mailFigure{f.Value, f.Label, strings.Join(f.Notes, comma.In(l)), f.Severity != ""})
	}
	for _, t := range m.digest.Tasks {
		p.RowsTitle = firstTasks.In(l)
		row := mailRow{Text: t.What, Host: t.Host}
		if t.Severity != "" {
			row.Text, row.Tag, row.Tone = t.Alert, severityWord(l, t.Severity), tone(t.Severity)
		}
		p.Rows = append(p.Rows, row)
	}
	p.File, p.FileNote = m.reportName(), attachedFile.In(l, m.digest.Pages, (len(m.report)+1023)/1024)
}

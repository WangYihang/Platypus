package alerts

import (
	_ "embed"
	"html/template"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// The strip of a mail has the lines of the cover of a report, and the mark is
// website/public/favicon.svg.
var (
	//go:embed mail/wave.png
	mailWave []byte
	//go:embed mail/mark.png
	mailMark []byte
	//go:embed mail/mail.html
	mailSource string
)

var mailTemplate = template.Must(template.New("mail").Funcs(template.FuncMap{
	"add": func(a, b int) int { return a + b },
	// mso is for Outlook on Windows alone, which needs tables of a fixed width.
	"mso": func(s template.HTML) template.HTML { return "<!--[if mso]>" + s + "<![endif]-->" },
}).Parse(mailSource))

// tone is the colour of a severity, "" for that of the text.
type tone string

var toneColours = map[tone]template.CSS{"critical": "#9b1c31", "high": "#b4380e", "medium": "#8a5a00", "low": "#1f5fa8", "soft": "#5b6472"}

func (t tone) Class() string {
	if t == "" {
		return "ink"
	}
	return string(t)
}

// Line is the class of a line, which only the urgent ones have.
func (t tone) Line() string { return t.Class() + "-line" }

func (t tone) Colour() template.CSS {
	if c, ok := toneColours[t]; ok {
		return c
	}
	return "#16181d"
}

// mailPage is what mail/mail.html shows.
type mailPage struct {
	Language, Subject, Heading, Project, Period, Late string
	Tiles                                             []mailTile
	TasksTitle                                        string
	Tasks                                             []mailTask
	Rows                                              []mailRow
	More                                              string
	Notes                                             []string
	Href, Button, File, FileNote, Why                 string
}

type mailTile struct {
	Value int
	Label string
	Notes []string
	Tone  tone
}

type mailTask struct{ What, Host string }

// mailRow is an alert, a host, an event or a part of a summary.
type mailRow struct {
	Label      string
	Tone       tone
	Text, Href string
	Lines      []string
}

func (m message) emailHTML() (string, error) {
	l := m.language
	p := mailPage{Language: string(l), Subject: m.title(), Project: shorten(m.project.Name, 200, plain), Late: m.late, More: openDetails.In(l), Why: m.why()}
	p.Href, p.Button = m.link()
	switch {
	case m.test:
		p.Heading, p.Notes = testWord.In(l), []string{testText.In(l)}
	case m.summary != nil:
		m.summaryPage(&p)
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
	for _, line := range lines {
		row := mailRow{Text: line}
		if label, text, ok := strings.Cut(line, "] "); ok && strings.HasPrefix(label, "[") {
			row = mailRow{Label: label[1:], Tone: m.toneOf(label[1:]), Text: text}
		}
		p.Rows = append(p.Rows, row)
	}
	if rest != "" {
		p.Notes = []string{rest}
	}
}

// toneOf is the severity of which label is the word.
func (m message) toneOf(label string) tone {
	i := slices.IndexFunc(Severities, func(s string) bool { return severityWord(m.language, s) == label })
	if i < 0 || Severities[i] == storage.SeverityInfo {
		return "soft"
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
		p.Tiles = append(p.Tiles, mailTile{f.Value, f.Label, f.Notes, tone(f.Severity)})
	}
	p.TasksTitle = firstTasks.In(l)
	for _, t := range m.digest.Tasks {
		p.Tasks = append(p.Tasks, mailTask(t))
	}
	p.File, p.FileNote = attachedFile.In(l, m.reportName()), pagesAndSize.In(l, m.digest.Pages, (len(m.report)+1023)/1024)
}

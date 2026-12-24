package hostreport

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/operations"
)

// The PDF is a book: a cover, contents, numbered chapters that refer to each
// other, and the long lists in appendices. Its text is that of the HTML file.

type book struct {
	Language Language
	// Kind is what it is, Title whose, Footer says both and when.
	Kind, Title, Footer, ContentsTitle string
	// Cover has names and values, About says who made it.
	Cover    [][2]line
	About    string
	Made     time.Time
	Chapters []chapter
}

// part is a section of a chapter, or the start of one.
type part struct {
	ID, Number, Title string
	Blocks            []block
}

func (p *part) heading() string { return p.Number + "  " + p.Title }

type chapter struct {
	part
	Parts             []part
	NewPage, Appendix bool
}

// IDs of the places that are not a section of the report.
const (
	placeSummary   = "chapter-summary"
	placeAttention = "chapter-attention"
	placeHost      = "chapter-host"
	placeData      = "chapter-data"
	placeFacts     = "facts"
	placeSources   = "sources"
	placeVersions  = "versions"
)

// bookWriter writes a book. names are what a reference calls the places that
// are in it, found what the report says about each section.
type bookWriter struct {
	writer
	names map[string]string
	found map[string][]string
	leaks []*problem
}

func newBook(r *operations.HostReport, l Language) *book {
	w := &bookWriter{writer{l, r}, map[string]string{}, map[string][]string{}, nil}
	if r.Config != nil {
		w.leaks = w.problems(r.Config.Items)
	}
	d := w.document()
	b := &book{
		Language: l, Kind: d.Kind, Title: d.Title, Footer: d.Footer, Made: d.Made,
		ContentsTitle: l.t("Table of contents"), About: l.t("Made with Platypus, open source host management."),
	}
	b.Cover = w.cover()
	b.Chapters = w.outline()
	for i := range b.Chapters {
		c := &b.Chapters[i]
		w.name(&c.part, c.Appendix)
		for j := range c.Parts {
			w.name(&c.Parts[j], false)
		}
	}
	w.nameProblems()
	for i := range b.Chapters {
		c := &b.Chapters[i]
		c.Blocks = w.write(&c.part)
		for j := range c.Parts {
			c.Parts[j].Blocks = w.write(&c.Parts[j])
		}
	}
	return b
}

// outline has the chapters and sections with their numbers. A section
// without data has no place; the chapter on the data says why.
func (w *bookWriter) outline() []chapter {
	parts := func(chapter string, first []part, sections ...string) []part {
		for i := range w.r.Sections {
			if sec := &w.r.Sections[i]; sec.State == operations.ReportIncluded && slices.Contains(sections, sec.Section) {
				first = append(first, part{ID: sec.Section, Title: w.sectionTitle(sec)})
			}
		}
		for i := range first {
			first[i].Number = chapter + "." + strconv.Itoa(i+1)
		}
		return first
	}
	out := []chapter{
		{part: part{ID: placeSummary, Number: "1", Title: w.t("Summary")}},
		{part: part{ID: placeAttention, Number: "2", Title: w.t("What needs attention")}, Parts: parts("2", nil, "findings", "alerts", "config")},
		{part: part{ID: placeHost, Number: "3", Title: w.t("The host")}, Parts: parts("3", []part{{ID: placeFacts, Title: w.t("System")}}, "ssh", "logins", "containers", "listeners")},
		{part: part{ID: placeData, Number: "4", Title: w.t("State of the data")}, Parts: parts("4", []part{{ID: placeSources, Title: w.t("Sources")}, {ID: placeVersions, Title: w.t("Versions")}})},
	}
	for i := range out {
		out[i].NewPage = true
	}
	appendix := 'A'
	for i := range w.r.Sections {
		if sec := &w.r.Sections[i]; sec.State == operations.ReportIncluded && inAppendix(sec) {
			out = append(out, chapter{part: part{ID: sec.Section, Number: w.t("Appendix %s", string(appendix)), Title: w.sectionTitle(sec)}, NewPage: appendix == 'A', Appendix: true})
			appendix++
		}
	}
	return out
}

func (w *bookWriter) name(p *part, appendix bool) {
	if w.names[p.ID] = p.Number; !appendix {
		w.names[p.ID] = w.t("Section %s", p.Number)
	}
}

// nameProblems numbers the findings, and keeps which of them are about each
// section.
func (w *bookWriter) nameProblems() {
	add := func(section string, i int, about string) {
		id := problemID(section, i)
		w.names[id] = w.t("Section %s", w.number(section)+"."+strconv.Itoa(i+1))
		if w.names[about] != "" {
			w.found[about] = append(w.found[about], id)
		}
	}
	if w.names["findings"] != "" {
		for i := range w.r.Findings.Items {
			add("findings", i, sectionOf(w.r.Findings.Items[i].CheckID))
		}
	}
	if w.names["config"] != "" {
		for i, p := range w.leaks {
			add("config", i, sectionOf(p.category))
		}
	}
}

func problemID(section string, i int) string { return section + "." + strconv.Itoa(i) }

// number is that of a section in chapter 2.
func (w *bookWriter) number(section string) string {
	n := 0
	for _, s := range []string{"findings", "alerts", "config"} {
		if w.names[s] != "" {
			n++
		}
		if s == section {
			break
		}
	}
	return "2." + strconv.Itoa(n)
}

// sectionOf is the section with the data that a check looks at, by the first
// word of its name.
func sectionOf(check string) string {
	kind, _, _ := strings.Cut(check, ".")
	switch kind {
	case "autostart", "containers", "services":
		return kind
	case "ssh", "ssh_audit":
		return "ssh"
	case "network_security":
		return "listeners"
	case "package_audit":
		return "packages"
	case "env":
		return "environment"
	}
	return ""
}

// with is a sentence with other lines in the places of its %s.
func (w *bookWriter) with(sentence string, parts ...line) line {
	var out line
	rest := w.t(sentence)
	for _, p := range parts {
		before, after, _ := strings.Cut(rest, "%s")
		out = append(append(out, span{Text: before}), p...)
		rest = after
	}
	return append(out, span{Text: rest})
}

// ref refers to a place, with its page. The number of the page comes from the
// layout.
func (w *bookWriter) ref(id string) line {
	out := leadsTo(w.with("%s, page %s", text(w.names[id]), line{{PageOf: id}}), id)
	for i := range out {
		out[i].Whole = true
	}
	return out
}

// refs refers to the first few places.
func (w *bookWriter) refs(ids []string) line {
	const most = 8
	var out line
	for i, id := range ids[:min(most, len(ids))] {
		if i > 0 {
			out = append(out, span{Text: w.t("; ")})
		}
		out = append(out, w.ref(id)...)
	}
	if len(ids) > most {
		out = append(out, span{Text: w.t(" and %d more", len(ids)-most)})
	}
	return out
}

// captioned gives each table the title before it as its caption.
func (w *bookWriter) captioned(title string, blocks []block) []block {
	caption := title
	var out []block
	for i, b := range blocks {
		next := block{}
		if i+1 < len(blocks) {
			next = blocks[i+1]
		}
		switch b.Kind {
		case heading:
			caption = b.Line[0].Text
			switch next.Kind {
			case table, list, facts:
				continue
			case paragraph: // "None."
				blocks[i+1].Line = append(w.with("%s: ", line{{Text: caption, Style: strong}}), next.Line...)
				continue
			}
		case table, list, facts:
			b.Caption = caption
		}
		out = append(out, b)
	}
	return out
}

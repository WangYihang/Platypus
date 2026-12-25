// Package pdfbook draws a book as a PDF for A4 paper: a cover, contents, numbered
// chapters that refer to each other, and appendices.
//
// Its text may come from a host and is untrusted: a PDF has it as glyphs only,
// characters that would hide or reorder text are shown, no link is made from it,
// and what is too long is cut.
package pdfbook

import (
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/translate"
)

// The words of the layout itself.
var (
	tableNumber = translate.Both("Table %d", "表 %d")
	chartNumber = translate.Both("Figure %d", "图 %d")
	cutOnPage   = translate.Both("cut on page %d", "在第 %d 页截断")
	cutSections = translate.Both("Sections that were cut in this PDF: %d. See the table of contents.", "有 %d 节在 PDF 中被截断，见目录。")
)

// Book is what a PDF has.
type Book struct {
	Language translate.Language
	// CutHere ends a section that is too long.
	CutHere string
	// Kind is what it is, Title whose, Footer says both and when.
	Kind, Title, Footer, ContentsTitle string
	// Cover has names and values, About says who made it.
	Cover    [][2]Line
	About    string
	Made     time.Time
	Chapters []Chapter
}

// Part is a section of a chapter, or the start of one.
type Part struct {
	ID, Number, Title string
	Blocks            []Block
}

// Heading is its number and title.
func (p *Part) Heading() string { return p.Number + "  " + p.Title }

// Chapter is a part with sections.
type Chapter struct {
	Part
	Parts             []Part
	NewPage, Appendix bool
	// Flows is for a short one, which follows on a page as long as it fits.
	Flows bool
}

// With is a sentence with other lines in the places of its %s.
func With(sentence string, parts ...Line) Line {
	var out Line
	for _, p := range parts {
		before, after, _ := strings.Cut(sentence, "%s")
		out = append(append(out, Span{Text: before}), p...)
		sentence = after
	}
	return append(out, Span{Text: sentence})
}

// Ref refers to a place, with the page that the layout finds: format has a %s
// for its name and one for the page.
func Ref(format, name, id string) Line {
	out := LeadsTo(With(format, Text(name), Line{{PageOf: id}}), id)
	for i := range out {
		out[i].Whole = true
	}
	return out
}

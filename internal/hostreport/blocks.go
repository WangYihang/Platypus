package hostreport

import "time"

// A report is made into blocks once, in the language of its reader. HTML
// and PDF only draw them, so they say the same.

// style is how a piece of text looks. It is also its CSS class.
type style string

const (
	plain    style = ""
	strong   style = "strong"
	soft     style = "soft"
	code     style = "code"
	softCode style = "code soft"
	tag      style = "tag"
)

// span is a piece of text of one style, line a line of them.
type (
	span struct {
		Text  string
		Style style
		// Link is the ID of a place in the PDF that it leads to. PageOf
		// is one whose page number is the text.
		Link, PageOf string
		// Whole is for one that does not break over lines.
		Whole bool
	}
	line []span
)

type blockKind string

const (
	paragraph blockKind = "paragraph"
	// heading is one inside a section.
	heading blockKind = "heading"
	// preformatted keeps the line breaks of its text; so does note.
	preformatted blockKind = "preformatted"
	note         blockKind = "note"
	// warning has a line and then Items.
	warning blockKind = "warning"
	// list has short Items, in columns.
	list  blockKind = "list"
	table blockKind = "table"
	// facts are names and values: Rows of two cells.
	facts blockKind = "facts"
	// finding has Blocks that belong together.
	finding blockKind = "finding"
)

type block struct {
	Kind    blockKind
	Line    line
	Items   []line
	Columns []column
	Rows    [][]cell
	Blocks  []block
	// Only the PDF has these. ID and Number are for a finding: refer to it
	// by them. Caption is that of a table.
	ID, Number, Caption string
}

type column struct {
	Name string
	// Number is for a column of numbers.
	Number bool
	// Share is its part of the width on paper, 1 if not set.
	Share float64
}

// cell has lines. Link is the section it leads to.
type cell struct {
	Lines []line
	Link  string
}

type section struct {
	ID, Title string
	Blocks    []block
}

// document is a report in one language.
type document struct {
	Language Language
	// Kind is what it is, Title whose, Footer says both and when.
	Kind, Title, Footer string
	Made                time.Time
	Head                []block
	ContentsTitle       string
	Contents            block
	Sections            []section
	// Appendix has the long lists, in small type.
	AppendixTitle string
	Appendix      []section
}

func text(s string) line { return line{{Text: s}} }

func styled(s string, st style) line { return line{{Text: s, Style: st}} }

func para(l line) block { return block{Kind: paragraph, Line: l} }

func softPara(s string) block { return para(styled(s, soft)) }

func title(s string) block { return block{Kind: heading, Line: text(s)} }

// one is a cell of one line.
func one(spans ...span) cell { return cell{Lines: []line{spans}} }

func txt(s string) cell { return one(span{Text: s}) }

func mono(s string) cell { return one(span{Text: s, Style: code}) }

// lines is a cell with a line for each text.
func lines(st style, texts ...string) cell {
	c := cell{}
	for _, s := range texts {
		c.add(s, st)
	}
	return c
}

// add adds a line, unless it is empty.
func (c *cell) add(s string, st style) {
	if s != "" {
		c.Lines = append(c.Lines, styled(s, st))
	}
}

func rowsOf[T any](items []T, row func(T) []cell) [][]cell {
	rows := make([][]cell, len(items))
	for i, item := range items {
		rows[i] = row(item)
	}
	return rows
}

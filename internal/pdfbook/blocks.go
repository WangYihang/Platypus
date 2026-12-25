package pdfbook

// A report is made into blocks once, in the language of its reader. HTML
// and PDF only draw them, so they say the same.

// Style is how a piece of text looks. It is also its CSS class.
type Style string

const (
	Plain    Style = ""
	Strong   Style = "strong"
	Soft     Style = "soft"
	Code     Style = "code"
	SoftCode Style = "code soft"
	Tag      Style = "tag"
)

// Span is a piece of text of one style, Line a line of them.
type (
	Span struct {
		Text  string
		Style Style
		// Link is the ID of a place in the PDF that it leads to. PageOf
		// is one whose page number is the text.
		Link, PageOf string
		// Whole is for one that does not break over lines.
		Whole bool
		// Meter, from 0 to 1, is a bar at the left of a text in a table.
		Meter float64
	}
	Line []Span
)

type BlockKind string

const (
	Paragraph BlockKind = "paragraph"
	// Heading is one inside a section.
	Heading BlockKind = "heading"
	// Preformatted keeps the line breaks of its text; so does Note.
	Preformatted BlockKind = "preformatted"
	Note         BlockKind = "note"
	// Warning has a line and then Items.
	Warning BlockKind = "warning"
	// List has short Items, in columns.
	List  BlockKind = "list"
	Table BlockKind = "table"
	// Facts are names and values: Rows of two cells.
	Facts BlockKind = "facts"
	// Finding has Blocks that belong together.
	Finding BlockKind = "finding"
	// Figures are a few numbers side by side, Stacks columns of parts. Only
	// the PDF draws these.
	Figures BlockKind = "figures"
	Stacks  BlockKind = "stacks"
)

type Block struct {
	Kind    BlockKind
	Line    Line
	Items   []Line
	Columns []Column
	Rows    [][]Cell
	Blocks  []Block
	// Only the PDF has these. ID and Number are for a finding: refer to it
	// by them. Caption is that of a table.
	ID, Number, Caption string
	Figures             []Figure
	Chart               Chart
}

type Column struct {
	Name string
	// Number is for a column of numbers.
	Number bool
	// Share is its part of the width on paper, 1 if not set.
	Share float64
}

// Cell has lines. Link is the section it leads to.
type Cell struct {
	Lines []Line
	Link  string
}

// Text is a line of plain text.
func Text(s string) Line { return Line{{Text: s}} }

// Styled is a line in one style.
func Styled(s string, st Style) Line { return Line{{Text: s, Style: st}} }

// Para is a paragraph, SoftPara one in grey, Title a heading.
func Para(l Line) Block { return Block{Kind: Paragraph, Line: l} }

func SoftPara(s string) Block { return Para(Styled(s, Soft)) }

func Title(s string) Block { return Block{Kind: Heading, Line: Text(s)} }

// CellOf is a cell of one line.
func CellOf(spans ...Span) Cell { return Cell{Lines: []Line{spans}} }

// TextCell is a cell of plain text, CodeCell one of code.
func TextCell(s string) Cell { return CellOf(Span{Text: s}) }

func CodeCell(s string) Cell { return CellOf(Span{Text: s, Style: Code}) }

// LinesCell is a cell with a line for each text.
func LinesCell(st Style, texts ...string) Cell {
	c := Cell{}
	for _, s := range texts {
		c.Add(s, st)
	}
	return c
}

// Add adds a line, unless it is empty.
func (c *Cell) Add(s string, st Style) {
	if s != "" {
		c.Lines = append(c.Lines, Styled(s, st))
	}
}

// RowsOf makes a row of each item.
func RowsOf[T any](items []T, row func(T) []Cell) [][]Cell {
	rows := make([][]Cell, len(items))
	for i, item := range items {
		rows[i] = row(item)
	}
	return rows
}

package hostreport

import "github.com/WangYihang/Platypus/internal/pdfbook"

// The words of the blocks that a report is made of.

type (
	style   = pdfbook.Style
	span    = pdfbook.Span
	line    = pdfbook.Line
	block   = pdfbook.Block
	column  = pdfbook.Column
	cell    = pdfbook.Cell
	book    = pdfbook.Book
	part    = pdfbook.Part
	chapter = pdfbook.Chapter
)

const (
	plain    = pdfbook.Plain
	strong   = pdfbook.Strong
	soft     = pdfbook.Soft
	code     = pdfbook.Code
	softCode = pdfbook.SoftCode
	tag      = pdfbook.Tag

	paragraph    = pdfbook.Paragraph
	heading      = pdfbook.Heading
	preformatted = pdfbook.Preformatted
	note         = pdfbook.Note
	warning      = pdfbook.Warning
	list         = pdfbook.List
	table        = pdfbook.Table
	facts        = pdfbook.Facts
	finding      = pdfbook.Finding
)

var (
	text          = pdfbook.Text
	styled        = pdfbook.Styled
	para          = pdfbook.Para
	softPara      = pdfbook.SoftPara
	title         = pdfbook.Title
	one           = pdfbook.CellOf
	txt           = pdfbook.TextCell
	mono          = pdfbook.CodeCell
	lines         = pdfbook.LinesCell
	leadsTo       = pdfbook.LeadsTo
	showInvisible = pdfbook.ShowInvisible
)

func rowsOf[T any](items []T, row func(T) []cell) [][]cell { return pdfbook.RowsOf(items, row) }
